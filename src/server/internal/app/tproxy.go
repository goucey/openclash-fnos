package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"openclash-fnos/server/internal/tunhelper"
)

// validateTProxySettings 校验 TProxy 透明代理设置（与 TUN 互斥，仅支持 IPv4 bypass）。
func validateTProxySettings(s Settings) error {
	if !validPort(s.TProxyPort) {
		return fmt.Errorf("TProxy 端口必须在 %d-%d 之间", minPort, maxPort)
	}
	if s.TunEnable && s.TProxyEnable {
		return errors.New("TUN 与 TProxy 不能同时启用，请二选一")
	}
	if s.TProxyEnable {
		for _, p := range enabledProxyPorts(s) {
			if p.Port == s.TProxyPort {
				return fmt.Errorf("TProxy 端口与%s不能相同", p.Name)
			}
		}
		if s.TProxyPort == s.DNSPort {
			return errors.New("TProxy 端口与 DNS 端口不能相同")
		}
	}
	if len(s.TProxyBypassCIDRs) > 64 {
		return errors.New("TProxy bypass 网段不能超过 64 条")
	}
	for _, raw := range s.TProxyBypassCIDRs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return fmt.Errorf("TProxy bypass 网段不合法：%s", raw)
		}
		if !prefix.Addr().Is4() {
			return fmt.Errorf("TProxy bypass 仅支持 IPv4 网段：%s", raw)
		}
		if prefix.Bits() == 0 {
			return errors.New("TProxy bypass 网段不能是 0.0.0.0/0")
		}
	}
	return nil
}

// normalizeTProxyBypass 规范化并去重用户填写的 TProxy bypass 网段（仅 IPv4）。
func normalizeTProxyBypass(cidrs []string) ([]string, error) {
	out := make([]string, 0, len(cidrs))
	seen := map[string]bool{}
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("TProxy bypass 网段不合法：%s", raw)
		}
		if !prefix.Addr().Is4() {
			return nil, fmt.Errorf("TProxy bypass 仅支持 IPv4 网段：%s", raw)
		}
		if prefix.Bits() == 0 {
			return nil, errors.New("TProxy bypass 网段不能是 0.0.0.0/0")
		}
		s := prefix.Masked().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 64 {
		return nil, errors.New("TProxy bypass 网段不能超过 64 条")
	}
	return out, nil
}

func (a *App) tproxyLastError() string {
	a.tproxyMu.Lock()
	defer a.tproxyMu.Unlock()
	return a.tproxyLastErr
}

func (a *App) setTProxyLastError(msg string) {
	a.tproxyMu.Lock()
	a.tproxyLastErr = msg
	a.tproxyMu.Unlock()
}

// appendTProxyWarning 在 warnings 列表后追加 TProxy 最近错误提示。
func (a *App) appendTProxyWarning(warnings []string) []string {
	if msg := a.tproxyLastError(); msg != "" {
		warnings = append(warnings, msg)
	}
	return warnings
}

// clearTProxyRules 通过 helper 清理 nftables TProxy 规则与策略路由。
func (a *App) clearTProxyRules() error {
	_, err := helperCall(a.helperSocketPath(), "tproxy_clear", nil, 8*time.Second)
	return err
}

// applyTProxyRulesFor 按设置同步 TProxy 规则：启用则应用，关闭则清理。
func (a *App) applyTProxyRulesFor(s Settings) error {
	if !s.TProxyEnable {
		_ = a.clearTProxyRules()
		a.setTProxyLastError("")
		return nil
	}
	if _, _, err := a.helperProbe(); err != nil {
		a.setTProxyLastError(err.Error())
		return fmt.Errorf("应用 TProxy 规则失败：%v", err)
	}
	params := tunhelper.TProxyParams{
		Port:        s.TProxyPort,
		UDP:         s.TProxyUDP,
		BypassCIDRs: effectiveTunExcludes(s.TProxyBypassCIDRs),
		SkipUID:     os.Getuid(),
	}
	resp, err := helperCall(a.helperSocketPath(), "tproxy_apply", params, 15*time.Second)
	if err != nil {
		a.setTProxyLastError(err.Error())
		return fmt.Errorf("应用 TProxy 规则失败：%v", err)
	}
	if resp.TProxy != nil && !resp.TProxy.Active {
		msg := "TProxy 规则未生效"
		a.setTProxyLastError(msg)
		return errors.New(msg)
	}
	a.setTProxyLastError("")
	return nil
}

// ---------- API：/api/tproxy/* ----------

type tproxyPublicSettings struct {
	Enable      bool     `json:"enable"`
	Port        int      `json:"port"`
	UDP         bool     `json:"udp"`
	BypassCIDRs []string `json:"bypass_cidrs"`
}

func publicTProxySettings(s Settings) tproxyPublicSettings {
	return tproxyPublicSettings{
		Enable:      s.TProxyEnable,
		Port:        s.TProxyPort,
		UDP:         s.TProxyUDP,
		BypassCIDRs: append([]string{}, s.TProxyBypassCIDRs...),
	}
}

type tproxyStatusResponse struct {
	Installed   bool                 `json:"installed"`
	Available   bool                 `json:"available"`
	Socket      string               `json:"socket"`
	Helper      *tunhelper.Status    `json:"helper,omitempty"`
	HelperError string               `json:"helper_error,omitempty"`
	CoreRunning bool                 `json:"core_running"`
	RulesActive bool                 `json:"rules_active"`
	Supported   bool                 `json:"supported"`
	LastError   string               `json:"last_error,omitempty"`
	Checks      []preflightCheck     `json:"checks"`
	Settings    tproxyPublicSettings `json:"tproxy_settings"`
}

func (a *App) tproxyChecks(s Settings, st tunhelper.Status, helperErr string, running bool, active bool) []preflightCheck {
	checks := []preflightCheck{}
	checks = append(checks, preflightCheck{Name: "TUN / TProxy 互斥", OK: !(s.TunEnable && s.TProxyEnable), Required: true, Detail: "TProxy 与 TUN 不能同时启用；开启 TProxy 会自动关闭 TUN"})
	if helperErr != "" {
		checks = append(checks, preflightCheck{Name: "opencode-helper", OK: false, Required: true, Detail: helperErr})
	} else {
		checks = append(checks, preflightCheck{Name: "opencode-helper", OK: true, Required: true, Detail: "运行中，版本 " + st.Version})
	}
	checks = append(checks, preflightCheck{Name: "nftables (nft)", OK: st.NFTables, Required: true, Detail: map[bool]string{true: "存在（用于写入 TProxy 透明代理规则）", false: "未找到 nft 命令，无法启用 TProxy"}[st.NFTables]})
	checks = append(checks, preflightCheck{Name: "iproute2 (ip)", OK: st.IPRoute, Required: true, Detail: map[bool]string{true: "存在（用于策略路由 fwmark / 本地路由表）", false: "未找到 ip 命令，无法启用 TProxy"}[st.IPRoute]})
	checks = append(checks, preflightCheck{Name: "TProxy 规则", OK: active, Detail: map[bool]string{true: "nftables 表 ip openclash_tproxy 已生效", false: "未生效（内核未运行或尚未开启 TProxy）"}[active]})
	checks = append(checks, preflightCheck{Name: "mihomo 内核", OK: running, Detail: map[bool]string{true: "运行中", false: "未运行，启动内核后才会监听 TProxy 端口"}[running]})
	proto := "TCP"
	if s.TProxyUDP {
		proto = "TCP / UDP"
	}
	checks = append(checks, preflightCheck{Name: "TProxy 端口", OK: true, Detail: fmt.Sprintf("mihomo tproxy-port = %d（%s）", s.TProxyPort, proto)})
	return checks
}

func (a *App) handleTProxyStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	running := a.core.Running()
	resp := tproxyStatusResponse{
		Socket:      a.helperSocketPath(),
		CoreRunning: running,
		LastError:   a.tproxyLastError(),
		Settings:    publicTProxySettings(s),
	}
	var st tunhelper.Status
	_, installed, err := a.helperProbe()
	resp.Installed = installed
	helperErr := ""
	if err != nil {
		helperErr = err.Error()
		resp.HelperError = err.Error()
	} else {
		resp.Available = true
		if hs, ok := a.helperStatus(); ok {
			st = hs
			resp.Helper = &hs
			resp.RulesActive = hs.TProxyActive
			resp.Supported = hs.NFTables && hs.IPRoute
		}
	}
	resp.Checks = a.tproxyChecks(s, st, helperErr, running, resp.RulesActive)
	writeJSON(w, http.StatusOK, resp)
}

// helperStatus 读取 helper 状态（供 TProxy 状态接口使用）。
func (a *App) helperStatus() (tunhelper.Status, bool) {
	st, _, err := a.helperProbe()
	if err != nil {
		return tunhelper.Status{}, false
	}
	return st, true
}

type tproxyUpdate struct {
	Enable      *bool     `json:"enable"`
	Port        *int      `json:"port"`
	UDP         *bool     `json:"udp"`
	BypassCIDRs *[]string `json:"bypass_cidrs"`
}

func (a *App) handlePutTProxy(w http.ResponseWriter, r *http.Request) {
	var in tproxyUpdate
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.RLock()
	cur := a.settings
	a.mu.RUnlock()
	next := cur
	if in.Enable != nil {
		next.TProxyEnable = *in.Enable
	}
	if in.Port != nil {
		next.TProxyPort = *in.Port
	}
	if in.UDP != nil {
		next.TProxyUDP = *in.UDP
	}
	if in.BypassCIDRs != nil {
		norm, err := normalizeTProxyBypass(*in.BypassCIDRs)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "%s", err.Error())
			return
		}
		next.TProxyBypassCIDRs = norm
	}
	switchedFromTun := false
	if next.TProxyEnable && next.TunEnable {
		if in.Enable != nil && *in.Enable {
			next.TunEnable = false
			switchedFromTun = true
		}
	}
	if err := ValidateSettings(next); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}

	enabling := next.TProxyEnable && !cur.TProxyEnable
	if enabling {
		st, _, perr := a.helperProbe()
		if perr != nil {
			writeErr(w, http.StatusBadRequest, "无法启用 TProxy：%s", perr.Error())
			return
		}
		if !st.NFTables || !st.IPRoute {
			writeErr(w, http.StatusBadRequest, "无法启用 TProxy：需要系统提供 nftables（nft）与 iproute2（ip）命令")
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

	if switchedFromTun {
		if err := a.clearTunCaps(); err != nil {
			warnings = append(warnings, "已自动关闭 TUN 并切换为 TProxy，但清除 TUN 内核文件能力失败："+err.Error())
		} else {
			warnings = append(warnings, "已自动关闭 TUN 并切换为 TProxy")
		}
	}

	if next.TProxyEnable {
		if runtimeChanged && running {
			if err := a.restartCore(); err != nil {
				a.restoreSettings(cur)
				if cur.TunEnable {
					_ = a.ensureTunCaps()
				}
				if !a.core.Running() {
					_ = a.restartCore()
				}
				writeErr(w, http.StatusBadRequest, "应用 TProxy 设置失败：%s（已恢复原设置）", err.Error())
				return
			}
		} else if !running {
			warnings = append(warnings, "TProxy 已开启，但内核当前未运行；启动内核后将自动应用 TProxy 透明代理规则")
		}
	} else {
		if cur.TProxyEnable {
			if err := a.clearTProxyRules(); err != nil {
				warnings = append(warnings, "已关闭 TProxy，但清理规则失败："+err.Error())
			}
		}
		if runtimeChanged && running {
			if err := a.restartCore(); err != nil {
				warnings = append(warnings, "TProxy 设置已保存，但内核重启失败："+err.Error())
			}
		}
	}
	if !next.TProxyEnable {
		a.setTProxyLastError("")
	}
	warnings = a.appendTunWarning(warnings)
	warnings = a.appendTProxyWarning(warnings)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": next.Public(),
		"warnings": warnings,
	})
}
