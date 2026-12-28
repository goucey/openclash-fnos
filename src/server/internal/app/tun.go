package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openclash-fnos/server/internal/tunhelper"
)

// DefaultTunBypassCIDRs 是 TUN 模式默认不接管（直连）的网段：回环、私网、链路本地、组播与保留地址。
var DefaultTunBypassCIDRs = []string{
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"224.0.0.0/4",
	"240.0.0.0/4",
}

var validTunStacks = []string{"mixed", "mips", "system", "gvisor"}
var validTunCongestion = []string{"", "bbr", "cubic", "reno"}

func validateTunSettings(s Settings) error {
	if !containsString(validTunStacks, s.TunStack) {
		return errors.New("TUN 协议栈仅支持 mixed / mips / system / gvisor")
	}
	if !containsString(validTunCongestion, s.TunCongestionController) {
		return errors.New("TUN TCP 拥塞控制仅支持 内核默认 / bbr / cubic / reno")
	}
	if s.TunMTU < 1280 || s.TunMTU > 65535 {
		return errors.New("TUN MTU 必须在 1280-65535 之间")
	}
	if s.TunAutoRedirect && !s.TunAutoRoute {
		return errors.New("启用 Auto Redirect 时必须同时启用自动路由")
	}
	if len(s.TunBypassCIDRs) > 64 {
		return errors.New("TUN bypass 网段不能超过 64 条")
	}
	for _, raw := range s.TunBypassCIDRs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return fmt.Errorf("TUN bypass 网段不合法：%s", raw)
		}
		if prefix.Bits() == 0 {
			return errors.New("TUN bypass 网段不能是 0.0.0.0/0 或 ::/0")
		}
	}
	return nil
}

// normalizeTunBypass 规范化并去重用户填写的额外 bypass 网段（支持 IPv4 / IPv6 CIDR）。
func normalizeTunBypass(cidrs []string) ([]string, error) {
	out := make([]string, 0, len(cidrs))
	seen := map[string]bool{}
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("TUN bypass 网段不合法：%s", raw)
		}
		if prefix.Bits() == 0 {
			return nil, errors.New("TUN bypass 网段不能是 0.0.0.0/0 或 ::/0")
		}
		s := prefix.Masked().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
		if len(out) > 64 {
			return nil, errors.New("TUN bypass 网段不能超过 64 条")
		}
	}
	return out, nil
}

// effectiveTunExcludes 合并默认 bypass 网段与用户额外网段（用于 mihomo tun.route-exclude-address）。
func effectiveTunExcludes(user []string) []string {
	out := make([]string, 0, len(DefaultTunBypassCIDRs)+len(user))
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return
		}
		s := prefix.Masked().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, c := range DefaultTunBypassCIDRs {
		add(c)
	}
	for _, c := range user {
		add(c)
	}
	return out
}

func (a *App) helperSocketPath() string {
	if a.helperSocket != "" {
		return a.helperSocket
	}
	if v := strings.TrimSpace(os.Getenv("OPENCODE_HELPER_SOCKET")); v != "" {
		return v
	}
	return filepath.Join(a.paths.DataDir, "opencode-helper.sock")
}

func (a *App) helperSocketExists() bool {
	st, err := os.Stat(a.helperSocketPath())
	return err == nil && st.Mode()&os.ModeSocket != 0
}

// helperCall 通过本机 Unix Socket 向 helper 发送一条 JSON 指令（每次调用独立连接）。
func helperCall(socket, action string, params any, timeout time.Duration) (tunhelper.Response, error) {
	var resp tunhelper.Response
	conn, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return resp, fmt.Errorf("连接 opencode-helper 失败：%v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	req := map[string]any{"action": action}
	if params != nil {
		req["params"] = params
	}
	data, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	data = append(data, '\n')
	if _, err := conn.Write(data); err != nil {
		return resp, fmt.Errorf("发送指令失败：%v", err)
	}
	reader := bufio.NewReaderSize(conn, tunhelper.MaxMessageSize)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return resp, fmt.Errorf("读取 helper 响应失败：%v", err)
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return resp, fmt.Errorf("解析 helper 响应失败：%v", err)
	}
	if !resp.OK {
		if resp.Error == "" {
			resp.Error = "helper 返回失败"
		}
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

// helperProbe 探测 helper 状态：installed 表示 Socket 存在且能响应；err 非空表示不可用。
func (a *App) helperProbe() (st tunhelper.Status, installed bool, err error) {
	sock := a.helperSocketPath()
	if info, statErr := os.Stat(sock); statErr != nil || info.Mode()&os.ModeSocket == 0 {
		return tunhelper.Status{}, false, errors.New("未安装或未启动 opencode-helper（未找到控制 Socket）")
	}
	resp, callErr := helperCall(sock, "status", nil, 4*time.Second)
	if callErr != nil {
		return tunhelper.Status{}, true, callErr
	}
	if resp.Status == nil {
		return tunhelper.Status{}, true, errors.New("opencode-helper 未返回状态")
	}
	st = *resp.Status
	if st.Protocol != tunhelper.ProtocolVersion {
		return st, true, fmt.Errorf("helper 协议版本不匹配（helper=%d，应用需要=%d），请升级 helper", st.Protocol, tunhelper.ProtocolVersion)
	}
	if !st.Ready {
		msg := st.ReadyError
		if msg == "" {
			msg = "opencode-helper 尚未就绪"
		}
		return st, true, errors.New(msg)
	}
	return st, true, nil
}

// tunCorePaths 返回当前存在的 mihomo 内核文件（应用包内置 + 数据目录在线更新版本）。
func (a *App) tunCorePaths() []string {
	paths := []string{}
	seen := map[string]bool{}
	for _, p := range []string{a.paths.CorePath, managedCorePath(a.paths)} {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			paths = append(paths, p)
		}
	}
	return paths
}

// tunCapsStatus 查询各内核文件是否已具备 TUN 能力（CAP_NET_ADMIN | CAP_NET_RAW）。
func (a *App) tunCapsStatus(paths []string) (map[string]bool, error) {
	res := map[string]bool{}
	if len(paths) == 0 {
		return res, nil
	}
	if !a.helperSocketExists() {
		return res, errors.New("opencode-helper 不可用")
	}
	resp, err := helperCall(a.helperSocketPath(), "caps_status", tunhelper.CapsStatusParams{Paths: paths}, 5*time.Second)
	if err != nil {
		return res, err
	}
	for _, p := range paths {
		res[p] = resp.Caps[p]
	}
	return res, nil
}

// ensureTunCaps 确保当前存在的 mihomo 内核文件已具备 TUN 文件能力（幂等）。
func (a *App) ensureTunCaps() error {
	a.tunMu.Lock()
	defer a.tunMu.Unlock()
	paths := a.tunCorePaths()
	if len(paths) == 0 {
		msg := "未找到可用的 mihomo 内核文件，无法授予 TUN 文件能力"
		a.tunLastErr = msg
		return errors.New(msg)
	}
	if !a.helperSocketExists() {
		msg := "未安装或未启动 opencode-helper，无法为 mihomo 授予 TUN 文件能力（CAP_NET_ADMIN / CAP_NET_RAW）"
		a.tunLastErr = msg
		return errors.New(msg)
	}
	if _, err := helperCall(a.helperSocketPath(), "set_caps", tunhelper.SetCapsParams{Enable: true, Paths: paths}, 10*time.Second); err != nil {
		msg := "设置 TUN 文件能力失败：" + err.Error()
		a.tunLastErr = msg
		return errors.New(msg)
	}
	a.tunLastErr = ""
	return nil
}

// clearTunCaps 清除 mihomo 内核文件上的 TUN 文件能力（关闭 TUN 时调用）。
func (a *App) clearTunCaps() error {
	a.tunMu.Lock()
	defer a.tunMu.Unlock()
	paths := a.tunCorePaths()
	if len(paths) == 0 {
		return nil
	}
	if !a.helperSocketExists() {
		return errors.New("未安装或未启动 opencode-helper，无法清除内核文件能力")
	}
	if _, err := helperCall(a.helperSocketPath(), "set_caps", tunhelper.SetCapsParams{Enable: false, Paths: paths}, 10*time.Second); err != nil {
		return errors.New("清除内核文件能力失败：" + err.Error())
	}
	return nil
}

// coreHasTunCaps 直接读取当前生效内核文件的 security.capability 扩展属性。
func (a *App) coreHasTunCaps() bool {
	active := a.core.effectiveCorePath()
	has, err := tunhelper.HasCoreCaps(active)
	return err == nil && has
}

func (a *App) tunLastError() string {
	a.tunMu.Lock()
	defer a.tunMu.Unlock()
	return a.tunLastErr
}

func (a *App) setTunLastError(msg string) {
	a.tunMu.Lock()
	a.tunLastErr = msg
	a.tunMu.Unlock()
}

// appendTunWarning 在 warnings 列表后追加 TUN 最近错误提示。
func (a *App) appendTunWarning(warnings []string) []string {
	if msg := a.tunLastError(); msg != "" {
		warnings = append(warnings, msg)
	}
	return warnings
}

// ---------- API：/api/tun/* ----------

type tunPublicSettings struct {
	Enable               bool     `json:"enable"`
	Stack                string   `json:"stack"`
	CongestionController string   `json:"congestion_controller"`
	MTU                  int      `json:"mtu"`
	AutoRoute            bool     `json:"auto_route"`
	AutoRedirect         bool     `json:"auto_redirect"`
	AutoDetectInterface  bool     `json:"auto_detect_interface"`
	DNSHijack            bool     `json:"dns_hijack"`
	StrictRoute          bool     `json:"strict_route"`
	BypassCIDRs          []string `json:"bypass_cidrs"`
}

func publicTunSettings(s Settings) tunPublicSettings {
	return tunPublicSettings{
		Enable:               s.TunEnable,
		Stack:                s.TunStack,
		CongestionController: s.TunCongestionController,
		MTU:                  s.TunMTU,
		AutoRoute:            s.TunAutoRoute,
		AutoRedirect:         s.TunAutoRedirect,
		AutoDetectInterface:  s.TunAutoDetectInterface,
		DNSHijack:            s.TunDNSHijack,
		StrictRoute:          s.TunStrictRoute,
		BypassCIDRs:          append([]string{}, s.TunBypassCIDRs...),
	}
}

type tunStatusResponse struct {
	Installed   bool              `json:"installed"`
	Available   bool              `json:"available"`
	Socket      string            `json:"socket"`
	Helper      *tunhelper.Status `json:"helper,omitempty"`
	HelperError string            `json:"helper_error,omitempty"`
	TunDevice   bool              `json:"tun_device"`
	CoreRunning bool              `json:"core_running"`
	CorePaths   []string          `json:"core_paths"`
	CoreCaps    map[string]bool   `json:"core_caps"`
	CapsError   string            `json:"caps_error,omitempty"`
	LastError   string            `json:"last_error,omitempty"`
	Settings    tunPublicSettings `json:"tun_settings"`
}

func tunDeviceExists() bool {
	fi, err := os.Stat("/dev/net/tun")
	return err == nil && !fi.IsDir()
}

func (a *App) handleTunStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	paths := a.tunCorePaths()
	resp := tunStatusResponse{
		Socket:      a.helperSocketPath(),
		TunDevice:   tunDeviceExists(),
		CoreRunning: a.core.Running(),
		CorePaths:   paths,
		CoreCaps:    map[string]bool{},
		LastError:   a.tunLastError(),
		Settings:    publicTunSettings(s),
	}
	st, installed, err := a.helperProbe()
	resp.Installed = installed
	if err != nil {
		resp.HelperError = err.Error()
		// helper 不可用时尝试直接读取内核文件能力（可能已预先设置）
		for _, p := range paths {
			if has, herr := tunhelper.HasCoreCaps(p); herr == nil && has {
				resp.CoreCaps[p] = true
			}
		}
	} else {
		resp.Available = true
		resp.Helper = &st
		resp.TunDevice = st.TunDevice
		caps, cerr := a.tunCapsStatus(paths)
		if cerr != nil {
			resp.CapsError = cerr.Error()
		} else {
			resp.CoreCaps = caps
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type tunUpdate struct {
	Enable               *bool     `json:"enable"`
	Stack                *string   `json:"stack"`
	CongestionController *string   `json:"congestion_controller"`
	MTU                  *int      `json:"mtu"`
	AutoRoute            *bool     `json:"auto_route"`
	AutoRedirect         *bool     `json:"auto_redirect"`
	AutoDetectInterface  *bool     `json:"auto_detect_interface"`
	DNSHijack            *bool     `json:"dns_hijack"`
	StrictRoute          *bool     `json:"strict_route"`
	BypassCIDRs          *[]string `json:"bypass_cidrs"`
}

// restoreSettings 在操作失败时把设置恢复为快照并写盘。
func (a *App) restoreSettings(prev Settings) {
	a.mu.Lock()
	a.settings = prev
	_ = saveSettings(a.paths, prev)
	a.mu.Unlock()
}

func (a *App) handlePutTun(w http.ResponseWriter, r *http.Request) {
	var in tunUpdate
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.RLock()
	cur := a.settings
	a.mu.RUnlock()
	next := cur
	if in.Enable != nil {
		next.TunEnable = *in.Enable
	}
	if in.Stack != nil {
		next.TunStack = strings.TrimSpace(*in.Stack)
	}
	if in.CongestionController != nil {
		next.TunCongestionController = strings.ToLower(strings.TrimSpace(*in.CongestionController))
	}
	if in.MTU != nil {
		next.TunMTU = *in.MTU
	}
	if in.AutoRoute != nil {
		next.TunAutoRoute = *in.AutoRoute
	}
	if in.AutoRedirect != nil {
		next.TunAutoRedirect = *in.AutoRedirect
	}
	if in.AutoDetectInterface != nil {
		next.TunAutoDetectInterface = *in.AutoDetectInterface
	}
	if in.DNSHijack != nil {
		next.TunDNSHijack = *in.DNSHijack
	}
	if in.StrictRoute != nil {
		next.TunStrictRoute = *in.StrictRoute
	}
	cidrs := cur.TunBypassCIDRs
	if in.BypassCIDRs != nil {
		cidrs = *in.BypassCIDRs
	}
	normCIDRs, err := normalizeTunBypass(cidrs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	next.TunBypassCIDRs = normCIDRs
	switchedFromTProxy := false
	if next.TunEnable && next.TProxyEnable {
		if in.Enable != nil && *in.Enable {
			next.TProxyEnable = false
			switchedFromTProxy = true
		}
	}
	if err := ValidateSettings(next); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}

	enabling := next.TunEnable && !cur.TunEnable
	if enabling {
		st, _, perr := a.helperProbe()
		if perr != nil {
			writeErr(w, http.StatusBadRequest, "无法启用 TUN：%s", perr.Error())
			return
		}
		if !st.TunDevice || !tunDeviceExists() {
			writeErr(w, http.StatusBadRequest, "无法启用 TUN：未检测到 /dev/net/tun（内核不支持 TUN 或模块未加载）")
			return
		}
	}

	a.mu.Lock()
	a.settings = next
	if err := saveSettings(a.paths, next); err != nil {
		a.settings = cur
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存设置失败：%v", err)
		return
	}
	a.mu.Unlock()

	warnings := []string{}
	runtimeChanged := RuntimeSettingsChanged(cur, next)
	running := a.core.Running()

	if switchedFromTProxy {
		if err := a.clearTProxyRules(); err != nil {
			warnings = append(warnings, "已自动关闭 TProxy 并切换为 TUN，但清理 TProxy 规则失败："+err.Error())
		} else {
			a.setTProxyLastError("")
			warnings = append(warnings, "已自动关闭 TProxy 并切换为 TUN")
		}
	}

	if next.TunEnable {
		// 先确保内核文件能力（关闭时会在下方清除）；失败则回滚设置
		if err := a.ensureTunCaps(); err != nil {
			if !cur.TunEnable {
				a.restoreSettings(cur)
				writeErr(w, http.StatusBadRequest, "无法启用 TUN：%s", err.Error())
				return
			}
			// 已处于启用状态但 helper 不可用：保留设置，restartCore 可能仍可依赖已存在的能力
		}
		if runtimeChanged && running {
			if err := a.restartCore(); err != nil {
				// 回滚设置并恢复原内核（若原配置可运行）
				a.restoreSettings(cur)
				if cur.TunEnable {
					_ = a.ensureTunCaps()
				} else {
					_ = a.clearTunCaps()
				}
				if !a.core.Running() {
					_ = a.restartCore()
				}
				writeErr(w, http.StatusBadRequest, "应用 TUN 设置失败：%s（已恢复原设置）", err.Error())
				return
			}
		} else if !running {
			warnings = append(warnings, "TUN 已开启，但内核当前未运行；启动内核后将自动授予文件能力并启用 TUN 透明代理")
		}
	} else {
		if cur.TunEnable {
			if err := a.clearTunCaps(); err != nil {
				warnings = append(warnings, "已关闭 TUN，但"+err.Error())
			}
		}
		if runtimeChanged && running {
			if err := a.restartCore(); err != nil {
				warnings = append(warnings, "TUN 设置已保存，但内核重启失败："+err.Error())
			}
		}
	}
	if !next.TunEnable {
		a.setTunLastError("")
	}
	warnings = a.appendTunWarning(warnings)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": next.Public(),
		"warnings": warnings,
	})
}

// ---------- 只读环境自检（POST /api/tun/preflight） ----------

type preflightCheck struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
}

func runReadOnlyCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func moduleLoaded(name string) bool {
	_, err := os.Stat("/sys/module/" + name)
	return err == nil
}

func (a *App) tunPreflightChecks() []preflightCheck {
	checks := []preflightCheck{}
	rel := "未知"
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		if s := strings.TrimSpace(string(data)); s != "" {
			rel = s
		}
	}
	checks = append(checks, preflightCheck{Name: "Linux 内核", OK: true, Detail: rel})

	// /dev/net/tun（必需）
	if fi, err := os.Stat("/dev/net/tun"); err == nil && !fi.IsDir() {
		checks = append(checks, preflightCheck{Name: "/dev/net/tun", OK: true, Required: true, Detail: "存在（TUN 模式必需）"})
	} else {
		checks = append(checks, preflightCheck{Name: "/dev/net/tun", OK: false, Required: true, Detail: "不存在（内核未启用 TUN 或未创建设备节点，TUN 模式不可用）"})
	}
	if moduleLoaded("tun") {
		checks = append(checks, preflightCheck{Name: "内核模块 tun", OK: true, Detail: "已加载 / 内建"})
	} else {
		checks = append(checks, preflightCheck{Name: "内核模块 tun", OK: false, Detail: "未检测到（可能未加载或内核不支持 TUN）"})
	}
	// 是否已安装 ip / nft 仅作信息提示（mihomo TUN 使用 netlink，不强制依赖）
	if _, err := exec.LookPath("ip"); err == nil {
		checks = append(checks, preflightCheck{Name: "iproute2 (ip)", OK: true, Detail: "存在（用于排查路由，可选）"})
	} else {
		checks = append(checks, preflightCheck{Name: "iproute2 (ip)", OK: false, Detail: "未找到 ip 命令（不影响 TUN，但排查路由不便）"})
	}

	st, _, probeErr := a.helperProbe()
	if probeErr != nil {
		checks = append(checks, preflightCheck{Name: "opencode-helper", OK: false, Detail: probeErr.Error()})
	} else {
		detail := "运行中，版本 " + st.Version
		checks = append(checks, preflightCheck{Name: "opencode-helper", OK: true, Detail: detail})
	}

	paths := a.tunCorePaths()
	if len(paths) == 0 {
		checks = append(checks, preflightCheck{Name: "mihomo 内核文件", OK: false, Required: true, Detail: "未找到内核文件"})
	} else if probeErr != nil {
		checks = append(checks, preflightCheck{Name: "mihomo 内核文件", OK: true, Detail: fmt.Sprintf("找到 %d 个内核文件；helper 不可用，无法通过应用授予文件能力", len(paths))})
	} else {
		caps, err := a.tunCapsStatus(paths)
		if err != nil {
			checks = append(checks, preflightCheck{Name: "mihomo 内核文件", OK: false, Detail: "查询文件能力失败：" + err.Error()})
		} else {
			parts := make([]string, 0, len(paths))
			allCapped := true
			for _, p := range paths {
				state := "未授予"
				if caps[p] {
					state = "已授予 CAP_NET_ADMIN / CAP_NET_RAW"
				} else {
					allCapped = false
				}
				parts = append(parts, p+"："+state)
			}
			detail := strings.Join(parts, "；")
			if !allCapped {
				detail += "（开启 TUN 或启动内核时会自动授予）"
			}
			checks = append(checks, preflightCheck{Name: "mihomo 内核文件", OK: true, Detail: detail})
		}
	}
	return checks
}

func (a *App) handleTunPreflight(w http.ResponseWriter, r *http.Request) {
	st, installed, probeErr := a.helperProbe()
	paths := a.tunCorePaths()
	caps := map[string]bool{}
	capsErr := ""
	if probeErr == nil {
		if c, err := a.tunCapsStatus(paths); err == nil {
			caps = c
		} else {
			capsErr = err.Error()
		}
	}
	resp := map[string]any{
		"checks":       a.tunPreflightChecks(),
		"socket":       a.helperSocketPath(),
		"installed":    installed,
		"available":    probeErr == nil,
		"helper_error": "",
		"tun_device":   tunDeviceExists(),
		"core_paths":   paths,
		"core_caps":    caps,
	}
	if probeErr != nil {
		resp["helper_error"] = probeErr.Error()
	} else {
		resp["helper"] = st
	}
	if capsErr != "" {
		resp["caps_error"] = capsErr
	}
	writeJSON(w, http.StatusOK, resp)
}
