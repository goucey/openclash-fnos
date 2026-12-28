package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectArchLabel(t *testing.T) {
	if got := detectArchLabel("amd64"); got != "x86" {
		t.Errorf("amd64 应映射为 x86，实际 %q", got)
	}
	if got := detectArchLabel("arm64"); got != "arm" {
		t.Errorf("arm64 应映射为 arm，实际 %q", got)
	}
	if got := detectArchLabel("riscv64"); got != "riscv64" {
		t.Errorf("未知架构应原样返回，实际 %q", got)
	}
}

func TestVersionText(t *testing.T) {
	cases := map[string]string{
		"1.2.1202":          "1.2.1202",
		"v1.2.1202":         "1.2.1202",
		"fnOS 1.2.1202":     "1.2.1202",
		"1.2.1202-abc\nfoo": "1.2.1202",
		"没有版本号":             "",
		"":                  "",
	}
	for in, want := range cases {
		if got := versionText(in); got != want {
			t.Errorf("versionText(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestOSReleaseFnOSVersion(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"fnos-pretty", "PRETTY_NAME=\"fnOS 1.2.1202\"\nID=fnos\n", "1.2.1202"},
		{"fnos-version-id", "NAME=\"fnOS\"\nID=fnos\nVERSION_ID=\"1.2.1202\"\n", "1.2.1202"},
		{"trim-trim-version", "NAME=\"Trim\"\nID_LIKE=debian\nVERSION_ID=\"1.0.3100\"\n", "1.0.3100"},
		{"debian-ignored", "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\nVERSION_ID=\"12\"\n", ""},
		{"ubuntu-ignored", "PRETTY_NAME=\"Ubuntu 20.04.6 LTS\"\nID=ubuntu\nVERSION_ID=\"20.04\"\n", ""},
	}
	for _, tc := range cases {
		if got := osReleaseFnOSVersion(tc.content); got != tc.want {
			t.Errorf("%s: osReleaseFnOSVersion() = %q，期望 %q", tc.name, got, tc.want)
		}
	}
}

func TestScanVersionFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "trim_version"), []byte("1.2.1202\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "other.txt"), []byte("9.9.9"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := scanVersionFiles([]string{dir}); got != "1.2.1202" {
		t.Errorf("scanVersionFiles() = %q，期望 1.2.1202", got)
	}
	// 仅含两段版本号的文件不应被识别为 fnOS 版本
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "fnos_version"), []byte("20.04"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := scanVersionFiles([]string{dir2}); got != "" {
		t.Errorf("两段版本号不应被识别，实际 %q", got)
	}
	// os-release 等发行版文件不应被当成 fnOS 版本来源
	dir3 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir3, "os-release"), []byte("PRETTY_NAME=\"Ubuntu 20.04.6 LTS\""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := scanVersionFiles([]string{dir3}); got != "" {
		t.Errorf("os-release 不应被扫描为 fnOS 版本，实际 %q", got)
	}
}

func TestSystemInfo(t *testing.T) {
	ver, arch := systemInfo()
	if strings.TrimSpace(ver) == "" {
		t.Errorf("系统版本不应为空")
	}
	if arch != detectArchLabel(runtime.GOARCH) {
		t.Errorf("架构信息不一致：%q", arch)
	}
}
