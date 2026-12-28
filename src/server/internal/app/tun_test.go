package app

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"

	"openclash-fnos/server/internal/tunhelper"
)

func TestLoadSettingsTunDefaults(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(p.ConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 旧版 settings.json 没有 TUN 字段：应回落到默认值（默认关闭、mixed、DNS 劫持开启）
	old := `{"mixed_port":7890,"dns_port":1053,"controller_port":9090,"allow_lan":false,"mode":"rule","log_level":"info","dns_mode":"","selected_profile":"config.yaml","secret":"abc"}`
	if err := os.WriteFile(filepath.Join(p.ConfigDir, "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, exists, err := loadSettings(p)
	if err != nil || !exists {
		t.Fatalf("加载旧设置失败：%v exists=%v", err, exists)
	}
	if s.TunEnable || s.TunStack != "mixed" || !s.TunDNSHijack {
		t.Errorf("TUN 默认值不正确：%+v", s)
	}
	if s.TunMTU != 1500 || !s.TunAutoRoute || s.TunAutoRedirect || !s.TunAutoDetectInterface || s.TunStrictRoute || s.TunCongestionController != "" {
		t.Errorf("TUN 扩展默认值不正确：%+v", s)
	}
	if s.TunBypassCIDRs == nil {
		t.Errorf("TUN bypass 列表应为空数组而非 nil")
	}
	// 显式关闭 DNS 劫持并指定 system 应被保留
	withFalse := strings.Replace(old, `"secret":"abc"`, `"secret":"abc","tun_dns_hijack":false,"tun_stack":"system","tun_bypass_cidrs":["100.64.0.0/10"]`, 1)
	if err := os.WriteFile(filepath.Join(p.ConfigDir, "settings.json"), []byte(withFalse), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, _, err := loadSettings(p)
	if err != nil {
		t.Fatal(err)
	}
	if s2.TunDNSHijack || s2.TunStack != "system" || len(s2.TunBypassCIDRs) != 1 {
		t.Errorf("显式配置的 TUN 字段被覆盖：%+v", s2)
	}
}

func TestValidateTunSettings(t *testing.T) {
	s := DefaultSettings()
	s.TunStack = "bad-stack"
	if err := ValidateSettings(s); err == nil {
		t.Errorf("非法 TUN 协议栈应被拒绝")
	}
	s = DefaultSettings()
	s.TunBypassCIDRs = []string{"0.0.0.0/0"}
	if err := ValidateSettings(s); err == nil {
		t.Errorf("0.0.0.0/0 bypass 应被拒绝")
	}
	s = DefaultSettings()
	s.TunBypassCIDRs = []string{"::/0"}
	if err := ValidateSettings(s); err == nil {
		t.Errorf("::/0 bypass 应被拒绝")
	}
	s = DefaultSettings()
	s.TunBypassCIDRs = []string{"not-a-cidr"}
	if err := ValidateSettings(s); err == nil {
		t.Errorf("非法 bypass CIDR 应被拒绝")
	}
	// 允许 IPv4 与 IPv6 非零前缀
	s = DefaultSettings()
	s.TunBypassCIDRs = []string{"100.64.0.0/10", "2001:db8::/32"}
	if err := ValidateSettings(s); err != nil {
		t.Errorf("合法 bypass 不应失败：%v", err)
	}
	// mips 协议栈 / 拥塞控制 / MTU / 严格路由 / Auto Redirect 依赖校验
	s = DefaultSettings()
	s.TunStack = "mips"
	s.TunCongestionController = "bbr"
	s.TunMTU = 1400
	s.TunStrictRoute = true
	s.TunAutoRedirect = true
	if err := ValidateSettings(s); err != nil {
		t.Errorf("合法扩展 TUN 设置不应失败：%v", err)
	}
	s = DefaultSettings()
	s.TunCongestionController = "bad"
	if err := ValidateSettings(s); err == nil {
		t.Errorf("非法拥塞控制应被拒绝")
	}
	s = DefaultSettings()
	s.TunMTU = 100
	if err := ValidateSettings(s); err == nil {
		t.Errorf("非法 MTU 应被拒绝")
	}
	s = DefaultSettings()
	s.TunAutoRedirect = true
	s.TunAutoRoute = false
	if err := ValidateSettings(s); err == nil {
		t.Errorf("未开自动路由时启用 Auto Redirect 应被拒绝")
	}
	// 空字符串项忽略（归一化时去除）
	s = DefaultSettings()
	if _, err := normalizeTunBypass([]string{" 100.64.0.0/10 ", "100.64.0.0/10", ""}); err != nil {
		t.Errorf("normalizeTunBypass 失败：%v", err)
	}
	got, _ := normalizeTunBypass([]string{" 100.64.0.0/10 ", "100.64.0.0/10", ""})
	if len(got) != 1 || got[0] != "100.64.0.0/10" {
		t.Errorf("normalizeTunBypass 去重不正确：%v", got)
	}
}

func TestBuildRuntimeConfigTun(t *testing.T) {
	profile := `mode: rule
proxies: []
proxy-groups: []
rules:
  - MATCH,DIRECT
`
	s := DefaultSettings()
	s.TunEnable = true
	s.TunStack = "mixed"
	s.TunDNSHijack = true
	s.TunBypassCIDRs = []string{"100.64.0.0/10"}
	out, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	tun, ok := cfg["tun"].(map[string]any)
	if !ok {
		t.Fatalf("启用 TUN 时运行配置应包含 tun 段：%v", cfg["tun"])
	}
	if tun["enable"] != true || tun["stack"] != "mixed" || tun["auto-route"] != true || tun["auto-detect-interface"] != true {
		t.Errorf("tun 基础字段不正确：%v", tun)
	}
	if tun["auto-redirect"] != false || tun["strict-route"] != false || tun["mtu"] != 1500 {
		t.Errorf("tun 扩展默认字段不正确：%v", tun)
	}
	if _, exists := tun["congestion-controller"]; exists {
		t.Errorf("默认不应写入 congestion-controller：%v", tun["congestion-controller"])
	}
	ra, _ := tun["route-address"].([]any)
	if len(ra) != 1 || ra[0] != "0.0.0.0/0" {
		t.Errorf("route-address 应为 [0.0.0.0/0]：%v", tun["route-address"])
	}
	hijack, _ := tun["dns-hijack"].([]any)
	if len(hijack) != 2 || hijack[0] != "any:53" || hijack[1] != "tcp://any:53" {
		t.Errorf("dns-hijack 不正确：%v", tun["dns-hijack"])
	}
	excludes := yamlStringList(tun["route-exclude-address"])
	joined := strings.Join(excludes, ",")
	for _, want := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10"} {
		if !strings.Contains(joined, want) {
			t.Errorf("route-exclude-address 缺少 %s：%v", want, excludes)
		}
	}
	if cfg["allow-lan"] != false {
		t.Errorf("TUN 不应强制修改 allow-lan：%v", cfg["allow-lan"])
	}
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != "127.0.0.1:1053" {
		t.Errorf("TUN 不应修改 DNS 监听地址：%v", dns["listen"])
	}
	sn := cfg["sniffer"].(map[string]any)
	if sn["enable"] != true {
		t.Errorf("TUN 应强制启用 sniffer")
	}
	if _, ok := sn["sniff"].(map[string]any)["TLS"]; !ok {
		t.Errorf("TUN 应补全默认 sniff 协议：%v", sn["sniff"])
	}

	// 关闭 DNS 劫持、切换 gvisor 协议栈
	s.TunDNSHijack = false
	s.TunStack = "gvisor"
	out2, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfg2 map[string]any
	if err := yaml.Unmarshal(out2, &cfg2); err != nil {
		t.Fatal(err)
	}
	tun2 := cfg2["tun"].(map[string]any)
	if tun2["stack"] != "gvisor" {
		t.Errorf("stack 应为 gvisor：%v", tun2["stack"])
	}
	if _, exists := tun2["dns-hijack"]; exists {
		t.Errorf("关闭 DNS 劫持时不应包含 dns-hijack：%v", tun2["dns-hijack"])
	}
	// 扩展 TUN 选项注入
	s.TunStack = "mips"
	s.TunCongestionController = "bbr"
	s.TunMTU = 1400
	s.TunAutoRoute = false
	s.TunAutoRedirect = false
	s.TunAutoDetectInterface = false
	s.TunStrictRoute = true
	outEx, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfgEx map[string]any
	if err := yaml.Unmarshal(outEx, &cfgEx); err != nil {
		t.Fatal(err)
	}
	tunEx := cfgEx["tun"].(map[string]any)
	if tunEx["stack"] != "mips" || tunEx["congestion-controller"] != "bbr" || tunEx["mtu"] != 1400 || tunEx["auto-route"] != false || tunEx["auto-redirect"] != false || tunEx["auto-detect-interface"] != false || tunEx["strict-route"] != true {
		t.Errorf("扩展 TUN 字段注入不正确：%v", tunEx)
	}

	// 未启用 TUN：不注入 tun，也不强制 sniffer
	s2 := DefaultSettings()
	out3, err := BuildRuntimeConfig([]byte(profile), s2, OverwriteConfig{}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfg3 map[string]any
	if err := yaml.Unmarshal(out3, &cfg3); err != nil {
		t.Fatal(err)
	}
	if _, exists := cfg3["tun"]; exists {
		t.Errorf("未启用 TUN 不应注入 tun 段")
	}
	if _, exists := cfg3["sniffer"]; exists {
		t.Errorf("未启用 TUN 且无覆写时不应注入 sniffer")
	}
}

// ---------- 模拟 helper ----------

type mockTunHelper struct {
	t            *testing.T
	sock         string
	ln           net.Listener
	mu           sync.Mutex
	tunDev       bool
	ready        bool
	caps         map[string]bool
	enabled      []bool
	sets         int
	env          tunhelper.SystemProxyState
	nftables     bool
	iproute      bool
	tproxyActive bool
	tproxyParams []tunhelper.TProxyParams
	tproxyPort   int
}

func startMockTunHelper(t *testing.T) *mockTunHelper {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	m := &mockTunHelper{t: t, sock: sock, ln: ln, tunDev: true, ready: true, caps: map[string]bool{}, nftables: true, iproute: true}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go m.handle(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return m
}

func (m *mockTunHelper) handle(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	enc := json.NewEncoder(conn)
	for scanner.Scan() {
		var req struct {
			Action string          `json:"action"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &req) != nil {
			_ = enc.Encode(tunhelper.Response{OK: false, Error: "bad json"})
			continue
		}
		_ = enc.Encode(m.dispatch(req.Action, req.Params))
	}
}

func (m *mockTunHelper) dispatch(action string, raw json.RawMessage) tunhelper.Response {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := &tunhelper.Status{Version: "mock-1", Protocol: tunhelper.ProtocolVersion, Ready: m.ready, TunDevice: m.tunDev, NFTables: m.nftables, IPRoute: m.iproute, TProxyActive: m.tproxyActive}
	if !m.ready {
		st.ReadyError = "mock not ready"
	}
	switch action {
	case "status":
		return tunhelper.Response{OK: true, Status: st}
	case "set_caps":
		var p tunhelper.SetCapsParams
		if json.Unmarshal(raw, &p) != nil {
			return tunhelper.Response{OK: false, Error: "bad params", Status: st}
		}
		m.sets++
		m.enabled = append(m.enabled, p.Enable)
		for _, path := range p.Paths {
			m.caps[path] = p.Enable
		}
		return tunhelper.Response{OK: true, Status: st}
	case "caps_status":
		var p tunhelper.CapsStatusParams
		_ = json.Unmarshal(raw, &p)
		out := map[string]bool{}
		for _, path := range p.Paths {
			out[path] = m.caps[path]
		}
		return tunhelper.Response{OK: true, Status: st, Caps: out}
	case "env_proxy_status":
		env := m.env
		if env.Files == nil {
			env.Files = append([]string{}, tunhelper.DefaultSystemProxyPaths...)
		}
		if env.Present == nil {
			env.Present = map[string]bool{}
		}
		return tunhelper.Response{OK: true, Status: st, Env: &env}
	case "env_proxy_set":
		var p tunhelper.SystemProxyParams
		if json.Unmarshal(raw, &p) != nil {
			return tunhelper.Response{OK: false, Error: "bad params", Status: st}
		}
		noProxy, err := tunhelper.NormalizeNoProxy(p.NoProxy)
		if err != nil {
			return tunhelper.Response{OK: false, Error: err.Error(), Status: st}
		}
		if p.Enable && (p.MixedPort < 1 || p.MixedPort > 65535) {
			return tunhelper.Response{OK: false, Error: "bad port", Status: st}
		}
		m.env = tunhelper.SystemProxyState{Files: append([]string{}, tunhelper.DefaultSystemProxyPaths...), Present: map[string]bool{}, Entries: map[string][]tunhelper.SystemProxyEntry{}}
		if p.Enable {
			m.env.Enabled = true
			m.env.MixedPort = p.MixedPort
			m.env.NoProxy = noProxy
			m.env.ProxyURL = "http://127.0.0.1:" + itoa(p.MixedPort)
			selected := map[string]bool{}
			for _, f := range p.Files {
				selected[f] = true
			}
			for _, f := range m.env.Files {
				if len(selected) > 0 && !selected[f] {
					continue
				}
				m.env.Present[f] = true
				m.env.Entries[f] = []tunhelper.SystemProxyEntry{
					{Key: "http_proxy", Value: m.env.ProxyURL, Line: 1},
					{Key: "ALL_PROXY", Value: "socks5h://127.0.0.1:" + itoa(p.MixedPort), Line: 2},
				}
			}
		}
		env := m.env
		return tunhelper.Response{OK: true, Status: st, Env: &env}
	case "tproxy_apply":
		var p tunhelper.TProxyParams
		if json.Unmarshal(raw, &p) != nil || p.Port < 1 || p.Port > 65535 {
			return tunhelper.Response{OK: false, Error: "bad params", Status: st}
		}
		m.tproxyPort = p.Port
		m.tproxyParams = append(m.tproxyParams, p)
		m.tproxyActive = true
		st.TProxyActive = true
		return tunhelper.Response{OK: true, Status: st, TProxy: &tunhelper.TProxyStatus{Supported: true, NFTables: true, IPRoute: true, Active: true}}
	case "tproxy_clear":
		m.tproxyActive = false
		st.TProxyActive = false
		return tunhelper.Response{OK: true, Status: st, TProxy: &tunhelper.TProxyStatus{Supported: true, NFTables: true, IPRoute: true, Active: false}}
	case "tproxy_status":
		tp := &tunhelper.TProxyStatus{Supported: m.nftables && m.iproute, NFTables: m.nftables, IPRoute: m.iproute, Active: m.tproxyActive}
		return tunhelper.Response{OK: true, Status: st, TProxy: tp}
	}
	return tunhelper.Response{OK: false, Error: "unknown action", Status: st}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func (m *mockTunHelper) snapshot() (sets int, enabled []bool, caps map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := map[string]bool{}
	for k, v := range m.caps {
		cp[k] = v
	}
	return m.sets, append([]bool{}, m.enabled...), cp
}

func writeTestCore(t *testing.T, p Paths) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p.CorePath), 0o755); err != nil {
		t.Fatal(err)
	}
	data := append([]byte("\x7fELF"), make([]byte, 2048)...)
	if err := os.WriteFile(p.CorePath, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestTunAPIWithMockHelper(t *testing.T) {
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

	// 初始状态
	rec := do("GET", "/api/tun/status", "")
	if rec.Code != 200 {
		t.Fatalf("status 失败：%d %s", rec.Code, rec.Body.String())
	}
	var stResp tunStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if !stResp.Installed || !stResp.Available || !stResp.TunDevice || stResp.CoreRunning {
		t.Fatalf("初始 TUN 状态不正确：%+v", stResp)
	}
	if len(stResp.CorePaths) != 1 || stResp.CorePaths[0] != p.CorePath || stResp.CoreCaps[p.CorePath] {
		t.Errorf("初始内核路径 / 能力状态不正确：%+v", stResp)
	}
	if stResp.Settings.Enable || stResp.Settings.Stack != "mixed" || !stResp.Settings.DNSHijack {
		t.Errorf("初始 TUN 设置不正确：%+v", stResp.Settings)
	}

	// 内核未运行时启用：保存成功、授予文件能力、提示启动内核后生效
	rec = do("PUT", "/api/tun", `{"enable":true,"stack":"mixed","dns_hijack":true,"bypass_cidrs":["100.64.0.0/10","100.64.0.0/10"]}`)
	if rec.Code != 200 {
		t.Fatalf("启用 TUN 失败：%d %s", rec.Code, rec.Body.String())
	}
	var putResp struct {
		OK       bool     `json:"ok"`
		Warnings []string `json:"warnings"`
		Settings Settings `json:"settings"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &putResp)
	if !putResp.OK || !putResp.Settings.TunEnable || putResp.Settings.TunStack != "mixed" || !putResp.Settings.TunDNSHijack {
		t.Fatalf("启用响应不正确：%+v", putResp)
	}
	if len(putResp.Settings.TunBypassCIDRs) != 1 || putResp.Settings.TunBypassCIDRs[0] != "100.64.0.0/10" {
		t.Errorf("bypass 未规范化去重：%+v", putResp.Settings.TunBypassCIDRs)
	}
	if len(putResp.Warnings) == 0 || !strings.Contains(strings.Join(putResp.Warnings, "|"), "内核当前未运行") {
		t.Errorf("内核未运行时应有提示：%v", putResp.Warnings)
	}
	sets, enabled, caps := mh.snapshot()
	if sets != 1 || len(enabled) != 1 || !enabled[0] || !caps[p.CorePath] {
		t.Errorf("启用时应调用 helper 授予文件能力：sets=%d enabled=%v caps=%v", sets, enabled, caps)
	}
	rec = do("GET", "/api/tun/status", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &stResp)
	if !stResp.CoreCaps[p.CorePath] {
		t.Errorf("status 应显示内核已具备能力：%+v", stResp.CoreCaps)
	}

	// 修改协议栈 / DNS 劫持 / bypass（未运行内核）→ 保存即可
	rec = do("PUT", "/api/tun", `{"stack":"system","dns_hijack":false,"bypass_cidrs":["2001:db8::/32"],"congestion_controller":"CUBIC","mtu":1400,"auto_route":false,"auto_redirect":false,"auto_detect_interface":false,"strict_route":true}`)
	if rec.Code != 200 {
		t.Fatalf("修改 TUN 设置失败：%d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &putResp)
	if putResp.Settings.TunStack != "system" || putResp.Settings.TunDNSHijack || len(putResp.Settings.TunBypassCIDRs) != 1 || putResp.Settings.TunBypassCIDRs[0] != "2001:db8::/32" {
		t.Errorf("修改后的设置不正确：%+v", putResp.Settings)
	}
	if putResp.Settings.TunCongestionController != "cubic" || putResp.Settings.TunMTU != 1400 || putResp.Settings.TunAutoRoute || putResp.Settings.TunAutoDetectInterface || !putResp.Settings.TunStrictRoute {
		t.Errorf("扩展 TUN 设置保存不正确：%+v", putResp.Settings)
	}

	// 关闭：清除文件能力
	rec = do("PUT", "/api/tun", `{"enable":false}`)
	if rec.Code != 200 {
		t.Fatalf("关闭 TUN 失败：%d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &putResp)
	if putResp.Settings.TunEnable {
		t.Errorf("关闭后 tun_enable 应为 false")
	}
	_, enabled, caps = mh.snapshot()
	if len(enabled) < 2 || enabled[len(enabled)-1] || caps[p.CorePath] {
		t.Errorf("关闭时应清除文件能力：enabled=%v caps=%v", enabled, caps)
	}
	saved, _, err := loadSettings(p)
	if err != nil || saved.TunEnable || saved.TunStack != "system" {
		t.Errorf("设置未正确持久化：%v %+v", err, saved)
	}

	// 非法输入
	if rec := do("PUT", "/api/tun", `{"bypass_cidrs":["0.0.0.0/0"]}`); rec.Code != 400 {
		t.Errorf("0.0.0.0/0 应返回 400，实际 %d", rec.Code)
	}
	if rec := do("PUT", "/api/tun", `{"bypass_cidrs":["not-a-cidr"]}`); rec.Code != 400 {
		t.Errorf("非法 CIDR 应返回 400，实际 %d", rec.Code)
	}
	if rec := do("PUT", "/api/tun", `{"stack":"bad"}`); rec.Code != 400 {
		t.Errorf("非法协议栈应返回 400，实际 %d", rec.Code)
	}
	if rec := do("PUT", "/api/tun", `{"mtu":100}`); rec.Code != 400 {
		t.Errorf("非法 MTU 应返回 400，实际 %d", rec.Code)
	}
	if rec := do("PUT", "/api/tun", `{"congestion_controller":"bad"}`); rec.Code != 400 {
		t.Errorf("非法拥塞控制应返回 400，实际 %d", rec.Code)
	}

	// 自检接口
	rec = do("POST", "/api/tun/preflight", "")
	if rec.Code != 200 {
		t.Fatalf("preflight 失败：%d %s", rec.Code, rec.Body.String())
	}
	var pf struct {
		Checks    []preflightCheck `json:"checks"`
		Available bool             `json:"available"`
		TunDevice bool             `json:"tun_device"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pf); err != nil {
		t.Fatal(err)
	}
	if len(pf.Checks) < 4 || !pf.Available {
		t.Errorf("preflight 结果不正确：%+v", pf)
	}
	foundTunCheck := false
	for _, c := range pf.Checks {
		if c.Name == "/dev/net/tun" {
			foundTunCheck = true
		}
	}
	if !foundTunCheck {
		t.Errorf("preflight 应包含 /dev/net/tun 检查：%+v", pf.Checks)
	}
}

func TestTunEnableWithoutHelper(t *testing.T) {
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
	rec := do("GET", "/api/tun/status", "")
	var st tunStatusResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Installed || st.Available || st.HelperError == "" {
		t.Errorf("未安装 helper 时状态不正确：%+v", st)
	}
	rec = do("PUT", "/api/tun", `{"enable":true}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "无法启用 TUN") {
		t.Errorf("无 helper 启用应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	s, _, _ := loadSettings(p)
	if s.TunEnable {
		t.Errorf("启用失败后不应保存 tun_enable=true")
	}
	// 关闭 / 修改 bypass 仍可保存
	if rec := do("PUT", "/api/tun", `{"enable":false,"bypass_cidrs":["100.64.0.0/10"]}`); rec.Code != 200 {
		t.Errorf("无 helper 时修改 bypass 应可保存：%d %s", rec.Code, rec.Body.String())
	}
	// helper 存在但就绪失败 / 缺少 /dev/net/tun
	mh := startMockTunHelper(t)
	mh.mu.Lock()
	mh.ready = false
	mh.mu.Unlock()
	a.helperSocket = mh.sock
	if rec := do("PUT", "/api/tun", `{"enable":true}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "mock not ready") {
		t.Errorf("helper 未就绪应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	mh.mu.Lock()
	mh.ready = true
	mh.tunDev = false
	mh.mu.Unlock()
	if rec := do("PUT", "/api/tun", `{"enable":true}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "/dev/net/tun") {
		t.Errorf("helper 报告缺少 /dev/net/tun 时应返回 400：%d %s", rec.Code, rec.Body.String())
	}

	// 直接测试 startCore/restartCore 在 TUN 启用且无 helper 时的错误（核心尚未运行）
	mh.mu.Lock()
	mh.tunDev = true
	mh.mu.Unlock()
	a.helperSocket = filepath.Join(t.TempDir(), "missing2.sock")
	a.mu.Lock()
	a.settings.TunEnable = true
	a.settings.SelectedProfile = "config.yaml"
	a.mu.Unlock()
	if err := a.startCore(); err == nil || !strings.Contains(err.Error(), "opencode-helper") {
		t.Errorf("TUN 启用且无 helper 时 startCore 应给出明确错误，实际：%v", err)
	}
}

func TestSystemProxyAPIWithMockHelper(t *testing.T) {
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

	// 初始状态
	rec := do("GET", "/api/system-proxy", "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/system-proxy 失败：%d %s", rec.Code, rec.Body.String())
	}
	var st systemProxyStateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Enabled || st.CurrentMixedPort != 7890 || len(st.Files) != 3 || len(st.Scope) != 3 || !st.AutoFollowPort {
		t.Fatalf("初始系统代理状态不正确：%+v", st)
	}

	// 启用：限定应用范围、关闭自动跟随端口
	rec = do("PUT", "/api/system-proxy", `{"enable":true,"no_proxy":"localhost,127.0.0.1,10.0.0.0/8","auto_follow_port":false,"files":["/etc/environment","/etc/profile"]}`)
	if rec.Code != 200 {
		t.Fatalf("启用系统代理失败：%d %s", rec.Code, rec.Body.String())
	}
	var put struct {
		OK     bool                     `json:"ok"`
		System systemProxyStateResponse `json:"system"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &put)
	if !put.OK || !put.System.Enabled || put.System.MixedPort != 7890 || put.System.ProxyURL != "http://127.0.0.1:7890" || put.System.NoProxy != "localhost,127.0.0.1,10.0.0.0/8" {
		t.Fatalf("启用响应不正确：%+v", put)
	}
	if put.System.AutoFollowPort || len(put.System.Scope) != 2 {
		t.Errorf("自动跟随 / 应用范围保存不正确：%+v", put.System)
	}
	if !put.System.Present["/etc/environment"] || !put.System.Present["/etc/profile"] || put.System.Present["/etc/bash.bashrc"] {
		t.Errorf("应用范围限定后仅选择的文件应写入：%+v", put.System.Present)
	}
	if len(put.System.Entries["/etc/environment"]) == 0 || len(put.System.Entries["/etc/profile"]) == 0 {
		t.Errorf("状态应返回检测到的环境变量记录：%+v", put.System.Entries)
	}

	// 关闭自动跟随：修改混合代理端口不应自动同步
	rec = do("PUT", "/api/settings", `{"mixed_port":7999}`)
	if rec.Code != 200 {
		t.Fatalf("修改端口失败：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("GET", "/api/system-proxy", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.Enabled || st.MixedPort != 7890 || st.CurrentMixedPort != 7999 {
		t.Errorf("关闭自动跟随后端口不应自动同步：%+v", st)
	}

	// 开启自动跟随并恢复全部应用范围
	rec = do("PUT", "/api/system-proxy", `{"enable":true,"no_proxy":"localhost,127.0.0.1,10.0.0.0/8","auto_follow_port":true,"files":["/etc/environment","/etc/profile","/etc/bash.bashrc"]}`)
	if rec.Code != 200 {
		t.Fatalf("重新启用系统代理失败：%d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &put)
	if !put.System.AutoFollowPort || len(put.System.Scope) != 3 || put.System.MixedPort != 7999 {
		t.Errorf("自动跟随 / 全范围恢复不正确：%+v", put.System)
	}
	if !put.System.Present["/etc/bash.bashrc"] {
		t.Errorf("恢复全范围后三份文件均应写入：%+v", put.System.Present)
	}

	// 修改混合代理端口：开启自动跟随时应自动同步端口
	rec = do("PUT", "/api/settings", `{"mixed_port":7888}`)
	if rec.Code != 200 {
		t.Fatalf("修改端口失败：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("GET", "/api/system-proxy", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.Enabled || st.MixedPort != 7888 || st.CurrentMixedPort != 7888 || st.ProxyURL != "http://127.0.0.1:7888" {
		t.Errorf("端口变化后系统代理未同步：%+v", st)
	}

	// 非法 no_proxy 注入字符
	if rec := do("PUT", "/api/system-proxy", `{"enable":true,"no_proxy":"localhost\"bad"}`); rec.Code != 400 {
		t.Errorf("非法 no_proxy 应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/system-proxy", `{"enable":true,"files":["/etc/passwd"]}`); rec.Code != 400 {
		t.Errorf("不支持的应用范围应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/system-proxy", `{"enable":true,"files":[]}`); rec.Code != 400 {
		t.Errorf("空应用范围应返回 400：%d %s", rec.Code, rec.Body.String())
	}
	// 关闭
	rec = do("PUT", "/api/system-proxy", `{"enable":false}`)
	if rec.Code != 200 {
		t.Fatalf("关闭系统代理失败：%d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &put)
	if put.System.Enabled {
		t.Errorf("关闭后 enabled 应为 false")
	}
	// 无 helper 场景
	a.helperSocket = filepath.Join(t.TempDir(), "missing.sock")
	rec = do("GET", "/api/system-proxy", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Available || st.HelperError == "" {
		t.Errorf("无 helper 时状态应显示不可用：%+v", st)
	}
	if rec := do("PUT", "/api/system-proxy", `{"enable":true}`); rec.Code != 400 {
		t.Errorf("无 helper 时启用应返回 400：%d", rec.Code)
	}
}

// TestTunCapsWithRealHelper 用真实 helper（Unix Socket + 文件能力）验证后端与 helper 的集成（不需要真实 mihomo）。
func TestTunCapsWithRealHelper(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	writeTestCore(t, p)
	a := newTestApp(t, p)
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- tunhelper.Serve(ctx, ln, &tunhelper.Helper{Version: "real-helper-test"}, []uint32{uint32(os.Getuid())})
	}()
	defer func() {
		cancel()
		_ = ln.Close()
		<-done
	}()
	a.helperSocket = sock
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
	// 启用 TUN（内核未运行，仅授予能力）
	rec := do("PUT", "/api/tun", `{"enable":true,"stack":"mixed","dns_hijack":true,"bypass_cidrs":[]}`)
	if rec.Code != 200 {
		body := rec.Body.String()
		if strings.Contains(body, "不支持 security.capability") {
			t.Skipf("当前文件系统不支持 security.capability：%s", body)
		}
		t.Fatalf("启用 TUN 失败：%d %s", rec.Code, body)
	}
	has, err := tunhelper.HasCoreCaps(p.CorePath)
	if err != nil || !has {
		t.Fatalf("启用后内核文件应具备 CAP_NET_ADMIN|CAP_NET_RAW：has=%v err=%v", has, err)
	}
	if !a.coreHasTunCaps() {
		// effectiveCorePath 是 p.CorePath（managed 不存在）
		t.Errorf("coreHasTunCaps 应返回 true")
	}
	// status 应显示能力已授予
	rec = do("GET", "/api/tun/status", "")
	var st tunStatusResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.CoreCaps[p.CorePath] {
		t.Errorf("status 应显示能力已授予：%+v", st.CoreCaps)
	}
	// 重复 ensure 幂等
	if err := a.ensureTunCaps(); err != nil {
		t.Errorf("重复 ensureTunCaps 应幂等：%v", err)
	}
	// 关闭后能力应清除
	rec = do("PUT", "/api/tun", `{"enable":false}`)
	if rec.Code != 200 {
		t.Fatalf("关闭 TUN 失败：%d %s", rec.Code, rec.Body.String())
	}
	has, err = tunhelper.HasCoreCaps(p.CorePath)
	if err != nil || has {
		t.Errorf("关闭后内核文件能力应清除：has=%v err=%v", has, err)
	}
}
