package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestParseMihomoVersionAndCompare(t *testing.T) {
	cases := map[string]string{
		"Mihomo Meta v1.19.36 linux amd64 with go1.26.12 Thu Dec 24 13:32:49 UTC 2026": "v1.19.36",
		"Mihomo Meta v1.20.0-alpha linux arm64":                                        "v1.20.0-alpha",
		"no version here":                                                              "",
	}
	for in, want := range cases {
		if got := parseMihomoVersion(in); got != want {
			t.Errorf("parseMihomoVersion(%q) = %q，期望 %q", in, got, want)
		}
	}
	if normalizeCoreVersion("1.19.36") != "v1.19.36" || normalizeCoreVersion("v1.19.36") != "v1.19.36" {
		t.Errorf("normalizeCoreVersion 结果不正确")
	}
	if compareCoreVersions("v1.19.36", "v1.19.37") != -1 || compareCoreVersions("v1.19.36", "v1.19.36") != 0 || compareCoreVersions("v1.20.0", "v1.19.99") != 1 {
		t.Errorf("compareCoreVersions 结果不正确")
	}
	if compareCoreVersions("1.19.36", "v1.19.36") != 0 {
		t.Errorf("compareCoreVersions 应忽略前导 v")
	}
}

func TestPickReleaseAsset(t *testing.T) {
	rel := ghRelease{
		TagName: "v1.19.36",
		Assets: []ghAsset{
			{Name: "mihomo-linux-amd64-v1.19.36.gz"},
			{Name: "mihomo-linux-amd64-compatible-v1.19.36.gz"},
			{Name: "mihomo-linux-arm64-v1.19.36.gz"},
			{Name: "mihomo-linux-amd64-compatible-v1.19.36.deb"},
		},
	}
	if a, ok := pickReleaseAsset(rel, "amd64"); !ok || a.Name != "mihomo-linux-amd64-compatible-v1.19.36.gz" {
		t.Errorf("amd64 应优先选择 compatible 版本：%+v %v", a, ok)
	}
	if a, ok := pickReleaseAsset(rel, "arm64"); !ok || a.Name != "mihomo-linux-arm64-v1.19.36.gz" {
		t.Errorf("arm64 选择不正确：%+v %v", a, ok)
	}
	if _, ok := pickReleaseAsset(rel, "riscv64"); ok {
		t.Errorf("不支持的架构不应选中资产")
	}
	// amd64 缺少 compatible 时退回普通版本
	rel2 := ghRelease{TagName: "v1.19.36", Assets: []ghAsset{{Name: "mihomo-linux-amd64-v1.19.36.gz"}}}
	if a, ok := pickReleaseAsset(rel2, "amd64"); !ok || a.Name != "mihomo-linux-amd64-v1.19.36.gz" {
		t.Errorf("amd64 缺少 compatible 时应退回普通版本：%+v %v", a, ok)
	}
}

func TestDownloadCoreIntegrityChecks(t *testing.T) {
	script := "#!/bin/sh\necho \"Mihomo Meta v9.9.9 linux " + runtime.GOARCH + "\"\n"
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, _ = gzw.Write([]byte(script))
	_ = gzw.Close()
	gzBytes := gzBuf.Bytes()
	sum := sha256.Sum256(gzBytes)
	goodDigest := "sha256:" + hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(gzBytes)
	}))
	defer srv.Close()

	// 摘要不匹配 → 拒绝
	_, _, _, err := downloadAndPrepareCore(context.Background(), ghAsset{
		Name: "core.gz", Size: int64(len(gzBytes)), Digest: "sha256:" + strings.Repeat("0", 64), BrowserDownloadURL: srv.URL + "/core.gz",
	}, "v9.9.9", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "SHA-256 校验失败") {
		t.Errorf("摘要不匹配应失败，实际：%v", err)
	}
	// 声明大小不一致 → 拒绝
	_, _, _, err = downloadAndPrepareCore(context.Background(), ghAsset{
		Name: "core.gz", Size: int64(len(gzBytes)) + 10, Digest: goodDigest, BrowserDownloadURL: srv.URL + "/core.gz",
	}, "v9.9.9", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Errorf("大小不一致应失败，实际：%v", err)
	}
	// 摘要与大小均正确但版本不匹配 → 拒绝
	_, _, _, err = downloadAndPrepareCore(context.Background(), ghAsset{
		Name: "core.gz", Size: int64(len(gzBytes)), Digest: goodDigest, BrowserDownloadURL: srv.URL + "/core.gz",
	}, "v9.9.10", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Errorf("版本不匹配应失败，实际：%v", err)
	}
	// 全部正确 → 成功并清理目录中的临时文件
	dir := t.TempDir()
	bin, sha, size, err := downloadAndPrepareCore(context.Background(), ghAsset{
		Name: "core.gz", Size: int64(len(gzBytes)), Digest: goodDigest, BrowserDownloadURL: srv.URL + "/core.gz",
	}, "v9.9.9", dir)
	if err != nil {
		t.Fatalf("合法内核下载失败：%v", err)
	}
	if len(sha) != 64 || size != int64(len(script)) {
		t.Errorf("返回的摘要或大小不正确：%s %d", sha, size)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("解压后的内核文件不存在：%v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("下载目录应只保留解压后的内核文件（gzip 临时文件已清理），实际 %d 个", len(entries))
	}
}

func TestCoreUpdateFlowWithMockGitHub(t *testing.T) {
	// 构造一个可执行脚本作为“内核”压缩包（校验逻辑只要求可执行且 -v 版本匹配）
	script := "#!/bin/sh\necho \"Mihomo Meta v9.9.9 linux " + runtime.GOARCH + " with go1.26\"\n"
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	_ = gzw.Close()
	gzBytes := gzBuf.Bytes()
	gzSum := sha256.Sum256(gzBytes)
	gzDigest := "sha256:" + hex.EncodeToString(gzSum[:])

	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"assets": []map[string]any{
				{
					"name":                 mihomoAssetName("v9.9.9", runtime.GOARCH),
					"size":                 len(gzBytes),
					"digest":               gzDigest,
					"browser_download_url": srv.URL + "/download/core.gz",
				},
			},
		})
	})
	mux.HandleFunc("/download/core.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(gzBytes)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	oldURL := githubReleaseURL
	githubReleaseURL = srv.URL + "/releases/latest"
	defer func() { githubReleaseURL = oldURL }()

	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	h := a.Handler()
	do := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 检查更新
	rec := do("GET", "/api/core/update/check")
	if rec.Code != 200 {
		t.Fatalf("检查更新失败：%d %s", rec.Code, rec.Body.String())
	}
	var chk coreUpdateCheckResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &chk)
	if chk.LatestVersion != "v9.9.9" || !chk.HasUpdate || chk.AssetSize != int64(len(gzBytes)) {
		t.Errorf("检查更新结果不正确：%+v", chk)
	}

	// 执行更新
	rec = do("POST", "/api/core/update")
	if rec.Code != 200 {
		t.Fatalf("在线更新失败：%d %s", rec.Code, rec.Body.String())
	}
	var up struct {
		OK      bool   `json:"ok"`
		Updated bool   `json:"updated"`
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	if !up.OK || !up.Updated || up.Version != "v9.9.9" || len(up.SHA256) != 64 {
		t.Errorf("更新响应不正确：%+v", up)
	}
	data, err := os.ReadFile(managedCorePath(p))
	if err != nil || !strings.Contains(string(data), "Mihomo Meta v9.9.9") {
		t.Errorf("受管内核文件未写入或内容不正确：%v", err)
	}
	if meta, ok := loadManagedCoreMeta(p); !ok || meta.Version != "v9.9.9" || meta.Asset != mihomoAssetName("v9.9.9", runtime.GOARCH) || meta.SHA256 != up.SHA256 {
		t.Errorf("内核元数据不正确：%+v ok=%v", meta, ok)
	}

	// 信息接口应显示 managed 来源与版本
	rec = do("GET", "/api/core/info")
	if rec.Code != 200 {
		t.Fatalf("core info 失败：%d %s", rec.Code, rec.Body.String())
	}
	var info CoreInfoResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if info.Source != "managed" || info.ManagedVersion != "v9.9.9" || info.Version != "v9.9.9" {
		t.Errorf("core info 不正确：%+v", info)
	}

	// 再次检查更新：当前已是 v9.9.9 → 无需更新
	rec = do("GET", "/api/core/update/check")
	_ = json.Unmarshal(rec.Body.Bytes(), &chk)
	if chk.HasUpdate {
		t.Errorf("已是最新版本时 has_update 应为 false：%+v", chk)
	}
	// 再次更新应返回 updated=false
	rec = do("POST", "/api/core/update")
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	if rec.Code != 200 || up.Updated {
		t.Errorf("已是最新版本时更新应返回 updated=false：%d %s", rec.Code, rec.Body.String())
	}

	// 恢复内置内核
	rec = do("POST", "/api/core/update/reset")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("恢复内置内核失败：%d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(managedCorePath(p)); !os.IsNotExist(err) {
		t.Errorf("恢复内置后受管内核文件应被删除")
	}
	rec = do("GET", "/api/core/info")
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if info.Source != "bundled" {
		t.Errorf("恢复后来源应为 bundled：%+v", info)
	}
}

func TestCoreSourceConfigAndCandidateURLs(t *testing.T) {
	rawAPI := "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"
	autoURLs := coreCandidateURLs(Settings{CoreSource: coreSourceAuto}, rawAPI)
	wantAuto := []string{rawAPI, "https://gh-proxy.org/" + rawAPI, "https://update.hwdns.net/" + rawAPI}
	if len(autoURLs) != len(wantAuto) {
		t.Fatalf("自动多线路候选数量不正确：%v", autoURLs)
	}
	for i := range wantAuto {
		if autoURLs[i] != wantAuto[i] {
			t.Errorf("自动多线路候选[%d] = %s，期望 %s", i, autoURLs[i], wantAuto[i])
		}
	}
	ghURLs := coreCandidateURLs(Settings{CoreSource: coreSourceGitHub}, rawAPI)
	if len(ghURLs) != 1 || ghURLs[0] != rawAPI {
		t.Errorf("GitHub 直连候选不正确：%v", ghURLs)
	}
	rawAsset := "https://github.com/MetaCubeX/mihomo/releases/download/v1/a.gz"
	customURLs := coreCandidateURLs(Settings{CoreSource: coreSourceCustom, CoreSourcePrefixes: []string{"https://my.mirror"}}, rawAsset)
	if len(customURLs) != 2 || customURLs[0] != "https://my.mirror/"+rawAsset || customURLs[1] != rawAsset {
		t.Errorf("自定义线路候选不正确：%v", customURLs)
	}
	local := coreCandidateURLs(Settings{CoreSource: coreSourceAuto}, "http://127.0.0.1:1234/x")
	if len(local) != 1 || local[0] != "http://127.0.0.1:1234/x" {
		t.Errorf("非 GitHub 地址不应拼接前缀：%v", local)
	}

	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	h := a.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := do("GET", "/api/core/info", "")
	var info CoreInfoResponse
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &info) != nil || info.UpdateSource != coreSourceAuto {
		t.Fatalf("默认内核来源信息不正确：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/core/source", `{"source":"custom"}`); rec.Code != 400 {
		t.Errorf("自定义内核线路为空应 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/core/source", `{"source":"none"}`); rec.Code != 400 {
		t.Errorf("非法内核来源应 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/core/source", `{"source":"custom","prefixes":["ftp://bad"]}`); rec.Code != 400 {
		t.Errorf("非法线路前缀应 400：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("PUT", "/api/core/source", `{"source":"custom","prefixes":["https://my.mirror"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"update_source":"custom"`) || !strings.Contains(rec.Body.String(), `"https://my.mirror/"`) {
		t.Fatalf("保存自定义内核来源失败：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("PUT", "/api/core/source", `{"source":"github"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"update_source":"github"`) {
		t.Fatalf("切换 GitHub 内核来源失败：%d %s", rec.Code, rec.Body.String())
	}
	saved, ok, err := loadSettings(p)
	if err != nil || !ok || saved.CoreSource != coreSourceGitHub || len(saved.CoreSourcePrefixes) != 1 || saved.CoreSourcePrefixes[0] != "https://my.mirror/" {
		t.Errorf("内核来源配置未持久化：%+v ok=%v err=%v", saved.CoreSource, ok, err)
	}
}

func TestDownloadAndPrepareCoreFromFallback(t *testing.T) {
	script := "#!/bin/sh\necho \"Mihomo Meta v9.9.9 linux " + runtime.GOARCH + " with go1.26\"\n"
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	_ = gzw.Close()
	gzBytes := gzBuf.Bytes()
	sum := sha256.Sum256(gzBytes)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	mux := http.NewServeMux()
	mux.HandleFunc("/bad/core.gz", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "mirror down", http.StatusBadGateway)
	})
	mux.HandleFunc("/good/core.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(gzBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	asset := ghAsset{Name: "core.gz", Size: int64(len(gzBytes)), Digest: digest}
	bin, _, _, err := downloadAndPrepareCoreFrom(context.Background(), asset, "v9.9.9", dir, []string{srv.URL + "/bad/core.gz", srv.URL + "/good/core.gz"})
	if err != nil {
		t.Fatalf("首条线路失败后应回退下一条线路：%v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("回退下载后的内核文件不存在：%v", err)
	}
}
