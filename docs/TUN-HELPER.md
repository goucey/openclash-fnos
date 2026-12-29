# TUN代理、TProxy代理、系统代理与 opencode-helper

> 状态：**v1.10.85** 已将生命周期切换为 fnOS **Root 模式**（`config/privilege` → `run-as: root`），随包内置受限 root 辅助组件 **`opencode-helper`**，安装后自动启动；TUN / TProxy 透明代理与系统代理开箱即用，无需手动安装 helper。
>
> 权限模型遵循 fnOS 官方「应用权限」建议：只有根生命周期脚本与受限辅助组件使用 root，长期对外提供服务的 Web 与代理进程仍降权为 `openclash` 包用户运行。

## 1. 进程与权限模型

| 进程 | 运行用户 | 说明 |
| --- | --- | --- |
| `cmd/main` 生命周期脚本 | root | 仅负责目录权限整理、启动 / 停止辅助组件与降权启动 Web 服务、管理 `app.sock` 符号链接 |
| `opencode-helper`（内置） | root | 只通过本机 Unix Socket 白名单执行特权操作；不代理流量、不执行 shell、不读取配置内容 |
| `openclash-server`（Web 后端） | `openclash`（包用户） | 通过 `setpriv --reuid/--regid --init-groups`（无 `setpriv` 时 `runuser`）降权启动，持有管理界面与后端 API |
| `mihomo` 内核 | `openclash`（包用户） | 普通模式无额外权限；开启 TUN 时通过文件能力获得 `CAP_NET_ADMIN` + `CAP_NET_RAW` |

`cmd/main` 启动流程：`mkdir/chown` 配置、数据与共享目录 → 启动 root `opencode-helper`（Socket 位于 `${TRIM_PKGVAR}/opencode-helper.sock`，chown 为 `openclash`、chmod 0600）→ 创建 `${TRIM_APPDEST}/app.sock` → `${TRIM_PKGVAR}/openclash.sock` 的符号链接（网关使用）→ 降权启动 `openclash-server serve`。停止时依次停止 Web 后端、mihomo 与 `opencode-helper` 并清理 Socket / PID 文件。

### opencode-helper 控制协议（Unix Socket，每行一条 JSON，≤64KB）

- Socket 仅 `openclash` 包用户可连接；helper 使用 `SO_PEERCRED` 校验对端 UID（允许包用户与自身 UID）。
- 动作白名单：

| 动作 | 参数 | 说明 |
| --- | --- | --- |
| `status` | 无 | 返回版本、协议版本、是否检测到 `/dev/net/tun`、tun 模块提示 |
| `set_caps` | `{enable, paths[]}` | 为 mihomo 内核文件设置 / 清除 `CAP_NET_ADMIN \| CAP_NET_RAW` 文件能力（`security.capability` 扩展属性，VFS_CAP_REVISION_2 + effective）；`paths` 1–8 个，先校验全部路径再统一操作 |
| `caps_status` | `{paths[]}` | 查询给定内核文件是否具备全部 TUN 能力 |
| `env_proxy_set` | `{enable, mixed_port, no_proxy}` | 受管写入 / 更新 / 移除 `/etc/environment`、`/etc/profile`、`/etc/bash.bashrc` 的系统代理块 |
| `env_proxy_status` | 无 | 返回受管块是否启用、端口、`no_proxy`、各文件是否已写入 |
| `env_proxy_cleanup` | 无 | 移除全部受管块（卸载时也通过 `opencode-helper cleanup-env` 调用） |

- 内核路径校验：规范化绝对路径、以 `/core/mihomo` 结尾、非符号链接的普通可执行文件、1KB–200MB、ELF 头（`\x7fELF`）。
- 系统代理写入校验：`mixed_port` 1–65535；`no_proxy` 仅允许 `[A-Za-z0-9._,:/@*<>\[\]-]`，长度 ≤1000，拒绝引号 / 空格 / shell 元字符；文件原子写入并保留原权限 / 所有者，任一步失败回滚已写文件。

## 2. TUN 透明代理

开启后后端注入 `var/runtime/config.yaml`（不改原始配置文件）：

```yaml
tun:
  enable: true
  stack: mixed             # mixed / system / gvisor
  auto-route: true
  auto-detect-interface: true
  route-address:
    - 0.0.0.0/0
  dns-hijack:              # tun_dns_hijack=true 时注入
    - any:53
    - tcp://any:53
  route-exclude-address:   # 默认网段 + 用户额外 bypass
    - 127.0.0.0/8
    - 10.0.0.0/8
    - 172.16.0.0/12
    - 192.168.0.0/16
    - 169.254.0.0/16
    - 224.0.0.0/4
    - 240.0.0.0/4
```

同时强制启用 `sniffer`（`enable: true`，缺少 `sniff` 段时补全 HTTP / TLS / QUIC 默认嗅探）。不强制修改 `allow-lan` / `bind-address` / `dns.listen`；未启用 TUN 时不改动用户配置中原有的 `tun` 段。

- 设置字段（`etc/settings.json`，默认关闭）：`tun_enable`（默认 `false`）、`tun_stack`（默认 `mixed`）、`tun_dns_hijack`（默认 `true`）、`tun_bypass_cidrs`（默认 `[]`，支持 IPv4 / IPv6 CIDR，拒绝 `0.0.0.0/0` 与 `::/0`，≤64 条，自动规范化去重）。
- API：`GET /api/tun/status`、`PUT /api/tun`、`POST /api/tun/preflight`；`PUT /api/tun` 首次启用要求 `opencode-helper` 可用且 `/dev/net/tun` 存在（否则 400）；启用时由 helper 为全部现存内核文件（内置 + 在线更新）授予文件能力；关闭时清除。内核运行中修改任意 TUN 设置会自动重启；启动失败自动回滚设置并尽量恢复原内核。
- 内核启动 / 重启：`startCore` / `restartCore` 直接读取当前生效内核的 `security.capability`，缺失时再调用 helper 授予；内核在线更新 / 恢复内置后自动重新授予。
- 限制：仅接管 IPv4（`route-address: 0.0.0.0/0`，TCP/UDP；IPv6 与 ICMP 不保证代理）；DNS 劫持只对经 TUN 的查询生效（若系统 DNS 指向被 bypass 的局域网路由器，该解析不被劫持，需依赖 Sniffer 还原域名或调整系统 DNS）；局域网其他设备仍需把 NAS 设为网关、流量经过 NAS 才会被代理。

## 3. 系统代理环境变量

- 设置目标：`/etc/environment`（不带 `export`，供 PAM 会话读取）、`/etc/profile`、`/etc/bash.bashrc`（带 `export`，供 shell 读取）。
- 写入受管块（`# >>> openclash-fnos system proxy >>>` … `# <<< openclash-fnos system proxy <<<`）：

```text
export http_proxy="http://127.0.0.1:7890"
export HTTP_PROXY="http://127.0.0.1:7890"
export https_proxy="http://127.0.0.1:7890"
export HTTPS_PROXY="http://127.0.0.1:7890"
export no_proxy="localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
export NO_PROXY="localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
```

- 默认 `no_proxy` 包含本机与常见私有网段；`/etc/environment` 中不带 `export`。
- 启用后修改混合代理端口会自动同步更新环境变量端口；关闭只移除受管块，保留文件其他内容；卸载应用时由 `uninstall_init` 调用 `opencode-helper cleanup-env` 清理。
- API：`GET /api/system-proxy`、`PUT /api/system-proxy`（`{enable, no_proxy}`）。
- 注意：只影响读取 `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` 的新登录会话 / 新终端；Docker、systemd 服务与不读取环境变量的程序不保证生效，需要完整透明接管请用 TUN。

## 4. 管理界面

- 设置页精简为 4 个 Tab：**基础设置**（含**内核与在线升级**卡片）、**覆写**、**TUN 透明代理**、**系统代理**；移除了“面板与代理模式 / 运行配置 / 关于代理模式”等冗余说明卡片（运行配置预览保留在“覆写”页）。
- 状态区：`opencode-helper 可用` 与版本、`/dev/net/tun` 状态、内核文件能力、TUN 开关；系统代理状态与三份文件是否已写入；异常时给出简短提示。
- 视觉升级：深色侧栏 + 浅色内容卡片 / 深色模式变量适配、统一圆角 / 阴影 / 字体层级 / 表头 / 按钮与表单样式；移动端自适应无横向溢出。

## 5. 真机验证步骤

完整清单见 `docs/VERIFY.md`。要点：

1. **安装与身份**：`ps -eo user,pid,cmd | grep -E 'opencode-helper|openclash-server|core/mihomo'` 应为：`opencode-helper` 为 root，`openclash-server` 与 `core/mihomo` 为 `openclash`（非 root）。
2. **helper 自动就绪**：设置页状态区显示 `opencode-helper 可用`，`${TRIM_PKGVAR}/opencode-helper.sock` 存在且属主 `openclash`、权限 0600。
3. **TUN**：开启后 `getcap <内核路径>` 显示 `cap_net_admin,cap_net_raw+ep`，`ip -br link` 出现 `Meta`，`ip -4 rule` 出现 9000+ 规则，`ip -4 route show table 2022` 含 `via 198.18.0.2 dev Meta`，经 TUN 访问外网生效；关闭后文件能力清空、`Meta` 与规则消失。
4. **系统代理**：启用后三份文件出现受管块且只出现一次；修改混合端口后块内端口自动更新；关闭后受管块被移除且其余内容保留；`uninstall_init` 后无受管块残留。
5. **只读诊断**：`sudo bash scripts/tun-helper/preflight.sh` 输出系统、`/dev/net/tun`、进程用户、内核能力、系统代理受管块与端口信息，不修改任何配置。

## 6. 安全要点

- 只有 `cmd/main` 与 `opencode-helper` 使用 root；Web 与 mihomo 始终以 `openclash` 包用户运行。
- helper 无 shell、不接受任意路径 / 命令；Socket 位于应用数据目录且仅包用户可连接并校验 `SO_PEERCRED` UID。
- 文件能力仅在开启 TUN 时授予 mihomo 内核文件（`CAP_NET_ADMIN` / `CAP_NET_RAW`），关闭时清除；mihomo 控制接口仅监听 `var/runtime/mihomo.sock`（运行目录 0700 / Socket 0600），不监听 TCP 控制端口。
- 系统代理写入使用固定路径、受管块标记、字符白名单与原子写入 + 失败回滚，不破坏用户原有配置。

## TProxy 透明代理

除 TUN 外，应用还提供 **TProxy** 透明代理模式（设置 → **TProxy代理**），与 TUN 互斥：开启 TProxy 会自动关闭 TUN，开启 TUN 也会自动关闭 TProxy。

- **原理**：`opencode-helper`（root）执行 nftables 与 `ip` 命令创建：
  - nftables 表 `ip openclash_tproxy`：
    - `prerouting` 链（`priority mangle`）：排除 bypass IPv4 网段后，将 TCP（可选 UDP）`tproxy to :<tproxy_port>` 交付给 mihomo；
    - `output` 链（`type route hook output priority mangle`）：跳过本应用 / mihomo 自身 UID，排除 bypass 网段后给本机出站 TCP / UDP 打 `fwmark 2026`；
  - 策略路由：`ip rule add fwmark 2026 lookup 2026` + `ip route replace local 0.0.0.0/0 dev lo table 2026`。
- **mihomo 运行配置**：开启时注入 `tproxy-port: <端口>` 并强制启用 sniffer，同时移除配置内的 `tun` 段；关闭时写入 `tproxy-port: 0`。
- **helper 动作**：新增 `tproxy_apply`（参数：`port` / `udp` / `bypass_cidrs` / `skip_uid`）、`tproxy_clear`、`tproxy_status`；helper 只以固定参数调用系统 `nft` 与 `ip` 命令，不接受任意命令或路径。
- **API**：`GET /api/tproxy/status` 返回依赖检查（helper / nft / ip / 规则 / 内核 / 端口）与当前设置；`PUT /api/tproxy` 保存并应用设置（与 TUN 互斥自动切换），内核运行中自动重启生效；停止 / 重启内核与应用退出时自动清理 TProxy 规则。
- **默认 bypass 网段**：与 TUN 相同（回环、私网、链路本地、组播与保留地址），可在界面追加自定义 IPv4 CIDR。
- **限制**：仅接管 IPv4（TCP 可选 UDP）；需要系统存在 `nft` 与 `ip`；DNS 不在此模式中单独劫持（继续由应用 DNS 监听与 Fake-IP / redir-host 配置处理）。
