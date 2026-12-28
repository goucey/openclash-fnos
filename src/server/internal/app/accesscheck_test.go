package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheckAccessService(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(25 * time.Millisecond)
		_, _ = w.Write([]byte("ok"))
	}))
	defer okSrv.Close()
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer badSrv.Close()
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer slowSrv.Close()

	client := &http.Client{Timeout: 120 * time.Millisecond}
	okItem := checkAccessService(context.Background(), client, "1.0", accessCheckService{ID: "ok", Name: "OK", URL: okSrv.URL})
	if okItem.Status != "ok" || okItem.LatencyMS < 1 {
		t.Errorf("正常站点检查结果不正确：%+v", okItem)
	}
	badItem := checkAccessService(context.Background(), client, "1.0", accessCheckService{ID: "bad", Name: "Bad", URL: badSrv.URL})
	if badItem.Status != "denied" || badItem.Error == "" {
		t.Errorf("HTTP 错误站点检查结果不正确：%+v", badItem)
	}
	slowItem := checkAccessService(context.Background(), client, "1.0", accessCheckService{ID: "slow", Name: "Slow", URL: slowSrv.URL})
	if slowItem.Status != "timeout" {
		t.Errorf("超时站点检查结果不正确：%+v", slowItem)
	}

	services := []accessCheckService{
		{ID: "ok", Name: "OK", URL: okSrv.URL},
		{ID: "bad", Name: "Bad", URL: badSrv.URL},
	}
	items := runAccessChecks(context.Background(), client, "1.0", services)
	if len(items) != 2 || items[0].ID != "ok" || items[0].Status != "ok" || items[1].ID != "bad" || items[1].Status != "denied" {
		t.Errorf("并发访问检查结果顺序或状态不正确：%+v", items)
	}
}

func TestAccessCheckProxyURLSelection(t *testing.T) {
	raw, err := accessCheckProxyURL(Settings{MixedPort: 7890, MixedPortEnabled: true, HTTPPort: 7891, HTTPPortEnabled: true, SocksPort: 7892, SocksPortEnabled: true})
	if err != nil || raw != "http://127.0.0.1:7890" {
		t.Errorf("应优先使用混合端口：%q %v", raw, err)
	}
	raw, err = accessCheckProxyURL(Settings{MixedPortEnabled: false, HTTPPort: 7891, HTTPPortEnabled: true, SocksPort: 7892, SocksPortEnabled: true})
	if err != nil || raw != "http://127.0.0.1:7891" {
		t.Errorf("混合端口关闭时应使用 HTTP(S) 端口：%q %v", raw, err)
	}
	raw, err = accessCheckProxyURL(Settings{MixedPortEnabled: false, HTTPPortEnabled: false, SocksPort: 7892, SocksPortEnabled: true})
	if err != nil || raw != "socks5://127.0.0.1:7892" {
		t.Errorf("仅启用 SOCKS5 时应使用 SOCKS5 代理：%q %v", raw, err)
	}
	if _, err := accessCheckProxyURL(Settings{}); err == nil {
		t.Errorf("未启用任何代理端口应返回错误")
	}
}
