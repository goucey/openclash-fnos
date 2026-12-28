package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUnlockRegionParsing(t *testing.T) {
	trace := "fl=123\nh=chatgpt.com\nip=1.2.3.4\nloc=US\ntls=TLSv1.3\n"
	if got := firstMatch(reTraceRegion, strings.ReplaceAll(trace, "\r", "")); got != "US" {
		t.Errorf("trace 地区解析错误：%q", got)
	}
	if got := firstMatch(reYouTubeRegion, `{"GL":"JP","x":1}`); got != "JP" {
		t.Errorf("YouTube 地区解析错误：%q", got)
	}
	if got := firstMatch(reNetflixRegion, `{"requestCountry":{"id":"SG"}}`); got != "SG" {
		t.Errorf("Netflix 地区解析错误：%q", got)
	}
	if got := firstMatch(reSpotifyRegion, `{"country":"DE"}`); got != "DE" {
		t.Errorf("Spotify 地区解析错误：%q", got)
	}
}

func TestSelectedUnlockServices(t *testing.T) {
	if len(unlockServices) != 17 {
		t.Errorf("解锁服务清单应包含 17 项，实际 %d", len(unlockServices))
	}
	req := httptest.NewRequest(http.MethodGet, "/api/access/unlock?services=netflix,claude,unknown", nil)
	got := selectedUnlockServices(req)
	if len(got) != 2 || got[0].ID != "claude" || got[1].ID != "netflix" {
		t.Errorf("服务过滤结果不正确：%+v", got)
	}
	reqAll := httptest.NewRequest(http.MethodGet, "/api/access/unlock", nil)
	if len(selectedUnlockServices(reqAll)) != len(unlockServices) {
		t.Errorf("未传 services 时应返回全部服务")
	}
	reqNone := httptest.NewRequest(http.MethodGet, "/api/access/unlock?services=nope", nil)
	if len(selectedUnlockServices(reqNone)) != 0 {
		t.Errorf("全部无效 id 时应返回空列表")
	}
}

func TestUnlockProbesWithFakeServers(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtube":
			_, _ = w.Write([]byte(`<html>"GL":"US"</html>`))
		case "/zone":
			_, _ = w.Write([]byte(`{"code":0,"data":{"country":"中国","province":"香港","city":"香港"}}`))
		case "/netflix-ok":
			_, _ = w.Write([]byte(`<html>"requestCountry":{"id":"JP"}</html>`))
		case "/netflix-blocked":
			_, _ = w.Write([]byte(`<html>This title is not available in your location</html>`))
		default:
			_, _ = w.Write([]byte(`ok`))
		}
	}))
	defer okSrv.Close()
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusForbidden)
	}))
	defer badSrv.Close()

	client := okSrv.Client()
	client.Timeout = 3 * time.Second

	ctx := context.Background()

	// 直接验证解析路径（通过替换 URL 不可行，这里验证 HTTP 结果判定的辅助行为）
	res, err := fetchUnlock(ctx, client, okSrv.URL+"/youtube")
	if err != nil || res.status != 200 {
		t.Fatalf("fetchUnlock 请求失败：%v", err)
	}
	if got := firstMatch(reYouTubeRegion, res.body); got != "US" {
		t.Errorf("YouTube 地区解析错误：%q", got)
	}

	res, err = fetchUnlock(ctx, client, okSrv.URL+"/zone")
	if err != nil {
		t.Fatalf("fetchUnlock 请求失败：%v", err)
	}
	if !strings.Contains(res.body, `"country":"中国"`) {
		t.Errorf("Bilibili zone 响应异常：%s", res.body)
	}

	res, err = fetchUnlock(ctx, client, badSrv.URL)
	if err != nil || res.status != http.StatusForbidden {
		t.Errorf("403 响应判定异常：%+v %v", res, err)
	}

	res, err = fetchUnlock(ctx, client, okSrv.URL+"/netflix-blocked")
	if err != nil {
		t.Fatalf("fetchUnlock 请求失败：%v", err)
	}
	if !strings.Contains(strings.ToLower(res.body), "not available in your location") {
		t.Errorf("Netflix 限制文案判定异常：%s", res.body)
	}

	// 并发执行器应保持顺序并补齐 ID / Name
	services := []unlockService{
		{ID: "a", Name: "A", Probe: func(ctx context.Context, c *http.Client) unlockItem {
			return unlockItem{Status: "unlocked"}
		}},
		{ID: "b", Name: "B", Probe: func(ctx context.Context, c *http.Client) unlockItem {
			return unlockItem{Status: "blocked"}
		}},
	}
	items := runUnlockChecks(ctx, client, services)
	if len(items) != 2 || items[0].ID != "a" || items[0].Name != "A" || items[0].Status != "unlocked" || items[1].ID != "b" || items[1].Status != "blocked" {
		t.Errorf("并发解锁检测结果不正确：%+v", items)
	}
}
