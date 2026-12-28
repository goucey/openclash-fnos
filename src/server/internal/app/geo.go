package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// geoAssetSpec 描述一个 GEO 数据文件及其在 meta-rules-dat 发布包中的文件名。
type geoAssetSpec struct {
	Name   string
	Remote string
}

var geoAssetSpecs = []geoAssetSpec{
	{Name: "Country.mmdb", Remote: "country.mmdb"},
	{Name: "GeoSite.dat", Remote: "geosite.dat"},
	{Name: "GeoIP.dat", Remote: "geoip.dat"},
	{Name: "ASN.mmdb", Remote: "GeoLite2-ASN.mmdb"},
}

const (
	geoSourceVerge  = "verge"  // Clash Verge Rev 同款镜像地址（默认）
	geoSourceGitHub = "github" // GitHub 官方发布地址
	geoSourceCustom = "custom" // 用户自定义每个文件的下载地址
)

// geoPresetURLs 保存内置来源预设；每个 GEO 文件可指向不同仓库 / 镜像。
var geoPresetURLs = map[string]map[string]string{
	geoSourceVerge: {
		"Country.mmdb": "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb",
		"GeoSite.dat":  "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat",
		"GeoIP.dat":    "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat",
		"ASN.mmdb":     "https://github.com/xishang0128/geoip/releases/download/latest/GeoLite2-ASN.mmdb",
	},
	geoSourceGitHub: {
		"Country.mmdb": "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/country.mmdb",
		"GeoSite.dat":  "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat",
		"GeoIP.dat":    "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geoip.dat",
		"ASN.mmdb":     "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb",
	},
}

// geoUpdateBaseURL 用于测试或环境覆盖：非空时所有 GEO 文件统一走该基地址 + Remote 文件名。
var geoUpdateBaseURL = ""

func geoSourceLabel(source string) string {
	switch source {
	case geoSourceGitHub:
		return "GitHub 官方"
	case geoSourceCustom:
		return "自定义"
	default:
		return "默认（Clash Verge 镜像）"
	}
}

func normalizeGeoSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case geoSourceGitHub:
		return geoSourceGitHub
	case geoSourceCustom:
		return geoSourceCustom
	default:
		return geoSourceVerge
	}
}

// geoResolveURLs 返回当前设置下每个 GEO 文件的最终下载地址。
func geoResolveURLs(s Settings) map[string]string {
	out := make(map[string]string, len(geoAssetSpecs))
	if override := strings.TrimRight(strings.TrimSpace(geoUpdateBaseURL), "/"); override != "" {
		for _, spec := range geoAssetSpecs {
			out[spec.Name] = override + "/" + spec.Remote
		}
		return out
	}
	if normalizeGeoSource(s.GeoSource) == geoSourceCustom {
		fallback := geoPresetURLs[geoSourceVerge]
		for _, spec := range geoAssetSpecs {
			u := strings.TrimSpace(s.GeoSourceURLs[spec.Name])
			if u == "" {
				u = fallback[spec.Name]
			}
			out[spec.Name] = u
		}
		return out
	}
	preset := geoPresetURLs[normalizeGeoSource(s.GeoSource)]
	for _, spec := range geoAssetSpecs {
		out[spec.Name] = preset[spec.Name]
	}
	return out
}

func validateGeoURL(raw string) error {
	u, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("仅支持 http:// 或 https:// 开头的完整地址")
	}
	return nil
}

type geoFileInfo struct {
	Name        string `json:"name"`
	Exists      bool   `json:"exists"`
	Size        int64  `json:"size"`
	ModTime     int64  `json:"mod_time"`
	Source      string `json:"source"` // bundled / online / missing
	BundledSize int64  `json:"bundled_size"`
}

type geoInfoResponse struct {
	Dir           string        `json:"dir"`
	Files         []geoFileInfo `json:"files"`
	Source        string        `json:"source"` // bundled / online / mixed / missing
	UpdatedAt     int64         `json:"updated_at"`
	AutoUpdate    bool          `json:"auto_update"`
	IntervalHours int           `json:"interval_hours"`
	Repo          string        `json:"repo"`
	Mirror        string        `json:"mirror"`
	// GEO 更新来源配置与各预设 / 最终下载地址
	SourcePreset string                       `json:"source_preset"`
	SourceURLs   map[string]string            `json:"source_urls"`
	CustomURLs   map[string]string            `json:"source_custom_urls"`
	Presets      map[string]map[string]string `json:"presets"`
}

func geoFileSource(dataPath, assetPath string) (exists bool, size int64, modTime int64, source string, bundledSize int64) {
	ast, aerr := os.Stat(assetPath)
	if aerr == nil && !ast.IsDir() {
		bundledSize = ast.Size()
	}
	dst, derr := os.Stat(dataPath)
	if derr != nil || dst.IsDir() {
		return false, 0, 0, "missing", bundledSize
	}
	exists = true
	size = dst.Size()
	modTime = dst.ModTime().Unix()
	if ast != nil && bundledSize > 0 && size == bundledSize {
		source = "bundled"
	} else {
		source = "online"
	}
	return
}

func (a *App) geoInfo() geoInfoResponse {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	geoAuto := s.GeoAutoUpdate
	geoInterval := s.GeoUpdateIntervalHours
	if geoInterval <= 0 {
		geoInterval = 24
	}
	preset := normalizeGeoSource(s.GeoSource)
	custom := make(map[string]string, len(geoAssetSpecs))
	for _, spec := range geoAssetSpecs {
		if v := strings.TrimSpace(s.GeoSourceURLs[spec.Name]); v != "" {
			custom[spec.Name] = v
		}
	}
	presets := make(map[string]map[string]string, len(geoPresetURLs))
	for k, v := range geoPresetURLs {
		m := make(map[string]string, len(v))
		for name, u := range v {
			m[name] = u
		}
		presets[k] = m
	}
	resp := geoInfoResponse{
		Dir:           a.paths.DataDir,
		AutoUpdate:    geoAuto,
		IntervalHours: geoInterval,
		Repo:          "MetaCubeX/meta-rules-dat",
		Mirror:        geoSourceLabel(preset),
		SourcePreset:  preset,
		SourceURLs:    geoResolveURLs(s),
		CustomURLs:    custom,
		Presets:       presets,
	}
	online, bundled := 0, 0
	for _, spec := range geoAssetSpecs {
		dataPath := filepath.Join(a.paths.DataDir, spec.Name)
		assetPath := filepath.Join(a.paths.AssetsDir, spec.Name)
		exists, size, modTime, source, bundledSize := geoFileSource(dataPath, assetPath)
		item := geoFileInfo{
			Name:        spec.Name,
			Exists:      exists,
			Size:        size,
			ModTime:     modTime,
			Source:      source,
			BundledSize: bundledSize,
		}
		if modTime > resp.UpdatedAt {
			resp.UpdatedAt = modTime
		}
		switch source {
		case "online":
			online++
		case "bundled":
			bundled++
		}
		resp.Files = append(resp.Files, item)
	}
	switch {
	case online > 0 && bundled > 0:
		resp.Source = "mixed"
	case online > 0:
		resp.Source = "online"
	case bundled > 0:
		resp.Source = "bundled"
	default:
		resp.Source = "missing"
	}
	return resp
}

func (a *App) handleGeoInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.geoInfo())
}

type geoUpdateRequest struct {
	Files []string `json:"files"`
}

type geoUpdateResponse struct {
	OK       bool            `json:"ok"`
	Updated  []string        `json:"updated"`
	Info     geoInfoResponse `json:"info"`
	Warnings []string        `json:"warnings,omitempty"`
}

type geoConfigRequest struct {
	AutoUpdate    *bool             `json:"auto_update"`
	IntervalHours *int              `json:"interval_hours"`
	Source        *string           `json:"source"`
	URLs          map[string]string `json:"urls"`
}

func (a *App) downloadGeoAssets(ctx context.Context, names []string) (map[string][]byte, error) {
	// GEO 数据文件体积较大（如 GeoIP.dat），下载耗时可能远超普通 API 请求；
	// 这里复用底层 Transport，但取消客户端整体超时，改由请求 context 统一控制，
	// 避免读取响应体阶段被较短的 Client.Timeout 中断。
	client := &http.Client{}
	if a.httpClient != nil {
		c := *a.httpClient
		c.Timeout = 0
		client = &c
	}
	selected := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		found := false
		for _, spec := range geoAssetSpecs {
			if spec.Name == n {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("不支持的 GEO 数据文件：%s", n)
		}
		selected[n] = true
	}
	a.mu.RLock()
	settings := a.settings
	a.mu.RUnlock()
	urls := geoResolveURLs(settings)
	results := make(map[string][]byte, len(geoAssetSpecs))
	const maxGeoBytes = 128 << 20
	for _, spec := range geoAssetSpecs {
		if len(selected) > 0 && !selected[spec.Name] {
			continue
		}
		downloadURL := urls[spec.Name]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
		if err != nil {
			return nil, fmt.Errorf("构造 GEO 下载请求失败（%s）：%v", spec.Name, err)
		}
		req.Header.Set("User-Agent", "openclash-fnos/"+a.version)
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("下载 %s 失败：%v", spec.Name, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGeoBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("读取 %s 响应失败：%v", spec.Name, readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("下载 %s 失败：HTTP %d", spec.Name, resp.StatusCode)
		}
		if len(body) == 0 {
			return nil, fmt.Errorf("下载 %s 失败：响应内容为空", spec.Name)
		}
		if len(body) > maxGeoBytes {
			return nil, fmt.Errorf("下载 %s 失败：文件超过大小限制", spec.Name)
		}
		results[spec.Name] = body
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("未选择需要更新的 GEO 数据文件")
	}
	return results, nil
}

// applyGeoAssets 把下载结果原子写入数据目录；写入失败时回滚已写入文件。
func (a *App) applyGeoAssets(files map[string][]byte) ([]string, error) {
	if err := os.MkdirAll(a.paths.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败：%v", err)
	}
	type backup struct {
		path    string
		existed bool
		data    []byte
	}
	backups := make([]backup, 0, len(files))
	updated := make([]string, 0, len(files))
	for _, spec := range geoAssetSpecs {
		data, ok := files[spec.Name]
		if !ok {
			continue
		}
		dst := filepath.Join(a.paths.DataDir, spec.Name)
		b := backup{path: dst}
		if old, err := os.ReadFile(dst); err == nil {
			b.existed = true
			b.data = old
		}
		backups = append(backups, b)
		if err := atomicWriteFile(dst, data, 0o644); err != nil {
			for i := len(backups) - 1; i >= 0; i-- {
				bk := backups[i]
				if bk.existed {
					_ = atomicWriteFile(bk.path, bk.data, 0o644)
				} else {
					_ = os.Remove(bk.path)
				}
			}
			return nil, fmt.Errorf("写入 %s 失败：%v", spec.Name, err)
		}
		updated = append(updated, spec.Name)
	}
	return updated, nil
}

func (a *App) handleGeoUpdate(w http.ResponseWriter, r *http.Request) {
	if !a.geoUpdateMu.TryLock() {
		writeErr(w, http.StatusConflict, "GEO 数据更新正在进行中，请稍候")
		return
	}
	defer a.geoUpdateMu.Unlock()
	var req geoUpdateRequest
	if r.Body != nil {
		if derr := json.NewDecoder(r.Body).Decode(&req); derr != nil && derr != io.EOF {
			writeErr(w, http.StatusBadRequest, "请求格式无效：%v", derr)
			return
		}
	}
	a.geoLastAttempt = time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	files, err := a.downloadGeoAssets(ctx, req.Files)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "%s", err.Error())
		return
	}
	updated, err := a.applyGeoAssets(files)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%s", err.Error())
		return
	}
	warnings := []string{}
	if a.core != nil && a.core.Running() {
		if err := a.restartCore(); err != nil {
			warnings = append(warnings, "GEO 数据已更新，但内核重启失败："+err.Error())
		}
	}
	writeJSON(w, http.StatusOK, geoUpdateResponse{
		OK:       true,
		Updated:  updated,
		Info:     a.geoInfo(),
		Warnings: warnings,
	})
}

func (a *App) handleGeoConfig(w http.ResponseWriter, r *http.Request) {
	var req geoConfigRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.Lock()
	prev := a.settings
	next := a.settings
	if req.AutoUpdate != nil {
		next.GeoAutoUpdate = *req.AutoUpdate
	}
	if req.IntervalHours != nil {
		next.GeoUpdateIntervalHours = *req.IntervalHours
	}
	if req.Source != nil {
		raw := strings.ToLower(strings.TrimSpace(*req.Source))
		if raw != geoSourceVerge && raw != geoSourceGitHub && raw != geoSourceCustom {
			a.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "GEO 更新来源仅支持 verge / github / custom")
			return
		}
		next.GeoSource = raw
	}
	if req.URLs != nil {
		custom := map[string]string{}
		for _, spec := range geoAssetSpecs {
			if v := strings.TrimSpace(req.URLs[spec.Name]); v != "" {
				custom[spec.Name] = v
			}
		}
		next.GeoSourceURLs = custom
	}
	a.settings = next
	if err := ValidateSettings(next); err != nil {
		a.settings = prev
		a.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if err := saveSettings(a.paths, next); err != nil {
		a.settings = prev
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存 GEO 设置失败：%v", err)
		return
	}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": a.geoInfo()})
}

func (a *App) runDueGeoUpdate() {
	a.mu.RLock()
	enabled := a.settings.GeoAutoUpdate
	interval := a.settings.GeoUpdateIntervalHours
	a.mu.RUnlock()
	if !enabled || interval <= 0 {
		return
	}
	info := a.geoInfo()
	last := time.Unix(info.UpdatedAt, 0)
	if a.geoLastAttempt.After(last) {
		last = a.geoLastAttempt
	}
	if time.Since(last) < time.Duration(interval)*time.Hour {
		return
	}
	if !a.geoUpdateMu.TryLock() {
		return
	}
	defer a.geoUpdateMu.Unlock()
	a.geoLastAttempt = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	files, err := a.downloadGeoAssets(ctx, nil)
	if err != nil {
		log.Printf("GEO 自动更新下载失败：%v", err)
		return
	}
	if _, err := a.applyGeoAssets(files); err != nil {
		log.Printf("GEO 自动更新写入失败：%v", err)
		return
	}
	if a.core != nil && a.core.Running() {
		if err := a.restartCore(); err != nil {
			log.Printf("GEO 自动更新后重启内核失败：%v", err)
		}
	}
}

// restoreBundledGeo 恢复随应用包内置的 GEO 数据：内置存在的覆盖回去，仅在线下载的额外文件删除。
func (a *App) restoreBundledGeo() ([]string, error) {
	if err := os.MkdirAll(a.paths.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败：%v", err)
	}
	changed := []string{}
	for _, spec := range geoAssetSpecs {
		src := filepath.Join(a.paths.AssetsDir, spec.Name)
		dst := filepath.Join(a.paths.DataDir, spec.Name)
		st, err := os.Stat(src)
		if err == nil && !st.IsDir() {
			data, rerr := os.ReadFile(src)
			if rerr != nil {
				return nil, fmt.Errorf("读取内置 %s 失败：%v", spec.Name, rerr)
			}
			if cur, cerr := os.ReadFile(dst); cerr != nil || string(cur) != string(data) {
				if werr := atomicWriteFile(dst, data, 0o644); werr != nil {
					return nil, fmt.Errorf("恢复内置 %s 失败：%v", spec.Name, werr)
				}
				changed = append(changed, spec.Name)
			}
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			if rerr := os.Remove(dst); rerr != nil {
				return nil, fmt.Errorf("移除在线 GEO 文件 %s 失败：%v", spec.Name, rerr)
			}
			changed = append(changed, spec.Name)
		}
	}
	return changed, nil
}

func (a *App) handleGeoReset(w http.ResponseWriter, r *http.Request) {
	if !a.geoUpdateMu.TryLock() {
		writeErr(w, http.StatusConflict, "GEO 数据更新正在进行中，请稍候")
		return
	}
	defer a.geoUpdateMu.Unlock()
	changed, err := a.restoreBundledGeo()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "%s", err.Error())
		return
	}
	warnings := []string{}
	if a.core != nil && a.core.Running() {
		if err := a.restartCore(); err != nil {
			warnings = append(warnings, "GEO 数据已恢复内置，但内核重启失败："+err.Error())
		}
	}
	writeJSON(w, http.StatusOK, geoUpdateResponse{
		OK:       true,
		Updated:  changed,
		Info:     a.geoInfo(),
		Warnings: warnings,
	})
}
