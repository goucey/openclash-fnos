package tunhelper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemProxyApplyUpdateCleanup(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "environment")
	profileFile := filepath.Join(dir, "profile")
	bashrcFile := filepath.Join(dir, "bash.bashrc")
	paths := []string{envFile, profileFile, bashrcFile}
	// 预置用户内容，验证只增删自己的受管块
	if err := os.WriteFile(envFile, []byte("PATH=/usr/bin\nLANG=zh_CN.UTF-8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profileFile, []byte("# user profile\nexport FOO=bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// bashrc 不存在：应被创建并写入受管块

	st, err := applySystemProxyTo(paths, SystemProxyParams{Enable: true, MixedPort: 7890, NoProxy: "localhost,127.0.0.1,10.0.0.0/8"})
	if err != nil {
		t.Fatalf("启用系统代理失败：%v", err)
	}
	if !st.Enabled || st.MixedPort != 7890 || st.NoProxy != "localhost,127.0.0.1,10.0.0.0/8" || st.ProxyURL != "http://127.0.0.1:7890" {
		t.Errorf("系统代理状态不正确：%+v", st)
	}
	for _, p := range paths {
		if !st.Present[p] {
			t.Errorf("状态应包含 %s 的受管块", p)
		}
	}
	envData, _ := os.ReadFile(envFile)
	envText := string(envData)
	if !strings.Contains(envText, "PATH=/usr/bin") || !strings.Contains(envText, "http_proxy=\"http://127.0.0.1:7890\"") || !strings.Contains(envText, "all_proxy=\"socks5h://127.0.0.1:7890\"") || !strings.Contains(envText, "ALL_PROXY=\"socks5h://127.0.0.1:7890\"") {
		t.Errorf("/etc/environment 内容不正确：%s", envText)
	}
	if len(st.Entries[envFile]) < 8 {
		t.Errorf("应解析到 environment 中的 8 个代理环境变量：%+v", st.Entries[envFile])
	}
	foundHTTP := false
	for _, e := range st.Entries[envFile] {
		if e.Key == "http_proxy" && e.Value == "http://127.0.0.1:7890" && e.Line > 0 {
			foundHTTP = true
		}
	}
	if !foundHTTP {
		t.Errorf("环境变量记录缺少 http_proxy 或行号：%+v", st.Entries[envFile])
	}
	if strings.Contains(envText, "export http_proxy") {
		t.Errorf("/etc/environment 不应使用 export：%s", envText)
	}
	profileData, _ := os.ReadFile(profileFile)
	profileText := string(profileData)
	if !strings.Contains(profileText, "export FOO=bar") || !strings.Contains(profileText, "export http_proxy=\"http://127.0.0.1:7890\"") || !strings.Contains(profileText, "export HTTPS_PROXY=") || !strings.Contains(profileText, "export ALL_PROXY=\"socks5h://127.0.0.1:7890\"") {
		t.Errorf("/etc/profile 内容不正确：%s", profileText)
	}
	if !strings.Contains(profileText, "export no_proxy=\"localhost,127.0.0.1,10.0.0.0/8\"") {
		t.Errorf("/etc/profile no_proxy 不正确：%s", profileText)
	}
	bashrcData, _ := os.ReadFile(bashrcFile)
	if !strings.Contains(string(bashrcData), managedProxyStart) || !strings.Contains(string(bashrcData), "export https_proxy=") {
		t.Errorf("新建 bash.bashrc 受管块不正确：%s", string(bashrcData))
	}

	// 更新端口：原用户内容保留，受管块只有一个
	st, err = applySystemProxyTo(paths, SystemProxyParams{Enable: true, MixedPort: 7899, NoProxy: ""})
	if err != nil {
		t.Fatalf("更新系统代理失败：%v", err)
	}
	if st.MixedPort != 7899 || st.NoProxy != DefaultNoProxy || st.ProxyURL != "http://127.0.0.1:7899" {
		t.Errorf("更新后状态不正确：%+v", st)
	}
	envData, _ = os.ReadFile(envFile)
	envText = string(envData)
	if strings.Count(envText, managedProxyStart) != 1 || !strings.Contains(envText, ":7899\"") || strings.Contains(envText, ":7890\"") {
		t.Errorf("更新端口后受管块应唯一且端口为 7899：%s", envText)
	}
	if !strings.Contains(envText, "PATH=/usr/bin") || strings.Count(envText, "PATH=/usr/bin") != 1 {
		t.Errorf("用户原内容应保留且不重复：%s", envText)
	}

	// 关闭：只移除受管块，保留用户内容
	st, err = applySystemProxyTo(paths, SystemProxyParams{Enable: false})
	if err != nil {
		t.Fatalf("关闭系统代理失败：%v", err)
	}
	if st.Enabled || st.MixedPort != 0 {
		t.Errorf("关闭后状态不正确：%+v", st)
	}
	envData, _ = os.ReadFile(envFile)
	if strings.Contains(string(envData), "http_proxy") || !strings.Contains(string(envData), "PATH=/usr/bin") {
		t.Errorf("关闭后 /etc/environment 内容不正确：%s", string(envData))
	}
	profileData, _ = os.ReadFile(profileFile)
	if strings.Contains(string(profileData), "http_proxy") || !strings.Contains(string(profileData), "export FOO=bar") {
		t.Errorf("关闭后 /etc/profile 内容不正确：%s", string(profileData))
	}
	// 关闭后 bashrc 曾由我们创建：仅剩空文件
	bashrcData, _ = os.ReadFile(bashrcFile)
	if strings.TrimSpace(string(bashrcData)) != "" {
		t.Errorf("关闭后 bash.bashrc 应为空：%q", string(bashrcData))
	}
	// 重复关闭幂等
	if _, err := applySystemProxyTo(paths, SystemProxyParams{Enable: false}); err != nil {
		t.Errorf("重复关闭应幂等：%v", err)
	}
}

func TestSystemProxyScopeSelection(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "environment")
	profileFile := filepath.Join(dir, "profile")
	bashrcFile := filepath.Join(dir, "bash.bashrc")
	paths := []string{envFile, profileFile, bashrcFile}
	if err := os.WriteFile(envFile, []byte("PATH=/usr/bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profileFile, []byte("# profile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 仅写入 environment
	st, err := applySystemProxyTo(paths, SystemProxyParams{Enable: true, MixedPort: 7890, NoProxy: "localhost", Files: []string{envFile}})
	if err != nil {
		t.Fatalf("按范围启用失败：%v", err)
	}
	if !st.Present[envFile] || st.Present[profileFile] || st.Present[bashrcFile] {
		t.Errorf("仅 environment 应写入：%+v", st.Present)
	}
	if data, _ := os.ReadFile(envFile); !strings.Contains(string(data), "HTTP_PROXY=") || !strings.Contains(string(data), "PATH=/usr/bin") {
		t.Errorf("environment 受管块或用户内容不正确：%s", string(data))
	}
	// 切换范围到 profile：environment 的受管块应被移除，用户内容保留
	st, err = applySystemProxyTo(paths, SystemProxyParams{Enable: true, MixedPort: 7890, NoProxy: "localhost", Files: []string{profileFile}})
	if err != nil {
		t.Fatalf("切换范围失败：%v", err)
	}
	if st.Present[envFile] || !st.Present[profileFile] || st.Present[bashrcFile] {
		t.Errorf("切换范围后写入状态不正确：%+v", st.Present)
	}
	envData, _ := os.ReadFile(envFile)
	if strings.Contains(string(envData), managedProxyStart) || !strings.Contains(string(envData), "PATH=/usr/bin") {
		t.Errorf("未选中的文件应移除受管块并保留用户内容：%s", string(envData))
	}
	if len(st.Entries[profileFile]) == 0 {
		t.Errorf("profile 应检测到代理环境变量：%+v", st.Entries)
	}
	// 关闭：无论范围如何都清理全部受管块
	st, err = applySystemProxyTo(paths, SystemProxyParams{Enable: false, Files: []string{profileFile}})
	if err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	if st.Enabled || st.Present[profileFile] {
		t.Errorf("关闭后不应保留受管块：%+v", st)
	}
	// ApplySystemProxy 应拒绝不在默认列表中的文件
	if _, err := ApplySystemProxy(SystemProxyParams{Enable: true, MixedPort: 7890, Files: []string{"/etc/passwd"}}); err == nil {
		t.Errorf("ApplySystemProxy 应拒绝未知文件")
	}
}

func TestSystemProxyValidation(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "environment")}
	bad := []SystemProxyParams{
		{Enable: true, MixedPort: 0},
		{Enable: true, MixedPort: 70000},
		{Enable: true, MixedPort: 7890, NoProxy: "localhost\"injected"},
		{Enable: true, MixedPort: 7890, NoProxy: "localhost;rm -rf /"},
		{Enable: true, MixedPort: 7890, NoProxy: "localhost\necho x"},
		{Enable: true, MixedPort: 7890, NoProxy: "localhost $HOME"},
		{Enable: true, MixedPort: 7890, NoProxy: "localhost`id`"},
	}
	for i, p := range bad {
		if _, err := applySystemProxyTo(paths, p); err == nil {
			t.Errorf("非法参数 #%d 应被拒绝：%+v", i, p)
		}
	}
	// 合法 no_proxy 字符
	if got, err := NormalizeNoProxy("localhost,127.0.0.1,::1,.local,10.0.0.0/8,*.example.com"); err != nil || got != "localhost,127.0.0.1,::1,.local,10.0.0.0/8,*.example.com" {
		t.Errorf("合法 no_proxy 校验失败：%q %v", got, err)
	}
	if got, _ := NormalizeNoProxy("  "); got != DefaultNoProxy {
		t.Errorf("空 no_proxy 应回落默认值：%q", got)
	}
}
