# OpenClash for fnOS

> 作者：Goucey · 当前版本：**v1.10.98**

**OpenClash for fnOS** 是基于 mihomo 内核的飞牛 fnOS 原生代理管理应用（`.fpk`）。项目参考 [OpenClash](https://github.com/vernesong/OpenClash) 的设计思路，复用 mihomo 内核、GEO 数据与规则集资产，重新实现符合 fnOS 规范的应用包、生命周期脚本、Go 后端与自研 Web 管理界面。

> 应用显示名称：`OpenClash for fnOS`（内部 `appname=openclash`，统一网关 `/app/openclash`，保证数据目录与升级兼容）。

![概览](docs/screenshots/overview.png)

## 特性概览

### 内核与订阅
- **mihomo 内核管理**：一键启动 / 停止 / 重启，启动前端口占用预检与就绪探测；服务启动时自动拉起内核。
- **内核在线升级**：支持自动多线路（GitHub → gh-proxy.org → update.hwdns.net 回退）/ GitHub 官方 / 自定义前缀；校验大小与 SHA-256、`-v` 版本，失败自动回滚，可一键恢复内置内核。
- **GEO 数据管理**：GeoIP / GeoSite / Country MMDB / ASN MMDB 状态展示、自动更新与单项下载；默认使用 jsDelivr / GitHub 镜像，支持自定义逐文件 URL。
- **订阅与配置**：远程订阅（自动更新间隔、ETag、User-Agent 预设、`Subscription-Userinfo` 流量与到期信息）与本地配置统一为卡片管理；支持模态化编辑节点、代理组、规则、覆写与脚本，内置简体中文 Monaco 编辑器（YAML 实时校验、JS 智能提示与格式化）。

### 管理界面
左侧菜单：**概览 / 代理 / 订阅 / 连接 / 规则 / 日志 / 设置**，全站响应式并适配浅色 / 深色主题（移动端顶部导航仅显示图标并保留无障碍标签），页面与设置卡片标题统一为左侧主题色竖条的 `card-head` 风格。
- **概览**：运行状态与代理端口、快捷控制栏（宽屏单行居中、窄屏 2 行 2 列：系统代理 / TUN代理 / TProxy代理 开关 + 代理模式）、实时流量曲线（1 / 5 / 10 分钟时间范围切换、横坐标时间标签 + 大图标指标卡片）、当前出口与代理信息、订阅流量卡片、**访问检查**（路由器 / 浏览器模式，百度 / 网易云 / GitHub / YouTube 延迟与趋势）与**解锁检测**（可选 17 项流媒体 / AI 服务，如 Netflix、YouTube Premium、Disney+、Prime Video、OpenAI、Claude、Bilibili 等）。
- **代理 / 连接 / 规则**：完全自研（无第三方 dashboard），卡片式代理组（折叠 / 定位 / 排序 / 测速）、代理模式热切换、规则集管理、活动连接管理与流量 / 内存实时状态；规则与连接表格在卡片内滚动、表头吸顶。
- **日志**：内核 / 服务日志切换、语义高亮（URL / 域名 / IP / 协议 / 耗时 / 策略等）、自动换行 / 自动刷新、合并导出日志（`GET /api/logs/download`）与脱敏调试日志（`POST /api/logs/debug`，Monaco 只读预览）。
- **设置**：基础设置（代理端口三项独立开关、日志等级 radio 按钮组、允许局域网连接 / 全局 IPv6 / 统一延迟开关、内核与 GEO、外观与编辑器）、**DNS 覆写**、**TUN代理**、**TProxy代理**、**系统代理**；DNS 覆写 / TUN / TProxy / 系统代理表单使用底部浮动固定保存栏，基础设置与 GEO 修改后自动保存。
- **侧栏内核信息卡片**：普通模式左下角显示 `mihomo` 内核版本、系统（fnOS 版本号）、架构与运行状态；右上角按钮可一键切换完整菜单 / 图标菜单。菜单图标模式下悬停底部状态图标显示完整内核信息弹出层。
- **外观与交互**：界面主题（跟随系统 / 浅色 / 深色，顶栏可快捷轮换）、Monaco 编辑器高亮与语法高亮主题、菜单图标模式、统一缓动与页面 / Tab / 弹窗 / 下拉 / Toast 过渡动画，支持 `prefers-reduced-motion`。

### 覆写能力
位于“设置 → **DNS 覆写**”：
- DNS 覆写总开关、监听地址、增强模式、Fake-IP IPv4 / IPv6 地址段与过滤模式（blacklist / whitelist / rule）
- 结构化 DNS 服务器表格（nameserver / fallback / default-nameserver / proxy-server-nameserver，支持启用、端口、类型 UDP/TCP/TLS/HTTPS/QUIC/H3、禁用 IPv6、排序）
- `nameserver-policy`、`proxy-server-nameserver-policy`（内联 Monaco YAML 校验）、回退过滤、Hosts 映射、直连域名服务器、Sniffer 域名嗅探
- 配置仅在生成运行配置时注入（`etc/overwrite.json`），**不修改原始配置文件**；“运行配置预览”以 Monaco 只读展示最终配置（密钥脱敏）

### 透明代理与系统代理
> 透明代理有两种互斥实现：**TUN** 与 **TProxy**（同一时间只能开启一种，开启一个会自动关闭另一个）；**系统代理** 是独立的环境变量代理方式，可与透明代理配合使用，但仅对读取环境变量的新会话生效。

- **TUN代理**：内置受限 root 辅助组件 `opencode-helper` 为 mihomo 内核文件授予 `CAP_NET_ADMIN` / `CAP_NET_RAW`，mihomo 以 `openclash` 用户身份创建原生 TUN（`Meta` 网卡 + auto-route，当前透明接管 IPv4）；支持协议栈（mixed / mips / system / gVisor）、TCP 拥塞控制、MTU、DNS 劫持、排除网段（IPv4 / IPv6 CIDR）与环境自检；默认关闭，内置 helper 无需手动安装。
- **TProxy代理**：设置页“TProxy代理”Tab 提供总开关、监听端口（默认 `7895`）、UDP 转发开关（关闭时仅接管 TCP）、IPv4 排除网段（仅支持 IPv4 CIDR）与环境自检；`opencode-helper` 通过 nftables 表 `ip openclash_tproxy`（prerouting / output 链）与策略路由（`fwmark 2026` → `table 2026` 本地路由）接管 IPv4 TCP / UDP 流量，mihomo 监听 `tproxy-port` 并启用 sniffer；与 TUN 互斥，开启 TProxy 自动关闭 TUN，反之亦然；停止 / 重启内核与退出时自动清理规则；需要系统提供 `nft`（nftables）与 `ip`（iproute2）命令；默认关闭。
- **系统代理**：一键管理 `/etc/environment`、`/etc/profile`、`/etc/bash.bashrc` 受管块（`http_proxy` / `https_proxy` / `all_proxy` / `no_proxy`，同时写入对应大写变量），支持自动跟随混合端口、应用范围开关与检测结果联动；关闭 / 卸载只清理本应用写入内容。
- 详见 [docs/TUN-HELPER.md](docs/TUN-HELPER.md)。

### 原生应用与安全
- **fnOS Root 模式权限模型**：`config/privilege` 为 `run-as: root`，生命周期脚本与 `opencode-helper` 以 root 运行，Web 服务通过 `setpriv` / `runuser` 降权为 `openclash` 包用户；mihomo 内核同样以 `openclash` 运行。
- **统一网关**：接入 `/app/openclash`，校验管理员 Header；`/clash/*` 反代经本机 Unix Socket（`var/runtime/mihomo.sock`，权限 0600，随机密钥，不监听 TCP 控制端口）。
- **受限 helper**：仅提供白名单动作（内核文件能力、系统代理受管块、TProxy nftables / 策略路由规则），不提供任意命令执行、不读取配置；界面资源同源内嵌并启用 CSP。
- **数据目录**：`TRIM_PKGETC`（设置 / 订阅 / 覆写 / 增强配置）、`TRIM_PKGVAR`（运行配置 / 运行时 Socket / 日志 / GEO 数据 / 在线升级内核）、共享目录 `openclash/profiles`（YAML 配置）。

## 界面预览

| 概览（浅色） | 概览（深色） |
| --- | --- |
| ![概览](docs/screenshots/overview.png) | ![深色概览](docs/screenshots/dark-overview.png) |

| 访问检查 | 解锁检测 |
| --- | --- |
| ![访问检查](docs/screenshots/access-check.png) | ![解锁检测](docs/screenshots/unlock-check.png) |

| 解锁服务选择 | 侧栏内核信息卡片 |
| --- | --- |
| ![解锁服务选择](docs/screenshots/unlock-services.png) | ![内核信息卡片](docs/screenshots/sidebar-kernel-card.png) |

| 菜单图标模式 | 图标模式弹出层 |
| --- | --- |
| ![菜单图标模式](docs/screenshots/menu-icon-only.png) | ![弹出层](docs/screenshots/menu-icon-popover.png) |

| 代理 | 连接 |
| --- | --- |
| ![代理](docs/screenshots/panel-proxies.png) | ![连接](docs/screenshots/panel-connections.png) |

| 规则 | 日志 |
| --- | --- |
| ![规则](docs/screenshots/panel-rules.png) | ![日志](docs/screenshots/logs.png) |

| 订阅与配置 | 设置 |
| --- | --- |
| ![订阅](docs/screenshots/subscriptions.png) | ![设置](docs/screenshots/settings.png) |

| DNS 覆写 | 内核与在线升级 |
| --- | --- |
| ![覆写](docs/screenshots/overwrite.png) | ![内核升级](docs/screenshots/kernel-upgrade.png) |

| TUN代理 | TProxy代理 |
| --- | --- |
| ![TUN代理](docs/screenshots/tun.png) | ![TProxy代理](docs/screenshots/tproxy.png) |

| 系统代理 |
| --- |
| ![系统代理](docs/screenshots/system-proxy.png) |

| 编辑器（Monaco） | 移动端 |
| --- | --- |
| ![编辑器](docs/screenshots/modal-file-editor.png) | ![移动端](docs/screenshots/panel-mobile.png) |

## 安装与升级（fnOS）

1. 在 fnOS 设备上安装（管理员权限）：

   ```bash
   appcenter-cli install-fpk openclash_1.10.98_amd64.fpk
   ```

   也可在应用中心“手动安装”选择 `.fpk`（构建时使用 `fnpack` 本地已导入的 fnOS 开发者证书签名）。
2. 安装向导填写混合代理端口（默认 `7890`）、DNS 监听端口（默认 `1053`）、是否允许局域网访问；向导中的端口冲突会自动修正。
3. 桌面入口 **OpenClash for fnOS** 仅管理员可见，打开后进入 `/app/openclash`。
4. 在“订阅”页添加远程订阅或本地配置，选择当前配置后在概览点击启动内核（或服务启动时自动启动）。
5. 升级使用**更高版本号**的 `.fpk`（例如 `1.10.98` 覆盖 `1.10.97`）；升级会停止旧服务、保留设置 / 配置 / 订阅 / 日志 / GEO 数据，`opencode-helper` 随包更新。

详细真机验证步骤见 [docs/VERIFY.md](docs/VERIFY.md)。

## 构建与本地开发

环境要求：Linux 或 WSL2、Go 1.23+、`fnpack 1.3.4`（[下载](https://developer.fnnas.com/docs/cli/fnpack)）、`curl`/`wget`、`gzip`。

> 打包使用 `fnpack` 证书签名；首次构建前请先导入 fnOS 开发者证书：`fnpack cert import -key ./developer.key -crt ./developer.crt`。

```bash
# 构建 .fpk（默认当前架构）
bash scripts/build.sh --arch amd64
bash scripts/build.sh --arch arm64

# Windows PowerShell（通过 WSL 调用）
powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Arch amd64
```

产物输出到 `dist/openclash_<version>_<arch>.fpk`。可选环境变量：`GO_BIN`、`FNPACK_BIN`、`MIHOMO_VERSION`（默认 `v1.19.36`）、`CORE_CACHE_DIR`、`BUILD_ROOT`。

本地直接运行后端（不经过 fnOS）：

```bash
cd src/server
go test ./...

OPENCLASH_CONFIG_DIR=/tmp/oc/etc \
OPENCLASH_DATA_DIR=/tmp/oc/var \
OPENCLASH_PROFILES_DIR=/tmp/oc/profiles \
OPENCLASH_ASSETS_DIR=$(pwd)/../../app/assets \
OPENCLASH_CORE_PATH=/path/to/mihomo \
OPENCLASH_LISTEN=127.0.0.1:18080 \
OPENCLASH_GATEWAY_PREFIX=/app/openclash \
go run . serve
```

打开 `http://127.0.0.1:18080/app/openclash`。测试命令：`bash scripts/smoke-test.sh`，以及 `go vet ./...` / `go test ./...`。

## 项目结构

```text
openclash-fnos/
├── manifest                  # fnOS 应用元数据（版本 / 维护者 / 平台）
├── ICON.PNG / ICON_256.PNG   # 应用图标
├── config/                   # privilege（Root 模式）与 data-share 共享目录声明
├── wizard/install            # 安装向导
├── cmd/                      # 生命周期脚本：install / upgrade / uninstall / config / main
├── app/                      # 桌面入口、图标与复用的 OpenClash 资产（GEO / 覆写模板 / 规则集）
├── src/server/               # Go 后端（go:embed 前端 web/ 与自研面板）
│   ├── cmd/opencode-helper/  # 内置受限 root 辅助组件
│   └── internal/tunhelper/   # 文件能力、系统代理受管块、TProxy 规则与控制协议
├── scripts/                  # 构建、冒烟测试、图标生成、真机只读自检
├── docs/                     # 验证清单、计划、TUN 说明与界面截图
├── vendor/cores/             # mihomo 内核下载缓存（不进入 fpk）
└── dist/                     # 构建产物 .fpk
```

## 文档

- [docs/TUN-HELPER.md](docs/TUN-HELPER.md) — TUN/TProxy 透明代理、系统代理、权限模型与辅助组件说明
- [docs/VERIFY.md](docs/VERIFY.md) — 真机安装 / 升级 / 功能验证清单与本地回归
- [docs/PLAN.md](docs/PLAN.md) — 阶段计划与版本演进

## 已知限制

- TUN / TProxy 透明代理当前仅接管 IPv4 流量：TUN 需要 `/dev/net/tun`，固定使用 `route-address: 0.0.0.0/0`，不会通过 TUN 接管 IPv6 路由；TProxy 需要系统提供 `nft` 与 `ip`，通过 `ip openclash_tproxy` 与 IPv4 策略路由接管 IPv4 TCP / UDP；二者互斥。应用内的“全局 IPv6”、DNS IPv6 解析 / Fake-IP IPv6 / `IP-CIDR6` 规则可用于代理端口与 DNS 场景；TUN 排除网段支持填写 IPv6 CIDR（仅用于排除，不代表接管 IPv6）；系统代理仅影响新会话读取的环境变量，Docker / systemd 等不保证生效。
- 覆写为结构化配置，不执行 OpenClash 的 Ruby 覆写脚本 DSL；全局 / 订阅扩展脚本使用内置 JavaScript 运行时（3 秒执行超时），规则由全局规则 / 订阅增强管理。
- 内核在线升级需要 NAS 能访问 GitHub（或配置可用镜像 / 代理）；离线时使用内置内核。
- 订阅源可能按 User-Agent / IP / 设备数限制，403 或 `UUID Invalid` 等需在订阅源或 User-Agent 设置中处理。

## 许可证与致谢

本项目以 MIT License 发布，详见 [LICENSE](LICENSE)。复用资产与参考项目：

- [OpenClash](https://github.com/vernesong/OpenClash)（MIT）— 概念、GEO 数据、覆写模板、规则集，以及访问检查 / 解锁检测 / 日志等功能参考
- [mihomo](https://github.com/MetaCubeX/mihomo)（GPL-3.0）— 内核（使用其 REST / WebSocket 控制接口）
- [MetaCubeX/meta-rules-dat](https://github.com/MetaCubeX/meta-rules-dat) — GeoIP / GeoSite / Country MMDB 数据来源
- [xishang0128/geoip](https://github.com/xishang0128/geoip) — GeoLite2-ASN.mmdb 数据来源
- [Clash Verge Rev](https://github.com/clash-verge-rev/clash-verge-rev) — 面板信息架构与 GEO 默认下载镜像参考（未复用代码或资源）
- [Monaco Editor](https://github.com/microsoft/monaco-editor)（MIT）— 内嵌代码 / YAML / JavaScript 编辑器
- [Clash-for-fnos](https://github.com/chenpingonline/Clash-for-fnos) — 内核信息卡片与弹出层结构参考（未复用代码或资源）

### 第三方数据与检测服务

- **出口 IP 检测**：概览页“查询出口 IP / 国家地区 / 位置 / 时区”会随机轮询 [api.ip.sb](https://api.ip.sb/geoip)、[ipapi.co](https://ipapi.co/)、[api.ipapi.is](https://api.ipapi.is/)、[ipwho.is](https://ipwho.is/)、[ip.api.skk.moe](https://ip.api.skk.moe/cf-geoip)（[skk.moe](https://ip.skk.moe/)）、[geojs.io](https://get.geojs.io/) 等第三方接口，仅用于展示当前出口信息。
- **访问检查 / 解锁检测**：通过当前代理访问目标站点或第三方检测接口获取连通性与区域可用性结果，仅用于界面展示。

> 第三方下载镜像（gh-proxy.org、update.hwdns.net、jsDelivr 等）与上述检测接口仅作为可选加速 / 查询服务，可用性及数据处理方式由对应服务提供方决定。
