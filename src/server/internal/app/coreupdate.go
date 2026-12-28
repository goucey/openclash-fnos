package app

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	maxCoreDownloadSize = 80 << 20  // mihomo 压缩包下载上限
	maxCoreBinarySize   = 200 << 20 // 解压后的二进制上限
)

// githubReleaseURL 指向 MetaCubeX/mihomo 的最新 Release API；单元测试中可替换为本地 httptest 地址。
var githubReleaseURL = "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"

const (
	coreSourceAuto   = "auto"   // 自动多线路：GitHub 原始地址 + 内置镜像前缀
	coreSourceGitHub = "github" // GitHub 官方直连
	coreSourceCustom = "custom" // 自定义线路前缀
)

// coreAutoPrefixes 是自动多线路模式下的内置镜像前缀（与 Clash Verge Rev 同源思路：前缀 + GitHub 原始地址）。
var coreAutoPrefixes = []string{"https://gh-proxy.org/", "https://update.hwdns.net/"}

func coreSourceLabel(source string) string {
	switch source {
	case coreSourceGitHub:
		return "GitHub 官方直连"
	case coreSourceCustom:
		return "自定义线路"
	default:
		return "自动多线路"
	}
}

func normalizeCoreSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case coreSourceGitHub:
		return coreSourceGitHub
	case coreSourceCustom:
		return coreSourceCustom
	default:
		return coreSourceAuto
	}
}

func normalizeCorePrefixes(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, raw := range list {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if !strings.HasSuffix(p, "/") {
			p += "/"
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func resolveCorePrefixes(s Settings) []string {
	switch normalizeCoreSource(s.CoreSource) {
	case coreSourceGitHub:
		return []string{""}
	case coreSourceCustom:
		custom := normalizeCorePrefixes(s.CoreSourcePrefixes)
		if len(custom) == 0 {
			return []string{""}
		}
		return custom
	default:
		return append([]string{""}, coreAutoPrefixes...)
	}
}

// coreCandidateURLs 按当前内核来源配置生成候选地址（仅对 GitHub 域名拼接线路前缀；原始地址始终作为最后兜底）。
func coreCandidateURLs(s Settings, rawURL string) []string {
	raw := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(raw, "https://github.com/") && !strings.HasPrefix(raw, "https://api.github.com/") {
		return []string{raw}
	}
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, prefix := range resolveCorePrefixes(s) {
		add(prefix + raw)
	}
	// 自定义 / 线路失效时回退 GitHub 原始地址
	add(raw)
	return out
}

func managedCoreDir(p Paths) string      { return filepath.Join(p.DataDir, "core") }
func managedCorePath(p Paths) string     { return filepath.Join(p.DataDir, "core", "mihomo") }
func managedCoreMetaPath(p Paths) string { return filepath.Join(p.DataDir, "core", "meta.json") }

// ManagedCoreMeta 记录在线更新的 mihomo 内核信息。
type ManagedCoreMeta struct {
	Version     string    `json:"version"`
	Asset       string    `json:"asset"`
	SHA256      string    `json:"sha256"`
	Size        int64     `json:"size"`
	InstalledAt time.Time `json:"installed_at"`
}

func loadManagedCoreMeta(p Paths) (ManagedCoreMeta, bool) {
	var m ManagedCoreMeta
	data, err := os.ReadFile(managedCoreMetaPath(p))
	if err != nil {
		return m, false
	}
	if json.Unmarshal(data, &m) != nil {
		return m, false
	}
	return m, true
}

// effectiveCorePath 返回实际使用的内核路径：数据目录中的在线更新版本优先，其次为应用包内置版本。
func (c *Core) effectiveCorePath() string {
	mp := managedCorePath(c.paths)
	if st, err := os.Stat(mp); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
		return mp
	}
	return c.paths.CorePath
}

func (c *Core) coreSource() string {
	if c.effectiveCorePath() == managedCorePath(c.paths) {
		return "managed"
	}
	return "bundled"
}

var mihomoVersionRe = regexp.MustCompile(`(?i)\bv(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.\-]+)?)`)

// parseMihomoVersion 从 `mihomo -v` 输出中解析版本号（如 Mihomo Meta v1.19.36 linux amd64 ...）。
func parseMihomoVersion(out string) string {
	m := mihomoVersionRe.FindStringSubmatch(out)
	if len(m) < 2 {
		return ""
	}
	return "v" + m[1]
}

func normalizeCoreVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if !strings.HasPrefix(v, "v") && !strings.HasPrefix(v, "V") {
		return "v" + v
	}
	return "v" + v[1:]
}

// coreBinaryVersion 执行内核的 `-v` 参数并解析版本；失败返回空字符串。
func coreBinaryVersion(path string) string {
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-v").CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return parseMihomoVersion(string(out))
}

// compareCoreVersions 比较两个版本号（忽略前导 v 与预发布后缀），返回 -1 / 0 / 1。
func compareCoreVersions(a, b string) int {
	parse := func(v string) []int {
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
		if i := strings.IndexAny(v, "-+"); i >= 0 {
			v = v[:i]
		}
		parts := strings.Split(v, ".")
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

type ghAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"` // GitHub API 提供的资产摘要，形如 sha256:<hex>
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName string    `json:"tag_name"`
	HTMLURL string    `json:"html_url"`
	Assets  []ghAsset `json:"assets"`
}

// mihomoAssetName 返回指定架构对应的 mihomo Release 文件名。
func mihomoAssetName(tag, goarch string) string {
	if goarch == "arm64" {
		return "mihomo-linux-arm64-" + tag + ".gz"
	}
	return "mihomo-linux-amd64-compatible-" + tag + ".gz"
}

// pickReleaseAsset 从 Release 资产中选择适配当前架构的 mihomo 内核（amd64 优先 compatible 版本）。
func pickReleaseAsset(rel ghRelease, goarch string) (ghAsset, bool) {
	tag := strings.TrimSpace(rel.TagName)
	if tag == "" {
		return ghAsset{}, false
	}
	if goarch != "amd64" && goarch != "arm64" {
		return ghAsset{}, false
	}
	wanted := mihomoAssetName(tag, goarch)
	for _, a := range rel.Assets {
		if a.Name == wanted {
			return a, true
		}
	}
	if goarch == "amd64" {
		alt := "mihomo-linux-amd64-" + tag + ".gz"
		for _, a := range rel.Assets {
			if a.Name == alt {
				return a, true
			}
		}
	}
	return ghAsset{}, false
}

func fetchLatestMihomoReleaseFrom(ctx context.Context, apiURL string) (ghRelease, error) {
	var rel ghRelease
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return rel, err
	}
	req.Header.Set("User-Agent", "openclash-fnos")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return rel, fmt.Errorf("无法访问 GitHub API：%v（请确认 NAS 可访问 GitHub，或稍后重试）", simplifyNetError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return rel, fmt.Errorf("GitHub API 返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return rel, fmt.Errorf("读取 GitHub API 响应失败：%v", err)
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return rel, fmt.Errorf("解析 GitHub API 响应失败：%v", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return rel, errors.New("GitHub API 响应缺少版本号")
	}
	return rel, nil
}

// fetchLatestMihomoRelease 按候选线路顺序请求 Release API，任一线路成功即返回。
func fetchLatestMihomoRelease(ctx context.Context, apiURLs []string) (ghRelease, error) {
	var lastErr error
	for _, u := range apiURLs {
		rel, err := fetchLatestMihomoReleaseFrom(ctx, u)
		if err == nil {
			return rel, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的内核更新线路")
	}
	return ghRelease{}, lastErr
}

// downloadCoreArchive 从单个线路下载内核压缩包到临时文件，校验大小与可选 SHA-256 摘要。
func downloadCoreArchive(ctx context.Context, asset ghAsset, rawURL, destDir string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("内核下载地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "openclash-fnos")
	// 大文件下载由请求 context 控制超时，避免 4 分钟客户端整体超时中断读取响应体
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载 mihomo 失败：%v", simplifyNetError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 mihomo 失败：服务器返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxCoreDownloadSize {
		return "", fmt.Errorf("内核压缩包超过 %d MB 限制", maxCoreDownloadSize>>20)
	}

	gzFile, err := os.CreateTemp(destDir, ".core-gz-*")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败：%v", err)
	}
	gzName := gzFile.Name()
	gzHasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(gzFile, gzHasher), io.LimitReader(resp.Body, maxCoreDownloadSize+1))
	closeErr := gzFile.Close()
	if copyErr != nil {
		os.Remove(gzName)
		return "", fmt.Errorf("下载 mihomo 失败：%v", copyErr)
	}
	if closeErr != nil {
		os.Remove(gzName)
		return "", fmt.Errorf("写入内核压缩包失败：%v", closeErr)
	}
	if n > maxCoreDownloadSize {
		os.Remove(gzName)
		return "", fmt.Errorf("内核压缩包超过 %d MB 限制", maxCoreDownloadSize>>20)
	}
	if asset.Size > 0 && n != asset.Size {
		os.Remove(gzName)
		return "", fmt.Errorf("下载的 mihomo 压缩包大小（%d）与 Release 声明（%d）不一致，下载可能不完整", n, asset.Size)
	}
	if digest := strings.TrimSpace(asset.Digest); digest != "" {
		parts := strings.SplitN(digest, ":", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "sha256") {
			os.Remove(gzName)
			return "", fmt.Errorf("Release 资产摘要算法不受支持：%s", digest)
		}
		want := strings.ToLower(strings.TrimSpace(parts[1]))
		got := hex.EncodeToString(gzHasher.Sum(nil))
		if got != want {
			os.Remove(gzName)
			return "", fmt.Errorf("mihomo 压缩包 SHA-256 校验失败（期望 %s，实际 %s）", want, got)
		}
	}
	return gzName, nil
}

// downloadAndPrepareCoreFrom 依次尝试候选线路下载指定 Release 资产并解压为可执行文件，校验 `-v` 版本与 Release 一致后返回临时文件路径、SHA256 与大小。
func downloadAndPrepareCoreFrom(ctx context.Context, asset ghAsset, latestVersion, destDir string, rawURLs []string) (binPath, sha string, size int64, err error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", "", 0, fmt.Errorf("创建内核目录失败：%v", err)
	}
	var gzName string
	var lastErr error
	for _, raw := range rawURLs {
		name, derr := downloadCoreArchive(ctx, asset, raw, destDir)
		if derr == nil {
			gzName = name
			break
		}
		lastErr = derr
	}
	if gzName == "" {
		if lastErr == nil {
			lastErr = errors.New("内核下载地址无效")
		}
		return "", "", 0, lastErr
	}
	defer os.Remove(gzName)

	f, err := os.Open(gzName)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return "", "", 0, errors.New("mihomo 内核压缩包损坏（gzip 校验失败）")
	}
	defer gzr.Close()

	binTmp, err := os.CreateTemp(destDir, ".core-bin-*")
	if err != nil {
		return "", "", 0, fmt.Errorf("创建临时文件失败：%v", err)
	}
	binName := binTmp.Name()
	fail := func(e error) (string, string, int64, error) {
		binTmp.Close()
		os.Remove(binName)
		return "", "", 0, e
	}
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(binTmp, hasher), io.LimitReader(gzr, maxCoreBinarySize+1))
	if err != nil {
		return fail(fmt.Errorf("解压 mihomo 失败：%v", err))
	}
	if err := binTmp.Close(); err != nil {
		return fail(fmt.Errorf("写入 mihomo 失败：%v", err))
	}
	if written > maxCoreBinarySize {
		return fail(fmt.Errorf("解压后的 mihomo 超过 %d MB 限制", maxCoreBinarySize>>20))
	}
	if written == 0 {
		return fail(errors.New("解压后的 mihomo 内核为空"))
	}
	if err := os.Chmod(binName, 0o755); err != nil {
		return fail(fmt.Errorf("设置内核可执行权限失败：%v", err))
	}
	gotVersion := coreBinaryVersion(binName)
	if gotVersion == "" {
		return fail(errors.New("下载的 mihomo 内核无法运行（版本检查失败），可能是架构不匹配或文件损坏"))
	}
	if latestVersion != "" && compareCoreVersions(gotVersion, latestVersion) != 0 {
		return fail(fmt.Errorf("下载的 mihomo 版本（%s）与最新 Release（%s）不一致", gotVersion, latestVersion))
	}
	return binName, hex.EncodeToString(hasher.Sum(nil)), written, nil
}

// downloadAndPrepareCore 使用资产自带下载地址下载并准备内核（兼容单线路调用与单元测试）。
func downloadAndPrepareCore(ctx context.Context, asset ghAsset, latestVersion, destDir string) (binPath, sha string, size int64, err error) {
	return downloadAndPrepareCoreFrom(ctx, asset, latestVersion, destDir, []string{asset.BrowserDownloadURL})
}

// CoreInfoResponse 返回内核版本、来源与在线更新记录。
type CoreInfoResponse struct {
	Running            bool       `json:"running"`
	Source             string     `json:"source"`
	ActivePath         string     `json:"active_path"`
	Version            string     `json:"version"`
	BundledVersion     string     `json:"bundled_version"`
	ManagedVersion     string     `json:"managed_version,omitempty"`
	ManagedInstalledAt *time.Time `json:"managed_installed_at,omitempty"`
	ManagedAsset       string     `json:"managed_asset,omitempty"`
	ManagedSHA256      string     `json:"managed_sha256,omitempty"`
	UpdateSource       string     `json:"update_source"`
	UpdatePrefixes     []string   `json:"update_prefixes"`
}

func (a *App) coreSourceSettings() Settings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

func (a *App) coreInfo() CoreInfoResponse {
	st := a.core.Status()
	active := a.core.effectiveCorePath()
	version := st.Version
	if version == "" {
		version = coreBinaryVersion(active)
	}
	s := a.coreSourceSettings()
	prefixes := normalizeCorePrefixes(s.CoreSourcePrefixes)
	if prefixes == nil {
		prefixes = []string{}
	}
	info := CoreInfoResponse{
		Running:        st.Running,
		Source:         a.core.coreSource(),
		ActivePath:     active,
		Version:        version,
		BundledVersion: coreBinaryVersion(a.paths.CorePath),
		UpdateSource:   normalizeCoreSource(s.CoreSource),
		UpdatePrefixes: prefixes,
	}
	if meta, ok := loadManagedCoreMeta(a.paths); ok {
		info.ManagedVersion = meta.Version
		t := meta.InstalledAt
		info.ManagedInstalledAt = &t
		info.ManagedAsset = meta.Asset
		info.ManagedSHA256 = meta.SHA256
	} else if info.Source == "managed" {
		info.ManagedVersion = coreBinaryVersion(managedCorePath(a.paths))
	}
	return info
}

func (a *App) handleCoreInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.coreInfo())
}

type coreSourceConfigRequest struct {
	Source   *string  `json:"source"`
	Prefixes []string `json:"prefixes"`
}

func (a *App) handleCoreSourceConfig(w http.ResponseWriter, r *http.Request) {
	var req coreSourceConfigRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.Lock()
	prev := a.settings
	next := a.settings
	if req.Source != nil {
		raw := strings.ToLower(strings.TrimSpace(*req.Source))
		if raw != coreSourceAuto && raw != coreSourceGitHub && raw != coreSourceCustom {
			a.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "内核更新来源仅支持 auto / github / custom")
			return
		}
		next.CoreSource = raw
	}
	if req.Prefixes != nil {
		next.CoreSourcePrefixes = normalizeCorePrefixes(req.Prefixes)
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
		writeErr(w, http.StatusInternalServerError, "保存内核更新来源失败：%v", err)
		return
	}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": a.coreInfo()})
}

type coreUpdateCheckResponse struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	HasUpdate      bool   `json:"has_update"`
	AssetName      string `json:"asset_name"`
	AssetSize      int64  `json:"asset_size"`
	ReleaseURL     string `json:"release_url,omitempty"`
}

func (a *App) handleCoreUpdateCheck(w http.ResponseWriter, r *http.Request) {
	rel, err := fetchLatestMihomoRelease(r.Context(), coreCandidateURLs(a.coreSourceSettings(), githubReleaseURL))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "%s", err.Error())
		return
	}
	asset, ok := pickReleaseAsset(rel, runtime.GOARCH)
	if !ok {
		writeErr(w, http.StatusNotFound, "GitHub Release %s 中未找到适配当前架构（%s）的 mihomo 内核文件", rel.TagName, runtime.GOARCH)
		return
	}
	info := a.coreInfo()
	latest := normalizeCoreVersion(rel.TagName)
	cur := normalizeCoreVersion(info.Version)
	writeJSON(w, http.StatusOK, coreUpdateCheckResponse{
		CurrentVersion: cur,
		LatestVersion:  latest,
		HasUpdate:      cur == "" || compareCoreVersions(latest, cur) > 0,
		AssetName:      asset.Name,
		AssetSize:      asset.Size,
		ReleaseURL:     "https://github.com/MetaCubeX/mihomo/releases/tag/" + rel.TagName,
	})
}

func (a *App) handleCoreUpdate(w http.ResponseWriter, r *http.Request) {
	if !a.coreUpdateMu.TryLock() {
		writeErr(w, http.StatusConflict, "内核更新正在进行中，请稍候")
		return
	}
	defer a.coreUpdateMu.Unlock()

	src := a.coreSourceSettings()
	rel, err := fetchLatestMihomoRelease(r.Context(), coreCandidateURLs(src, githubReleaseURL))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "%s", err.Error())
		return
	}
	asset, ok := pickReleaseAsset(rel, runtime.GOARCH)
	if !ok {
		writeErr(w, http.StatusNotFound, "GitHub Release %s 中未找到适配当前架构（%s）的 mihomo 内核文件", rel.TagName, runtime.GOARCH)
		return
	}
	latest := normalizeCoreVersion(rel.TagName)
	info := a.coreInfo()
	if info.Version != "" && compareCoreVersions(normalizeCoreVersion(info.Version), latest) >= 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "updated": false, "version": normalizeCoreVersion(info.Version), "warnings": []string{}})
		return
	}

	downloadCtx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	dir := managedCoreDir(a.paths)
	downloadURLs := coreCandidateURLs(src, asset.BrowserDownloadURL)
	newBin, sha, size, err := downloadAndPrepareCoreFrom(downloadCtx, asset, latest, dir, downloadURLs)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "%s", err.Error())
		return
	}
	defer os.Remove(newBin) // 替换成功后该路径已被重命名，不存在时 Remove 无副作用；失败时清理临时文件

	wasRunning := a.core.Running()
	if wasRunning {
		_ = a.stopCore()
	}
	managed := managedCorePath(a.paths)
	prevBin := managed + ".prev"
	metaPath := managedCoreMetaPath(a.paths)
	prevMetaBytes, prevMetaErr := os.ReadFile(metaPath)
	hadPrev := false
	if _, err := os.Stat(managed); err == nil {
		_ = os.Remove(prevBin)
		if err := os.Rename(managed, prevBin); err == nil {
			hadPrev = true
		}
	}
	rollback := func() {
		_ = os.Remove(managed)
		if hadPrev {
			_ = os.Rename(prevBin, managed)
		}
		if prevMetaErr == nil {
			_ = atomicWriteFile(metaPath, prevMetaBytes, 0o600)
		} else {
			_ = os.Remove(metaPath)
		}
		if wasRunning {
			_ = a.startCore()
		}
	}
	if err := os.Rename(newBin, managed); err != nil {
		rollback()
		writeErr(w, http.StatusInternalServerError, "替换 mihomo 内核失败：%v", err)
		return
	}
	_ = os.Chmod(managed, 0o755)
	meta := ManagedCoreMeta{Version: latest, Asset: asset.Name, SHA256: sha, Size: size, InstalledAt: time.Now().UTC()}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	if err := atomicWriteFile(metaPath, append(metaBytes, '\n'), 0o600); err != nil {
		rollback()
		writeErr(w, http.StatusInternalServerError, "保存内核元数据失败：%v", err)
		return
	}
	if wasRunning {
		if err := a.startCore(); err != nil {
			rollback()
			writeErr(w, http.StatusBadGateway, "新内核启动失败，已自动回滚到之前的版本：%v", err)
			return
		}
	}
	_ = os.Remove(prevBin)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"updated":   true,
		"version":   latest,
		"sha256":    sha,
		"size":      size,
		"asset":     asset.Name,
		"restarted": wasRunning,
		"warnings":  []string{},
	})
}

func (a *App) handleCoreUpdateReset(w http.ResponseWriter, r *http.Request) {
	if !a.coreUpdateMu.TryLock() {
		writeErr(w, http.StatusConflict, "内核更新正在进行中，请稍候")
		return
	}
	defer a.coreUpdateMu.Unlock()

	managed := managedCorePath(a.paths)
	hadManaged := false
	if _, err := os.Stat(managed); err == nil {
		hadManaged = true
	}
	_ = os.Remove(managed + ".prev")
	wasRunning := a.core.Running()
	if wasRunning {
		_ = a.stopCore()
	}
	_ = os.Remove(managed)
	_ = os.Remove(managedCoreMetaPath(a.paths))
	warnings := []string{}
	if wasRunning {
		if err := a.startCore(); err != nil {
			warnings = append(warnings, "已恢复内置内核，但启动失败："+err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"removed":  hadManaged,
		"source":   "bundled",
		"warnings": warnings,
	})
}
