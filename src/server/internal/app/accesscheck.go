package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type accessCheckService struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type accessCheckItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"` // ok / timeout / denied
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Error     string `json:"error,omitempty"`
}

// accessCheckServices 为访问检查的探测目标（参考 OpenClash 的访问检查服务列表）。
var accessCheckServices = []accessCheckService{
	{ID: "baidu", Name: "百度搜索", URL: "https://www.baidu.com/favicon.ico"},
	{ID: "163", Name: "网易云音乐", URL: "https://music.163.com/favicon.ico"},
	{ID: "github", Name: "GitHub", URL: "https://github.com/favicon.ico"},
	{ID: "youtube", Name: "YouTube", URL: "https://www.youtube.com/favicon.ico"},
}

func accessCheckProxyURL(s Settings) (string, error) {
	if s.MixedPortEnabled {
		return fmt.Sprintf("http://127.0.0.1:%d", s.MixedPort), nil
	}
	if s.HTTPPortEnabled {
		return fmt.Sprintf("http://127.0.0.1:%d", s.HTTPPort), nil
	}
	if s.SocksPortEnabled {
		return fmt.Sprintf("socks5://127.0.0.1:%d", s.SocksPort), nil
	}
	return "", errors.New("未启用任何代理端口，无法进行访问检查")
}

func newAccessCheckClient(s Settings) (*http.Client, error) {
	raw, err := accessCheckProxyURL(s)
	if err != nil {
		return nil, err
	}
	proxyURL, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("代理地址无效：%v", err)
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyURL(proxyURL),
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		DisableKeepAlives:     true,
	}
	return &http.Client{Transport: tr, Timeout: 6 * time.Second}, nil
}

func checkAccessService(ctx context.Context, client *http.Client, version string, svc accessCheckService) accessCheckItem {
	item := accessCheckItem{ID: svc.ID, Name: svc.Name}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, svc.URL, nil)
	if err != nil {
		item.Status = "denied"
		item.Error = err.Error()
		return item
	}
	req.Header.Set("User-Agent", "openclash-fnos/"+version)
	req.Header.Set("Cache-Control", "no-cache")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		item.Status = "denied"
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			item.Status = "timeout"
		} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			item.Status = "timeout"
		}
		item.Error = simplifyNetError(err)
		return item
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
	elapsed := time.Since(start).Milliseconds()
	if elapsed < 1 {
		elapsed = 1
	}
	if resp.StatusCode >= 400 {
		item.Status = "denied"
		item.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return item
	}
	item.Status = "ok"
	item.LatencyMS = elapsed
	return item
}

func runAccessChecks(ctx context.Context, client *http.Client, version string, services []accessCheckService) []accessCheckItem {
	items := make([]accessCheckItem, len(services))
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func(idx int, target accessCheckService) {
			defer wg.Done()
			items[idx] = checkAccessService(ctx, client, version, target)
		}(i, svc)
	}
	wg.Wait()
	return items
}

func (a *App) handleAccessCheck(w http.ResponseWriter, r *http.Request) {
	if !a.core.Running() {
		writeErr(w, http.StatusBadRequest, "内核未运行，无法进行访问检查")
		return
	}
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	client, err := newAccessCheckClient(s)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
	defer cancel()
	items := runAccessChecks(ctx, client, a.version, accessCheckServices)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"items":      items,
		"checked_at": time.Now().Format(time.RFC3339),
	})
}
