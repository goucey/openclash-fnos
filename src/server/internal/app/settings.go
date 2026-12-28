package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Settings 是保存在 {ConfigDir}/settings.json 的应用设置。
// Secret 不会通过 API 返回：面板与控制 API 的鉴权由后端反代统一注入。
type Settings struct {
	MixedPort        int    `json:"mixed_port"`
	MixedPortEnabled bool   `json:"mixed_port_enabled"`
	SocksPort        int    `json:"socks_port"`
	SocksPortEnabled bool   `json:"socks_port_enabled"`
	HTTPPort         int    `json:"http_port"`
	HTTPPortEnabled  bool   `json:"http_port_enabled"`
	DNSPort          int    `json:"dns_port"`
	AllowLan         bool   `json:"allow_lan"`
	Mode             string `json:"mode"`
	LogLevel         string `json:"log_level"`
	DNSMode          string `json:"dns_mode"`
	IPv6             bool   `json:"ipv6"`
	UnifiedDelay     bool   `json:"unified_delay"`
	SelectedProfile  string `json:"selected_profile"`
	Secret           string `json:"secret,omitempty"`

	// TUN 透明代理（本地可选 helper 增强，默认关闭）
	TunEnable               bool     `json:"tun_enable"`
	TunStack                string   `json:"tun_stack"`
	TunCongestionController string   `json:"tun_congestion_controller"`
	TunMTU                  int      `json:"tun_mtu"`
	TunAutoRoute            bool     `json:"tun_auto_route"`
	TunAutoRedirect         bool     `json:"tun_auto_redirect"`
	TunAutoDetectInterface  bool     `json:"tun_auto_detect_interface"`
	TunDNSHijack            bool     `json:"tun_dns_hijack"`
	TunStrictRoute          bool     `json:"tun_strict_route"`
	TunBypassCIDRs          []string `json:"tun_bypass_cidrs"`

	// TProxy 透明代理（nftables + 策略路由，与 TUN 互斥）
	TProxyEnable      bool     `json:"tproxy_enable"`
	TProxyPort        int      `json:"tproxy_port"`
	TProxyUDP         bool     `json:"tproxy_udp"`
	TProxyBypassCIDRs []string `json:"tproxy_bypass_cidrs"`

	// 系统代理环境变量
	SysProxyAutoFollowPort bool     `json:"sysproxy_auto_follow_port"`
	SysProxyFiles          []string `json:"sysproxy_files"`

	// GEO 数据自动更新与下载来源
	GeoAutoUpdate          bool              `json:"geo_auto_update"`
	GeoUpdateIntervalHours int               `json:"geo_update_interval_hours"`
	GeoSource              string            `json:"geo_source"`      // verge / github / custom
	GeoSourceURLs          map[string]string `json:"geo_source_urls"` // 自定义时每个文件的下载地址

	// 内核在线更新来源 / 多线路模式
	CoreSource         string   `json:"core_source"`          // auto / github / custom
	CoreSourcePrefixes []string `json:"core_source_prefixes"` // 自定义线路前缀（拼接到 GitHub 原始地址前）

	// 界面亮暗主题与 Monaco 编辑器高亮配色
	UITheme           string `json:"ui_theme"`            // system / light / dark
	EditorTheme       string `json:"editor_theme"`        // auto / light / dark / contrast
	EditorSyntaxTheme string `json:"editor_syntax_theme"` // auto / github-dark / one-dark / monokai / dracula / solarized-light
	MenuIconOnly      bool   `json:"menu_icon_only"`      // 左侧菜单仅显示图标模式
}

// SettingsUpdate 是 PUT /api/settings 的入参，指针字段用于区分“未提供”。
type SettingsUpdate struct {
	MixedPort         *int    `json:"mixed_port"`
	MixedPortEnabled  *bool   `json:"mixed_port_enabled"`
	SocksPort         *int    `json:"socks_port"`
	SocksPortEnabled  *bool   `json:"socks_port_enabled"`
	HTTPPort          *int    `json:"http_port"`
	HTTPPortEnabled   *bool   `json:"http_port_enabled"`
	DNSPort           *int    `json:"dns_port"`
	AllowLan          *bool   `json:"allow_lan"`
	Mode              *string `json:"mode"`
	LogLevel          *string `json:"log_level"`
	DNSMode           *string `json:"dns_mode"`
	IPv6              *bool   `json:"ipv6"`
	UnifiedDelay      *bool   `json:"unified_delay"`
	UITheme           *string `json:"ui_theme"`
	EditorTheme       *string `json:"editor_theme"`
	EditorSyntaxTheme *string `json:"editor_syntax_theme"`
	MenuIconOnly      *bool   `json:"menu_icon_only"`
}

var defaultSystemProxyPaths = []string{"/etc/environment", "/etc/profile", "/etc/bash.bashrc"}

const (
	maxPort = 65535
	minPort = 1
)

// DefaultSettings 返回默认设置（随机密钥）。
func DefaultSettings() Settings {
	return Settings{
		MixedPort:               7890,
		MixedPortEnabled:        true,
		SocksPort:               7898,
		SocksPortEnabled:        false,
		HTTPPort:                7899,
		HTTPPortEnabled:         false,
		DNSPort:                 1053,
		AllowLan:                false,
		Mode:                    "rule",
		LogLevel:                "info",
		DNSMode:                 "",
		SelectedProfile:         "config.yaml",
		Secret:                  randomHex(24),
		TunEnable:               false,
		TunStack:                "mixed",
		TunCongestionController: "",
		TunMTU:                  1500,
		TunAutoRoute:            true,
		TunAutoRedirect:         false,
		TunAutoDetectInterface:  true,
		TunDNSHijack:            true,
		TunStrictRoute:          false,
		TunBypassCIDRs:          []string{},
		TProxyEnable:            false,
		TProxyPort:              7895,
		TProxyUDP:               true,
		TProxyBypassCIDRs:       []string{},
		SysProxyAutoFollowPort:  true,
		SysProxyFiles:           append([]string{}, defaultSystemProxyPaths...),
		GeoAutoUpdate:           false,
		GeoUpdateIntervalHours:  24,
		GeoSource:               geoSourceVerge,
		GeoSourceURLs:           map[string]string{},
		CoreSource:              coreSourceAuto,
		CoreSourcePrefixes:      []string{},
		UITheme:                 "system",
		EditorTheme:             "auto",
		EditorSyntaxTheme:       "auto",
	}
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败时退回时间相关的伪随机风险很高，但几乎不会发生
		panic("无法生成随机密钥: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

// Public 返回给前端的设置副本（不含密钥）。
func (s Settings) Public() Settings {
	s.Secret = ""
	return s
}

func validPort(p int) bool {
	return p >= minPort && p <= maxPort
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var (
	validModes     = []string{"rule", "global", "direct"}
	validLogLevels = []string{"debug", "info", "warning", "error", "silent"}
	validDNSModes  = []string{"", "fake-ip", "redir-host"}
)

// ValidateSettings 校验设置的合法性。
// proxyPortEntry 描述一个代理监听端口及其启用开关。
type proxyPortEntry struct {
	Name    string
	Port    int
	Enabled bool
}

func enabledProxyPorts(s Settings) []proxyPortEntry {
	all := []proxyPortEntry{
		{Name: "混合代理端口", Port: s.MixedPort, Enabled: s.MixedPortEnabled},
		{Name: "SOCKS5 代理端口", Port: s.SocksPort, Enabled: s.SocksPortEnabled},
		{Name: "HTTP(S) 代理端口", Port: s.HTTPPort, Enabled: s.HTTPPortEnabled},
	}
	out := make([]proxyPortEntry, 0, len(all))
	for _, p := range all {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out
}

func ValidateSettings(s Settings) error {
	if !validPort(s.MixedPort) {
		return fmt.Errorf("混合代理端口必须在 %d-%d 之间", minPort, maxPort)
	}
	if !validPort(s.SocksPort) {
		return fmt.Errorf("SOCKS5 代理端口必须在 %d-%d 之间", minPort, maxPort)
	}
	if !validPort(s.HTTPPort) {
		return fmt.Errorf("HTTP(S) 代理端口必须在 %d-%d 之间", minPort, maxPort)
	}
	if !validPort(s.DNSPort) {
		return fmt.Errorf("DNS 端口必须在 %d-%d 之间", minPort, maxPort)
	}
	seenPorts := map[int]string{}
	for _, p := range enabledProxyPorts(s) {
		if p.Port == s.DNSPort {
			if p.Name == "混合代理端口" {
				return fmt.Errorf("代理端口与 DNS 端口不能相同")
			}
			return fmt.Errorf("%s与 DNS 端口不能相同", p.Name)
		}
		if other, exists := seenPorts[p.Port]; exists {
			return fmt.Errorf("%s与 %s 不能相同", p.Name, other)
		}
		seenPorts[p.Port] = p.Name
	}
	if !containsString(validModes, s.Mode) {
		return fmt.Errorf("代理模式仅支持 rule / global / direct")
	}
	if !containsString(validLogLevels, s.LogLevel) {
		return fmt.Errorf("日志等级仅支持 debug / info / warning / error / silent")
	}
	if !containsString(validDNSModes, s.DNSMode) {
		return fmt.Errorf("DNS 增强模式仅支持 fake-ip / redir-host 或跟随配置")
	}
	if s.SelectedProfile != "" && !ValidProfileName(s.SelectedProfile) {
		return fmt.Errorf("当前配置文件名不合法")
	}
	if err := validateTunSettings(s); err != nil {
		return err
	}
	if err := validateTProxySettings(s); err != nil {
		return err
	}
	if len(s.SysProxyFiles) == 0 {
		return fmt.Errorf("系统代理应用范围至少选择一项")
	}
	seenSysFiles := map[string]bool{}
	for _, f := range s.SysProxyFiles {
		if !containsString(defaultSystemProxyPaths, f) {
			return fmt.Errorf("系统代理应用范围不支持：%s", f)
		}
		if seenSysFiles[f] {
			return fmt.Errorf("系统代理应用范围重复：%s", f)
		}
		seenSysFiles[f] = true
	}
	if s.GeoUpdateIntervalHours != 6 && s.GeoUpdateIntervalHours != 12 && s.GeoUpdateIntervalHours != 24 && s.GeoUpdateIntervalHours != 48 && s.GeoUpdateIntervalHours != 72 {
		return fmt.Errorf("GEO 自动更新周期仅支持 6 / 12 / 24 / 48 / 72 小时")
	}
	if s.GeoSource != geoSourceVerge && s.GeoSource != geoSourceGitHub && s.GeoSource != geoSourceCustom {
		return fmt.Errorf("GEO 更新来源仅支持 verge / github / custom")
	}
	if s.GeoSource == geoSourceCustom {
		for _, spec := range geoAssetSpecs {
			raw := strings.TrimSpace(s.GeoSourceURLs[spec.Name])
			if raw == "" {
				return fmt.Errorf("自定义 GEO 来源缺少 %s 的下载地址", spec.Name)
			}
			if err := validateGeoURL(raw); err != nil {
				return fmt.Errorf("%s 下载地址无效：%v", spec.Name, err)
			}
		}
	}
	if s.CoreSource != coreSourceAuto && s.CoreSource != coreSourceGitHub && s.CoreSource != coreSourceCustom {
		return fmt.Errorf("内核更新来源仅支持 auto / github / custom")
	}
	if s.CoreSource == coreSourceCustom {
		prefixes := normalizeCorePrefixes(s.CoreSourcePrefixes)
		if len(prefixes) == 0 {
			return fmt.Errorf("自定义内核更新线路至少填写一个线路前缀")
		}
		for _, p := range prefixes {
			if err := validateGeoURL(p); err != nil {
				return fmt.Errorf("内核线路前缀无效（%s）：%v", p, err)
			}
		}
	}
	if s.UITheme != "system" && s.UITheme != "light" && s.UITheme != "dark" {
		return fmt.Errorf("界面主题仅支持 system / light / dark")
	}
	if s.EditorTheme != "auto" && s.EditorTheme != "light" && s.EditorTheme != "dark" && s.EditorTheme != "contrast" {
		return fmt.Errorf("Monaco 编辑器高亮仅支持 auto / light / dark / contrast")
	}
	if !containsString([]string{"auto", "github-dark", "one-dark", "monokai", "dracula", "solarized-light"}, s.EditorSyntaxTheme) {
		return fmt.Errorf("Monaco 语法高亮主题仅支持 auto / github-dark / one-dark / monokai / dracula / solarized-light")
	}
	return nil
}

// ApplySettingsUpdate 将更新合并到现有设置，并返回新设置。
func ApplySettingsUpdate(cur Settings, up SettingsUpdate) (Settings, error) {
	next := cur
	if up.MixedPort != nil {
		next.MixedPort = *up.MixedPort
	}
	if up.MixedPortEnabled != nil {
		next.MixedPortEnabled = *up.MixedPortEnabled
	}
	if up.SocksPort != nil {
		next.SocksPort = *up.SocksPort
	}
	if up.SocksPortEnabled != nil {
		next.SocksPortEnabled = *up.SocksPortEnabled
	}
	if up.HTTPPort != nil {
		next.HTTPPort = *up.HTTPPort
	}
	if up.HTTPPortEnabled != nil {
		next.HTTPPortEnabled = *up.HTTPPortEnabled
	}
	if up.DNSPort != nil {
		next.DNSPort = *up.DNSPort
	}
	if up.AllowLan != nil {
		next.AllowLan = *up.AllowLan
	}
	if up.Mode != nil {
		next.Mode = strings.TrimSpace(*up.Mode)
	}
	if up.LogLevel != nil {
		next.LogLevel = strings.TrimSpace(*up.LogLevel)
	}
	if up.DNSMode != nil {
		next.DNSMode = strings.TrimSpace(*up.DNSMode)
	}
	if up.IPv6 != nil {
		next.IPv6 = *up.IPv6
	}
	if up.UnifiedDelay != nil {
		next.UnifiedDelay = *up.UnifiedDelay
	}
	if up.UITheme != nil {
		next.UITheme = strings.TrimSpace(*up.UITheme)
	}
	if up.EditorTheme != nil {
		next.EditorTheme = strings.TrimSpace(*up.EditorTheme)
	}
	if up.EditorSyntaxTheme != nil {
		next.EditorSyntaxTheme = strings.TrimSpace(*up.EditorSyntaxTheme)
	}
	if up.MenuIconOnly != nil {
		next.MenuIconOnly = *up.MenuIconOnly
	}
	if next.Secret == "" {
		next.Secret = randomHex(24)
	}
	if err := ValidateSettings(next); err != nil {
		return cur, err
	}
	return next, nil
}

func settingsPath(p Paths) string      { return filepath.Join(p.ConfigDir, "settings.json") }
func subscriptionsPath(p Paths) string { return filepath.Join(p.ConfigDir, "subscriptions.json") }

// RuntimeSettingsChanged 判断两套设置之间是否存在需要重启内核才能生效的差异。
// 代理模式（Mode）可通过 mihomo 的 PATCH /configs 热切换，因此不在重启条件内；
// 当前配置等非运行字段的变化也不会触发内核重启。
func RuntimeSettingsChanged(a, b Settings) bool {
	return a.MixedPort != b.MixedPort ||
		a.MixedPortEnabled != b.MixedPortEnabled ||
		a.SocksPort != b.SocksPort ||
		a.SocksPortEnabled != b.SocksPortEnabled ||
		a.HTTPPort != b.HTTPPort ||
		a.HTTPPortEnabled != b.HTTPPortEnabled ||
		a.DNSPort != b.DNSPort ||
		a.AllowLan != b.AllowLan ||
		a.LogLevel != b.LogLevel ||
		a.DNSMode != b.DNSMode ||
		a.IPv6 != b.IPv6 ||
		a.UnifiedDelay != b.UnifiedDelay ||
		a.Secret != b.Secret ||
		a.TunEnable != b.TunEnable ||
		a.TunStack != b.TunStack ||
		a.TunCongestionController != b.TunCongestionController ||
		a.TunMTU != b.TunMTU ||
		a.TunAutoRoute != b.TunAutoRoute ||
		a.TunAutoRedirect != b.TunAutoRedirect ||
		a.TunAutoDetectInterface != b.TunAutoDetectInterface ||
		a.TunDNSHijack != b.TunDNSHijack ||
		a.TunStrictRoute != b.TunStrictRoute ||
		strings.Join(a.TunBypassCIDRs, ",") != strings.Join(b.TunBypassCIDRs, ",") ||
		a.TProxyEnable != b.TProxyEnable ||
		a.TProxyPort != b.TProxyPort ||
		a.TProxyUDP != b.TProxyUDP ||
		strings.Join(a.TProxyBypassCIDRs, ",") != strings.Join(b.TProxyBypassCIDRs, ",")
}

// loadSettings 读取设置文件；不存在时返回默认设置与 exists=false。
func loadSettings(p Paths) (Settings, bool, error) {
	data, err := os.ReadFile(settingsPath(p))
	if os.IsNotExist(err) {
		return DefaultSettings(), false, nil
	}
	if err != nil {
		return Settings{}, false, err
	}
	s := DefaultSettings()
	s.Secret = ""
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, true, fmt.Errorf("settings.json 解析失败: %w", err)
	}
	if s.Secret == "" {
		s.Secret = randomHex(24)
	}
	// 兼容旧版本字段缺失：用零值字段逐项回落到默认值
	def := DefaultSettings()
	if s.MixedPort == 0 {
		s.MixedPort = def.MixedPort
	}
	if s.DNSPort == 0 {
		s.DNSPort = def.DNSPort
	}
	if s.Mode == "" {
		s.Mode = def.Mode
	}
	if s.LogLevel == "" {
		s.LogLevel = def.LogLevel
	}
	if s.TunStack == "" {
		s.TunStack = def.TunStack
	}
	if s.TunBypassCIDRs == nil {
		s.TunBypassCIDRs = []string{}
	}
	if s.TunMTU <= 0 {
		s.TunMTU = def.TunMTU
	}
	if s.TProxyPort <= 0 {
		s.TProxyPort = def.TProxyPort
	}
	if s.TProxyBypassCIDRs == nil {
		s.TProxyBypassCIDRs = []string{}
	}
	if len(s.SysProxyFiles) == 0 {
		s.SysProxyFiles = append([]string{}, def.SysProxyFiles...)
	}
	if s.GeoUpdateIntervalHours == 0 {
		s.GeoUpdateIntervalHours = def.GeoUpdateIntervalHours
	}
	if s.GeoSource == "" {
		s.GeoSource = def.GeoSource
	}
	if s.GeoSourceURLs == nil {
		s.GeoSourceURLs = map[string]string{}
	}
	if s.CoreSource == "" {
		s.CoreSource = def.CoreSource
	}
	if s.CoreSourcePrefixes == nil {
		s.CoreSourcePrefixes = []string{}
	}
	if s.UITheme == "" {
		s.UITheme = def.UITheme
	}
	if s.EditorTheme == "" {
		s.EditorTheme = def.EditorTheme
	}
	if s.EditorSyntaxTheme == "" {
		s.EditorSyntaxTheme = def.EditorSyntaxTheme
	}
	return s, true, nil
}

func saveSettings(p Paths, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWriteFile(settingsPath(p), data, 0o600)
}

// atomicWriteFile 写入同目录临时文件后重命名，避免半截文件。
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	// 共享目录可能由 Windows ACL 控制权限，chmod 失败不视为致命错误
	_ = tmp.Chmod(perm)
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
