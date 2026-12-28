package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func testPaths(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	return Paths{
		AppDest:     root,
		ConfigDir:   filepath.Join(root, "etc"),
		DataDir:     filepath.Join(root, "var"),
		ProfilesDir: filepath.Join(root, "share", "profiles"),
		RuntimeDir:  filepath.Join(root, "var", "runtime"),
		LogsDir:     filepath.Join(root, "var", "logs"),
		AssetsDir:   filepath.Join(root, "assets"),
		CorePath:    filepath.Join(root, "core", "mihomo"),
		SocketPath:  filepath.Join(root, "app.sock"),
		Prefix:      "/app/openclash",
	}
}

func newTestApp(t *testing.T, p Paths) *App {
	t.Helper()
	a, err := NewApp(p, "test-version")
	if err != nil {
		t.Fatalf("NewApp 失败：%v", err)
	}
	t.Cleanup(func() { a.Shutdown() })
	return a
}

func TestValidProfileName(t *testing.T) {
	valid := []string{"config.yaml", "my-config.yml", "机场 订阅.yaml", "a_b-c(1).yaml", "订阅.yml"}
	for _, n := range valid {
		if !ValidProfileName(n) {
			t.Errorf("应当接受合法名称：%q", n)
		}
	}
	invalid := []string{"", "../x.yaml", "a/b.yaml", "a\\b.yaml", ".hidden.yaml", "x.txt", "a..yaml", "x.yaml ", "x.yaml\x00", strings.Repeat("a", 98) + ".yaml", "a\nb.yaml"}
	for _, n := range invalid {
		if ValidProfileName(n) {
			t.Errorf("应当拒绝非法名称：%q", n)
		}
	}
}

func TestValidateYAMLConfig(t *testing.T) {
	if err := ValidateYAMLConfig([]byte("mode: rule\nproxies: []\n")); err != nil {
		t.Errorf("合法 YAML 被拒绝：%v", err)
	}
	cases := map[string]string{
		"空内容":    "",
		"只有空白":   "   \n\t\n",
		"语法错误":   "a: [b",
		"列表而非映射": "- a\n- b\n",
		"纯标量":    "hello\n",
		"超限":     strings.Repeat("#", maxConfigSize+1),
	}
	for name, content := range cases {
		if err := ValidateYAMLConfig([]byte(content)); err == nil {
			t.Errorf("%s 应校验失败", name)
		}
	}
}

func TestBuildRuntimeConfig(t *testing.T) {
	s := DefaultSettings()
	s.MixedPort = 7899
	s.DNSPort = 1055
	s.AllowLan = true
	s.Mode = "global"
	s.LogLevel = "debug"
	s.IPv6 = true
	s.UnifiedDelay = true
	sock := "/tmp/openclash-test-mihomo.sock"

	profile := `mixed-port: 1234
allow-lan: false
mode: keep
external-controller: 0.0.0.0:1
external-ui: /tmp/ui
external-controller-unix: /tmp/x.sock
external-controller-pipe: /tmp/x.pipe
external-controller-tls: 0.0.0.0:9443
secret: old
dns:
  nameserver:
    - 1.1.1.1
  enhanced-mode: redir-host
proxies:
  - name: demo
    type: direct
rules:
  - MATCH,demo
`
	out, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, sock)
	if err != nil {
		t.Fatalf("BuildRuntimeConfig 失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("输出不是合法 YAML：%v", err)
	}
	if cfg["mixed-port"] != 7899 || cfg["mode"] != "global" || cfg["log-level"] != "debug" {
		t.Errorf("设置未正确覆盖：%v", cfg)
	}
	if cfg["socks-port"] != 0 || cfg["port"] != 0 {
		t.Errorf("默认应关闭独立 SOCKS5 / HTTP 端口：%v %v", cfg["socks-port"], cfg["port"])
	}
	// 启用混合 / SOCKS5 / HTTP(S) 三端口并关闭混合端口
	s.MixedPortEnabled = false
	s.SocksPort = 7898
	s.SocksPortEnabled = true
	s.HTTPPort = 7899
	s.HTTPPortEnabled = true
	out, err = BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, sock)
	if err != nil {
		t.Fatalf("多端口运行配置生成失败：%v", err)
	}
	cfg = nil
	_ = yaml.Unmarshal(out, &cfg)
	if cfg["mixed-port"] != 0 || cfg["socks-port"] != 7898 || cfg["port"] != 7899 {
		t.Errorf("多端口注入不正确：%v %v %v", cfg["mixed-port"], cfg["socks-port"], cfg["port"])
	}
	s.MixedPortEnabled = true
	s.SocksPortEnabled = false
	s.HTTPPortEnabled = false
	if cfg["allow-lan"] != true || cfg["bind-address"] != "*" {
		t.Errorf("allow-lan / bind-address 不正确：%v %v", cfg["allow-lan"], cfg["bind-address"])
	}
	if cfg["ipv6"] != true || cfg["unified-delay"] != true {
		t.Errorf("ipv6 / unified-delay 注入不正确：%v %v", cfg["ipv6"], cfg["unified-delay"])
	}
	// 控制接口只走 Unix Socket：配置文件中的 TCP external-controller 必须被删除
	if _, ok := cfg["external-controller"]; ok {
		t.Errorf("external-controller 应被删除（不监听 TCP 控制端口）：%v", cfg["external-controller"])
	}
	if cfg["external-controller-unix"] != sock {
		t.Errorf("external-controller-unix 应覆盖为 %s，实际：%v", sock, cfg["external-controller-unix"])
	}
	if cfg["secret"] != s.Secret {
		t.Errorf("secret 未注入")
	}
	for _, k := range []string{"external-ui", "external-controller-pipe", "external-controller-tls"} {
		if _, ok := cfg[k]; ok {
			t.Errorf("应删除字段 %s", k)
		}
	}
	// 空路径 / 过长路径应报错
	if _, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, ""); err == nil {
		t.Errorf("空 Socket 路径应报错")
	}
	if _, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, "/"+strings.Repeat("a", 110)); err == nil {
		t.Errorf("过长 Socket 路径应报错")
	}
	if cfg["geo-auto-update"] != false {
		t.Errorf("geo-auto-update 应为 false")
	}
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != "127.0.0.1:1055" || dns["enhanced-mode"] != "redir-host" || dns["enable"] != true {
		t.Errorf("dns 字段不正确：%v", dns)
	}
	if _, ok := dns["nameserver"]; !ok {
		t.Errorf("dns.nameserver 应保留")
	}
	if _, ok := cfg["proxies"]; !ok {
		t.Errorf("proxies 不应丢失")
	}

	// DNSMode 显式覆盖；allow_lan=false 时 bind-address 为 127.0.0.1
	s.AllowLan = false
	s.DNSMode = "fake-ip"
	out, _ = BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, sock)
	cfg = nil
	_ = yaml.Unmarshal(out, &cfg)
	if cfg["bind-address"] != "127.0.0.1" {
		t.Errorf("bind-address 应为 127.0.0.1")
	}
	if cfg["dns"].(map[string]any)["enhanced-mode"] != "fake-ip" {
		t.Errorf("DNSMode 应覆盖 enhanced-mode")
	}

	// 没有 dns 段时生成默认 DNS，并补全 enhanced-mode
	minimal := "proxies: []\nrules:\n  - MATCH,DIRECT\n"
	s.DNSMode = ""
	out, err = BuildRuntimeConfig([]byte(minimal), s, OverwriteConfig{}, sock)
	if err != nil {
		t.Fatalf("最小配置生成失败：%v", err)
	}
	cfg = nil
	_ = yaml.Unmarshal(out, &cfg)
	dns = cfg["dns"].(map[string]any)
	if dns["enable"] != true || dns["enhanced-mode"] != "fake-ip" || dns["listen"] != "127.0.0.1:1055" {
		t.Errorf("默认 dns 不正确：%v", dns)
	}
	if _, ok := dns["nameserver"]; !ok {
		t.Errorf("默认 dns 应包含 nameserver")
	}
}

func TestApplySettingsUpdateAndValidation(t *testing.T) {
	cur := DefaultSettings()
	port := 8080
	lan := true
	next, err := ApplySettingsUpdate(cur, SettingsUpdate{MixedPort: &port, AllowLan: &lan})
	if err != nil {
		t.Fatalf("合法更新失败：%v", err)
	}
	if next.MixedPort != 8080 || !next.AllowLan || next.Secret != cur.Secret {
		t.Errorf("更新结果不正确：%+v", next)
	}
	if !RuntimeSettingsChanged(cur, next) {
		t.Errorf("端口变化应视为需要重启")
	}
	if RuntimeSettingsChanged(cur, cur) {
		t.Errorf("设置未变化不应触发内核重启")
	}
	// 代理模式改为热切换（PATCH /configs），不应触发内核重启
	global := "global"
	nextMode, err := ApplySettingsUpdate(cur, SettingsUpdate{Mode: &global})
	if err != nil {
		t.Fatalf("更新代理模式失败：%v", err)
	}
	if RuntimeSettingsChanged(cur, nextMode) {
		t.Errorf("仅切换代理模式应热更新，不应触发内核重启")
	}
	logDebug := "debug"
	nextLog, err := ApplySettingsUpdate(cur, SettingsUpdate{LogLevel: &logDebug})
	if err != nil {
		t.Fatalf("更新日志等级失败：%v", err)
	}
	if !RuntimeSettingsChanged(cur, nextLog) {
		t.Errorf("日志等级变化应视为需要重启")
	}
	ipv6On := true
	nextIPv6, err := ApplySettingsUpdate(cur, SettingsUpdate{IPv6: &ipv6On})
	if err != nil || !nextIPv6.IPv6 || !RuntimeSettingsChanged(cur, nextIPv6) {
		t.Errorf("全局 IPv6 更新 / 重启判断不正确：%v %+v", err, nextIPv6)
	}
	udOn := true
	nextUD, err := ApplySettingsUpdate(cur, SettingsUpdate{UnifiedDelay: &udOn})
	if err != nil || !nextUD.UnifiedDelay || !RuntimeSettingsChanged(cur, nextUD) {
		t.Errorf("统一延迟更新 / 重启判断不正确：%v %+v", err, nextUD)
	}
	darkTheme := "dark"
	editorContrast := "contrast"
	nextTheme, err := ApplySettingsUpdate(cur, SettingsUpdate{UITheme: &darkTheme, EditorTheme: &editorContrast})
	if err != nil || nextTheme.UITheme != "dark" || nextTheme.EditorTheme != "contrast" {
		t.Errorf("外观 / 编辑器主题更新不正确：%v %+v", err, nextTheme)
	}
	if RuntimeSettingsChanged(cur, nextTheme) {
		t.Errorf("仅切换界面 / 编辑器主题不应触发内核重启")
	}
	badTheme := "midnight"
	badEditor := "neon"
	if _, err := ApplySettingsUpdate(cur, SettingsUpdate{UITheme: &badTheme}); err == nil {
		t.Errorf("非法界面主题应被拒绝")
	}
	if _, err := ApplySettingsUpdate(cur, SettingsUpdate{EditorTheme: &badEditor}); err == nil {
		t.Errorf("非法编辑器高亮类型应被拒绝")
	}
	syntaxMonokai := "monokai"
	nextSyntax, err := ApplySettingsUpdate(cur, SettingsUpdate{EditorSyntaxTheme: &syntaxMonokai})
	if err != nil || nextSyntax.EditorSyntaxTheme != "monokai" || RuntimeSettingsChanged(cur, nextSyntax) {
		t.Errorf("Monaco 语法高亮主题更新不正确：%v %+v", err, nextSyntax)
	}
	badSyntax := "neon"
	if _, err := ApplySettingsUpdate(cur, SettingsUpdate{EditorSyntaxTheme: &badSyntax}); err == nil {
		t.Errorf("非法语法高亮主题应被拒绝")
	}
	menuIconOn := true
	nextMenuIcon, err := ApplySettingsUpdate(cur, SettingsUpdate{MenuIconOnly: &menuIconOn})
	if err != nil || !nextMenuIcon.MenuIconOnly || RuntimeSettingsChanged(cur, nextMenuIcon) {
		t.Errorf("菜单图标模式更新不正确：%v %+v", err, nextMenuIcon)
	}

	// 独立 SOCKS5 / HTTP(S) 端口更新与校验
	socksPort := 7898
	socksOn := true
	nextPorts, err := ApplySettingsUpdate(cur, SettingsUpdate{SocksPort: &socksPort, SocksPortEnabled: &socksOn})
	if err != nil || !nextPorts.SocksPortEnabled || nextPorts.SocksPort != 7898 || !RuntimeSettingsChanged(cur, nextPorts) {
		t.Errorf("SOCKS5 端口更新 / 重启判断不正确：%v %+v", err, nextPorts)
	}
	httpPort := 7899
	httpOn := true
	nextHTTP, err := ApplySettingsUpdate(cur, SettingsUpdate{HTTPPort: &httpPort, HTTPPortEnabled: &httpOn})
	if err != nil || !nextHTTP.HTTPPortEnabled || nextHTTP.HTTPPort != 7899 || !RuntimeSettingsChanged(cur, nextHTTP) {
		t.Errorf("HTTP(S) 端口更新 / 重启判断不正确：%v %+v", err, nextHTTP)
	}
	mixedOff := false
	nextMixedOff, err := ApplySettingsUpdate(cur, SettingsUpdate{MixedPortEnabled: &mixedOff})
	if err != nil || nextMixedOff.MixedPortEnabled || RuntimeSettingsChanged(cur, nextMixedOff) != true {
		t.Errorf("混合代理端口开关更新不正确：%v %+v", err, nextMixedOff)
	}
	badPort := 0
	sameDNS := 1053
	socksConflict := 7890 // 与默认混合端口相同
	socksDnsConflict := 1053
	socksEnabled := true
	mode := "bogus"
	dnsMode := "oops"
	for name, up := range map[string]SettingsUpdate{
		"端口 0":         {MixedPort: &badPort},
		"端口相同":         {MixedPort: &sameDNS}, // 1053 与默认 DNS 端口冲突
		"SOCKS5 端口 0":  {SocksPort: &badPort},
		"SOCKS5 端口冲突":  {SocksPort: &socksConflict, SocksPortEnabled: &socksEnabled},
		"SOCKS5 与 DNS": {SocksPort: &socksDnsConflict, SocksPortEnabled: &socksEnabled},
		"非法 mode":      {Mode: &mode},
		"非法 DNS":       {DNSMode: &dnsMode},
	} {
		if _, err := ApplySettingsUpdate(cur, up); err == nil {
			t.Errorf("%s 应当校验失败", name)
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(p.ConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := DefaultSettings()
	s.MixedPort = 7999
	if err := saveSettings(p, s); err != nil {
		t.Fatal(err)
	}
	got, exists, err := loadSettings(p)
	if err != nil || !exists {
		t.Fatalf("加载失败：%v exists=%v", err, exists)
	}
	if got.MixedPort != 7999 || got.Secret != s.Secret || got.SelectedProfile != s.SelectedProfile {
		t.Errorf("往返不一致：%+v", got)
	}
	// Public 不含 secret
	if got.Public().Secret != "" {
		t.Errorf("Public 不应包含 secret")
	}
	// JSON 序列化时 omitempty 隐藏空 secret
	b, _ := json.Marshal(got.Public())
	if strings.Contains(string(b), "secret") {
		t.Errorf("Public JSON 不应包含 secret 字段：%s", b)
	}
	// 缺失文件返回默认设置
	p2 := testPaths(t)
	def, exists2, err := loadSettings(p2)
	if err != nil || exists2 || def.MixedPort != 7890 {
		t.Errorf("默认设置不正确：%+v exists=%v err=%v", def, exists2, err)
	}
}

func TestProfileStoreCRUD(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profiles")
	ps := NewProfileStore(dir)
	created, err := ps.EnsureDefault()
	if err != nil || !created {
		t.Fatalf("EnsureDefault: created=%v err=%v", created, err)
	}
	if !ps.Exists("config.yaml") {
		t.Errorf("默认 config.yaml 应存在")
	}
	if created, _ := ps.EnsureDefault(); created {
		t.Errorf("已有配置时 EnsureDefault 不应再次创建")
	}
	if _, err := ps.path("../evil.yaml"); err == nil {
		t.Errorf("非法路径应被拒绝")
	}
	if err := ps.Write("b.yaml", []byte("rules: []\n")); err != nil {
		t.Fatal(err)
	}
	list, err := ps.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("List 结果不正确：%v %v", list, err)
	}
	// 列表项按更新时间倒序，b.yaml 最新在前
	if list[0].Name != "b.yaml" {
		t.Errorf("最新文件应排在前面，实际：%v", list)
	}
	if err := ps.Rename("b.yaml", "c.yaml"); err != nil {
		t.Fatal(err)
	}
	if ps.Exists("b.yaml") || !ps.Exists("c.yaml") {
		t.Errorf("重命名结果不正确")
	}
	if err := ps.Rename("c.yaml", "config.yaml"); err == nil {
		t.Errorf("重命名到已存在文件应失败")
	}
	if err := ps.Write("d.yaml", []byte("x: 1\n")); err != nil {
		t.Fatal(err)
	}
	if err := ps.Rename("d.yaml", "../escape.yaml"); err == nil {
		t.Errorf("重命名到非法名称应失败")
	}
	if err := ps.Delete("c.yaml"); err != nil {
		t.Fatal(err)
	}
	if ps.Exists("c.yaml") {
		t.Errorf("删除后仍存在")
	}
	if _, err := ps.Read("missing.yaml"); !os.IsNotExist(err) {
		t.Errorf("读取不存在文件应返回 ErrNotExist，实际 %v", err)
	}
}

func TestTailFile(t *testing.T) {
	dir := t.TempDir()
	lines, err := tailFile(filepath.Join(dir, "missing.log"), 10, 1024)
	if err != nil || len(lines) != 0 {
		t.Errorf("不存在文件应返回空列表：%v %v", lines, err)
	}
	f := filepath.Join(dir, "a.log")
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line-%02d\n", i)
	}
	if err := os.WriteFile(f, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := tailFile(f, 5, 4096)
	if err != nil || len(got) != 5 || got[0] != "line-46" || got[4] != "line-50" {
		t.Errorf("tail 结果不正确：%v %v", got, err)
	}
	// 字节上限截断时丢弃可能不完整的第一行
	got, err = tailFile(f, 100, 20)
	if err != nil || len(got) == 0 {
		t.Fatalf("小字节上限应返回部分行：%v %v", got, err)
	}
	for _, l := range got {
		if !strings.HasPrefix(l, "line-") || len(l) != 7 {
			t.Errorf("不应返回被截断的半行：%q", l)
		}
	}
	if got[len(got)-1] != "line-50" {
		t.Errorf("最后一行应为 line-50，实际 %q", got[len(got)-1])
	}
}

func TestCopyGeoAssets(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(p.AssetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsDir, "Country.mmdb"), []byte("mmdb-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsDir, "GeoSite.dat"), []byte("geo-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyGeoAssets(p, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(p.DataDir, "Country.mmdb"))
	if err != nil || string(got) != "mmdb-v1" {
		t.Fatalf("Geo 数据未复制：%q %v", got, err)
	}
	// 目标已是最新时不覆盖（检查修改时间不变）
	oldTime := time.Now().Add(-2 * time.Hour)
	dst := filepath.Join(p.DataDir, "Country.mmdb")
	if err := os.Chtimes(dst, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := copyGeoAssets(p, false); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(dst); !st.ModTime().Equal(oldTime) {
		t.Errorf("未变化的 Geo 文件不应被覆盖")
	}
	// 源文件大小变化后应覆盖
	if err := os.WriteFile(filepath.Join(p.AssetsDir, "Country.mmdb"), []byte("mmdb-v2-longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyGeoAssets(p, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "mmdb-v2-longer" {
		t.Errorf("Geo 源更新后应覆盖目标，实际 %q", got)
	}
}

func TestInitIdempotentWithWizardEnv(t *testing.T) {
	p := testPaths(t)
	t.Setenv("wizard_mixed_port", "8899")
	t.Setenv("wizard_dns_port", "8899") // 与代理端口冲突 → 自动修正
	t.Setenv("wizard_allow_lan", "true")
	if err := Init(p); err != nil {
		t.Fatalf("Init 失败：%v", err)
	}
	s, exists, err := loadSettings(p)
	if err != nil || !exists {
		t.Fatalf("读取设置失败：%v", err)
	}
	if s.MixedPort != 8899 || s.DNSPort == s.MixedPort || !s.AllowLan {
		t.Errorf("向导变量未正确应用：%+v", s)
	}
	if s.SelectedProfile != "config.yaml" || !NewProfileStore(p.ProfilesDir).Exists("config.yaml") {
		t.Errorf("应选中默认 config.yaml")
	}
	if s.Secret == "" {
		t.Errorf("应生成随机密钥")
	}
	// 修改设置后再次执行 Init，不应覆盖已有设置
	s.MixedPort = 7891
	if err := saveSettings(p, s); err != nil {
		t.Fatal(err)
	}
	t.Setenv("wizard_mixed_port", "7777")
	if err := Init(p); err != nil {
		t.Fatalf("重复 Init 失败：%v", err)
	}
	s2, _, _ := loadSettings(p)
	if s2.MixedPort != 7891 {
		t.Errorf("重复 Init 不应覆盖已有设置，实际端口 %d", s2.MixedPort)
	}
}

func TestSubscriptionFlow(t *testing.T) {
	payload := "proxies: []\nrules:\n  - MATCH,DIRECT\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub.yaml":
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			if r.Header.Get("User-Agent") != defaultSubscriptionUA {
				t.Errorf("默认 User-Agent 不正确：%q", r.Header.Get("User-Agent"))
			}
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write([]byte(payload))
		case "/bad.yaml":
			_, _ = w.Write([]byte("not: [valid"))
		case "/html.yaml":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		case "/forbidden.yaml":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("proxies:\n  - name: blocked\n    password: blocked\n"))
		case "/ua-verge.yaml":
			if r.Header.Get("User-Agent") != "clash-verge/v2.2.3" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("blocked"))
				return
			}
			_, _ = w.Write([]byte(payload))
		case "/json-error.yaml":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"订阅已过期，请续费"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := testPaths(t)
	a := newTestApp(t, p)

	sub, err := a.CreateSubscription(SubscriptionInput{Name: "机场订阅", URL: srv.URL + "/sub.yaml", IntervalHours: intPtr(24)})
	if err != nil {
		t.Fatalf("创建订阅失败：%v", err)
	}
	if sub.LastStatus != "ok" || sub.LastError != "" {
		t.Errorf("首次下载应成功：%+v", sub)
	}
	if sub.Profile != "机场订阅.yaml" {
		t.Errorf("自动生成的配置名不正确：%q", sub.Profile)
	}
	if !a.profiles.Exists(sub.Profile) {
		t.Errorf("订阅配置文件应已写入")
	}
	if sub.ETag != `"v1"` {
		t.Errorf("应记录 ETag：%q", sub.ETag)
	}

	// 条件请求 304 → not_modified
	sub2, _, err := a.UpdateSubscription(sub.ID, false)
	if err != nil || sub2.LastStatus != "not_modified" {
		t.Errorf("条件更新应返回 not_modified：%+v %v", sub2, err)
	}
	// 强制更新 → 200
	sub3, _, err := a.UpdateSubscription(sub.ID, true)
	if err != nil || sub3.LastStatus != "ok" {
		t.Errorf("强制更新应成功：%+v %v", sub3, err)
	}
	if !sub3.UpdatedAt.After(sub.UpdatedAt.Add(-time.Second)) {
		t.Errorf("UpdatedAt 应刷新")
	}

	// 下载失败 / 非 YAML 内容：记录保留并带 LastError
	for _, tc := range []struct{ name, path, want string }{
		{"bad.yaml", "/bad.yaml", "YAML"},
		{"server500.yaml", "/html.yaml", "HTTP 500"},
		{"missing.yaml", "/nope.yaml", "HTTP 404"},
		{"forbidden.yaml", "/forbidden.yaml", "User-Agent"},
		{"json-error.yaml", "/json-error.yaml", "订阅已过期"},
	} {
		bad, err := a.CreateSubscription(SubscriptionInput{Name: tc.name, URL: srv.URL + tc.path, IntervalHours: intPtr(0)})
		if err != nil {
			t.Fatalf("创建失败订阅记录报错：%v", err)
		}
		if bad.LastStatus != "error" || !strings.Contains(bad.LastError, tc.want) {
			t.Errorf("%s 应记录失败：status=%q err=%q", tc.name, bad.LastStatus, bad.LastError)
		}
		if a.profiles.Exists(bad.Profile) {
			t.Errorf("%s 失败时不应生成配置文件", tc.name)
		}
	}

	// 明确指定 User-Agent（部分订阅源拒绝默认之外的 UA，例如只接受 clash-verge）
	uaSub, err := a.CreateSubscription(SubscriptionInput{Name: "ua-sub", URL: srv.URL + "/ua-verge.yaml", UserAgent: "clash-verge/v2.2.3", IntervalHours: intPtr(0)})
	if err != nil || uaSub.LastStatus != "ok" {
		t.Errorf("自定义 User-Agent 订阅应成功：%+v %v", uaSub, err)
	}

	// 重复 profile 冲突
	other, err := a.CreateSubscription(SubscriptionInput{Name: "另一个", URL: srv.URL + "/sub.yaml", Profile: sub.Profile})
	if err == nil || !strings.Contains(err.Error(), "已被其他订阅使用") {
		t.Errorf("重复 profile 应报冲突，实际 %v（%+v）", err, other)
	}

	// 更新元数据
	updated, err := a.UpdateSubscriptionMeta(sub.ID, SubscriptionInput{Name: "改名订阅", URL: srv.URL + "/sub.yaml", Profile: "renamed.yaml", IntervalHours: intPtr(12)})
	if err != nil || updated.Name != "改名订阅" || updated.Profile != "renamed.yaml" || updated.IntervalHours != 12 {
		t.Errorf("更新元数据失败：%+v %v", updated, err)
	}

	// 删除（带配置文件）
	warnings, err := a.DeleteSubscription(sub.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("非当前配置删除不应产生警告：%v", warnings)
	}
	if a.profiles.Exists("renamed.yaml") {
		t.Errorf("删除订阅时应删除配置文件")
	}
	if _, err := a.DeleteSubscription(sub.ID, false); !os.IsNotExist(err) {
		t.Errorf("重复删除应返回 ErrNotExist，实际 %v", err)
	}

	// due 逻辑：间隔 0 不参与；间隔 >0 且从未尝试 → 到期
	a.mu.Lock()
	a.subs = []Subscription{
		{ID: "a", IntervalHours: 0},
		{ID: "b", IntervalHours: 6, LastAttemptAt: &[]time.Time{time.Now()}[0]},
		{ID: "c", IntervalHours: 6},
		{ID: "d", IntervalHours: 6, LastAttemptAt: &[]time.Time{time.Now().Add(-7 * time.Hour)}[0]},
	}
	a.mu.Unlock()
	now := time.Now()
	var due []string
	a.mu.RLock()
	for _, sub := range a.subs {
		if sub.IntervalHours > 0 && (sub.LastAttemptAt == nil || now.Sub(*sub.LastAttemptAt) >= time.Duration(sub.IntervalHours)*time.Hour) {
			due = append(due, sub.ID)
		}
	}
	a.mu.RUnlock()
	if strings.Join(due, ",") != "c,d" {
		t.Errorf("到期订阅计算不正确：%v", due)
	}
}

func intPtr(v int) *int { return &v }

func TestHandlerRoutingAndAuth(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	if _, err := a.profiles.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	do := func(method, path string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := do("GET", "/api/health", nil); rec.Code != 200 {
		t.Errorf("health 应为 200，实际 %d", rec.Code)
	}
	if rec := do("GET", "/api/status", nil); rec.Code != 200 {
		t.Errorf("status 应为 200，实际 %d", rec.Code)
	}
	if rec := do("GET", "/api/status", map[string]string{"X-Trim-Isadmin": "false"}); rec.Code != 403 {
		t.Errorf("非管理员应 403，实际 %d", rec.Code)
	}
	if rec := do("GET", "/api/status", map[string]string{"X-Trim-Isadmin": "true"}); rec.Code != 200 {
		t.Errorf("管理员应 200，实际 %d", rec.Code)
	}
	if rec := do("GET", "/api/status", map[string]string{"X-Trim-Isadmin": "TRUE"}); rec.Code != 200 {
		t.Errorf("管理员大小写不敏感，实际 %d", rec.Code)
	}

	// 前缀访问 + BASE 注入
	rec := do("GET", "/app/openclash", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `window.__OC_BASE__ = "/app/openclash"`) {
		t.Errorf("首页应注入 BASE：code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `href="/app/openclash/assets/app.css"`) {
		t.Errorf("首页静态资源应带前缀")
	}
	if rec := do("GET", "/app/openclash/api/health", nil); rec.Code != 200 {
		t.Errorf("带前缀 health 应 200，实际 %d", rec.Code)
	}
	// 无前缀访问 BASE 为空
	rec = do("GET", "/", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `window.__OC_BASE__ = ""`) {
		t.Errorf("无前缀首页 BASE 应为空")
	}
	if rec := do("GET", "/assets/app.js", nil); rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("app.js 应可访问")
	}

	// 旧版内置面板地址（metacubexd / zashboard）统一重定向到自研面板页；
	// 内置面板静态资源已移除，不再提供外部面板文件。
	for _, legacy := range []string{"/panel", "/panel/", "/panel/metacubexd/", "/panel/zashboard/", "/panel/unknown/"} {
		rec := do("GET", "/app/openclash"+legacy, nil)
		if rec.Code != 302 || rec.Header().Get("Location") != "/app/openclash/#/panel" {
			t.Errorf("旧面板地址 %s 应重定向到自研面板页，实际 %d %q", legacy, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := do("GET", "/panel/metacubexd/", nil); rec.Code != 302 || rec.Header().Get("Location") != "/#/panel" {
		t.Errorf("无前缀旧面板地址应重定向到 /#/panel，实际 %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// /clash 反代：内核未运行返回 502 JSON
	rec = do("GET", "/app/openclash/clash/version", nil)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "内核未运行") {
		t.Errorf("内核未运行时 clash 反代应 502，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("GET", "/app/openclash/clash", nil); rec.Code != 302 || rec.Header().Get("Location") != "/app/openclash/clash/" {
		t.Errorf("/clash 重定向不正确：%d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := do("GET", "/nope", nil); rec.Code != 404 {
		t.Errorf("未知路径应 404，实际 %d", rec.Code)
	}
	// 安全响应头
	if rec := do("GET", "/app/openclash/", nil); rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("缺少安全响应头")
	}
}

func TestRuntimePreviewSecretMasked(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	if _, err := a.profiles.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.settings.SelectedProfile = "config.yaml"
	secret := a.settings.Secret
	a.mu.Unlock()

	req := httptest.NewRequest("GET", "/api/runtime-config", nil)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("runtime-config 应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Config string `json:"config"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Config == "" || strings.Contains(body.Config, secret) || !strings.Contains(body.Config, "******") {
		t.Errorf("运行配置预览应隐藏真实密钥")
	}
	if !strings.Contains(body.Config, "mixed-port: 7890") {
		t.Errorf("运行配置应包含注入的端口")
	}
}
