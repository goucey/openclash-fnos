#!/bin/bash
# OpenClash for fnOS — TUN / 系统代理真机只读自检脚本
# 用途：在不修改系统任何配置的前提下，收集 fnOS 内核、/dev/net/tun、tun 模块、运行用户、
#       opencode-helper、mihomo 内核能力与系统代理环境变量现状，便于排查。
# 用法：sudo bash preflight.sh
set -u

section() { printf '\n===== %s =====\n' "$1"; }
run() {
  local label="$1"; shift
  printf '$ %s\n' "$*"
  if command -v "$1" >/dev/null 2>&1; then
    "$@" 2>&1 | sed 's/^/  /' || true
  else
    printf '  (命令不存在：%s)\n' "$1"
  fi
}
line() { printf '%-34s %s\n' "$1" "$2"; }

ROOT=0
[ "$(id -u)" -eq 0 ] && ROOT=1

printf 'OpenClash for fnOS TUN / 系统代理只读自检报告\n'
printf '时间：%s\n' "$(date '+%Y-%m-%d %H:%M:%S %z')"
line '当前用户' "$(id)"

section '1. 系统与内核'
if [ -r /etc/os-release ]; then sed 's/^/  /' /etc/os-release | head -n 8; fi
run 'uname' uname -a
run '架构' uname -m

section '2. TUN 设备与内核模块'
if [ -e /dev/net/tun ]; then
  line '/dev/net/tun' "$(ls -l /dev/net/tun 2>&1)"
  if [ -c /dev/net/tun ]; then line '/dev/net/tun 类型' '字符设备（正常）'; else line '/dev/net/tun 类型' '不是字符设备（异常）'; fi
else
  line '/dev/net/tun' '不存在（TUN 模式不可用，请检查内核 CONFIG_TUN 与 tun 模块）'
fi
printf '%-34s' 'sys/module 检查：'
for mod in tun; do
  if [ -d "/sys/module/$mod" ]; then printf '%s=有 ' "$mod"; else printf '%s=无 ' "$mod"; fi
done
printf '\n'
if command -v lsmod >/dev/null 2>&1; then
  lsmod 2>/dev/null | grep -E '(^|_)tun' | sed 's/^/  /' || printf '  (无匹配，可能为内建模块)\n'
fi

section '3. 运行身份与进程'
if id openclash >/dev/null 2>&1; then line '包用户 openclash' "$(id openclash)"; else line '包用户 openclash' '不存在'; fi
if [ "$ROOT" -eq 1 ]; then
  printf '$ ps -eo user,pid,cmd | grep -E "opencode-helper|openclash-server|core/mihomo" | grep -v grep\n'
  ps -eo user,pid,cmd 2>/dev/null | grep -E 'opencode-helper|openclash-server|core/mihomo' | grep -v grep | sed 's/^/  /' || true
  printf '期望：opencode-helper 为 root；openclash-server 与 core/mihomo 为 openclash（包用户，不长期使用 root）。\n'
else
  line '进程检查' '需要 root：sudo 后重跑'
fi

section '4. opencode-helper 与 mihomo 内核能力'
for sock in /var/apps/openclash/var/opencode-helper.sock /vol*/@appdata/openclash/opencode-helper.sock; do
  [ -S "$sock" ] && line 'helper Socket' "$sock" && break
done
printf '$ find /var/apps /vol* /usr/local/apps -maxdepth 6 -path "*/core/mihomo" -type f 2>/dev/null | head -n 5\n'
if command -v getcap >/dev/null 2>&1; then
  while IFS= read -r f; do
    [ -n "$f" ] && getcap "$f" 2>&1 | sed 's/^/  /' || true
  done < <(find /var/apps /vol* /usr/local/apps -maxdepth 6 -path '*/core/mihomo' -type f 2>/dev/null | head -n 5)
else
  line 'getcap' '未安装（可选）；可查看 security.capability 扩展属性'
fi
printf '说明：开启 TUN 时 mihomo 内核文件应具备 cap_net_admin,cap_net_raw+ep；关闭 TUN 后清除。\n'

section '5. 系统代理环境变量受管块'
for f in /etc/environment /etc/profile /etc/bash.bashrc; do
  if [ -r "$f" ] && grep -q "openclash-fnos system proxy" "$f" 2>/dev/null; then
    line "$f" '含 openclash-fnos 受管块'
    sed -n '/openclash-fnos system proxy/,/openclash-fnos system proxy/p' "$f" 2>/dev/null | sed 's/^/    /'
  else
    line "$f" '无 openclash-fnos 受管块'
  fi
done

section '6. 网络与端口（只读）'
if command -v ip >/dev/null 2>&1; then
  run '接口' ip -br link
  run '地址' ip -br addr
  run '策略路由' ip -4 rule show
fi
if command -v ss >/dev/null 2>&1; then
  printf '$ ss -lntup | head -n 40\n'
  ss -lntup 2>/dev/null | head -n 40 | sed 's/^/  /' || true
fi

echo
echo '本脚本未修改任何系统配置。若 opencode-helper 不可用，请在应用中心重启应用并查看 TRIM_PKGVAR/logs/opencode-helper.log 与 server.log。'
