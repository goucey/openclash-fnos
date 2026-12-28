package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

type unlockItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // unlocked / partial / blocked / error
	Region string `json:"region,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type unlockResult struct {
	status int
	final  string
	body   string
}

var (
	reTraceRegion   = regexp.MustCompile(`(?m)^loc=([A-Z]{2})$`)
	reYouTubeRegion = regexp.MustCompile(`"GL":"([A-Z]{2})"`)
	reNetflixRegion = regexp.MustCompile(`"requestCountry":\{"id":"([A-Z]{2})"`)
	reSpotifyRegion = regexp.MustCompile(`"country":"([A-Z]{2})"`)
	reRegionField   = regexp.MustCompile(`"region":"([A-Z]{2})"`)
)

func fetchUnlock(ctx context.Context, client *http.Client, target string) (unlockResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return unlockResult{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return unlockResult{}, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	final := ""
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return unlockResult{status: resp.StatusCode, final: final, body: string(data)}, nil
}

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

func unlockFailure(err error) unlockItem {
	detail := simplifyNetError(err)
	if detail == "" {
		detail = err.Error()
	}
	return unlockItem{Status: "error", Detail: detail}
}

func probeNetflix(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://www.netflix.com/title/81280792")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	region := firstMatch(reNetflixRegion, res.body)
	body := strings.ToLower(res.body)
	if res.status >= 400 || strings.Contains(body, "not available in your location") || strings.Contains(body, "this title is not available") {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区无法访问"}
	}
	if strings.Contains(body, "oh no!") && strings.Contains(body, "lost") {
		return unlockItem{Status: "partial", Region: region, Detail: "仅原创内容"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 Netflix 原创内容"}
}

func probeYouTube(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://www.youtube.com/premium")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	region := firstMatch(reYouTubeRegion, res.body)
	body := strings.ToLower(res.body)
	if res.status >= 400 {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	if strings.Contains(body, "not available in your country") || strings.Contains(body, "premium is not available") {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区未开通 Premium"}
	}
	if region == "" {
		region = firstMatch(reRegionField, res.body)
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 YouTube Premium"}
}

func probeDisney(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://www.disneyplus.com/")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	region := firstMatch(reRegionField, res.body)
	if res.status == http.StatusOK && region == "" {
		region = firstMatch(reNetflixRegion, res.body)
	}
	if res.status >= 400 {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	if strings.Contains(res.final, "unavailable") {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 Disney+"}
}

func probePrimeVideo(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://www.primevideo.com/")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	region := firstMatch(regexp.MustCompile(`"(?:currentTerritory|territory)":"([A-Z]{2})"`), res.body)
	if res.status >= 400 || strings.Contains(res.final, "unavailable") {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 Prime Video"}
}

func probeOpenAI(ctx context.Context, client *http.Client) unlockItem {
	region := ""
	if trace, err := fetchUnlock(ctx, client, "https://chatgpt.com/cdn-cgi/trace"); err == nil {
		region = firstMatch(reTraceRegion, strings.ReplaceAll(trace.body, "\r", ""))
	}
	res, err := fetchUnlock(ctx, client, "https://chatgpt.com/")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		item.Region = region
		return item
	}
	if res.status == http.StatusForbidden || res.status == http.StatusUnavailableForLegalReasons {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区被限制访问"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 ChatGPT"}
}

func probeClaude(ctx context.Context, client *http.Client) unlockItem {
	region := ""
	if trace, err := fetchUnlock(ctx, client, "https://claude.ai/cdn-cgi/trace"); err == nil {
		region = firstMatch(reTraceRegion, strings.ReplaceAll(trace.body, "\r", ""))
	}
	res, err := fetchUnlock(ctx, client, "https://claude.ai/")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		item.Region = region
		return item
	}
	if res.status == http.StatusForbidden || res.status == http.StatusUnavailableForLegalReasons || strings.Contains(res.final, "unavailable") {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 Claude"}
}

func probeBilibili(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://api.bilibili.com/x/web-interface/zone")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	if res.status >= 400 {
		return unlockItem{Status: "blocked", Detail: "接口不可用"}
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			Country  string `json:"country"`
			Province string `json:"province"`
			City     string `json:"city"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.body), &payload); err != nil || payload.Code != 0 {
		return unlockItem{Status: "error", Detail: "无法解析地区信息"}
	}
	country := strings.TrimSpace(payload.Data.Country)
	region := country
	if country == "中国" {
		if payload.Data.Province == "香港" {
			region = "HK"
		} else if payload.Data.Province == "澳门" {
			region = "MO"
		} else if payload.Data.Province == "台湾" {
			region = "TW"
		} else {
			region = "CN"
		}
	}
	detail := "可访问哔哩哔哩"
	if region == "CN" {
		detail = "大陆地区"
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: detail}
}

func probeSpotify(ctx context.Context, client *http.Client) unlockItem {
	res, err := fetchUnlock(ctx, client, "https://open.spotify.com/")
	if err != nil {
		item := unlockFailure(err)
		item.Status = "blocked"
		return item
	}
	region := firstMatch(reSpotifyRegion, res.body)
	if res.status >= 400 {
		return unlockItem{Status: "blocked", Region: region, Detail: "当前地区不可用"}
	}
	return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 Spotify"}
}

type unlockService struct {
	ID    string
	Name  string
	Probe func(ctx context.Context, client *http.Client) unlockItem
}

var reCountryCode = regexp.MustCompile(`"countryCode":"([A-Z]{2})"`)

// probeRegionGeneric 以 HTTP 状态与页面中的地区字段判定服务可用性（用于通用站点）。
func probeRegionGeneric(target, displayName string) func(ctx context.Context, client *http.Client) unlockItem {
	return func(ctx context.Context, client *http.Client) unlockItem {
		res, err := fetchUnlock(ctx, client, target)
		if err != nil {
			item := unlockFailure(err)
			item.Status = "blocked"
			return item
		}
		lowerBody := strings.ToLower(res.body)
		lowerFinal := strings.ToLower(res.final)
		if res.status >= 400 || strings.Contains(lowerFinal, "unavailable") || strings.Contains(lowerBody, "not available in your country") {
			return unlockItem{Status: "blocked", Detail: "当前地区不可用"}
		}
		region := firstMatch(reSpotifyRegion, res.body)
		if region == "" {
			region = firstMatch(reNetflixRegion, res.body)
		}
		if region == "" {
			region = firstMatch(reCountryCode, res.body)
		}
		return unlockItem{Status: "unlocked", Region: region, Detail: "可访问 " + displayName}
	}
}

// unlockServices 为解锁检测服务清单（参考 OpenClash 解锁检测服务列表）。
var unlockServices = []unlockService{
	{ID: "prime_video", Name: "Amazon Prime Video", Probe: probePrimeVideo},
	{ID: "bahamut", Name: "Bahamut Anime", Probe: probeRegionGeneric("https://ani.gamer.com.tw/", "Bahamut Anime")},
	{ID: "bilibili", Name: "Bilibili", Probe: probeBilibili},
	{ID: "claude", Name: "Claude", Probe: probeClaude},
	{ID: "dazn", Name: "DAZN", Probe: probeRegionGeneric("https://www.dazn.com/", "DAZN")},
	{ID: "discovery", Name: "Discovery Plus", Probe: probeRegionGeneric("https://www.discoveryplus.com/", "Discovery Plus")},
	{ID: "disney", Name: "Disney+", Probe: probeDisney},
	{ID: "gemini", Name: "Gemini", Probe: probeRegionGeneric("https://gemini.google.com/", "Gemini")},
	{ID: "google", Name: "Google", Probe: probeRegionGeneric("https://www.google.com/", "Google")},
	{ID: "hbo_max", Name: "HBO Max", Probe: probeRegionGeneric("https://www.max.com/", "HBO Max")},
	{ID: "netflix", Name: "Netflix", Probe: probeNetflix},
	{ID: "openai", Name: "OpenAI", Probe: probeOpenAI},
	{ID: "paramount", Name: "Paramount+", Probe: probeRegionGeneric("https://www.paramountplus.com/", "Paramount+")},
	{ID: "spotify", Name: "Spotify", Probe: probeSpotify},
	{ID: "steam", Name: "Steam", Probe: probeRegionGeneric("https://store.steampowered.com/", "Steam")},
	{ID: "tvb", Name: "TVB Anywhere+", Probe: probeRegionGeneric("https://www.tvbanywhere.com/", "TVB Anywhere+")},
	{ID: "ytb", Name: "YouTube Premium", Probe: probeYouTube},
}

// selectedUnlockServices 根据 ?services=id1,id2 过滤解锁检测服务；未传时返回全部服务。
func selectedUnlockServices(r *http.Request) []unlockService {
	raw := strings.TrimSpace(r.URL.Query().Get("services"))
	if raw == "" {
		return unlockServices
	}
	wanted := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		if id := strings.TrimSpace(part); id != "" {
			wanted[id] = true
		}
	}
	out := make([]unlockService, 0, len(wanted))
	for _, svc := range unlockServices {
		if wanted[svc.ID] {
			out = append(out, svc)
		}
	}
	return out
}

func runUnlockChecks(ctx context.Context, client *http.Client, services []unlockService) []unlockItem {
	items := make([]unlockItem, len(services))
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func(idx int, target unlockService) {
			defer wg.Done()
			item := target.Probe(ctx, client)
			item.ID = target.ID
			item.Name = target.Name
			items[idx] = item
		}(i, svc)
	}
	wg.Wait()
	return items
}

func (a *App) handleAccessUnlock(w http.ResponseWriter, r *http.Request) {
	if !a.core.Running() {
		writeErr(w, http.StatusBadRequest, "内核未运行，无法进行解锁检测")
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
	client.Timeout = 8 * time.Second
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	items := runUnlockChecks(ctx, client, selectedUnlockServices(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"items":      items,
		"checked_at": time.Now().Format(time.RFC3339),
	})
}
