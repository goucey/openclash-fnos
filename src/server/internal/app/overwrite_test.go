package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNormalizeOverwrite(t *testing.T) {
	ov, err := NormalizeOverwrite(OverwriteConfig{
		DNSEnable:             true,
		DNSNameserver:         []string{"223.5.5.5", " 223.5.5.5 ", "https://doh.pub/dns-query", ""},
		DNSFallback:           []string{"tls://1.1.1.1"},
		DNSDefaultNS:          []string{"119.29.29.29"},
		DNSFakeIPFilterEnable: true,
		DNSFakeIPFilterMode:   "whitelist",
		DNSFakeIPFilter:       []string{"+.lan", "+.local", "+.lan"},
		DNSFakeIPRange:        " 198.18.0.1/16 ",
		Hosts:                 "# hosts\nnas.home 192.168.1.10\nrouter.lan 192.168.1.1\n",
		SnifferEnable:         true,
	})
	if err != nil {
		t.Fatalf("合法覆写配置校验失败：%v", err)
	}
	if !ov.DNSEnable || !ov.DNSFakeIPFilterEnable || ov.DNSFakeIPFilterMode != "whitelist" {
		t.Errorf("DNS 开关 / 过滤模式规范化不正确：%+v", ov)
	}
	if len(ov.DNSNameserver) != 2 || ov.DNSNameserver[0] != "223.5.5.5" {
		t.Errorf("DNS 服务器未去重/去空白：%v", ov.DNSNameserver)
	}
	if len(ov.DNSFakeIPFilter) != 2 {
		t.Errorf("Fake-IP 过滤未去重：%v", ov.DNSFakeIPFilter)
	}
	if ov.DNSFakeIPRange != "198.18.0.1/16" {
		t.Errorf("Fake-IP 地址段未 trim：%q", ov.DNSFakeIPRange)
	}
	if ov.Hosts != "nas.home 192.168.1.10\nrouter.lan 192.168.1.1" {
		t.Errorf("Hosts 规范化不正确：%q", ov.Hosts)
	}

	bad := []OverwriteConfig{
		{DNSFakeIPFilterMode: "invalid-mode"},
		{DNSFakeIPRange: "not-a-cidr"},
		{Hosts: "example.com not-an-ip"},
		{Hosts: "only-one-field"},
		{DNSNameserver: []string{"8.8.8.8 8.8.4.4"}},
	}
	for i, b := range bad {
		if _, err := NormalizeOverwrite(b); err == nil {
			t.Errorf("非法覆写配置 #%d 应当校验失败：%+v", i, b)
		}
	}
}

func TestOverwriteRuntimeInjection(t *testing.T) {
	s := DefaultSettings()
	profile := `mode: rule
proxies: []
rules:
  - DOMAIN-SUFFIX,cn,DIRECT
  - MATCH,默认代理
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  fake-ip-filter:
    - "+.lan"
  nameserver:
    - 1.1.1.1
hosts:
  old.example: 1.2.3.4
sniffer:
  enable: false
  sniff:
    TLS:
      ports: [443]
`
	ov := OverwriteConfig{
		DNSEnable:             true,
		DNSNameserver:         []string{"https://doh.pub/dns-query"},
		DNSFallback:           []string{"tls://8.8.8.8"},
		DNSDefaultNS:          []string{"223.5.5.5"},
		DNSFakeIPFilterEnable: true,
		DNSFakeIPFilterMode:   "whitelist",
		DNSFakeIPFilter:       []string{"+.lan", "geosite:cn"},
		DNSFakeIPRange:        "198.18.0.1/24",
		Hosts:                 "nas.home 192.168.1.10\nold.example 5.6.7.8",
		SnifferEnable:         true,
	}
	out, err := BuildRuntimeConfig([]byte(profile), s, ov, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}

	// 覆写不再注入自定义规则，原配置规则保持不变（规则由订阅增强 / 全局规则管理）
	rules := yamlStringList(cfg["rules"])
	want := []string{"DOMAIN-SUFFIX,cn,DIRECT", "MATCH,默认代理"}
	if strings.Join(rules, "|") != strings.Join(want, "|") {
		t.Errorf("覆写不应修改配置中的规则：%v", rules)
	}

	// DNS 覆写与 Fake-IP 过滤合并去重
	dns := cfg["dns"].(map[string]any)
	if got := strings.Join(yamlStringList(dns["nameserver"]), ","); got != "https://doh.pub/dns-query" {
		t.Errorf("nameserver 未覆盖：%v", dns["nameserver"])
	}
	if got := strings.Join(yamlStringList(dns["fallback"]), ","); got != "tls://8.8.8.8" {
		t.Errorf("fallback 未覆盖：%v", dns["fallback"])
	}
	if got := strings.Join(yamlStringList(dns["default-nameserver"]), ","); got != "223.5.5.5" {
		t.Errorf("default-nameserver 未覆盖：%v", dns["default-nameserver"])
	}
	if dns["fake-ip-range"] != "198.18.0.1/24" {
		t.Errorf("fake-ip-range 未覆盖：%v", dns["fake-ip-range"])
	}
	if got := strings.Join(yamlStringList(dns["fake-ip-filter"]), ","); got != "+.lan,geosite:cn" {
		t.Errorf("fake-ip-filter 合并结果不正确：%v", dns["fake-ip-filter"])
	}
	if dns["fake-ip-filter-mode"] != "whitelist" {
		t.Errorf("fake-ip-filter-mode 未设为 whitelist：%v", dns["fake-ip-filter-mode"])
	}
	// DNS 总开关关闭时不修改配置中的 DNS；Fake-IP 过滤开关关闭时也不注入过滤列表与模式
	out4, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{DNSEnable: false, DNSNameserver: []string{"9.9.9.9"}, DNSFakeIPFilterEnable: true, DNSFakeIPFilter: []string{"+.should-not-inject"}}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfg4 map[string]any
	_ = yaml.Unmarshal(out4, &cfg4)
	dns4 := cfg4["dns"].(map[string]any)
	if got := strings.Join(yamlStringList(dns4["nameserver"]), ","); got != "1.1.1.1" {
		t.Errorf("DNS 开关关闭时不应覆盖 nameserver：%v", dns4["nameserver"])
	}
	if strings.Contains(string(out4), "should-not-inject") {
		t.Errorf("DNS 开关关闭时不应注入 fake-ip-filter")
	}
	out5, err := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{DNSEnable: true, DNSFakeIPFilterEnable: false, DNSFakeIPFilter: []string{"+.should-not-inject"}}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out5), "should-not-inject") || strings.Contains(string(out5), "fake-ip-filter-mode") {
		t.Errorf("Fake-IP 过滤开关关闭时不应注入过滤列表或模式")
	}

	// Hosts 合并覆盖
	hosts := cfg["hosts"].(map[string]any)
	if hosts["old.example"] != "5.6.7.8" || hosts["nas.home"] != "192.168.1.10" {
		t.Errorf("hosts 合并结果不正确：%v", hosts)
	}

	// Sniffer：仅启用已有配置，不覆盖已有 sniff 段
	sn := cfg["sniffer"].(map[string]any)
	if sn["enable"] != true {
		t.Errorf("sniffer.enable 应为 true")
	}
	sniff := sn["sniff"].(map[string]any)
	if _, ok := sniff["HTTP"]; ok {
		t.Errorf("已有 sniffer.sniff 时不应补全默认协议：%v", sniff)
	}

	// 没有 sniffer 段的配置：补全默认嗅探协议
	minimal := "rules:\n  - MATCH,DIRECT\n"
	out2, err := BuildRuntimeConfig([]byte(minimal), s, OverwriteConfig{SnifferEnable: true}, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatal(err)
	}
	var cfg2 map[string]any
	_ = yaml.Unmarshal(out2, &cfg2)
	sn2 := cfg2["sniffer"].(map[string]any)
	sniff2 := sn2["sniff"].(map[string]any)
	for _, k := range []string{"HTTP", "TLS", "QUIC"} {
		if _, ok := sniff2[k]; !ok {
			t.Errorf("默认 sniff 缺少 %s：%v", k, sniff2)
		}
	}

	// 未启用 Sniffer 时不修改配置文件中的 sniffer
	out3, _ := BuildRuntimeConfig([]byte(profile), s, OverwriteConfig{}, "/tmp/openclash-test-mihomo.sock")
	var cfg3 map[string]any
	_ = yaml.Unmarshal(out3, &cfg3)
	if cfg3["sniffer"].(map[string]any)["enable"] != false {
		t.Errorf("未开启 Sniffer 时不应修改配置中的 sniffer.enable")
	}
}

func TestDNSOverwriteMasterOff(t *testing.T) {
	profile := `mode: rule
rules:
  - MATCH,DIRECT
dns:
  enable: true
  enhanced-mode: redir-host
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - 1.1.1.1
hosts:
  old.example: 1.2.3.4
`
	s := DefaultSettings()
	ov := OverwriteConfig{
		DNSEnable:                  false,
		DNSListen:                  "127.0.0.1:15353",
		DNSEnhancedMode:            "fake-ip",
		DNSNameserver:              []string{"8.8.8.8"},
		DNSFakeIPFilterEnable:      true,
		DNSFakeIPFilterMode:        "whitelist",
		DNSFakeIPFilter:            []string{"+.lan"},
		DNSNameserverPolicy:        "'geosite:cn': 223.5.5.5",
		DNSFallbackFilterEnable:    true,
		DNSDirectNameserver:        []string{"system", "223.6.6.6"},
		DNSProxyServerNameserver:   []string{"223.5.5.5"},
		DNSProxyServerPolicyEnable: true,
		DNSProxyServerPolicy:       "'geosite:cn': 223.5.5.5",
		Hosts:                      "nas.home 192.168.1.10",
	}
	out, err := BuildRuntimeConfig([]byte(profile), s, ov, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != fmt.Sprintf("127.0.0.1:%d", s.DNSPort) || dns["enhanced-mode"] != "redir-host" {
		t.Errorf("总开关关闭时不应修改 DNS 监听 / 增强模式：%v", dns)
	}
	if got := strings.Join(yamlStringList(dns["nameserver"]), ","); got != "1.1.1.1" {
		t.Errorf("总开关关闭时不应覆盖 nameserver：%v", dns["nameserver"])
	}
	for _, k := range []string{"fake-ip-filter-mode", "nameserver-policy", "fallback-filter", "fallback-lazy-query", "direct-nameserver", "direct-nameserver-follow-policy", "proxy-server-nameserver", "proxy-server-nameserver-policy"} {
		if _, exists := dns[k]; exists {
			t.Errorf("总开关关闭时不应注入 %s：%v", k, dns[k])
		}
	}
	hosts := cfg["hosts"].(map[string]any)
	if hosts["old.example"] != "1.2.3.4" || hosts["nas.home"] != nil {
		t.Errorf("总开关关闭时不应合并 Hosts 映射：%v", hosts)
	}
}

func TestValidateDNSPolicyYAML(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	h := a.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/yaml/validate", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	ok := post(`{"mode":"dns-policy","content":"'geosite:cn':\n  - 223.5.5.5\n'+.example.com': 1.1.1.1\n"}`)
	if ok.Code != 200 || !strings.Contains(ok.Body.String(), `"ok":true`) {
		t.Errorf("合法 DNS 策略应通过校验：%d %s", ok.Code, ok.Body.String())
	}
	bad := post(`{"mode":"dns-policy","content":"'geosite:cn': 123\n"}`)
	if bad.Code != 200 || !strings.Contains(bad.Body.String(), `"ok":false`) {
		t.Errorf("非法 DNS 策略应返回 ok=false：%d %s", bad.Code, bad.Body.String())
	}
	badSyntax := post(`{"mode":"dns-policy","content":"'geosite:cn': [223.5.5.5\n"}`)
	if badSyntax.Code != 200 || !strings.Contains(badSyntax.Body.String(), `"ok":false`) {
		t.Errorf("语法错误的 DNS 策略应返回 ok=false：%d %s", badSyntax.Code, badSyntax.Body.String())
	}
}

func TestProxyServerPolicySwitch(t *testing.T) {
	profile := "mode: rule\nrules:\n  - MATCH,DIRECT\ndns:\n  enable: true\n  nameserver:\n    - 1.1.1.1\n"
	base := OverwriteConfig{
		DNSEnable:                  true,
		DNSRespectRules:            true,
		DNSServers:                 []DNSServerEntry{{Enabled: true, Group: "proxy-server-nameserver", Address: "223.5.5.5", Type: "udp"}},
		DNSProxyServerPolicyEnable: false,
		DNSProxyServerPolicy:       "'geosite:cn': 223.5.5.5",
	}
	baseNorm, err := NormalizeOverwrite(base)
	if err != nil {
		t.Fatalf("规范化失败：%v", err)
	}
	out, err := BuildRuntimeConfig([]byte(profile), DefaultSettings(), baseNorm, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	dns := cfg["dns"].(map[string]any)
	if _, exists := dns["proxy-server-nameserver-policy"]; exists {
		t.Errorf("关闭开关时不应注入 proxy-server-nameserver-policy：%v", dns["proxy-server-nameserver-policy"])
	}
	if len(yamlStringList(dns["proxy-server-nameserver"])) != 1 {
		t.Errorf("proxy-server-nameserver 应正常注入：%v", dns["proxy-server-nameserver"])
	}
	// 开启开关后注入映射
	enabled, err := NormalizeOverwrite(OverwriteConfig{
		DNSEnable:                  true,
		DNSServers:                 base.DNSServers,
		DNSProxyServerPolicyEnable: true,
		DNSProxyServerPolicy:       "'geosite:cn': 223.5.5.5",
	})
	if err != nil {
		t.Fatalf("开启代理策略开关应合法：%v", err)
	}
	out2, err := BuildRuntimeConfig([]byte(profile), DefaultSettings(), enabled, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg2 map[string]any
	if err := yaml.Unmarshal(out2, &cfg2); err != nil {
		t.Fatal(err)
	}
	dns2 := cfg2["dns"].(map[string]any)
	policy, ok := dns2["proxy-server-nameserver-policy"].(map[string]any)
	if !ok || policy["geosite:cn"] != "223.5.5.5" {
		t.Errorf("开启开关后应注入 proxy-server-nameserver-policy：%#v", dns2["proxy-server-nameserver-policy"])
	}
}

func TestFakeIPFilterRuleMode(t *testing.T) {
	ov, err := NormalizeOverwrite(OverwriteConfig{
		DNSEnable:             true,
		DNSFakeIPFilterEnable: true,
		DNSFakeIPFilterMode:   "rule",
		DNSFakeIPFilter:       []string{"DOMAIN-SUFFIX,example.com", "GEOSITE,cn"},
	})
	if err != nil {
		t.Fatalf("rule 过滤模式应通过规范化：%v", err)
	}
	if ov.DNSFakeIPFilterMode != "rule" {
		t.Errorf("过滤模式应为 rule：%q", ov.DNSFakeIPFilterMode)
	}
	profile := "mode: rule\nrules:\n  - MATCH,DIRECT\ndns:\n  enable: true\n  fake-ip-filter:\n    - +.lan\n"
	out, err := BuildRuntimeConfig([]byte(profile), DefaultSettings(), ov, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	dns := cfg["dns"].(map[string]any)
	if dns["fake-ip-filter-mode"] != "rule" {
		t.Errorf("fake-ip-filter-mode 未设为 rule：%v", dns["fake-ip-filter-mode"])
	}
	list := strings.Join(yamlStringList(dns["fake-ip-filter"]), "|")
	if !strings.Contains(list, "+.lan") || !strings.Contains(list, "DOMAIN-SUFFIX,example.com") || !strings.Contains(list, "GEOSITE,cn") {
		t.Errorf("rule 过滤列表合并结果不正确：%v", list)
	}
}

func TestDNSOverwriteExtras(t *testing.T) {
	ipv6 := false
	ov := OverwriteConfig{
		DNSEnable:             true,
		DNSListen:             "127.0.0.1:15353",
		DNSEnhancedMode:       "redir-host",
		DNSIPv6:               &ipv6,
		DNSPreferH3:           true,
		DNSRespectRules:       true,
		DNSUseHosts:           true,
		DNSUseSystemHosts:     true,
		DNSDirectFollowPolicy: true,
		DNSServers: []DNSServerEntry{
			{Enabled: true, Group: "nameserver", Address: "223.5.5.5", Type: "udp"},
			{Enabled: true, Group: "proxy-server-nameserver", Address: "223.5.5.5", Type: "udp"},
			{Enabled: true, Group: "proxy-server-nameserver", Address: "doh.pub/dns-query", Type: "https"},
		},
		DNSDirectNameserver:        []string{"system", " 223.6.6.6 "},
		DNSProxyServerPolicyEnable: true,
		DNSProxyServerPolicy:       "'geosite:cn':\n  - 223.5.5.5\n'+.proxy.example': 1.1.1.1\n",
		DNSFakeIPRange:             "198.18.0.1/16",
		DNSFakeIPRange6:            "fdfe:dcba:9876::1/64",
		DNSFakeIPFilterEnable:      true,
		DNSFakeIPFilterMode:        "whitelist",
		DNSFakeIPFilter:            []string{"+.lan"},
		DNSNameserverPolicy:        "'geosite:cn':\n  - 223.5.5.5\n'+.example.com': 1.1.1.1\n",
		DNSFallbackFilterEnable:    true,
		DNSFallbackFilterGeoIP:     true,
		DNSFallbackFilterGeoIPCode: "US",
		DNSFallbackFilterIPCIDR:    []string{"240.0.0.0/4"},
		DNSFallbackFilterDomain:    []string{"example.com"},
		DNSFallbackLazyQuery:       true,
	}
	norm, err := NormalizeOverwrite(ov)
	if err != nil {
		t.Fatalf("DNS 扩展配置规范化失败：%v", err)
	}
	if norm.DNSListen != "127.0.0.1:15353" || norm.DNSEnhancedMode != "redir-host" || norm.DNSIPv6 == nil || *norm.DNSIPv6 != false {
		t.Errorf("DNS 基础字段规范化不正确：%+v", norm)
	}
	if !norm.DNSFallbackFilterGeoIP || norm.DNSFallbackFilterGeoIPCode != "US" || len(norm.DNSFallbackFilterIPCIDR) != 1 || len(norm.DNSFallbackFilterDomain) != 1 {
		t.Errorf("回退过滤字段规范化不正确：%+v", norm)
	}
	profile := "mode: rule\nrules:\n  - MATCH,DIRECT\ndns:\n  enable: true\n"
	out, err := BuildRuntimeConfig([]byte(profile), DefaultSettings(), norm, "/tmp/openclash-test-mihomo.sock")
	if err != nil {
		t.Fatalf("生成运行配置失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	dns := cfg["dns"].(map[string]any)
	if dns["enable"] != true || dns["listen"] != "127.0.0.1:15353" || dns["enhanced-mode"] != "redir-host" || dns["ipv6"] != false {
		t.Errorf("DNS 基础注入不正确：%v", dns)
	}
	for _, k := range []string{"prefer-h3", "respect-rules", "use-hosts", "use-system-hosts", "direct-nameserver-follow-policy", "fallback-lazy-query"} {
		if dns[k] != true {
			t.Errorf("DNS 开关 %s 应为 true：%v", k, dns[k])
		}
	}
	if dns["fake-ip-range"] != "198.18.0.1/16" || dns["fake-ip-range6"] != "fdfe:dcba:9876::1/64" || dns["fake-ip-filter-mode"] != "whitelist" {
		t.Errorf("Fake-IP 注入不正确：%v", dns)
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok || policy["geosite:cn"] == nil || policy["+.example.com"] != "1.1.1.1" {
		t.Errorf("nameserver-policy 注入不正确：%#v", dns["nameserver-policy"])
	}
	if got := strings.Join(yamlStringList(dns["direct-nameserver"]), ","); got != "system,223.6.6.6" {
		t.Errorf("direct-nameserver 注入不正确：%v", dns["direct-nameserver"])
	}
	if got := strings.Join(yamlStringList(dns["proxy-server-nameserver"]), ","); got != "223.5.5.5,https://doh.pub/dns-query" {
		t.Errorf("proxy-server-nameserver 注入不正确：%v", dns["proxy-server-nameserver"])
	}
	proxyPolicy, ok := dns["proxy-server-nameserver-policy"].(map[string]any)
	if !ok || proxyPolicy["geosite:cn"] == nil || proxyPolicy["+.proxy.example"] != "1.1.1.1" {
		t.Errorf("proxy-server-nameserver-policy 注入不正确：%#v", dns["proxy-server-nameserver-policy"])
	}
	ff, ok := dns["fallback-filter"].(map[string]any)
	if !ok || ff["geoip"] != true || ff["geoip-code"] != "US" {
		t.Errorf("fallback-filter 注入不正确：%#v", dns["fallback-filter"])
	}
	if items := yamlStringList(ff["ipcidr"]); len(items) != 1 || items[0] != "240.0.0.0/4" {
		t.Errorf("fallback-filter.ipcidr 不正确：%#v", ff["ipcidr"])
	}
	if items := yamlStringList(ff["domain"]); len(items) != 1 || items[0] != "example.com" {
		t.Errorf("fallback-filter.domain 不正确：%#v", ff["domain"])
	}
	// 非法扩展 DNS 配置校验
	bad := []OverwriteConfig{
		{DNSListen: "not-a-listen"},
		{DNSListen: "127.0.0.1:99999"},
		{DNSEnhancedMode: "bad-mode"},
		{DNSFakeIPRange6: "198.18.0.1/16"},
		{DNSNameserverPolicy: "- a\n- b\n"},
		{DNSNameserverPolicy: "'x': 123"},
		{DNSProxyServerPolicyEnable: true, DNSProxyServerPolicy: "'x': 123", DNSProxyServerNameserver: []string{"223.5.5.5"}},
		{DNSProxyServerPolicyEnable: true, DNSProxyServerPolicy: "- a\n- b\n", DNSProxyServerNameserver: []string{"223.5.5.5"}},
		{DNSProxyServerPolicyEnable: true, DNSProxyServerPolicy: "'geosite:cn': 223.5.5.5"},
		{DNSRespectRules: true},
		{DNSDirectNameserver: []string{"bad address"}},
		{DNSProxyServerNameserver: []string{"bad address"}},
		{DNSFallbackFilterIPCIDR: []string{"not-a-cidr"}},
	}
	for i, b := range bad {
		if _, err := NormalizeOverwrite(b); err == nil {
			t.Errorf("非法 DNS 扩展配置 #%d 应校验失败：%+v", i, b)
		}
	}
}

func TestStructuredDNSServers(t *testing.T) {
	ov := OverwriteConfig{
		DNSEnable: true,
		DNSServers: []DNSServerEntry{
			{Enabled: true, Group: "nameserver", Address: "114.114.114.114", Type: "udp"},
			{Enabled: true, Group: "nameserver", Address: "doh.pub/dns-query", Type: "https", DisableIPv6: true},
			{Enabled: false, Group: "fallback", Address: "8.8.8.8", Type: "udp"},
			{Enabled: true, Group: "default-nameserver", Address: "223.5.5.5", Port: "53", Type: "udp"},
			{Enabled: true, Group: "proxy-server-nameserver", Address: "223.5.5.5", Type: "udp"},
		},
	}
	norm, err := NormalizeOverwrite(ov)
	if err != nil {
		t.Fatalf("结构化 DNS 规范化失败：%v", err)
	}
	if len(norm.DNSServers) != 5 {
		t.Fatalf("条目数量不正确：%#v", norm.DNSServers)
	}
	if len(norm.DNSProxyServerNameserver) != 1 || norm.DNSProxyServerNameserver[0] != "223.5.5.5" {
		t.Errorf("proxy-server-nameserver 分组格式化不正确：%#v", norm.DNSProxyServerNameserver)
	}
	if len(norm.DNSNameserver) != 2 || norm.DNSNameserver[0] != "114.114.114.114" || norm.DNSNameserver[1] != "https://doh.pub/dns-query#disable-ipv6=true" {
		t.Errorf("nameserver 格式化不正确：%#v", norm.DNSNameserver)
	}
	if len(norm.DNSFallback) != 0 {
		t.Errorf("禁用条目不应注入：%#v", norm.DNSFallback)
	}
	if len(norm.DNSDefaultNS) != 1 || norm.DNSDefaultNS[0] != "udp://223.5.5.5:53" {
		t.Errorf("default-nameserver 格式化不正确：%#v", norm.DNSDefaultNS)
	}
	// 非法条目校验
	bad := []DNSServerEntry{
		{Enabled: true, Group: "nameserver", Address: "", Type: "udp"},
		{Enabled: true, Group: "bad-group", Address: "1.1.1.1", Type: "udp"},
		{Enabled: true, Group: "nameserver", Address: "1.1.1.1", Port: "99999", Type: "udp"},
		{Enabled: true, Group: "nameserver", Address: "1.1.1.1", Type: "badtype"},
	}
	for i, e := range bad {
		if _, err := NormalizeOverwrite(OverwriteConfig{DNSServers: []DNSServerEntry{e}}); err == nil {
			t.Errorf("非法 DNS 条目 #%d 应校验失败：%+v", i, e)
		}
	}
	// 旧版字符串列表自动转换为结构化条目
	legacy := OverwriteConfig{DNSEnable: true, DNSNameserver: []string{"https://doh.pub/dns-query", "223.5.5.5"}, DNSFallback: []string{"tls://1.1.1.1"}}
	conv, err := NormalizeOverwrite(legacy)
	if err != nil {
		t.Fatalf("旧版 DNS 列表转换失败：%v", err)
	}
	if len(conv.DNSServers) != 3 || conv.DNSServers[0].Type != "https" || conv.DNSServers[0].Address != "doh.pub/dns-query" || conv.DNSServers[2].Type != "tls" {
		t.Errorf("旧版 DNS 列表转换结果不正确：%#v", conv.DNSServers)
	}
}

func TestOverwriteHandlers(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	h := a.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		var reader *strings.Reader
		if body == "" {
			reader = strings.NewReader("")
		} else {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 默认返回空覆写，且不再包含已移除的自定义规则字段
	rec := do("GET", "/api/overwrite", "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"custom_rules"`) {
		t.Fatalf("GET /api/overwrite 默认值不正确：%d %s", rec.Code, rec.Body.String())
	}
	// 保存合法覆写
	payload := `{"dns_enable":true,"dns_nameserver":["223.5.5.5"],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter_enable":true,"dns_fake_ip_filter_mode":"whitelist","dns_fake_ip_filter":["+.lan"],"dns_fake_ip_range":"","hosts":"nas.home 192.168.1.10","sniffer_enable":true}`
	rec = do("PUT", "/api/overwrite", payload)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("PUT /api/overwrite 失败：%d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Overwrite OverwriteConfig `json:"overwrite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp.Overwrite.SnifferEnable || !resp.Overwrite.DNSEnable || !resp.Overwrite.DNSFakeIPFilterEnable || resp.Overwrite.DNSFakeIPFilterMode != "whitelist" || len(resp.Overwrite.DNSNameserver) != 1 {
		t.Errorf("保存结果不正确：%+v", resp.Overwrite)
	}
	// 非法覆写返回 400
	rec = do("PUT", "/api/overwrite", `{"dns_enable":true,"dns_nameserver":[],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter_enable":false,"dns_fake_ip_filter_mode":"invalid","dns_fake_ip_filter":[],"dns_fake_ip_range":"","hosts":"","sniffer_enable":false}`)
	if rec.Code != 400 {
		t.Errorf("非法 Fake-IP 过滤模式应返回 400，实际 %d：%s", rec.Code, rec.Body.String())
	}
	rec = do("PUT", "/api/overwrite", `{"dns_enable":true,"dns_nameserver":[],"dns_fallback":[],"dns_default_nameserver":[],"dns_fake_ip_filter_enable":false,"dns_fake_ip_filter_mode":"blacklist","dns_fake_ip_filter":[],"dns_fake_ip_range":"bad","hosts":"","sniffer_enable":false}`)
	if rec.Code != 400 {
		t.Errorf("非法 Fake-IP 地址段应返回 400，实际 %d", rec.Code)
	}
	// 运行配置预览应包含覆写注入
	rec = do("GET", "/api/runtime-config", "")
	if rec.Code != 200 {
		t.Fatalf("runtime-config 失败：%d %s", rec.Code, rec.Body.String())
	}
	var rc struct {
		Config string `json:"config"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rc)
	for _, want := range []string{"223.5.5.5", "nas.home", "sniffer"} {
		if !strings.Contains(rc.Config, want) {
			t.Errorf("运行配置预览缺少覆写内容 %q", want)
		}
	}
}
