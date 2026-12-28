package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogsDownloadAndDebugReport(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.LogsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.LogsDir, "mihomo.log"), []byte("time=\"2026-12-28T23:00:00+08:00\" level=info msg=\"[TCP] 127.0.0.1:1234 --> example.com:443\"\ntime=\"2026-12-28T23:00:01+08:00\" level=info msg=\"dial 203.0.113.9:443 ok\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.LogsDir, "server.log"), []byte("2026/12/28 23:00:02 POST /api/logs (5ms)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.LogsDir, "opencode-helper.log"), []byte("helper ready\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := "mixed-port: 7890\nsecret: topsecretvalue\nproxies:\n  - name: secret-node\n    server: 198.51.100.7\nproxy-providers:\n  sub:\n    url: http://example.com/sub.yaml\nrules:\n  - MATCH,DIRECT\n"
	if err := os.WriteFile(filepath.Join(p.ProfilesDir, "config.yaml"), []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	a.mu.Lock()
	a.settings.Secret = "topsecretvalue"
	a.mu.Unlock()
	h := a.Handler()

	// 下载日志：合并内核 / 服务 / helper 日志
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/logs/download?lines=100", nil))
	if rec.Code != 200 {
		t.Fatalf("下载日志失败：%d %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "openclash-logs-") {
		t.Errorf("下载日志响应头不正确：%q", cd)
	}
	body := rec.Body.String()
	for _, want := range []string{"OpenClash for fnOS 日志", "内核日志（mihomo.log）", "服务日志（server.log）", "辅助组件日志（opencode-helper.log）", "example.com:443", "POST /api/logs (5ms)", "helper ready"} {
		if !strings.Contains(body, want) {
			t.Errorf("下载日志缺少内容 %q", want)
		}
	}

	// 生成调试日志
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/logs/debug", nil))
	if rec.Code != 200 {
		t.Fatalf("生成调试日志失败：%d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK          bool   `json:"ok"`
		Filename    string `json:"filename"`
		LogName     string `json:"log_name"`
		Size        int    `json:"size"`
		Content     string `json:"content"`
		GeneratedAt string `json:"generated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.Filename == "" || resp.LogName != "openclash-debug.log" || resp.Size == 0 || resp.GeneratedAt == "" {
		t.Errorf("生成调试日志响应不正确：%+v", resp)
	}
	for _, want := range []string{"# OpenClash for fnOS 调试日志", "## 系统信息", "## 内核检查", "## GEO 数据文件", "## 当前配置文件", "## 最近内核日志", "MATCH,DIRECT", "secret: ***", "203.0.*.*", "127.0.0.1:1234"} {
		if !strings.Contains(resp.Content, want) {
			t.Errorf("调试日志缺少内容 %q", want)
		}
	}
	for _, secret := range []string{"secret-node", "198.51.100.7", "topsecretvalue", "example.com/sub.yaml", "203.0.113.9"} {
		if strings.Contains(resp.Content, secret) {
			t.Errorf("调试日志不应包含敏感内容 %q", secret)
		}
	}
	saved, err := os.ReadFile(filepath.Join(p.LogsDir, "openclash-debug.log"))
	if err != nil || len(saved) == 0 {
		t.Errorf("调试日志文件未保存：%v", err)
	}
}
