package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEgressIPAPIThroughProxy(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)
	h := a.Handler()

	// 内核未运行时返回 400
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/egress/ip", nil))
	if rec.Code != 400 {
		t.Fatalf("内核未运行应返回 400：%d %s", rec.Code, rec.Body.String())
	}

	// 假的“mihomo 混合代理”（实际是本地 HTTP 代理，返回固定 ip.sb JSON）
	var hits int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if !strings.HasPrefix(r.URL.String(), "http://ip-api.test/") {
			t.Errorf("请求应通过代理访问目标 URL，实际：%s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{"ip":"203.0.113.10","country":"日本","country_code":"JP","region":"东京都","city":"东京","organization":"Example ISP","asn":12345,"asn_organization":"Example Org","timezone":"Asia/Tokyo"}`))
	}))
	defer proxySrv.Close()
	addr := strings.TrimPrefix(proxySrv.URL, "http://")
	idx := strings.LastIndex(addr, ":")
	var port int
	for _, ch := range addr[idx+1:] {
		port = port*10 + int(ch-'0')
	}
	a.mu.Lock()
	a.settings.MixedPort = port
	a.mu.Unlock()
	a.core.cmd = exec.Command("true")
	defer func() {
		a.core.mu.Lock()
		a.core.cmd = nil
		a.core.mu.Unlock()
	}()
	oldServices := egressIPServices
	egressIPServices = []egressService{{Name: "ip.sb", URL: "http://ip-api.test/geoip", Parse: parseIPSB}}
	defer func() { egressIPServices = oldServices }()

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/egress/ip", nil))
	if rec.Code != 200 {
		t.Fatalf("获取出口 IP 失败：%d %s", rec.Code, rec.Body.String())
	}
	var info egressIPInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.IP != "203.0.113.10" || info.CountryCode != "JP" || info.City != "东京" || info.ISP != "Example ISP" || info.ASN != "AS12345 Example Org" || info.Timezone != "Asia/Tokyo" || info.Source != "ip.sb" || info.Cached {
		t.Errorf("出口 IP 解析结果不正确：%+v", info)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Errorf("应请求代理一次，实际 %d", hits)
	}

	// 第二次命中缓存，不再请求代理
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/egress/ip", nil))
	info = egressIPInfo{}
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if !info.Cached || atomic.LoadInt32(&hits) != 1 {
		t.Errorf("第二次应命中缓存：cached=%v hits=%d", info.Cached, hits)
	}
	// refresh=1 强制重新获取
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/egress/ip?refresh=1", nil))
	info = egressIPInfo{}
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if info.Cached || atomic.LoadInt32(&hits) != 2 {
		t.Errorf("refresh=1 应强制刷新：cached=%v hits=%d", info.Cached, hits)
	}
	// 模式变化使缓存失效
	a.mu.Lock()
	a.settings.Mode = "global"
	a.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/egress/ip", nil))
	info = egressIPInfo{}
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if info.Cached || atomic.LoadInt32(&hits) != 3 {
		t.Errorf("模式变化后应重新获取：cached=%v hits=%d", info.Cached, hits)
	}
}
