package app

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
)

var (
	sysInfoOnce  sync.Once
	sysVersion   string
	sysArchLabel string
	versionNumRe = regexp.MustCompile(`\d+(?:\.\d+)+`)
	// fnOS 版本号形如 1.2.1202 / 1.1.3100，至少包含 3 段数字（避免误匹配 Debian 的 12.10）
	fnosVersionRe = regexp.MustCompile(`\d+\.\d+\.\d+(?:\.\d+)?`)
)

// versionText 从文本中提取版本号（如 1.2.1202）；无版本号时返回空。
func versionText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if m := versionNumRe.FindString(text); m != "" {
		return m
	}
	first := strings.TrimSpace(strings.Split(text, "\n")[0])
	for _, r := range first {
		if r >= '0' && r <= '9' {
			return first
		}
	}
	return ""
}

func readFirstLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return ""
	}
	return strings.TrimSpace(strings.Split(text, "\n")[0])
}

func parseOSRelease(content string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), "\"")
		}
	}
	return fields
}

// osReleaseFnOSVersion 从 /etc/os-release 中识别 fnOS 版本号；非 fnOS 系统返回空。
func osReleaseFnOSVersion(content string) string {
	fields := parseOSRelease(content)
	ident := strings.ToLower(strings.Join([]string{
		fields["ID"], fields["NAME"], fields["PRETTY_NAME"], fields["ID_LIKE"], fields["VERSION"],
	}, " "))
	if !strings.Contains(ident, "fnos") && !strings.Contains(ident, "trim") {
		return ""
	}
	for _, key := range []string{"VERSION_ID", "VERSION", "PRETTY_NAME"} {
		if v := versionText(fields[key]); v != "" {
			return v
		}
	}
	return ""
}

// scanVersionFiles 在指定目录浅层扫描文件名含 fnos / trim / version / release 的小文件，提取 fnOS 风格版本号。
func scanVersionFiles(roots []string) string {
	var found []string
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		baseDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := strings.ToLower(d.Name())
				if name == "bin" || name == "sbin" || name == "lib" || name == "lib64" || name == "logs" || name == "log" || name == "cache" || name == "node_modules" {
					return filepath.SkipDir
				}
				if strings.Count(filepath.Clean(path), string(os.PathSeparator))-baseDepth >= 2 {
					return filepath.SkipDir
				}
				return nil
			}
			low := strings.ToLower(d.Name())
			if !strings.Contains(low, "fnos") && !strings.Contains(low, "trim") && !strings.Contains(low, "version") && !strings.Contains(low, "release") {
				return nil
			}
			if strings.HasSuffix(low, ".so") || strings.HasSuffix(low, ".db") || strings.HasSuffix(low, ".log") {
				return nil
			}
			// os-release / lsb-release / debian_version 可能是 Debian 系发行版信息（如 Ubuntu 20.04.6），不作为 fnOS 版本来源
			if low == "os-release" || low == "lsb-release" || low == "debian_version" {
				return nil
			}
			fi, err := d.Info()
			if err != nil || fi.Size() > 256<<10 {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return nil
			}
			data, _ := io.ReadAll(io.LimitReader(f, 256<<10))
			_ = f.Close()
			if v := fnosVersionRe.FindString(string(data)); v != "" {
				priority := 2
				if strings.Contains(low, "fnos") {
					priority = 0
				} else if strings.Contains(low, "trim") {
					priority = 1
				}
				found = append(found, string(rune('0'+priority))+v)
			}
			return nil
		})
	}
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	return found[0][1:]
}

// detectSystemVersion 读取系统版本号：优先读取 fnOS / trim 版本文件与目录扫描，其次 /etc/os-release。
func detectSystemVersion() string {
	candidates := []string{
		"/etc/fnos-version",
		"/etc/fnos_version",
		"/etc/fnos/version",
		"/etc/fnos-release",
		"/etc/trim-version",
		"/etc/trim_version",
		"/etc/trim/version",
		"/etc/trim/release",
		"/usr/trim/etc/fnos-version",
		"/usr/trim/etc/trim-version",
		"/usr/trim/etc/trim_version",
		"/usr/trim/etc/version",
		"/usr/trim/version",
		"/var/trim/version",
		"/var/lib/trim/version",
		"/etc/version",
	}
	for _, p := range candidates {
		raw := readFirstLine(p)
		if v := versionText(raw); v != "" {
			// 含 3 段以上数字时视为 fnOS 版本号；仅版本文件（非 /etc/version）兼容 2 段
			if fnosVersionRe.MatchString(raw) || p != "/etc/version" {
				return v
			}
		}
	}
	if v := scanVersionFiles([]string{"/etc", "/usr/trim", "/usr/trim/etc", "/var/trim", "/var/lib/trim"}); v != "" {
		return v
	}
	for _, pattern := range []string{
		"/etc/*fnos*version*",
		"/etc/*trim*version*",
		"/usr/trim/etc/*fnos*",
		"/usr/trim/etc/*version*",
		"/usr/trim/*version*",
	} {
		matches, _ := filepath.Glob(pattern)
		sort.Strings(matches)
		for _, p := range matches {
			info, err := os.Stat(p)
			if err != nil || info.IsDir() {
				continue
			}
			if v := versionText(readFirstLine(p)); v != "" {
				return v
			}
		}
	}
	for _, key := range []string{"FNOS_VERSION", "TRIM_VERSION", "FNOS_SYSTEM_VERSION"} {
		if v := versionText(os.Getenv(key)); v != "" {
			return v
		}
	}
	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		content := string(data)
		if v := osReleaseFnOSVersion(content); v != "" {
			return v
		}
		fields := parseOSRelease(content)
		if v := fields["VERSION_ID"]; v != "" {
			if num := versionNumRe.FindString(v); num != "" {
				return num
			}
			return strings.TrimSpace(v)
		}
		if pretty := fields["PRETTY_NAME"]; pretty != "" {
			if num := versionNumRe.FindString(pretty); num != "" {
				return num
			}
		}
	}
	return runtime.GOOS
}

// detectArchLabel 将 Go 架构名映射为界面展示用的简写（x86 / arm）。
func detectArchLabel(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86"
	case "arm64":
		return "arm"
	default:
		return goarch
	}
}

// systemInfo 返回缓存的系统版本与架构展示文案。
func systemInfo() (string, string) {
	sysInfoOnce.Do(func() {
		sysVersion = detectSystemVersion()
		sysArchLabel = detectArchLabel(runtime.GOARCH)
	})
	return sysVersion, sysArchLabel
}
