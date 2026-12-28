package tunhelper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// 系统代理通过受管块写入以下文件（/etc/environment 供 PAM 会话读取，两个 shell 文件供交互登录 / 新 shell 读取）。
var DefaultSystemProxyPaths = []string{"/etc/environment", "/etc/profile", "/etc/bash.bashrc"}

const (
	managedProxyStart = "# >>> openclash-fnos system proxy >>>"
	managedProxyEnd   = "# <<< openclash-fnos system proxy <<<"
	// DefaultNoProxy 是系统代理默认 bypass 列表（本机与常见私有网段）。
	DefaultNoProxy = "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
)

var noProxyRe = regexp.MustCompile(`^[A-Za-z0-9._,:/@*<>\[\]-]+$`)
var proxyPortRe = regexp.MustCompile(`http_proxy="http://127\.0\.0\.1:(\d+)"`)
var noProxyLineRe = regexp.MustCompile(`no_proxy="([^"]*)"`)
var envProxyLineRe = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s#]+))`)

var proxyEnvKeys = map[string]bool{"http_proxy": true, "https_proxy": true, "all_proxy": true, "no_proxy": true}

// SystemProxyParams 是设置 / 更新系统代理环境变量的参数。
type SystemProxyParams struct {
	Enable    bool     `json:"enable"`
	MixedPort int      `json:"mixed_port"`
	NoProxy   string   `json:"no_proxy"`
	Files     []string `json:"files,omitempty"`
}

// SystemProxyEntry 是文件中检测到的代理环境变量记录。
type SystemProxyEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Line  int    `json:"line"`
}

// SystemProxyState 是系统代理环境变量当前状态。
type SystemProxyState struct {
	Enabled   bool                          `json:"enabled"`
	MixedPort int                           `json:"mixed_port,omitempty"`
	NoProxy   string                        `json:"no_proxy,omitempty"`
	ProxyURL  string                        `json:"proxy_url,omitempty"`
	Files     []string                      `json:"files"`
	Present   map[string]bool               `json:"present"`
	Entries   map[string][]SystemProxyEntry `json:"entries,omitempty"`
}

// NormalizeNoProxy 校验并规范化 no_proxy 列表，防止写入 shell 文件时被注入。
func NormalizeNoProxy(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return DefaultNoProxy, nil
	}
	if len(v) > 1000 {
		return "", errors.New("no_proxy 过长（最多 1000 字符）")
	}
	if !noProxyRe.MatchString(v) {
		return "", errors.New("no_proxy 包含不允许的字符（仅允许字母、数字及 . , _ : / @ * < > [ ] -）")
	}
	return v, nil
}

// buildProxyBlock 生成受管块；shell 文件使用 export，/etc/environment 不使用。
func buildProxyBlock(path string, port int, noProxy string, enable bool) string {
	if !enable {
		return ""
	}
	proxyURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	allURL := fmt.Sprintf("socks5h://127.0.0.1:%d", port)
	var b strings.Builder
	b.WriteString(managedProxyStart + "\n")
	if strings.HasSuffix(path, "/environment") {
		fmt.Fprintf(&b, "http_proxy=\"%s\"\nHTTP_PROXY=\"%s\"\nhttps_proxy=\"%s\"\nHTTPS_PROXY=\"%s\"\nall_proxy=\"%s\"\nALL_PROXY=\"%s\"\nno_proxy=\"%s\"\nNO_PROXY=\"%s\"\n", proxyURL, proxyURL, proxyURL, proxyURL, allURL, allURL, noProxy, noProxy)
	} else {
		fmt.Fprintf(&b, "export http_proxy=\"%s\"\nexport HTTP_PROXY=\"%s\"\nexport https_proxy=\"%s\"\nexport HTTPS_PROXY=\"%s\"\nexport all_proxy=\"%s\"\nexport ALL_PROXY=\"%s\"\nexport no_proxy=\"%s\"\nexport NO_PROXY=\"%s\"\n", proxyURL, proxyURL, proxyURL, proxyURL, allURL, allURL, noProxy, noProxy)
	}
	b.WriteString(managedProxyEnd + "\n")
	return b.String()
}

// removeManagedProxyBlock 只移除本应用受管块，保留文件其余内容。
func removeManagedProxyBlock(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	inBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == managedProxyStart {
			inBlock = true
			continue
		}
		if inBlock {
			if trimmed == managedProxyEnd {
				inBlock = false
			}
			continue
		}
		out = append(out, line)
	}
	res := strings.Join(out, "\n")
	res = strings.TrimRight(res, "\n")
	if res != "" {
		res += "\n"
	}
	return res
}

type proxyFileSnapshot struct {
	path    string
	existed bool
	data    []byte
	mode    os.FileMode
	uid     int
	gid     int
}

func writeFileAtomicPreserve(path string, data []byte, mode os.FileMode, uid, gid int) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".openclash-proxy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	_ = tmp.Chown(uid, gid)
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// applySystemProxyTo 把受管块写入 / 移除到指定文件列表；任一步失败回滚已写文件。
func applySystemProxyTo(paths []string, params SystemProxyParams) (SystemProxyState, error) {
	noProxy, err := NormalizeNoProxy(params.NoProxy)
	if err != nil {
		return SystemProxyState{}, err
	}
	if params.Enable {
		if params.MixedPort < 1 || params.MixedPort > 65535 {
			return SystemProxyState{}, fmt.Errorf("代理端口必须在 1-65535 之间")
		}
	}
	type writePlan struct {
		snap proxyFileSnapshot
		next []byte
	}
	selectedFiles := map[string]bool{}
	for _, f := range params.Files {
		selectedFiles[f] = true
	}
	plans := make([]writePlan, 0, len(paths))
	for _, path := range paths {
		snap := proxyFileSnapshot{path: path, mode: 0o644}
		if fi, statErr := os.Lstat(path); statErr == nil {
			if !fi.Mode().IsRegular() {
				return SystemProxyState{}, fmt.Errorf("%s 不是普通文件，拒绝修改", path)
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return SystemProxyState{}, readErr
			}
			snap.existed = true
			snap.data = data
			snap.mode = fi.Mode().Perm()
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				snap.uid = int(st.Uid)
				snap.gid = int(st.Gid)
			}
		} else if !os.IsNotExist(statErr) {
			return SystemProxyState{}, statErr
		}
		base := removeManagedProxyBlock(string(snap.data))
		enableForPath := params.Enable
		if len(selectedFiles) > 0 {
			enableForPath = params.Enable && selectedFiles[path]
		}
		block := buildProxyBlock(path, params.MixedPort, noProxy, enableForPath)
		next := base
		if block != "" {
			next = base + block
		}
		if next == string(snap.data) {
			continue
		}
		plans = append(plans, writePlan{snap: snap, next: []byte(next)})
	}

	written := make([]proxyFileSnapshot, 0, len(plans))
	rollback := func() {
		for i := len(written) - 1; i >= 0; i-- {
			w := written[i]
			if !w.existed {
				_ = os.Remove(w.path)
				continue
			}
			_ = writeFileAtomicPreserve(w.path, w.data, w.mode, w.uid, w.gid)
		}
	}
	for _, p := range plans {
		if err := writeFileAtomicPreserve(p.snap.path, p.next, p.snap.mode, p.snap.uid, p.snap.gid); err != nil {
			rollback()
			return SystemProxyState{}, fmt.Errorf("写入 %s 失败：%v", p.snap.path, err)
		}
		written = append(written, p.snap)
	}
	return readSystemProxyState(paths), nil
}

// ApplySystemProxy 设置 / 关闭系统代理环境变量（默认 /etc 下三份文件）。
func ApplySystemProxy(params SystemProxyParams) (SystemProxyState, error) {
	if params.Enable {
		for _, f := range params.Files {
			found := false
			for _, def := range DefaultSystemProxyPaths {
				if def == f {
					found = true
					break
				}
			}
			if !found {
				return SystemProxyState{}, fmt.Errorf("不支持的系统代理文件：%s", f)
			}
		}
	}
	return applySystemProxyTo(DefaultSystemProxyPaths, params)
}

// SystemProxyStatus 读取当前系统代理受管块状态。
func SystemProxyStatus() SystemProxyState {
	return readSystemProxyState(DefaultSystemProxyPaths)
}

// CleanupSystemProxy 移除所有受管块（卸载应用时调用）。
func CleanupSystemProxy() error {
	_, err := applySystemProxyTo(DefaultSystemProxyPaths, SystemProxyParams{Enable: false})
	return err
}

func readSystemProxyState(paths []string) SystemProxyState {
	st := SystemProxyState{Files: append([]string{}, paths...), Present: map[string]bool{}, Entries: map[string][]SystemProxyEntry{}}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			st.Present[path] = false
			continue
		}
		content := string(data)
		lines := strings.Split(content, "\n")
		for idx, line := range lines {
			m := envProxyLineRe.FindStringSubmatch(line)
			if len(m) == 0 {
				continue
			}
			if !proxyEnvKeys[strings.ToLower(m[1])] {
				continue
			}
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			st.Entries[path] = append(st.Entries[path], SystemProxyEntry{Key: m[1], Value: val, Line: idx + 1})
		}
		if !strings.Contains(content, managedProxyStart) {
			st.Present[path] = false
			continue
		}
		st.Present[path] = true
		// 仅解析受管块内部内容
		inBlock := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == managedProxyStart {
				inBlock = true
				continue
			}
			if inBlock {
				if trimmed == managedProxyEnd {
					inBlock = false
					continue
				}
				if m := proxyPortRe.FindStringSubmatch(trimmed); len(m) == 2 && st.MixedPort == 0 {
					if n, convErr := strconv.Atoi(m[1]); convErr == nil {
						st.MixedPort = n
					}
				}
				if m := noProxyLineRe.FindStringSubmatch(trimmed); len(m) == 2 && st.NoProxy == "" {
					st.NoProxy = m[1]
				}
			}
		}
	}
	for _, present := range st.Present {
		if present {
			st.Enabled = true
			break
		}
	}
	if st.Enabled && st.MixedPort > 0 {
		st.ProxyURL = fmt.Sprintf("http://127.0.0.1:%d", st.MixedPort)
	}
	if st.Enabled && st.NoProxy == "" {
		st.NoProxy = DefaultNoProxy
	}
	return st
}
