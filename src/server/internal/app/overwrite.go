package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// OverwriteConfig 是“覆写”页面配置的额外加工项，保存在 {ConfigDir}/overwrite.json。
// 这些设置仅在生成运行配置时注入到用户配置文件之上，不会修改原始配置文件。
type OverwriteConfig struct {
	DNSEnable                  bool             `json:"dns_enable"`
	DNSListen                  string           `json:"dns_listen"`
	DNSEnhancedMode            string           `json:"dns_enhanced_mode"`
	DNSIPv6                    *bool            `json:"dns_ipv6,omitempty"`
	DNSPreferH3                bool             `json:"dns_prefer_h3"`
	DNSRespectRules            bool             `json:"dns_respect_rules"`
	DNSUseHosts                bool             `json:"dns_use_hosts"`
	DNSUseSystemHosts          bool             `json:"dns_use_system_hosts"`
	DNSDirectFollowPolicy      bool             `json:"dns_direct_follow_policy"`
	DNSDirectNameserver        []string         `json:"dns_direct_nameserver"`
	DNSProxyServerNameserver   []string         `json:"dns_proxy_server_nameserver"`
	DNSProxyServerPolicyEnable bool             `json:"dns_proxy_server_policy_enable"`
	DNSProxyServerPolicy       string           `json:"dns_proxy_server_policy"`
	DNSServers                 []DNSServerEntry `json:"dns_servers"`
	DNSNameserver              []string         `json:"dns_nameserver"`
	DNSFallback                []string         `json:"dns_fallback"`
	DNSDefaultNS               []string         `json:"dns_default_nameserver"`
	DNSFakeIPFilterEnable      bool             `json:"dns_fake_ip_filter_enable"`
	DNSFakeIPFilterMode        string           `json:"dns_fake_ip_filter_mode"`
	DNSFakeIPFilter            []string         `json:"dns_fake_ip_filter"`
	DNSFakeIPRange             string           `json:"dns_fake_ip_range"`
	DNSFakeIPRange6            string           `json:"dns_fake_ip_range6"`
	DNSNameserverPolicy        string           `json:"dns_nameserver_policy"`
	DNSFallbackFilterEnable    bool             `json:"dns_fallback_filter_enable"`
	DNSFallbackFilterGeoIP     bool             `json:"dns_fallback_filter_geoip"`
	DNSFallbackFilterGeoIPCode string           `json:"dns_fallback_filter_geoip_code"`
	DNSFallbackFilterIPCIDR    []string         `json:"dns_fallback_filter_ipcidr"`
	DNSFallbackFilterDomain    []string         `json:"dns_fallback_filter_domain"`
	DNSFallbackLazyQuery       bool             `json:"dns_fallback_lazy_query"`
	Hosts                      string           `json:"hosts"`
	SnifferEnable              bool             `json:"sniffer_enable"`
}

// DNSServerEntry 是结构化 DNS 服务器条目（对应 DNS 覆写表格中的一行）。
type DNSServerEntry struct {
	Enabled     bool   `json:"enabled"`
	Group       string `json:"group"` // nameserver / fallback / default-nameserver
	Address     string `json:"address"`
	Port        string `json:"port,omitempty"`
	Type        string `json:"type"` // udp / tcp / tls / https / quic / h3 / raw
	DisableIPv6 bool   `json:"disable_ipv6"`
}

func defaultOverwrite() OverwriteConfig {
	return OverwriteConfig{
		DNSServers:                 []DNSServerEntry{},
		DNSNameserver:              []string{},
		DNSFallback:                []string{},
		DNSDefaultNS:               []string{},
		DNSDirectNameserver:        []string{},
		DNSProxyServerNameserver:   []string{},
		DNSFakeIPFilterMode:        "blacklist",
		DNSFakeIPFilter:            []string{},
		DNSFallbackFilterGeoIP:     true,
		DNSFallbackFilterGeoIPCode: "CN",
		DNSFallbackFilterIPCIDR:    []string{},
		DNSFallbackFilterDomain:    []string{},
	}
}

func overwritePath(p Paths) string { return filepath.Join(p.ConfigDir, "overwrite.json") }

func loadOverwrite(p Paths) (OverwriteConfig, error) {
	data, err := os.ReadFile(overwritePath(p))
	if os.IsNotExist(err) {
		return defaultOverwrite(), nil
	}
	if err != nil {
		return defaultOverwrite(), err
	}
	ov := defaultOverwrite()
	if err := json.Unmarshal(data, &ov); err != nil {
		return defaultOverwrite(), fmt.Errorf("overwrite.json 解析失败: %w", err)
	}
	if ov.DNSNameserver == nil {
		ov.DNSNameserver = []string{}
	}
	if ov.DNSFallback == nil {
		ov.DNSFallback = []string{}
	}
	if ov.DNSDefaultNS == nil {
		ov.DNSDefaultNS = []string{}
	}
	if ov.DNSFakeIPFilter == nil {
		ov.DNSFakeIPFilter = []string{}
	}
	if strings.TrimSpace(ov.DNSFakeIPFilterMode) == "" {
		ov.DNSFakeIPFilterMode = "blacklist"
	}
	// 兼容旧 overwrite.json：缺少开关字段时，根据是否已有 DNS / Fake-IP 过滤内容推断为开启；
	// 缺少结构化 dns_servers 时，将旧版字符串列表转换为结构化条目。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err == nil {
		if _, ok := raw["dns_enable"]; !ok {
			ov.DNSEnable = len(ov.DNSNameserver) > 0 || len(ov.DNSFallback) > 0 || len(ov.DNSDefaultNS) > 0 ||
				len(ov.DNSFakeIPFilter) > 0 || strings.TrimSpace(ov.DNSFakeIPRange) != ""
		}
		if _, ok := raw["dns_fake_ip_filter_enable"]; !ok {
			ov.DNSFakeIPFilterEnable = len(ov.DNSFakeIPFilter) > 0
		}
		if _, ok := raw["dns_proxy_server_policy_enable"]; !ok {
			ov.DNSProxyServerPolicyEnable = strings.TrimSpace(ov.DNSProxyServerPolicy) != ""
		}
		if _, ok := raw["dns_servers"]; !ok {
			entries := make([]DNSServerEntry, 0, len(ov.DNSNameserver)+len(ov.DNSFallback)+len(ov.DNSDefaultNS))
			for _, x := range ov.DNSNameserver {
				if strings.TrimSpace(x) != "" {
					entries = append(entries, parseDNSServerURI("nameserver", x))
				}
			}
			for _, x := range ov.DNSFallback {
				if strings.TrimSpace(x) != "" {
					entries = append(entries, parseDNSServerURI("fallback", x))
				}
			}
			for _, x := range ov.DNSDefaultNS {
				if strings.TrimSpace(x) != "" {
					entries = append(entries, parseDNSServerURI("default-nameserver", x))
				}
			}
			ov.DNSServers = entries
		}
	}
	if ov.DNSServers == nil {
		ov.DNSServers = []DNSServerEntry{}
	}
	if normServers, groups, nerr := normalizeDNSServers(ov); nerr == nil {
		ov.DNSServers = normServers
		ov.DNSNameserver = groups["nameserver"]
		ov.DNSFallback = groups["fallback"]
		ov.DNSDefaultNS = groups["default-nameserver"]
		ov.DNSProxyServerNameserver = groups["proxy-server-nameserver"]
	}
	return ov, nil
}

func splitDNSHostPath(raw string) (string, string) {
	if idx := strings.Index(raw, "/"); idx >= 0 {
		return raw[:idx], raw[idx:]
	}
	return raw, ""
}

func splitDNSHostPort(raw string) (string, string) {
	if strings.HasPrefix(raw, "[") {
		if i := strings.Index(raw, "]"); i > 0 {
			rest := raw[i+1:]
			if strings.HasPrefix(rest, ":") {
				return raw[:i+1], rest[1:]
			}
			return raw, ""
		}
	}
	if strings.Count(raw, ":") == 1 {
		i := strings.LastIndex(raw, ":")
		return raw[:i], raw[i+1:]
	}
	return raw, ""
}

func joinDNSHostPort(addr, port string) string {
	if strings.TrimSpace(port) == "" {
		return addr
	}
	if strings.Contains(addr, ":") && !strings.HasPrefix(addr, "[") {
		return "[" + addr + "]:" + port
	}
	return addr + ":" + port
}

// parseDNSServerURI 将旧版字符串形式的 DNS 服务器转换为结构化条目。
func parseDNSServerURI(group, raw string) DNSServerEntry {
	e := DNSServerEntry{Enabled: true, Group: group, Type: "udp", Address: strings.TrimSpace(raw)}
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "#"); i >= 0 {
		frag := s[i+1:]
		s = s[:i]
		disableV6 := false
		onlyDisable := true
		for _, tok := range strings.Split(frag, "&") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if strings.EqualFold(tok, "disable-ipv6=true") || strings.EqualFold(tok, "disable-ipv6") {
				disableV6 = true
				continue
			}
			onlyDisable = false
		}
		if !onlyDisable {
			e.Type = "raw"
			e.Address = strings.TrimSpace(raw)
			return e
		}
		e.DisableIPv6 = disableV6
	}
	low := strings.ToLower(s)
	if low == "system" || strings.HasPrefix(low, "dhcp://") || strings.HasPrefix(low, "dhcp:") || strings.HasPrefix(low, "rcode://") {
		e.Type = "raw"
		e.Address = strings.TrimSpace(raw)
		return e
	}
	scheme := ""
	for _, p := range []struct{ prefix, typ string }{
		{"https://", "https"}, {"http://", "https"}, {"tls://", "tls"}, {"udp://", "udp"},
		{"tcp://", "tcp"}, {"quic://", "quic"}, {"h3://", "h3"},
	} {
		if strings.HasPrefix(low, p.prefix) {
			scheme = p.typ
			s = s[len(p.prefix):]
			break
		}
	}
	if scheme == "" {
		scheme = "udp"
	}
	e.Type = scheme
	if scheme == "https" {
		host, path := splitDNSHostPath(s)
		addr, port := splitDNSHostPort(host)
		e.Address = addr + path
		e.Port = port
	} else {
		addr, port := splitDNSHostPort(s)
		e.Address = addr
		e.Port = port
	}
	return e
}

// formatDNSServerURI 将结构化 DNS 服务器条目格式化为 mihomo 支持的 URI 字符串。
func formatDNSServerURI(e DNSServerEntry) string {
	if e.Type == "raw" {
		return e.Address
	}
	addr := e.Address
	var uri string
	switch e.Type {
	case "udp":
		if e.Port != "" {
			uri = "udp://" + joinDNSHostPort(addr, e.Port)
		} else {
			uri = addr
		}
	case "https":
		host, path := splitDNSHostPath(addr)
		uri = "https://" + joinDNSHostPort(host, e.Port) + path
	case "tcp", "tls", "quic", "h3":
		uri = e.Type + "://" + joinDNSHostPort(addr, e.Port)
	default:
		uri = addr
	}
	if e.DisableIPv6 {
		if strings.Contains(uri, "#") {
			uri += "&disable-ipv6=true"
		} else {
			uri += "#disable-ipv6=true"
		}
	}
	return uri
}

func normalizeDNSServers(ov OverwriteConfig) ([]DNSServerEntry, map[string][]string, error) {
	entries := ov.DNSServers
	if entries == nil {
		entries = make([]DNSServerEntry, 0, len(ov.DNSNameserver)+len(ov.DNSFallback)+len(ov.DNSDefaultNS))
		for _, x := range ov.DNSNameserver {
			if strings.TrimSpace(x) != "" {
				entries = append(entries, parseDNSServerURI("nameserver", x))
			}
		}
		for _, x := range ov.DNSFallback {
			if strings.TrimSpace(x) != "" {
				entries = append(entries, parseDNSServerURI("fallback", x))
			}
		}
		for _, x := range ov.DNSDefaultNS {
			if strings.TrimSpace(x) != "" {
				entries = append(entries, parseDNSServerURI("default-nameserver", x))
			}
		}
	}
	norm := make([]DNSServerEntry, 0, len(entries))
	seen := map[string]bool{}
	groups := map[string][]string{
		"nameserver":              {},
		"fallback":                {},
		"default-nameserver":      {},
		"proxy-server-nameserver": {},
	}
	for _, x := range ov.DNSProxyServerNameserver {
		if strings.TrimSpace(x) != "" {
			entries = append(entries, parseDNSServerURI("proxy-server-nameserver", x))
		}
	}
	for i, e := range entries {
		group := strings.ToLower(strings.TrimSpace(e.Group))
		if group == "" {
			group = "nameserver"
		}
		if _, ok := groups[group]; !ok {
			return nil, nil, fmt.Errorf("DNS 服务器第 %d 行分组不合法：%s", i+1, e.Group)
		}
		typ := strings.ToLower(strings.TrimSpace(e.Type))
		if typ == "" {
			typ = "udp"
		}
		switch typ {
		case "udp", "tcp", "tls", "https", "quic", "h3", "raw":
		default:
			return nil, nil, fmt.Errorf("DNS 服务器第 %d 行类型不合法：%s", i+1, e.Type)
		}
		addr := strings.TrimSpace(e.Address)
		if addr == "" {
			if e.Enabled {
				return nil, nil, fmt.Errorf("DNS 服务器第 %d 行地址不能为空", i+1)
			}
			continue
		}
		if strings.ContainsAny(addr, " \t\r\n") {
			return nil, nil, fmt.Errorf("DNS 服务器第 %d 行地址包含非法空白字符", i+1)
		}
		port := strings.TrimSpace(e.Port)
		if port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return nil, nil, fmt.Errorf("DNS 服务器第 %d 行端口必须是 1-65535", i+1)
			}
			port = strconv.Itoa(n)
		}
		if typ != "raw" {
			low := strings.ToLower(addr)
			for _, prefix := range []string{"https://", "http://", "tls://", "udp://", "tcp://", "quic://", "h3://"} {
				if strings.HasPrefix(low, prefix) {
					addr = addr[len(prefix):]
					break
				}
			}
			if addr == "" {
				return nil, nil, fmt.Errorf("DNS 服务器第 %d 行地址不能为空", i+1)
			}
		}
		entry := DNSServerEntry{Enabled: e.Enabled, Group: group, Address: addr, Port: port, Type: typ, DisableIPv6: e.DisableIPv6}
		key := fmt.Sprintf("%s|%t|%s|%s|%s|%t", group, entry.Enabled, typ, addr, port, entry.DisableIPv6)
		if seen[key] {
			continue
		}
		seen[key] = true
		norm = append(norm, entry)
		if entry.Enabled {
			groups[group] = append(groups[group], formatDNSServerURI(entry))
		}
	}
	return norm, groups, nil
}

func saveOverwrite(p Paths, ov OverwriteConfig) error {
	data, err := json.MarshalIndent(ov, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(overwritePath(p), append(data, '\n'), 0o600)
}

func toAnyList(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case []string:
		out := make([]any, len(t))
		for i := range t {
			out[i] = t[i]
		}
		return out
	}
	return nil
}

func yamlStringList(v any) []string {
	out := []string{}
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, t...)
	}
	return out
}

func normalizeDNSList(field string, list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for i, raw := range list {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > 300 || strings.ContainsAny(v, " \t\r\n") {
			return nil, fmt.Errorf("%s 第 %d 项不合法：不能包含空白字符", field, i+1)
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
		if len(out) > 100 {
			return nil, fmt.Errorf("%s 不能超过 100 项", field)
		}
	}
	return out, nil
}

// parseHostsLines 解析 “域名 IP” 行；返回映射与规范化后的行列表。
func parseHostsLines(text string) (map[string]string, []string, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	hosts := map[string]string{}
	out := make([]string, 0, len(lines))
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, nil, fmt.Errorf("Hosts 第 %d 行格式不正确，应为“域名 IP”", i+1)
		}
		domain, ip := fields[0], fields[1]
		if net.ParseIP(ip) == nil {
			return nil, nil, fmt.Errorf("Hosts 第 %d 行的 IP 地址不合法：%s", i+1, ip)
		}
		if len(domain) > 253 || strings.ContainsAny(domain, ",/\\") {
			return nil, nil, fmt.Errorf("Hosts 第 %d 行的域名不合法：%s", i+1, domain)
		}
		hosts[domain] = ip
		out = append(out, domain+" "+ip)
		if len(out) > 2000 {
			return nil, nil, errors.New("Hosts 不能超过 2000 条")
		}
	}
	return hosts, out, nil
}

// validateNameServerPolicy 校验 YAML 映射格式的 DNS 策略字段（nameserver-policy / proxy-server-nameserver-policy）。
func validateNameServerPolicy(field, policy string) (string, error) {
	policy = strings.TrimSpace(policy)
	if policy == "" {
		return "", nil
	}
	var pm map[string]any
	if perr := yaml.Unmarshal([]byte(policy), &pm); perr != nil {
		return "", fmt.Errorf("%s YAML 解析失败：%v", field, perr)
	}
	if pm == nil {
		return "", fmt.Errorf("%s 必须是 YAML 映射对象", field)
	}
	for k, v := range pm {
		switch tv := v.(type) {
		case string:
			if strings.TrimSpace(tv) == "" {
				return "", fmt.Errorf("%s 中 %q 的值不能为空", field, k)
			}
		case []any:
			if len(tv) == 0 {
				return "", fmt.Errorf("%s 中 %q 的服务器列表不能为空", field, k)
			}
			for _, item := range tv {
				if s, ok := item.(string); !ok || strings.TrimSpace(s) == "" {
					return "", fmt.Errorf("%s 中 %q 的值必须是字符串或字符串列表", field, k)
				}
			}
		default:
			return "", fmt.Errorf("%s 中 %q 的值必须是字符串或字符串列表", field, k)
		}
	}
	return policy, nil
}

// NormalizeOverwrite 校验并规范化覆写配置，返回可保存、可注入运行配置的副本。
func NormalizeOverwrite(ov OverwriteConfig) (OverwriteConfig, error) {
	out := defaultOverwrite()
	out.DNSEnable = ov.DNSEnable
	out.DNSFakeIPFilterEnable = ov.DNSFakeIPFilterEnable
	mode := strings.ToLower(strings.TrimSpace(ov.DNSFakeIPFilterMode))
	if mode == "" {
		mode = "blacklist"
	}
	if mode != "blacklist" && mode != "whitelist" && mode != "rule" {
		return defaultOverwrite(), errors.New("Fake-IP 过滤模式仅支持 blacklist、whitelist 或 rule")
	}
	out.DNSFakeIPFilterMode = mode
	out.DNSIPv6 = ov.DNSIPv6
	out.DNSPreferH3 = ov.DNSPreferH3
	out.DNSRespectRules = ov.DNSRespectRules
	out.DNSUseHosts = ov.DNSUseHosts
	out.DNSUseSystemHosts = ov.DNSUseSystemHosts
	out.DNSDirectFollowPolicy = ov.DNSDirectFollowPolicy
	out.DNSProxyServerPolicyEnable = ov.DNSProxyServerPolicyEnable
	listenVal := strings.TrimSpace(ov.DNSListen)
	if listenVal != "" {
		_, port, lerr := net.SplitHostPort(listenVal)
		if lerr != nil {
			return defaultOverwrite(), errors.New("DNS 监听地址格式不正确，应类似 127.0.0.1:1053")
		}
		n, perr := strconv.Atoi(port)
		if perr != nil || n < 1 || n > 65535 {
			return defaultOverwrite(), errors.New("DNS 监听端口必须是 1-65535")
		}
	}
	out.DNSListen = listenVal
	enhanced := strings.ToLower(strings.TrimSpace(ov.DNSEnhancedMode))
	if enhanced != "" && enhanced != "fake-ip" && enhanced != "redir-host" {
		return defaultOverwrite(), errors.New("DNS 增强模式仅支持 fake-ip 或 redir-host")
	}
	out.DNSEnhancedMode = enhanced
	range6 := strings.TrimSpace(ov.DNSFakeIPRange6)
	if range6 != "" {
		if _, _, rerr := net.ParseCIDR(range6); rerr != nil || !strings.Contains(range6, ":") {
			return defaultOverwrite(), errors.New("Fake-IP IPv6 地址段格式不正确，应类似 fdfe:dcba:9876::1/64")
		}
	}
	out.DNSFakeIPRange6 = range6
	var err error
	if out.DNSNameserverPolicy, err = validateNameServerPolicy("nameserver-policy", ov.DNSNameserverPolicy); err != nil {
		return defaultOverwrite(), err
	}
	if out.DNSDirectNameserver, err = normalizeDNSList("直连域名服务器", ov.DNSDirectNameserver); err != nil {
		return defaultOverwrite(), err
	}
	if out.DNSProxyServerNameserver, err = normalizeDNSList("代理服务器 DNS", ov.DNSProxyServerNameserver); err != nil {
		return defaultOverwrite(), err
	}
	if out.DNSProxyServerPolicy, err = validateNameServerPolicy("proxy-server-nameserver-policy", ov.DNSProxyServerPolicy); err != nil {
		return defaultOverwrite(), err
	}
	ov.DNSProxyServerNameserver = out.DNSProxyServerNameserver
	out.DNSFallbackFilterEnable = ov.DNSFallbackFilterEnable
	out.DNSFallbackFilterGeoIP = ov.DNSFallbackFilterGeoIP
	geoipCode := strings.TrimSpace(ov.DNSFallbackFilterGeoIPCode)
	if geoipCode == "" {
		geoipCode = "CN"
	}
	out.DNSFallbackFilterGeoIPCode = geoipCode
	if out.DNSFallbackFilterIPCIDR, err = normalizeDNSList("回退过滤 IP 网段", ov.DNSFallbackFilterIPCIDR); err != nil {
		return defaultOverwrite(), err
	}
	for _, cidr := range out.DNSFallbackFilterIPCIDR {
		if _, _, cerr := net.ParseCIDR(cidr); cerr != nil {
			return defaultOverwrite(), fmt.Errorf("回退过滤 IP 网段格式不正确：%s", cidr)
		}
	}
	if out.DNSFallbackFilterDomain, err = normalizeDNSList("回退过滤域名", ov.DNSFallbackFilterDomain); err != nil {
		return defaultOverwrite(), err
	}
	out.DNSFallbackLazyQuery = ov.DNSFallbackLazyQuery
	normServers, groups, err := normalizeDNSServers(ov)
	if err != nil {
		return defaultOverwrite(), err
	}
	out.DNSServers = normServers
	out.DNSNameserver = groups["nameserver"]
	out.DNSFallback = groups["fallback"]
	out.DNSDefaultNS = groups["default-nameserver"]
	out.DNSProxyServerNameserver = groups["proxy-server-nameserver"]
	if out.DNSProxyServerPolicyEnable && out.DNSProxyServerPolicy != "" && len(out.DNSProxyServerNameserver) == 0 {
		return defaultOverwrite(), errors.New("启用代理服务器 DNS 策略时必须在“解析服务器 → proxy-server-nameserver”中配置代理服务器 DNS")
	}
	if out.DNSRespectRules && len(out.DNSProxyServerNameserver) == 0 {
		return defaultOverwrite(), errors.New("开启“DNS 遵循路由规则”时必须在“解析服务器 → proxy-server-nameserver”中配置代理服务器 DNS")
	}
	if out.DNSFakeIPFilter, err = normalizeDNSList("Fake-IP 过滤", ov.DNSFakeIPFilter); err != nil {
		return defaultOverwrite(), err
	}
	rangeVal := strings.TrimSpace(ov.DNSFakeIPRange)
	if rangeVal != "" {
		if _, _, err := net.ParseCIDR(rangeVal); err != nil {
			return defaultOverwrite(), errors.New("Fake-IP 地址段格式不正确，应类似 198.18.0.1/16")
		}
	}
	out.DNSFakeIPRange = rangeVal
	_, hostsNorm, err := parseHostsLines(ov.Hosts)
	if err != nil {
		return defaultOverwrite(), err
	}
	out.Hosts = strings.Join(hostsNorm, "\n")
	out.SnifferEnable = ov.SnifferEnable
	return out, nil
}

// applyOverwriteToConfig 把覆写配置注入到已解析的运行配置 map 中。
// 调用方：BuildRuntimeConfig。
func applyOverwriteToConfig(cfg map[string]any, dnsMap map[string]any, ov OverwriteConfig) {
	// DNS 覆写：总开关关闭时完全不修改配置中的 DNS 设置
	if ov.DNSEnable {
		if ov.DNSListen != "" {
			dnsMap["listen"] = ov.DNSListen
		}
		if ov.DNSEnhancedMode != "" {
			dnsMap["enhanced-mode"] = ov.DNSEnhancedMode
		}
		dnsMap["enable"] = true
		if ov.DNSIPv6 != nil {
			dnsMap["ipv6"] = *ov.DNSIPv6
		}
		dnsMap["prefer-h3"] = ov.DNSPreferH3
		dnsMap["respect-rules"] = ov.DNSRespectRules
		dnsMap["use-hosts"] = ov.DNSUseHosts
		dnsMap["use-system-hosts"] = ov.DNSUseSystemHosts
		dnsMap["direct-nameserver-follow-policy"] = ov.DNSDirectFollowPolicy
		if len(ov.DNSNameserver) > 0 {
			dnsMap["nameserver"] = append([]string{}, ov.DNSNameserver...)
		}
		if len(ov.DNSFallback) > 0 {
			dnsMap["fallback"] = append([]string{}, ov.DNSFallback...)
		}
		if len(ov.DNSDefaultNS) > 0 {
			dnsMap["default-nameserver"] = append([]string{}, ov.DNSDefaultNS...)
		}
		if ov.DNSFakeIPRange != "" {
			dnsMap["fake-ip-range"] = ov.DNSFakeIPRange
		}
		if ov.DNSFakeIPRange6 != "" {
			dnsMap["fake-ip-range6"] = ov.DNSFakeIPRange6
		}
		if ov.DNSFakeIPFilterEnable {
			if len(ov.DNSFakeIPFilter) > 0 {
				merged := yamlStringList(dnsMap["fake-ip-filter"])
				seen := map[string]bool{}
				for _, x := range merged {
					seen[x] = true
				}
				for _, x := range ov.DNSFakeIPFilter {
					if !seen[x] {
						seen[x] = true
						merged = append(merged, x)
					}
				}
				dnsMap["fake-ip-filter"] = merged
			}
			mode := strings.ToLower(strings.TrimSpace(ov.DNSFakeIPFilterMode))
			if mode == "" {
				mode = "blacklist"
			}
			dnsMap["fake-ip-filter-mode"] = mode
		}
		if strings.TrimSpace(ov.DNSNameserverPolicy) != "" {
			var pm map[string]any
			if err := yaml.Unmarshal([]byte(ov.DNSNameserverPolicy), &pm); err == nil && pm != nil {
				dnsMap["nameserver-policy"] = pm
			}
		}
		if len(ov.DNSDirectNameserver) > 0 {
			dnsMap["direct-nameserver"] = append([]string{}, ov.DNSDirectNameserver...)
		}
		if len(ov.DNSProxyServerNameserver) > 0 {
			dnsMap["proxy-server-nameserver"] = append([]string{}, ov.DNSProxyServerNameserver...)
		}
		if ov.DNSProxyServerPolicyEnable && strings.TrimSpace(ov.DNSProxyServerPolicy) != "" {
			var pm map[string]any
			if err := yaml.Unmarshal([]byte(ov.DNSProxyServerPolicy), &pm); err == nil && pm != nil {
				dnsMap["proxy-server-nameserver-policy"] = pm
			}
		}
		if ov.DNSFallbackFilterEnable {
			code := strings.TrimSpace(ov.DNSFallbackFilterGeoIPCode)
			if code == "" {
				code = "CN"
			}
			ff := map[string]any{
				"geoip":      ov.DNSFallbackFilterGeoIP,
				"geoip-code": code,
			}
			if len(ov.DNSFallbackFilterIPCIDR) > 0 {
				ff["ipcidr"] = append([]string{}, ov.DNSFallbackFilterIPCIDR...)
			}
			if len(ov.DNSFallbackFilterDomain) > 0 {
				ff["domain"] = append([]string{}, ov.DNSFallbackFilterDomain...)
			}
			dnsMap["fallback-filter"] = ff
			dnsMap["fallback-lazy-query"] = ov.DNSFallbackLazyQuery
		}
		// Hosts 映射属于 DNS 覆写模板的一部分，同样受总开关控制：合并到配置文件的 hosts，同名覆盖
		if hosts, _, err := parseHostsLines(ov.Hosts); err == nil && len(hosts) > 0 {
			hm, ok := cfg["hosts"].(map[string]any)
			if !ok || hm == nil {
				hm = map[string]any{}
			}
			for k, v := range hosts {
				hm[k] = v
			}
			cfg["hosts"] = hm
		}
	}

	// Sniffer：开启时强制 enable=true；若配置中没有 sniff 段则补全默认端口
	if ov.SnifferEnable {
		ensureSnifferEnabled(cfg)
	}
}

// ensureSnifferEnabled 启用 sniffer 并在缺少 sniff 段时补全默认嗅探协议与端口。
// 供“覆写”的 Sniffer 开关与透明代理共用（透明代理基于域名的分流依赖嗅探）。
func ensureSnifferEnabled(cfg map[string]any) {
	sn, ok := cfg["sniffer"].(map[string]any)
	if !ok || sn == nil {
		sn = map[string]any{}
	}
	sn["enable"] = true
	if _, exists := sn["sniff"]; !exists {
		sn["sniff"] = map[string]any{
			"HTTP": map[string]any{"ports": []any{80, "8080-8880"}, "override-destination": true},
			"TLS":  map[string]any{"ports": []any{443, 8443}},
			"QUIC": map[string]any{"ports": []any{443, 8443}},
		}
	}
	cfg["sniffer"] = sn
}

// ---------- HTTP handlers ----------

func (a *App) handleGetOverwrite(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	ov := a.overwrite
	a.mu.RUnlock()
	writeJSON(w, http.StatusOK, ov)
}

func (a *App) handlePutOverwrite(w http.ResponseWriter, r *http.Request) {
	var in OverwriteConfig
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	norm, err := NormalizeOverwrite(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.Lock()
	prev := a.overwrite
	a.overwrite = norm
	if err := saveOverwrite(a.paths, norm); err != nil {
		a.overwrite = prev
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存覆写配置失败：%v", err)
		return
	}
	a.mu.Unlock()

	warnings := []string{}
	if a.core.Running() {
		if err := a.restartCore(); err != nil {
			warnings = append(warnings, "覆写配置已保存，但内核重启失败："+err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"overwrite": norm,
		"warnings":  warnings,
	})
}
