package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTProxySettingsDefaultsAndValidation(t *testing.T) {
	s := DefaultSettings()
	if s.TProxyEnable || s.TProxyPort != 7895 || !s.TProxyUDP {
		t.Fatalf("TProxy 默认值不正确：enable=%v port=%d udp=%v", s.TProxyEnable, s.TProxyPort, s.TProxyUDP)
	}
	if err := ValidateSettings(s); err != nil {
		t.Fatalf("默认设置应通过校验：%v", err)
	}
	s.TunEnable = true
	s.TProxyEnable = true
	if err := ValidateSettings(s); err == nil || !strings.Contains(err.Error(), "不能同时启用") {
		t.Errorf("TUN 与 TProxy 同时启用应被拒绝，实际：%v", err)
	}
	s = DefaultSettings()
	s.TProxyEnable = true
	s.TProxyPort = s.MixedPort
	if err := ValidateSettings(s); err == nil || !strings.Contains(err.Error(), "TProxy 端口") {
		t.Errorf("TProxy 端口与混合端口冲突应被拒绝，实际：%v", err)
	}
	s.TProxyPort = s.DNSPort
	if err := ValidateSettings(s); err == nil || !strings.Contains(err.Error(), "DNS 端口") {
		t.Errorf("TProxy 端口与 DNS 端口冲突应被拒绝，实际：%v", err)
	}
	s = DefaultSettings()
	s.TProxyEnable = true
	s.TProxyBypassCIDRs = []string{"fc00::/7"}
	if err := ValidateSettings(s); err == nil || !strings.Contains(err.Error(), "IPv4") {
		t.Errorf("IPv6 bypass 应被拒绝，实际：%v", err)
	}
	s.TProxyBypassCIDRs = []string{"0.0.0.0/0"}
	if err := ValidateSettings(s); err == nil {
		t.Errorf("0.0.0.0/0 bypass 应被拒绝")
	}
	s.TProxyBypassCIDRs = []string{"100.64.0.0/10", "100.64.0.0/10"}
	norm, err := normalizeTProxyBypass(s.TProxyBypassCIDRs)
	if err != nil || len(norm) != 1 || norm[0] != "100.64.0.0/10" {
		t.Errorf("bypass 规范化失败：%v %v", norm, err)
	}
}

func TestBuildRuntimeConfigTProxy(t *testing.T) {
	s := DefaultSettings()
	s.TProxyEnable = true
	s.TProxyPort = 7895
	s.TProxyUDP = true
	profile := []byte("mixed-port: 7890\nproxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n")
	out, err := BuildRuntimeConfig(profile, s, defaultOverwrite(), "/tmp/mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if port, ok := cfg["tproxy-port"].(int); !ok || port != 7895 {
		t.Errorf("运行配置应写入 tproxy-port=7895，实际：%#v", cfg["tproxy-port"])
	}
	if _, exists := cfg["tun"]; exists {
		t.Errorf("启用 TProxy 时应移除运行配置中的 tun 段")
	}
	sn, _ := cfg["sniffer"].(map[string]any)
	if sn == nil || sn["enable"] != true {
		t.Errorf("启用 TProxy 时应强制启用 sniffer：%#v", cfg["sniffer"])
	}

	s.TProxyEnable = false
	out, err = BuildRuntimeConfig(profile, s, defaultOverwrite(), "/tmp/mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	cfg = map[string]any{}
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if port, ok := cfg["tproxy-port"].(int); !ok || port != 0 {
		t.Errorf("未启用 TProxy 时 tproxy-port 应为 0，实际：%#v", cfg["tproxy-port"])
	}
	if _, exists := cfg["tun"]; exists {
		t.Errorf("未启用 TUN 时不应注入 tun 段")
	}
}

func TestTProxyEnableWithoutHelper(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	writeTestCore(t, p)
	a := newTestApp(t, p)
	a.helperSocket = filepath.Join(t.TempDir(), "missing.sock")
	h := a.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	rec := do("GET", "/api/tproxy/status", "")
	if rec.Code != 200 {
		t.Fatalf("读取 TProxy 状态失败：%d %s", rec.Code, rec.Body.String())
	}
	var st tproxyStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Available || st.HelperError == "" || len(st.Checks) == 0 {
		t.Errorf("无 helper 时 TProxy 状态不正确：%+v", st)
	}
	rec = do("PUT", "/api/tproxy", `{"enable":true}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "无法启用 TProxy") {
		t.Errorf("无 helper 启用 TProxy 应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	saved, _, _ := loadSettings(p)
	if saved.TProxyEnable {
		t.Errorf("启用失败后不应保存 tproxy_enable=true")
	}
	rec = do("PUT", "/api/tproxy", `{"port":7896,"udp":false,"bypass_cidrs":["100.64.0.0/10"]}`)
	if rec.Code != 200 {
		t.Errorf("关闭状态下修改 TProxy 配置应可保存：%d %s", rec.Code, rec.Body.String())
	}
	saved, _, _ = loadSettings(p)
	if saved.TProxyPort != 7896 || saved.TProxyUDP || len(saved.TProxyBypassCIDRs) != 1 {
		t.Errorf("TProxy 配置未保存：%+v", saved)
	}
}

func TestTProxyAPISwitchingWithMockHelper(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	writeTestCore(t, p)
	a := newTestApp(t, p)
	mh := startMockTunHelper(t)
	a.helperSocket = mh.sock
	h := a.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	if rec := do("PUT", "/api/tproxy", `{"enable":true,"port":7895,"udp":true,"bypass_cidrs":["100.64.0.0/10"]}`); rec.Code != 200 {
		t.Fatalf("启用 TProxy 失败：%d %s", rec.Code, rec.Body.String())
	}
	saved, _, _ := loadSettings(p)
	if !saved.TProxyEnable || saved.TProxyPort != 7895 || !saved.TProxyUDP {
		t.Fatalf("TProxy 设置未保存：%+v", saved)
	}
	if rec := do("PUT", "/api/tproxy", `{"port":7890}`); rec.Code != 400 {
		t.Errorf("端口冲突应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/tproxy", `{"bypass_cidrs":["fc00::/7"]}`); rec.Code != 400 {
		t.Errorf("IPv6 bypass 应返回 400：%d %s", rec.Code, rec.Body.String())
	}

	// 开启 TUN 应自动关闭 TProxy
	if rec := do("PUT", "/api/tun", `{"enable":true}`); rec.Code != 200 {
		t.Fatalf("切换到 TUN 失败：%d %s", rec.Code, rec.Body.String())
	}
	saved, _, _ = loadSettings(p)
	if !saved.TunEnable || saved.TProxyEnable {
		t.Errorf("启用 TUN 后应自动关闭 TProxy：%+v", saved)
	}
	if mh.tproxyActive {
		t.Errorf("切换到 TUN 后应清理 TProxy 规则")
	}

	// 再开启 TProxy 应自动关闭 TUN
	if rec := do("PUT", "/api/tproxy", `{"enable":true,"port":7895}`); rec.Code != 200 {
		t.Fatalf("切换到 TProxy 失败：%d %s", rec.Code, rec.Body.String())
	}
	saved, _, _ = loadSettings(p)
	if saved.TunEnable || !saved.TProxyEnable {
		t.Errorf("启用 TProxy 后应自动关闭 TUN：%+v", saved)
	}
	// 内核未运行时仅保存设置；模拟内核启动时应用规则
	if err := a.applyTProxyRulesFor(saved); err != nil {
		t.Fatalf("应用 TProxy 规则失败：%v", err)
	}
	if !mh.tproxyActive || mh.tproxyPort != 7895 || len(mh.tproxyParams) != 1 {
		t.Errorf("TProxy 规则参数不正确：active=%v port=%d params=%+v", mh.tproxyActive, mh.tproxyPort, mh.tproxyParams)
	}
	if len(mh.tproxyParams) == 1 && mh.tproxyParams[0].SkipUID != os.Getuid() {
		t.Errorf("SkipUID 应为当前进程 UID：%+v", mh.tproxyParams[0])
	}

	// 关闭 TProxy 应清理规则
	if rec := do("PUT", "/api/tproxy", `{"enable":false}`); rec.Code != 200 {
		t.Fatalf("关闭 TProxy 失败：%d %s", rec.Code, rec.Body.String())
	}
	if mh.tproxyActive {
		t.Errorf("关闭 TProxy 后应清理规则")
	}
}
