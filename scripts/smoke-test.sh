#!/bin/bash
# OpenClash 本地冒烟测试（Linux / WSL）
#
# 用法：bash scripts/smoke-test.sh
#
# 脚本会：
#   1. 用当前源码编译 Go 后端（linux/<当前架构>）；
#   2. 使用 vendor/cores 中的 mihomo 内核（缺失时自动下载）；
#   3. 在临时目录以随机端口启动完整后端，验证：init、设置、配置 CRUD、订阅、
#      内核启停（真实 mihomo）、HTTP 代理转发、Clash 反代与 WebSocket、
#      管理员 Header、日志、Unix Socket 模式与 healthcheck；
#   4. 结束后清理所有临时文件与进程。
#
# 依赖：Go 1.23+、curl、gzip、python3（提供本地 HTTP 订阅源）。
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

# 清除外层可能存在的 OPENCLASH_* 变量，避免干扰
unset OPENCLASH_CONFIG_DIR OPENCLASH_DATA_DIR OPENCLASH_PROFILES_DIR OPENCLASH_ASSETS_DIR \
      OPENCLASH_CORE_PATH OPENCLASH_SOCKET_PATH OPENCLASH_LISTEN \
      OPENCLASH_GATEWAY_PREFIX OPENCLASH_APPDEST OPENCLASH_SHARE_DIR

ARCH="amd64"
case "$(uname -m)" in
  aarch64|arm64) ARCH="arm64" ;;
esac

GO_BIN="${GO_BIN:-}"
if [ -z "$GO_BIN" ]; then
  for c in "$(command -v go 2>/dev/null || true)" /opt/ocbuild/tools/go/bin/go /usr/local/go/bin/go; do
    if [ -n "$c" ] && [ -x "$c" ] && "$c" version >/dev/null 2>&1; then GO_BIN="$c"; break; fi
  done
fi
if [ -z "$GO_BIN" ]; then
  echo "错误：未找到 Go 工具链（可用 GO_BIN 指定）"
  exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "错误：需要 python3 以运行本地订阅源与 JSON 断言"
  exit 1
fi

MIHOMO_VERSION="${MIHOMO_VERSION:-v1.19.36}"
case "$ARCH" in
  amd64) CORE_FILE="mihomo-linux-amd64-compatible-${MIHOMO_VERSION}.gz" ;;
  arm64) CORE_FILE="mihomo-linux-arm64-${MIHOMO_VERSION}.gz" ;;
esac
CORE_CACHE_DIR="${CORE_CACHE_DIR:-$ROOT/vendor/cores}"
CORE_CACHE="$CORE_CACHE_DIR/$CORE_FILE"
if [ ! -s "$CORE_CACHE" ]; then
  mkdir -p "$CORE_CACHE_DIR"
  echo "下载 mihomo ${MIHOMO_VERSION} ..."
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 -o "$CORE_CACHE.part" "https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${CORE_FILE}" || exit 1
  else
    echo "错误：需要 curl 下载 mihomo"; exit 1
  fi
  mv "$CORE_CACHE.part" "$CORE_CACHE"
fi

TMP="$(mktemp -d "${TMPDIR:-/tmp}/openclash-smoke-XXXXXX")"
SRV_PID=""
SUB_PID=""
cleanup() {
  [ -n "$SRV_PID" ] && kill "$SRV_PID" 2>/dev/null
  [ -n "$SUB_PID" ] && kill "$SUB_PID" 2>/dev/null
  pkill -f "$TMP/core/mihomo -d $TMP/var" 2>/dev/null
  rm -rf "$TMP"
}
trap cleanup EXIT

# 选取 3 个互不相同且当前空闲的端口（避开 2xxxx 区间里已被占用的）
PORT_BASE=$(( (RANDOM % 1000) * 10 + 20000 ))
pick_ports() {
  local p found=0
  for p in $(seq "$PORT_BASE" $((PORT_BASE + 60))); do
    if ! (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null; then
      found=$((found + 1))
      printf '%s ' "$p"
      [ "$found" -ge 4 ] && return 0
    fi
  done
  return 1
}
read -r HTTP_PORT SUB_PORT MIXED_PORT DNS_PORT _ < <(pick_ports; echo)
HTTP_PORT="${HTTP_PORT:-$((PORT_BASE + 1))}"
SUB_PORT="${SUB_PORT:-$((PORT_BASE + 2))}"
MIXED_PORT="${MIXED_PORT:-$((PORT_BASE + 3))}"
DNS_PORT="${DNS_PORT:-$((PORT_BASE + 4))}"

PASS=0; FAIL=0; SKIP=0
ok() { PASS=$((PASS + 1)); echo "  PASS: $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL: $1"; }
skip() { SKIP=$((SKIP + 1)); echo "  SKIP: $1"; }
eq() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (期望 [$3] 实际 [$2])"; fi; }
has() { case "$2" in *"$3"*) ok "$1";; *) bad "$1 (未找到 [$3])";; esac; }
jget() { python3 -c "import json,sys; d=json.load(open(sys.argv[1])); print($2)" "$1" 2>/dev/null; }
code() { curl -sS -o /dev/null -w '%{http_code}' "$@" 2>/dev/null; }
post() { local data="${2:-}"; [ -n "$data" ] || data='{}'; curl -sS -X POST -H 'Content-Type: application/json' -d "$data" "$1" 2>/dev/null; }
put() { curl -sS -X PUT -H 'Content-Type: application/json' -d "$2" "$1" 2>/dev/null; }
json_body() { python3 -c 'import json,sys; print(json.dumps(dict(zip(sys.argv[1::2], sys.argv[2::2]))))' "$@"; }

echo "编译后端（linux/$ARCH）..."
mkdir -p "$TMP/core" "$TMP/etc" "$TMP/var" "$TMP/share/profiles" "$TMP/subsrv"
if ! (cd "$ROOT/src/server" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" "$GO_BIN" build -trimpath \
      -ldflags "-s -w -X main.Version=smoke" -o "$TMP/server" .); then
  echo "错误：后端编译失败"
  exit 1
fi
gzip -dc "$CORE_CACHE" > "$TMP/core/mihomo"
chmod 0755 "$TMP/core/mihomo"
cp -r "$ROOT/app/assets" "$TMP/assets"

export OPENCLASH_CONFIG_DIR="$TMP/etc"
export OPENCLASH_DATA_DIR="$TMP/var"
export OPENCLASH_PROFILES_DIR="$TMP/share/profiles"
export OPENCLASH_ASSETS_DIR="$TMP/assets"
export OPENCLASH_CORE_PATH="$TMP/core/mihomo"
export OPENCLASH_GATEWAY_PREFIX="/app/openclash"
export OPENCLASH_HELPER_SOCKET="$TMP/no-helper.sock"
BASE="http://127.0.0.1:$HTTP_PORT"
GW="$BASE/app/openclash"

echo "== init =="
if "$TMP/server" init > "$TMP/init.log" 2>&1; then ok "init 成功"; else bad "init 失败：$(cat "$TMP/init.log")"; fi
[ -f "$TMP/etc/settings.json" ] && ok "生成 settings.json" || bad "缺少 settings.json"
[ -f "$TMP/share/profiles/config.yaml" ] && ok "生成默认配置文件" || bad "缺少默认配置文件"
[ -f "$TMP/var/Country.mmdb" ] && ok "复制 GEO 数据" || bad "未复制 Country.mmdb"

echo "== 启动服务 =="
OPENCLASH_LISTEN="127.0.0.1:$HTTP_PORT" "$TMP/server" serve > "$TMP/server.out" 2>&1 &
SRV_PID=$!
for _ in $(seq 1 60); do curl -fsS "$BASE/api/health" >/dev/null 2>&1 && break; sleep 0.2; done
eq "health 200" "$(code "$BASE/api/health")" "200"
eq "网关前缀首页 200" "$(code "$GW")" "200"
has "首页注入 BASE" "$(curl -sS "$GW" 2>/dev/null)" 'window.__OC_BASE__ = "/app/openclash"'
eq "非管理员 403" "$(code -H 'X-Trim-Isadmin: false' "$BASE/api/status")" "403"
eq "管理员 200" "$(code -H 'X-Trim-Isadmin: true' "$BASE/api/status")" "200"
curl -sS "$BASE/api/status" > "$TMP/status.json"
eq "默认配置已选中" "$(jget "$TMP/status.json" 'd["settings"]["selected_profile"]')" "config.yaml"
eq "API 不返回 secret" "$(jget "$TMP/status.json" '"secret" in d["settings"]')" "False"

echo "== 自研面板与旧地址兼容 =="
eq "旧面板地址重定向" "$(code "$GW/panel/metacubexd/")" "302"
eq "旧面板地址重定向目标" "$(curl -sS -o /dev/null -w '%{redirect_url}' "$GW/panel/zashboard/" 2>/dev/null)" "$GW/#/panel"
eq "旧面板静态资源不再提供" "$(code "$GW/panel/metacubexd/assets/index.js")" "302"
for _ in $(seq 1 80); do
  curl -sS "$BASE/api/status" > "$TMP/status.json" 2>/dev/null || true
  [ "$(jget "$TMP/status.json" 'd["core"]["running"]')" = "True" ] && break
  sleep 0.25
done
eq "服务启动后内核自动运行" "$(jget "$TMP/status.json" 'd["core"]["running"]')" "True"
eq "自动启动后反代 /clash/version 200" "$(code "$GW/clash/version")" "200"

echo "== 设置（随机端口，避免冲突） =="
put "$BASE/api/settings" "{\"mixed_port\":$MIXED_PORT,\"dns_port\":$DNS_PORT}" > "$TMP/put.json"
eq "修改端口 ok" "$(jget "$TMP/put.json" 'd.get("ok")')" "True"
eq "非法端口 → 400" "$(code -X PUT -H 'Content-Type: application/json' -d '{"mixed_port":0}' "$BASE/api/settings")" "400"

echo "== 启动内核（真实 mihomo） =="
curl -sS -X POST "$BASE/api/core/start" > "$TMP/start.json"
eq "core start ok" "$(jget "$TMP/start.json" 'd.get("ok") == True and d["core"]["running"] == True')" "True"
has "内核版本" "$(jget "$TMP/start.json" 'd["core"].get("version","")')" "v1.19"
curl -sS "$GW/clash/version" > "$TMP/ver.json"
has "反代 /clash/version" "$(cat "$TMP/ver.json")" '"version"'
curl -sS "$GW/clash/configs" > "$TMP/configs.json"
eq "反代 /clash/configs 端口" "$(jget "$TMP/configs.json" 'd.get("mixed-port")')" "$MIXED_PORT"
PCODE=$(curl -sS -m 12 -x "http://127.0.0.1:$MIXED_PORT" -o /dev/null -w '%{http_code}' https://www.baidu.com 2>/dev/null)
if [ "$PCODE" = "200" ] || [ "$PCODE" = "301" ] || [ "$PCODE" = "302" ]; then
  ok "经代理端口访问外网（HTTP $PCODE）"
else
  skip "经代理端口访问外网（当前网络环境不可达，HTTP $PCODE）"
fi
curl -sS -i -N --max-time 2 -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
  -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' -H 'Sec-WebSocket-Version: 13' \
  "$GW/clash/traffic" > "$TMP/ws.out" 2>/dev/null
has "WebSocket 反代 101" "$(head -1 "$TMP/ws.out" | tr -d '\r')" "101"

echo "== 自研面板数据接口（经 /clash 反代） =="
curl -sS "$GW/clash/proxies" > "$TMP/proxies.json"
eq "代理组数据可读" "$(jget "$TMP/proxies.json" 'isinstance(d.get("proxies"), dict) and "GLOBAL" in d["proxies"]')" "True"
curl -sS "$GW/clash/rules" > "$TMP/rules.json"
eq "规则数据可读" "$(jget "$TMP/rules.json" 'isinstance(d.get("rules"), list) and len(d["rules"]) > 0')" "True"
curl -sS "$GW/clash/connections" > "$TMP/conns.json"
eq "连接数据可读" "$(jget "$TMP/conns.json" '"connections" in d and "downloadTotal" in d and "uploadTotal" in d')" "True"
put "$BASE/api/settings" '{"mode":"global"}' > "$TMP/mode.json"
eq "运行模式热切换（无警告）" "$(jget "$TMP/mode.json" 'd.get("ok") == True and d.get("warnings") == []')" "True"
curl -sS "$BASE/api/status" > "$TMP/status-mode.json"
eq "热切换后配置为 global" "$(jget "$TMP/status-mode.json" 'd["settings"]["mode"]')" "global"
put "$BASE/api/settings" '{"mode":"rule"}' > "$TMP/mode-back.json"
eq "热切换回 rule（无警告）" "$(jget "$TMP/mode-back.json" 'd.get("ok") == True and d.get("warnings") == []')" "True"

echo "== 配置文件 CRUD =="
BODY=$(json_body name test.yaml content $'mode: rule\nproxies: []\nrules:\n  - MATCH,DIRECT\n')
eq "创建 test.yaml → 201" "$(printf '%s' "$BODY" | curl -sS -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d @- "$BASE/api/profiles" 2>/dev/null)" "201"
eq "重复创建 → 409" "$(code -X POST -H 'Content-Type: application/json' -d "$BODY" "$BASE/api/profiles")" "409"
eq "非法文件名 → 400" "$(code -X POST -H 'Content-Type: application/json' -d '{"name":"../x.yaml","content":"a: 1"}' "$BASE/api/profiles")" "400"
eq "非法 YAML → 400" "$(code -X POST -H 'Content-Type: application/json' -d '{"name":"bad.yaml","content":"a: [b"}' "$BASE/api/profiles")" "400"
put "$BASE/api/profiles/test.yaml" '{"new_name":"test2.yaml"}' > "$TMP/ren.json"
eq "重命名 ok" "$(jget "$TMP/ren.json" 'd.get("name")')" "test2.yaml"
post "$BASE/api/profiles/test2.yaml/activate" > "$TMP/act.json"
eq "激活并重启内核" "$(jget "$TMP/act.json" 'd.get("restarted")')" "True"

echo "== 订阅（本地 HTTP 源） =="
printf 'proxies: []\nrules:\n  - MATCH,DIRECT\n' > "$TMP/subsrv/sub.yaml"
printf 'not: [valid\n' > "$TMP/subsrv/bad.yaml"
python3 -m http.server "$SUB_PORT" --bind 127.0.0.1 --directory "$TMP/subsrv" > "$TMP/subsrv.log" 2>&1 &
SUB_PID=$!
sleep 1
post "$BASE/api/subscriptions" "{\"name\":\"smoke-sub\",\"url\":\"http://127.0.0.1:$SUB_PORT/sub.yaml\",\"interval_hours\":24}" > "$TMP/sub.json"
eq "创建订阅 ok" "$(jget "$TMP/sub.json" 'd.get("ok") == True and d["subscription"]["last_status"] == "ok"')" "True"
SUBID=$(jget "$TMP/sub.json" 'd["subscription"]["id"]')
post "$BASE/api/subscriptions/$SUBID/update" > "$TMP/subupd.json"
eq "立即更新 ok" "$(jget "$TMP/subupd.json" 'd.get("ok")')" "True"
post "$BASE/api/subscriptions" "{\"name\":\"bad-sub\",\"url\":\"http://127.0.0.1:$SUB_PORT/bad.yaml\",\"interval_hours\":0}" > "$TMP/subbad.json"
eq "坏订阅记录失败" "$(jget "$TMP/subbad.json" 'd["subscription"]["last_status"]')" "error"
eq "删除订阅 ok" "$(code -X DELETE "$BASE/api/subscriptions/$SUBID?delete_profile=1")" "200"

echo "== 日志与运行配置预览 =="
curl -sS "$BASE/api/logs?source=core&lines=30" > "$TMP/logs.json"
eq "内核日志非空" "$(jget "$TMP/logs.json" 'len(d["lines"]) > 0')" "True"
curl -sS "$BASE/api/runtime-config" > "$TMP/rc.json"
eq "运行配置隐藏密钥" "$(jget "$TMP/rc.json" '"******" in d["config"]')" "True"

echo "== 内核信息与恢复内置 =="
curl -sS "$BASE/api/core/info" > "$TMP/coreinfo.json"
eq "内核信息：来源为内置且版本匹配" "$(jget "$TMP/coreinfo.json" 'd.get("source") == "bundled" and d.get("bundled_version") == d.get("version") and d.get("running") == True')" "True"
curl -sS "$BASE/api/status" > "$TMP/stcore.json"
eq "状态包含生效内核路径与来源" "$(jget "$TMP/stcore.json" 'd["core"].get("core_source") == "bundled" and d["core"].get("core_path", "").endswith("/core/mihomo")')" "True"
post "$BASE/api/core/update/reset" > "$TMP/corereset.json"
eq "恢复内置内核（当前已是内置，无警告）" "$(jget "$TMP/corereset.json" 'd.get("ok") == True and d.get("removed") == False and d.get("warnings") == []')" "True"
curl -sS "$BASE/api/status" > "$TMP/status-afterreset.json"
eq "恢复内置后内核仍运行" "$(jget "$TMP/status-afterreset.json" 'd["core"]["running"] == True')" "True"

echo "== TUN 透明代理（可选 helper 未安装时的行为） =="
curl -sS "$BASE/api/tun/status" > "$TMP/tunstatus.json"
eq "TUN 默认关闭且未安装 helper" "$(jget "$TMP/tunstatus.json" 'd.get("installed") == False and d.get("available") == False and d["tun_settings"]["enable"] == False and d["tun_settings"]["stack"] == "mixed" and d["tun_settings"]["dns_hijack"] == True')" "True"
eq "未安装 helper 时启用 TUN → 400" "$(code -X PUT -H 'Content-Type: application/json' -d '{"enable":true}' "$BASE/api/tun")" "400"
curl -sS -X POST "$BASE/api/tun/preflight" > "$TMP/tunpf.json"
eq "TUN 环境自检返回检查项" "$(jget "$TMP/tunpf.json" 'len(d.get("checks", [])) >= 4')" "True"
put "$BASE/api/tun" '{"enable":false,"stack":"system","dns_hijack":false,"bypass_cidrs":["100.64.0.0/10","2001:db8::/32","100.64.0.0/10"]}' > "$TMP/tunput.json"
eq "TUN bypass 保存 ok" "$(jget "$TMP/tunput.json" 'd.get("ok") == True and d["settings"]["tun_stack"] == "system" and d["settings"]["tun_dns_hijack"] == False and d["settings"]["tun_bypass_cidrs"] == ["100.64.0.0/10", "2001:db8::/32"]')" "True"
eq "非法 TUN bypass 网段 → 400" "$(code -X PUT -H 'Content-Type: application/json' -d '{"bypass_cidrs":["0.0.0.0/0"]}' "$BASE/api/tun")" "400"
eq "非法 TUN 协议栈 → 400" "$(code -X PUT -H 'Content-Type: application/json' -d '{"stack":"bad"}' "$BASE/api/tun")" "400"
curl -sS "$BASE/api/runtime-config" > "$TMP/rc-tun.json"
eq "未启用 TUN 时运行配置无 tun 注入" "$(jget "$TMP/rc-tun.json" '"tun:" not in d["config"]')" "True"

echo "== 覆写（DNS / Hosts / Sniffer） =="
OW_BODY='{"dns_enable":true,"dns_nameserver":["https://doh.pub/dns-query"],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter_enable":true,"dns_fake_ip_filter_mode":"blacklist","dns_fake_ip_filter":["+.smoke.test"],"dns_fake_ip_range":"","hosts":"nas.home 192.168.50.10","sniffer_enable":true}'
put "$BASE/api/overwrite" "$OW_BODY" > "$TMP/ow.json"
eq "保存覆写（内核运行中自动重启，无警告）" "$(jget "$TMP/ow.json" 'd.get("ok") == True and d.get("warnings") == []')" "True"
curl -sS "$BASE/api/overwrite" > "$TMP/owget.json"
eq "读取覆写配置" "$(jget "$TMP/owget.json" '"nas.home" in d.get("hosts","")')" "True"
curl -sS "$BASE/api/runtime-config" > "$TMP/rc-ow.json"
eq "覆写不再注入自定义规则" "$(jget "$TMP/rc-ow.json" '"smoke-overwrite" not in d["config"]')" "True"
eq "运行配置注入 DNS / Fake-IP 过滤 / Hosts" "$(jget "$TMP/rc-ow.json" 'all(x in d["config"] for x in ["https://doh.pub/dns-query", "+.smoke.test", "nas.home"])')" "True"
eq "运行配置注入 Sniffer 默认嗅探" "$(jget "$TMP/rc-ow.json" '"sniffer:" in d["config"] and "override-destination" in d["config"]')" "True"
curl -sS "$BASE/api/status" > "$TMP/status-ow.json"
eq "覆写生效后内核仍运行" "$(jget "$TMP/status-ow.json" 'd["core"]["running"]')" "True"
eq "旧 custom_rules 字段已移除 → 400" "$(code -X PUT -H 'Content-Type: application/json' -d '{"custom_rules":"BADRULE","dns_nameserver":[],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter":[],"dns_fake_ip_range":"","hosts":"","sniffer_enable":false}' "$BASE/api/overwrite")" "400"
put "$BASE/api/overwrite" '{"dns_nameserver":[],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter":[],"dns_fake_ip_range":"","hosts":"","sniffer_enable":false}' > "$TMP/owclear.json"
eq "清空覆写 ok" "$(jget "$TMP/owclear.json" 'd.get("ok") == True and d.get("warnings") == []')" "True"
curl -sS "$BASE/api/runtime-config" > "$TMP/rc-clear.json"
eq "清空后运行配置不再含注入项" "$(jget "$TMP/rc-clear.json" '"smoke-overwrite" not in d["config"] and "nas.home" not in d["config"]')" "True"

echo "== 停止内核 =="
post "$BASE/api/core/stop" > "$TMP/stop.json"
eq "core stop ok" "$(jget "$TMP/stop.json" 'd.get("ok") == True and d["core"]["running"] == False')" "True"
sleep 0.5
pgrep -f "$TMP/core/mihomo -d $TMP/var" >/dev/null 2>&1 && bad "停止后 mihomo 残留" || ok "停止后无 mihomo 残留"

echo "== Unix Socket 模式与 healthcheck =="
kill -TERM "$SRV_PID" 2>/dev/null
for _ in $(seq 1 40); do kill -0 "$SRV_PID" 2>/dev/null || break; sleep 0.2; done
kill -0 "$SRV_PID" 2>/dev/null && bad "服务未在 TERM 后退出" || ok "服务已优雅退出"
kill "$SUB_PID" 2>/dev/null; SUB_PID=""
unset OPENCLASH_LISTEN
export OPENCLASH_SOCKET_PATH="$TMP/app.sock"
"$TMP/server" serve > "$TMP/server-sock.out" 2>&1 &
SRV_PID=$!
for _ in $(seq 1 60); do [ -S "$TMP/app.sock" ] && break; sleep 0.2; done
[ -S "$TMP/app.sock" ] && ok "创建 Unix Socket" || bad "未创建 Unix Socket"
"$TMP/server" healthcheck --socket "$TMP/app.sock" && ok "healthcheck 返回 0" || bad "healthcheck 失败"
eq "curl --unix-socket status 200" "$(curl -sS --unix-socket "$TMP/app.sock" -o /dev/null -w '%{http_code}' http://unix/api/status 2>/dev/null)" "200"
kill -TERM "$SRV_PID" 2>/dev/null
for _ in $(seq 1 40); do kill -0 "$SRV_PID" 2>/dev/null || break; sleep 0.2; done
SRV_PID=""
[ ! -S "$TMP/app.sock" ] && ok "退出后清理 Socket" || bad "Socket 未清理"

echo
echo "===== 冒烟测试结果：PASS=$PASS FAIL=$FAIL SKIP=$SKIP ====="
[ "$FAIL" -eq 0 ]
