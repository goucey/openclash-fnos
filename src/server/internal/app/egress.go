package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type egressIPInfo struct {
	IP          string    `json:"ip"`
	Country     string    `json:"country,omitempty"`
	CountryCode string    `json:"country_code,omitempty"`
	Region      string    `json:"region,omitempty"`
	City        string    `json:"city,omitempty"`
	ISP         string    `json:"isp,omitempty"`
	ASN         string    `json:"asn,omitempty"`
	Org         string    `json:"org,omitempty"`
	Timezone    string    `json:"timezone,omitempty"`
	Source      string    `json:"source,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	Cached      bool      `json:"cached,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// egressService 描述一个出口 IP 检测服务及其字段归一化逻辑。
type egressService struct {
	Name  string
	URL   string
	Parse func(map[string]any) egressIPInfo
}

// egressIPServices 与 Clash Verge Rev 的 IP 检测服务列表保持一致，
// 每次查询随机打乱顺序逐个尝试，任意一个成功即返回。
var egressIPServices = []egressService{
	{Name: "api.ip.sb", URL: "https://api.ip.sb/geoip", Parse: parseIPSB},
	{Name: "ipapi.co", URL: "https://ipapi.co/json", Parse: parseIPAPICo},
	{Name: "api.ipapi.is", URL: "https://api.ipapi.is/", Parse: parseIPAPIIS},
	{Name: "ipwho.is", URL: "https://ipwho.is/", Parse: parseIPWhoIs},
	{Name: "ip.api.skk.moe", URL: "https://ip.api.skk.moe/cf-geoip", Parse: parseSKK},
	{Name: "geojs.io", URL: "https://get.geojs.io/v1/ip/geo.json", Parse: parseGeoJS},
}

func mapAt(v any, keys ...string) map[string]any {
	cur := v
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	m, _ := cur.(map[string]any)
	return m
}

func strVal(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return ""
		}
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return strings.TrimSpace(t.String())
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func strAt(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	cur := any(m)
	for i, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[k]
		if i == len(keys)-1 {
			return strVal(cur)
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatASN(raw, org string) string {
	raw = strings.TrimSpace(raw)
	org = strings.TrimSpace(org)
	if raw == "" {
		return org
	}
	upper := strings.ToUpper(raw)
	if !strings.HasPrefix(upper, "AS") {
		raw = "AS" + raw
	}
	if org != "" && !strings.Contains(strings.ToUpper(raw), strings.ToUpper(org)) {
		return raw + " " + org
	}
	return raw
}

func parseIPSB(m map[string]any) egressIPInfo {
	org := firstNonEmpty(strAt(m, "organization"), strAt(m, "isp"))
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     strAt(m, "country"),
		CountryCode: strAt(m, "country_code"),
		Region:      strAt(m, "region"),
		City:        strAt(m, "city"),
		ISP:         org,
		ASN:         formatASN(strAt(m, "asn"), firstNonEmpty(strAt(m, "asn_organization"), org)),
		Timezone:    strAt(m, "timezone"),
	}
}

func parseIPAPICo(m map[string]any) egressIPInfo {
	org := strAt(m, "org")
	rawASN := strAt(m, "asn")
	if fields := strings.Fields(rawASN); len(fields) > 1 {
		rawASN = fields[0]
	}
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     strAt(m, "country_name"),
		CountryCode: strAt(m, "country_code"),
		Region:      strAt(m, "region"),
		City:        strAt(m, "city"),
		ISP:         org,
		ASN:         formatASN(rawASN, org),
		Timezone:    strAt(m, "timezone"),
	}
}

func parseIPAPIIS(m map[string]any) egressIPInfo {
	loc := mapAt(m, "location")
	asn := mapAt(m, "asn")
	company := mapAt(m, "company")
	org := firstNonEmpty(strVal(asn["org"]), strVal(company["name"]))
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     strAt(loc, "country"),
		CountryCode: strAt(loc, "country_code"),
		Region:      strAt(loc, "state"),
		City:        strAt(loc, "city"),
		ISP:         org,
		ASN:         formatASN(strVal(asn["asn"]), strVal(asn["org"])),
		Timezone:    strAt(loc, "timezone"),
	}
}

func parseIPWhoIs(m map[string]any) egressIPInfo {
	conn := mapAt(m, "connection")
	org := firstNonEmpty(strVal(conn["org"]), strVal(conn["isp"]))
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     strAt(m, "country"),
		CountryCode: strAt(m, "country_code"),
		Region:      strAt(m, "region"),
		City:        strAt(m, "city"),
		ISP:         org,
		ASN:         formatASN(strVal(conn["asn"]), firstNonEmpty(strVal(conn["isp"]), org)),
		Timezone:    strAt(m, "timezone", "id"),
	}
}

func parseSKK(m map[string]any) egressIPInfo {
	country := strAt(m, "country")
	org := firstNonEmpty(strAt(m, "asOrg"), strAt(m, "org"))
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     country,
		CountryCode: country,
		Region:      strAt(m, "region"),
		City:        strAt(m, "city"),
		ISP:         org,
		ASN:         formatASN(strAt(m, "asn"), org),
		Timezone:    strAt(m, "timezone"),
	}
}

func parseGeoJS(m map[string]any) egressIPInfo {
	org := strAt(m, "organization_name")
	return egressIPInfo{
		IP:          strAt(m, "ip"),
		Country:     strAt(m, "country"),
		CountryCode: strAt(m, "country_code"),
		Region:      strAt(m, "region"),
		City:        strAt(m, "city"),
		ISP:         org,
		ASN:         formatASN(strAt(m, "asn"), org),
		Timezone:    strAt(m, "timezone"),
	}
}

func egressHTTPClient(mixedPort int) *http.Client {
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyURL(proxyURL),
			DialContext:           (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 6 * time.Second,
			DisableKeepAlives:     true,
		},
	}
}

func getJSONViaProxy(ctx context.Context, client *http.Client, target string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "openclash-fnos")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(dst)
}

func fetchEgressIP(ctx context.Context, mixedPort int) (egressIPInfo, error) {
	client := egressHTTPClient(mixedPort)
	services := make([]egressService, len(egressIPServices))
	copy(services, egressIPServices)
	rand.Shuffle(len(services), func(i, j int) { services[i], services[j] = services[j], services[i] })

	var errs []string
	for _, svc := range services {
		if ctx.Err() != nil {
			errs = append(errs, "请求超时")
			break
		}
		svcCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var raw map[string]any
		err := getJSONViaProxy(svcCtx, client, svc.URL, &raw)
		cancel()
		if err != nil {
			errs = append(errs, svc.Name+"："+simplifyNetError(err))
			continue
		}
		info := svc.Parse(raw)
		if strings.TrimSpace(info.IP) == "" {
			errs = append(errs, svc.Name+"：响应缺少 IP")
			continue
		}
		info.Source = svc.Name
		return info, nil
	}
	if len(errs) == 0 {
		return egressIPInfo{}, errors.New("获取出口 IP 失败：没有可用的检测服务")
	}
	return egressIPInfo{}, errors.New("获取出口 IP 失败：" + strings.Join(errs, "；"))
}

func (a *App) handleEgressIP(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	if !a.core.Running() {
		writeErr(w, http.StatusBadRequest, "内核未运行，无法获取当前代理出口 IP")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	key := fmt.Sprintf("%s|%d|%s", s.Mode, s.MixedPort, s.SelectedProfile)

	a.egressMu.Lock()
	if !refresh && a.egressCache.IP != "" && a.egressCacheKey == key && time.Since(a.egressCacheAt) < 60*time.Second {
		info := a.egressCache
		info.Cached = true
		a.egressMu.Unlock()
		writeJSON(w, http.StatusOK, info)
		return
	}
	a.egressMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	info, err := fetchEgressIP(ctx, s.MixedPort)
	if err != nil {
		// 出口探测属于非关键信息：以 200 + error 字段返回，避免浏览器因 5xx 产生控制台报错
		writeJSON(w, http.StatusOK, egressIPInfo{Error: err.Error(), UpdatedAt: time.Now()})
		return
	}
	info.UpdatedAt = time.Now()
	a.egressMu.Lock()
	a.egressCache = info
	a.egressCacheAt = time.Now()
	a.egressCacheKey = key
	a.egressMu.Unlock()
	writeJSON(w, http.StatusOK, info)
}

// invalidateEgressCache 在配置 / 模式 / 端口变化后让出口 IP 缓存失效。
func (a *App) invalidateEgressCache() {
	a.egressMu.Lock()
	a.egressCacheAt = time.Time{}
	a.egressCacheKey = ""
	a.egressMu.Unlock()
}
