package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeoInfoUpdateAndResetHandlers(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.AssetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsDir, "Country.mmdb"), []byte("bundled-mmdb-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsDir, "GeoSite.dat"), []byte("bundled-geosite-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyGeoAssets(p, true); err != nil {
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

	// 初始信息：内置文件为 bundled，缺失文件为 missing
	rec := do("GET", "/api/geo/info", "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/geo/info 失败：%d %s", rec.Code, rec.Body.String())
	}
	var info geoInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Source != "bundled" || info.AutoUpdate || info.IntervalHours != 24 || len(info.Files) != 4 {
		t.Fatalf("初始 GEO 信息不正确：%+v", info)
	}
	byName := map[string]geoFileInfo{}
	for _, f := range info.Files {
		byName[f.Name] = f
	}
	if byName["Country.mmdb"].Source != "bundled" || byName["GeoSite.dat"].Source != "bundled" || byName["ASN.mmdb"].Source != "missing" {
		t.Errorf("文件来源不正确：%+v", byName)
	}

	// 配置自动更新
	rec = do("PUT", "/api/geo/config", `{"auto_update":true,"interval_hours":12}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"auto_update":true`) || !strings.Contains(rec.Body.String(), `"interval_hours":12`) {
		t.Fatalf("保存 GEO 配置失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/geo/config", `{"interval_hours":7}`); rec.Code != 400 {
		t.Errorf("非法更新周期应 400：%d", rec.Code)
	}

	// 模拟在线源
	var requested []string
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		switch r.URL.Path {
		case "/country.mmdb":
			_, _ = w.Write([]byte("online-mmdb-v2-longer"))
		case "/geosite.dat":
			_, _ = w.Write([]byte("online-geosite-v2-longer"))
		case "/geoip.dat":
			_, _ = w.Write([]byte("online-geoip-v2-longer"))
		case "/GeoLite2-ASN.mmdb":
			_, _ = w.Write([]byte("online-asn-v2-longer"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()
	oldBase := geoUpdateBaseURL
	geoUpdateBaseURL = mirror.URL + "/"
	defer func() { geoUpdateBaseURL = oldBase }()

	// 立即更新全部
	rec = do("POST", "/api/geo/update", "{}")
	if rec.Code != 200 {
		t.Fatalf("GEO 在线更新失败：%d %s", rec.Code, rec.Body.String())
	}
	var up geoUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil {
		t.Fatal(err)
	}
	if !up.OK || len(up.Updated) != 4 || up.Info.Source != "online" {
		t.Errorf("GEO 更新结果不正确：%+v", up)
	}
	if len(requested) != 4 {
		t.Errorf("应请求全部 4 个 GEO 文件：%v", requested)
	}
	requestedPaths := strings.Join(requested, ",")
	for _, want := range []string{"/country.mmdb", "/geosite.dat", "/geoip.dat", "/GeoLite2-ASN.mmdb"} {
		if !strings.Contains(requestedPaths, want) {
			t.Errorf("GEO 下载路径缺少 %s：%v", want, requested)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(p.DataDir, "ASN.mmdb")); string(data) != "online-asn-v2-longer" {
		t.Errorf("ASN.mmdb 未写入：%q", string(data))
	}

	// 仅下载单个文件
	requested = nil
	rec = do("POST", "/api/geo/update", `{"files":["GeoIP.dat"]}`)
	if rec.Code != 200 || len(requested) != 1 || requested[0] != "/geoip.dat" {
		t.Errorf("按文件更新不正确：%d %s requested=%v", rec.Code, rec.Body.String(), requested)
	}
	if rec := do("POST", "/api/geo/update", `{"files":["/etc/passwd"]}`); rec.Code != 502 {
		t.Errorf("非法文件名应下载失败：%d %s", rec.Code, rec.Body.String())
	}

	// 恢复内置：内置存在的覆盖回去，仅在线下载的额外文件删除
	rec = do("POST", "/api/geo/reset", "")
	if rec.Code != 200 {
		t.Fatalf("恢复内置 GEO 失败：%d %s", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(filepath.Join(p.DataDir, "Country.mmdb")); string(data) != "bundled-mmdb-v1" {
		t.Errorf("恢复后 Country.mmdb 应为内置内容：%q", string(data))
	}
	if _, err := os.Stat(filepath.Join(p.DataDir, "GeoIP.dat")); !os.IsNotExist(err) {
		t.Errorf("恢复内置后额外的 GeoIP.dat 应被移除")
	}
	var resetResp geoUpdateResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resetResp)
	if resetResp.Info.Source != "bundled" {
		t.Errorf("恢复后来源应为 bundled：%+v", resetResp.Info)
	}
}

// TestGeoDownloadIgnoresClientOverallTimeout 验证下载 GEO 大文件时不受主 HTTP 客户端短整体超时限制。
func TestGeoDownloadIgnoresClientOverallTimeout(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(180 * time.Millisecond)
		_, _ = w.Write([]byte("slow-but-ok"))
	}))
	defer mirror.Close()
	oldBase := geoUpdateBaseURL
	geoUpdateBaseURL = mirror.URL + "/"
	defer func() { geoUpdateBaseURL = oldBase }()

	// 模拟原先 30 秒整体超时：读取慢响应不应被 Client.Timeout 中断
	a.httpClient = &http.Client{Timeout: 60 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files, err := a.downloadGeoAssets(ctx, []string{"GeoIP.dat"})
	if err != nil {
		t.Fatalf("慢响应下载失败：%v", err)
	}
	if string(files["GeoIP.dat"]) != "slow-but-ok" {
		t.Errorf("下载内容不正确：%q", string(files["GeoIP.dat"]))
	}
}

func TestGeoSourceConfigAndCustomDownload(t *testing.T) {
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

	// 默认来源为 Clash Verge 同款镜像（jsDelivr + xishang0128 ASN）
	rec := do("GET", "/api/geo/info", "")
	if rec.Code != 200 {
		t.Fatalf("GET /api/geo/info 失败：%d %s", rec.Code, rec.Body.String())
	}
	var info geoInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.SourcePreset != geoSourceVerge {
		t.Errorf("默认来源应为 verge：%s", info.SourcePreset)
	}
	if got := info.SourceURLs["Country.mmdb"]; got != "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb" {
		t.Errorf("Country.mmdb 默认地址不正确：%s", got)
	}
	if got := info.SourceURLs["ASN.mmdb"]; got != "https://github.com/xishang0128/geoip/releases/download/latest/GeoLite2-ASN.mmdb" {
		t.Errorf("ASN.mmdb 默认地址不正确：%s", got)
	}
	if len(info.Presets[geoSourceGitHub]) != 4 {
		t.Errorf("GitHub 预设应包含 4 个文件地址：%+v", info.Presets[geoSourceGitHub])
	}

	// 切换 GitHub 预设
	rec = do("PUT", "/api/geo/config", `{"source":"github"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"source_preset":"github"`) || !strings.Contains(rec.Body.String(), "github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geoip.dat") {
		t.Fatalf("切换 GitHub 来源失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/geo/config", `{"source":"bad"}`); rec.Code != 400 {
		t.Errorf("非法 GEO 来源应 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/geo/config", `{"source":"custom","urls":{"Country.mmdb":"https://example.com/country.mmdb"}}`); rec.Code != 400 {
		t.Errorf("自定义来源缺少地址应 400：%d %s", rec.Code, rec.Body.String())
	}
	if rec := do("PUT", "/api/geo/config", `{"source":"custom","urls":{"Country.mmdb":"ftp://bad"}}`); rec.Code != 400 {
		t.Errorf("自定义来源非法协议应 400：%d %s", rec.Code, rec.Body.String())
	}

	// 自定义完整地址并实际通过自定义 URL 下载
	oldBase := geoUpdateBaseURL
	geoUpdateBaseURL = ""
	defer func() { geoUpdateBaseURL = oldBase }()
	var gotPath string
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("custom-geoip-v3"))
	}))
	defer mirror.Close()
	urls := map[string]string{}
	for _, spec := range geoAssetSpecs {
		urls[spec.Name] = mirror.URL + "/custom/" + spec.Remote
	}
	payload, _ := json.Marshal(map[string]any{"source": "custom", "urls": urls})
	rec = do("PUT", "/api/geo/config", string(payload))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"source_preset":"custom"`) {
		t.Fatalf("保存自定义 GEO 来源失败：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("POST", "/api/geo/update", `{"files":["GeoIP.dat"]}`)
	if rec.Code != 200 || gotPath != "/custom/geoip.dat" {
		t.Fatalf("自定义 GEO 地址下载失败：%d %s path=%s", rec.Code, rec.Body.String(), gotPath)
	}
	if data, _ := os.ReadFile(filepath.Join(p.DataDir, "GeoIP.dat")); string(data) != "custom-geoip-v3" {
		t.Errorf("自定义下载的 GeoIP.dat 内容不正确：%q", string(data))
	}
	// 设置持久化
	saved, ok, err := loadSettings(p)
	if err != nil || !ok || saved.GeoSource != geoSourceCustom || saved.GeoSourceURLs["GeoIP.dat"] != urls["GeoIP.dat"] {
		t.Errorf("GEO 来源配置未持久化：%+v ok=%v err=%v", saved.GeoSource, ok, err)
	}
}
