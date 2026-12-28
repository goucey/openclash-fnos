package app

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var debugIPv4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

// maskDebugIPv4 对调试日志中的 IPv4 地址做部分脱敏（保留前两段，回环地址保留）。
func maskDebugIPv4(s string) string {
	return debugIPv4Re.ReplaceAllStringFunc(s, func(ip string) string {
		if ip == "127.0.0.1" || strings.HasPrefix(ip, "127.") {
			return ip
		}
		parts := strings.Split(ip, ".")
		if len(parts) != 4 {
			return ip
		}
		return parts[0] + "." + parts[1] + ".*.*"
	})
}

// filterDebugProfile 过滤配置文件中的代理节点 / 订阅提供者与敏感字段，避免调试日志泄漏节点信息。
func filterDebugProfile(content string) string {
	var out []string
	skip := false
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(raw)
		if raw != "" && raw[0] != ' ' && raw[0] != '\t' && raw[0] != '-' {
			key := strings.TrimSpace(strings.SplitN(raw, ":", 2)[0])
			skip = key == "proxies" || key == "proxy-providers"
		}
		if skip {
			continue
		}
		lower := strings.ToLower(trimmed)
		for _, key := range []string{"secret:", "password:", "uuid:", "private-key:", "token:", "authorization:"} {
			if strings.HasPrefix(lower, key) {
				indent := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
				raw = indent + strings.TrimSpace(strings.SplitN(raw, ":", 2)[0]) + ": ***"
				break
			}
		}
		out = append(out, raw)
	}
	return strings.Join(out, "\n")
}

func readTrimmedFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "读取失败：" + err.Error()
	}
	return strings.TrimSpace(string(data))
}

func formatUptime(procUptime string) string {
	fields := strings.Fields(procUptime)
	if len(fields) == 0 {
		return "未知"
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "未知"
	}
	d := time.Duration(sec) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时 %d 分钟", days, hours, mins)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", hours, mins)
}

func formatMemInfo(procMeminfo string) string {
	get := func(key string) int64 {
		for _, line := range strings.Split(procMeminfo, "\n") {
			if strings.HasPrefix(line, key+":") {
				f := strings.Fields(strings.TrimPrefix(line, key+":"))
				if len(f) > 0 {
					n, _ := strconv.ParseInt(f[0], 10, 64)
					return n
				}
			}
		}
		return 0
	}
	total := get("MemTotal")
	avail := get("MemAvailable")
	if total <= 0 {
		return "未知"
	}
	return fmt.Sprintf("总计 %.1f MB，可用 %.1f MB", float64(total)/1024, float64(avail)/1024)
}

func (a *App) debugReport() string {
	now := time.Now()
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	coreStatus := a.core.Status()
	coreInfo := a.coreInfo()
	geo := a.geoInfo()
	sysProxy := a.systemProxyState()
	helperStatus, helperInstalled, helperErr := a.helperProbe()
	hostname, _ := os.Hostname()
	memInfo := readTrimmedFile("/proc/meminfo")
	uptimeText := formatUptime(readTrimmedFile("/proc/uptime"))
	kernel := readTrimmedFile("/proc/sys/kernel/osrelease")

	line("# OpenClash for fnOS 调试日志")
	line("")
	line("> 生成时间: %s", now.Format("2006-01-02 15:04:05"))
	line("> 应用版本: %s", a.version)
	line("> 隐私提示: 本日志已过滤代理节点 / 订阅提供者与密钥字段，并对 IPv4 地址做了部分脱敏；上传前仍请检查是否包含敏感信息。")
	line("")

	line("## 系统信息")
	line("")
	line("| 项目 | 值 |")
	line("|------|----|")
	line("| 主机名 | %s |", hostname)
	line("| 操作系统 | %s / %s |", runtime.GOOS, runtime.GOARCH)
	line("| CPU 核心数 | %d |", runtime.NumCPU())
	line("| 内核版本 | %s |", kernel)
	line("| 系统运行时间 | %s |", uptimeText)
	line("| 应用运行时间 | %s |", func() string {
		if a.startedAt.IsZero() {
			return "未知"
		}
		return time.Since(a.startedAt).Round(time.Second).String()
	}())
	line("| 内存 | %s |", formatMemInfo(memInfo))
	line("")

	line("## 应用路径与设置摘要")
	line("")
	line("| 项目 | 值 |")
	line("|------|----|")
	line("| 配置目录 | %s |", a.paths.ConfigDir)
	line("| 数据目录 | %s |", a.paths.DataDir)
	line("| 配置文件目录 | %s |", a.paths.ProfilesDir)
	line("| 日志目录 | %s |", a.paths.LogsDir)
	line("| 当前配置 | %s |", s.SelectedProfile)
	line("| 混合代理端口 | %d（启用：%v） |", s.MixedPort, s.MixedPortEnabled)
	line("| SOCKS5 代理端口 | %d（启用：%v） |", s.SocksPort, s.SocksPortEnabled)
	line("| HTTP(S) 代理端口 | %d（启用：%v） |", s.HTTPPort, s.HTTPPortEnabled)
	line("| 日志等级 | %s |", s.LogLevel)
	line("| 代理模式 | %s |", s.Mode)
	line("| 允许局域网连接 | %v |", s.AllowLan)
	line("| 全局 IPv6 | %v |", s.IPv6)
	line("| 统一延迟 | %v |", s.UnifiedDelay)
	line("| DNS 增强模式 | %s |", valueOrDash(s.DNSMode))
	line("| 界面主题 | %s |", s.UITheme)
	line("| Monaco 编辑器高亮 | %s |", s.EditorTheme)
	line("| Monaco 语法高亮主题 | %s |", s.EditorSyntaxTheme)
	line("| GEO 自动更新 | %v（周期 %d 小时，来源 %s） |", s.GeoAutoUpdate, s.GeoUpdateIntervalHours, geo.SourcePreset)
	line("| 内核更新来源 | %s %s |", s.CoreSource, strings.Join(normalizeCorePrefixes(s.CoreSourcePrefixes), ", "))
	line("| TUN 透明代理 | enable=%v stack=%s congestion=%s mtu=%d auto_route=%v auto_redirect=%v auto_detect=%v dns_hijack=%v strict_route=%v |",
		s.TunEnable, s.TunStack, valueOrDash(s.TunCongestionController), s.TunMTU, s.TunAutoRoute, s.TunAutoRedirect, s.TunAutoDetectInterface, s.TunDNSHijack, s.TunStrictRoute)
	line("| TUN 排除网段 | %s |", valueOrDash(strings.Join(s.TunBypassCIDRs, ", ")))
	line("| TProxy 透明代理 | enable=%v port=%d udp=%v |", s.TProxyEnable, s.TProxyPort, s.TProxyUDP)
	line("| TProxy 排除网段 | %s |", valueOrDash(strings.Join(s.TProxyBypassCIDRs, ", ")))
	line("| 系统代理 | enabled=%v auto_follow_port=%v files=%s |", sysProxy.Enabled, sysProxy.AutoFollowPort, strings.Join(sysProxy.Scope, ", "))
	line("")

	line("## 内核检查")
	line("")
	line("| 项目 | 值 |")
	line("|------|----|")
	line("| 运行状态 | %s |", boolLabel(coreStatus.Running, "运行中", "未运行"))
	if coreStatus.PID > 0 {
		line("| 进程 PID | %d |", coreStatus.PID)
	}
	line("| 内核来源 | %s |", coreInfo.Source)
	line("| 当前版本 | %s |", valueOrDash(coreInfo.Version))
	line("| 内置版本 | %s |", valueOrDash(coreInfo.BundledVersion))
	line("| 在线更新版本 | %s |", valueOrDash(coreInfo.ManagedVersion))
	line("| 当前内核路径 | %s |", coreInfo.ActivePath)
	line("| 内核文件存在 | %v |", fileExists(coreInfo.ActivePath))
	line("| 内核文件可执行 | %v |", fileExecutable(coreInfo.ActivePath))
	line("| 最近错误 | %s |", valueOrDash(coreStatus.LastError))
	line("| 内核更新来源 | %s %s |", coreInfo.UpdateSource, strings.Join(coreInfo.UpdatePrefixes, ", "))
	line("")

	line("## GEO 数据文件")
	line("")
	line("| 文件 | 状态 | 大小 | 修改时间 |")
	line("|------|------|------|----------|")
	for _, f := range geo.Files {
		size := "-"
		if f.Exists {
			size = fmt.Sprintf("%d B", f.Size)
		}
		mod := "-"
		if f.ModTime > 0 {
			mod = time.Unix(f.ModTime, 0).Format("2006-01-02 15:04:05")
		}
		line("| %s | %s | %s | %s |", f.Name, f.Source, size, mod)
	}
	line("")

	line("## 辅助组件 / TUN / 系统代理")
	line("")
	line("| 项目 | 值 |")
	line("|------|----|")
	line("| opencode-helper socket | %s |", a.helperSocketPath())
	line("| opencode-helper 状态 | installed=%v available=%v err=%s |", helperInstalled, helperErr == nil, valueOrDash(errorString(helperErr)))
	if helperErr == nil {
		line("| opencode-helper 版本 | %s |", valueOrDash(helperStatus.Version))
	}
	line("| /dev/net/tun | %s |", boolLabel(tunDeviceExists(), "存在", "不存在"))
	line("| TUN 内核路径 | %s |", strings.Join(a.tunCorePaths(), ", "))
	line("| 系统代理可用 | %v |", sysProxy.Available)
	line("| 系统代理检测结果 | enabled=%v mixed_port=%d no_proxy=%s |", sysProxy.Enabled, sysProxy.MixedPort, valueOrDash(sysProxy.NoProxy))
	line("| 系统代理 helper 错误 | %s |", valueOrDash(sysProxy.HelperError))
	line("")

	line("## 网络接口与 DNS")
	line("")
	if ifaces, err := net.Interfaces(); err == nil {
		line("```text")
		for _, iface := range ifaces {
			line("%s: flags=%s mtu=%d", iface.Name, iface.Flags.String(), iface.MTU)
			if addrs, aerr := iface.Addrs(); aerr == nil {
				for _, addr := range addrs {
					line("  %s", addr.String())
				}
			}
		}
		line("```")
	} else {
		line("- 读取网络接口失败：%v", err)
	}
	line("")
	line("### /etc/resolv.conf")
	line("")
	line("```text")
	line("%s", readTrimmedFile("/etc/resolv.conf"))
	line("```")
	line("")

	line("## 当前配置文件（已过滤 proxies / proxy-providers 与敏感字段）")
	line("")
	line("```yaml")
	if s.SelectedProfile != "" {
		profilePath := filepath.Join(a.paths.ProfilesDir, s.SelectedProfile)
		if data, err := os.ReadFile(profilePath); err == nil {
			line("%s", filterDebugProfile(string(data)))
		} else {
			line("# 读取失败：%v", err)
		}
	} else {
		line("# 未选择配置文件")
	}
	line("```")
	line("")

	logSection := func(title, path string, lines int) {
		line("## %s", title)
		line("")
		line("```text")
		data, err := tailFile(path, lines, 512<<10)
		if err != nil {
			line("# 读取失败：%v", err)
		} else if len(data) == 0 {
			line("（暂无日志）")
		} else {
			for _, l := range data {
				line("%s", l)
			}
		}
		line("```")
		line("")
	}
	logSection("最近内核日志（mihomo.log，最后 200 行）", a.coreLogPath(), 200)
	logSection("最近服务日志（server.log，最后 150 行）", a.serverLogPath(), 150)
	logSection("最近辅助组件日志（opencode-helper.log，最后 100 行）", filepath.Join(a.paths.LogsDir, "opencode-helper.log"), 100)

	return maskDebugIPv4(b.String())
}

func valueOrDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}

func boolLabel(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func fileExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

func (a *App) handleLogsDownload(w http.ResponseWriter, r *http.Request) {
	lines := 1000
	if v := r.URL.Query().Get("lines"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			lines = n
		}
	}
	if lines < 50 {
		lines = 50
	}
	if lines > 5000 {
		lines = 5000
	}
	now := time.Now()
	var b strings.Builder
	fmt.Fprintf(&b, "OpenClash for fnOS 日志\n生成时间: %s\n应用版本: %s\n\n", now.Format("2006-01-02 15:04:05"), a.version)
	appendLog := func(title, path string, maxLines int) {
		fmt.Fprintf(&b, "==================== %s ====================\n", title)
		data, err := tailFile(path, maxLines, 1024<<10)
		if err != nil {
			fmt.Fprintf(&b, "# 读取失败：%v\n", err)
		} else if len(data) == 0 {
			b.WriteString("（暂无日志）\n")
		} else {
			b.WriteString(strings.Join(data, "\n") + "\n")
		}
		b.WriteString("\n")
	}
	appendLog("内核日志（mihomo.log）", a.coreLogPath(), lines)
	appendLog("服务日志（server.log）", a.serverLogPath(), lines)
	helperLog := filepath.Join(a.paths.LogsDir, "opencode-helper.log")
	if st, err := os.Stat(helperLog); err == nil && !st.IsDir() && st.Size() > 0 {
		helperLines := lines
		if helperLines > 500 {
			helperLines = 500
		}
		appendLog("辅助组件日志（opencode-helper.log）", helperLog, helperLines)
	}
	filename := "openclash-logs-" + now.Format("20060102-150405") + ".log"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func (a *App) handleLogsDebug(w http.ResponseWriter, r *http.Request) {
	content := a.debugReport()
	now := time.Now()
	if err := os.MkdirAll(a.paths.LogsDir, 0o755); err == nil {
		_ = atomicWriteFile(filepath.Join(a.paths.LogsDir, "openclash-debug.log"), []byte(content), 0o644)
	}
	filename := "openclash-debug-" + now.Format("20060102-150405") + ".md"
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"filename":     filename,
		"log_name":     "openclash-debug.log",
		"generated_at": now.Format(time.RFC3339),
		"size":         len(content),
		"content":      content,
	})
}
