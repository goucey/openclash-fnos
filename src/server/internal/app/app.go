package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Subscription 描述一个订阅源及其最近一次更新结果。
type Subscription struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	Profile       string `json:"profile"`
	UserAgent     string `json:"user_agent,omitempty"`
	IntervalHours int    `json:"interval_hours"`
	ETag          string `json:"etag,omitempty"`
	LastModified  string `json:"last_modified,omitempty"`
	// subscription-userinfo 响应头中的流量与到期信息（原始字节 / Unix 秒）
	Upload        int64      `json:"upload,omitempty"`
	Download      int64      `json:"download,omitempty"`
	Total         int64      `json:"total,omitempty"`
	Expire        int64      `json:"expire,omitempty"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastStatus    string     `json:"last_status,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

type subscriptionFile struct {
	Subscriptions []Subscription `json:"subscriptions"`
}

// App 汇总配置、订阅、内核与 HTTP 服务所需的全部运行时对象。
type App struct {
	paths   Paths
	version string

	mu                sync.RWMutex
	settings          Settings
	subs              []Subscription
	overwrite         OverwriteConfig
	enhancements      map[string]ProfileEnhancement
	globalEnhancement GlobalEnhancement

	profiles *ProfileStore
	core     *Core

	downloadMu     sync.Mutex // 串行化订阅下载，避免并发写同一配置文件
	coreUpdateMu   sync.Mutex // 串行化内核在线更新 / 恢复操作
	geoUpdateMu    sync.Mutex // 串行化 GEO 数据在线更新 / 恢复操作
	geoLastAttempt time.Time

	// 可选 TUN / TProxy 辅助 helper
	helperSocket  string
	tunMu         sync.Mutex
	tunLastErr    string
	tproxyMu      sync.Mutex
	tproxyLastErr string

	// 概览页“当前代理 IP”查询缓存
	egressMu       sync.Mutex
	egressCache    egressIPInfo
	egressCacheAt  time.Time
	egressCacheKey string

	httpClient *http.Client
	startedAt  time.Time

	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewApp 加载磁盘上的设置与订阅，并初始化目录。
func NewApp(paths Paths, version string) (*App, error) {
	for _, d := range []string{paths.ConfigDir, paths.DataDir, paths.RuntimeDir, paths.LogsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("创建目录 %s 失败：%w", d, err)
		}
	}
	// 运行目录包含控制接口 Socket 与含密钥的运行配置，仅允许包用户访问
	_ = os.Chmod(paths.RuntimeDir, 0o700)
	ps := NewProfileStore(paths.ProfilesDir)
	if err := ps.EnsureDir(); err != nil {
		return nil, fmt.Errorf("创建配置目录失败：%w", err)
	}

	s, exists, err := loadSettings(paths)
	if err != nil {
		return nil, err
	}
	if !exists {
		if err := saveSettings(paths, s); err != nil {
			return nil, fmt.Errorf("写入默认设置失败：%w", err)
		}
	}
	if err := ValidateSettings(s); err != nil {
		// 手工改坏设置文件时保留备份并回退默认值，保证应用仍能启动
		log.Printf("settings.json 无效（%v），已备份并回退为默认设置", err)
		_ = os.Rename(settingsPath(paths), settingsPath(paths)+".invalid")
		s = DefaultSettings()
		if err := saveSettings(paths, s); err != nil {
			return nil, err
		}
	}

	subs, err := loadSubscriptions(paths)
	if err != nil {
		log.Printf("subscriptions.json 解析失败（%v），已备份并使用空订阅列表", err)
		_ = os.Rename(subscriptionsPath(paths), subscriptionsPath(paths)+".invalid")
		subs = []Subscription{}
	}

	ov, ovErr := loadOverwrite(paths)
	if ovErr != nil {
		log.Printf("overwrite.json 解析失败（%v），已备份并使用默认覆写配置", ovErr)
		_ = os.Rename(overwritePath(paths), overwritePath(paths)+".invalid")
		ov = defaultOverwrite()
	}

	enhancements, enhErr := loadEnhancements(paths)
	if enhErr != nil {
		log.Printf("enhancements.json 解析失败（%v），已备份并使用空增强配置", enhErr)
		_ = os.Rename(enhancementsPath(paths), enhancementsPath(paths)+".invalid")
		enhancements = map[string]ProfileEnhancement{}
	}
	globalEnh, globalErr := loadGlobalEnhancement(paths)
	if globalErr != nil {
		log.Printf("global-enhancement.json 解析失败（%v），已备份并使用空全局增强", globalErr)
		_ = os.Rename(globalEnhancementPath(paths), globalEnhancementPath(paths)+".invalid")
		globalEnh = GlobalEnhancement{}
	}

	a := &App{
		paths:             paths,
		version:           version,
		settings:          s,
		subs:              subs,
		overwrite:         ov,
		enhancements:      enhancements,
		globalEnhancement: globalEnh,
		profiles:          ps,
		core:              NewCore(paths),
		helperSocket:      strings.TrimSpace(os.Getenv("OPENCODE_HELPER_SOCKET")),
		httpClient:        &http.Client{Timeout: 30 * time.Second},
		startedAt:         time.Now(),
		stopCh:            make(chan struct{}),
	}

	// 当前选中的配置文件可能已被用户在文件管理器中删除
	if a.settings.SelectedProfile != "" && !a.profiles.Exists(a.settings.SelectedProfile) {
		a.settings.SelectedProfile = ""
		_ = saveSettings(paths, a.settings)
	}
	return a, nil
}

// Init 执行幂等初始化（安装 / 升级回调调用）。
func Init(paths Paths) error {
	for _, d := range []string{paths.ConfigDir, paths.DataDir, paths.RuntimeDir, paths.LogsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败：%w", d, err)
		}
	}
	ps := NewProfileStore(paths.ProfilesDir)
	if err := ps.EnsureDir(); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	if created, err := ps.EnsureDefault(); err != nil {
		return fmt.Errorf("初始化默认配置文件失败：%w", err)
	} else if created {
		log.Printf("已创建默认配置文件 config.yaml（%s）", paths.ProfilesDir)
	}

	s, exists, err := loadSettings(paths)
	if err != nil {
		return err
	}
	if !exists {
		s = DefaultSettings()
		applyWizardEnv(&s)
		if err := ValidateSettings(s); err != nil {
			return fmt.Errorf("安装配置无效：%w", err)
		}
		if err := saveSettings(paths, s); err != nil {
			return fmt.Errorf("写入设置失败：%w", err)
		}
		log.Printf("已按安装向导写入初始设置：代理端口 %d，DNS 端口 %d，允许局域网 %v", s.MixedPort, s.DNSPort, s.AllowLan)
	} else if s.SelectedProfile == "" && ps.Exists("config.yaml") {
		s.SelectedProfile = "config.yaml"
		if err := saveSettings(paths, s); err != nil {
			return err
		}
	}
	if err := copyGeoAssets(paths, false); err != nil {
		return err
	}
	log.Printf("初始化完成：配置目录 %s，数据目录 %s，配置文件夹 %s", paths.ConfigDir, paths.DataDir, paths.ProfilesDir)
	return nil
}

// applyWizardEnv 从安装向导环境变量读取初始端口等设置。
func applyWizardEnv(s *Settings) {
	if v := strings.TrimSpace(os.Getenv("wizard_mixed_port")); v != "" {
		if p, err := strconv.Atoi(v); err == nil && validPort(p) {
			s.MixedPort = p
		} else {
			log.Printf("忽略无效的向导代理端口：%q", v)
		}
	}
	if v := strings.TrimSpace(os.Getenv("wizard_dns_port")); v != "" {
		if p, err := strconv.Atoi(v); err == nil && validPort(p) {
			s.DNSPort = p
		} else {
			log.Printf("忽略无效的向导 DNS 端口：%q", v)
		}
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("wizard_allow_lan"))); v == "true" || v == "1" || v == "on" || v == "yes" {
		s.AllowLan = true
	}
	// 端口冲突时自动修正 DNS 端口，避免安装向导把应用卡在无效配置上
	if s.DNSPort == s.MixedPort {
		s.DNSPort = 1053
		if s.DNSPort == s.MixedPort {
			s.DNSPort = 1054
		}
		log.Printf("向导中的 DNS 端口与代理端口冲突，已调整为 %d", s.DNSPort)
	}
}

func loadSubscriptions(p Paths) ([]Subscription, error) {
	data, err := os.ReadFile(subscriptionsPath(p))
	if os.IsNotExist(err) {
		return []Subscription{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f subscriptionFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Subscriptions == nil {
		f.Subscriptions = []Subscription{}
	}
	return f.Subscriptions, nil
}

func saveSubscriptions(p Paths, subs []Subscription) error {
	if subs == nil {
		subs = []Subscription{}
	}
	data, err := json.MarshalIndent(subscriptionFile{Subscriptions: subs}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(subscriptionsPath(p), append(data, '\n'), 0o600)
}

// Shutdown 停止后台任务与内核进程。
func (a *App) Shutdown() {
	a.stopOnce.Do(func() {
		close(a.stopCh)
		_ = a.clearTProxyRules()
		_ = a.core.Stop()
	})
}

// StartBackground 启动订阅定时更新任务。
func (a *App) StartBackground() {
	go func() {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-a.stopCh:
				return
			case <-timer.C:
				a.runDueSubscriptions()
				a.runDueGeoUpdate()
				timer.Reset(10 * time.Minute)
			}
		}
	}()
}

func (a *App) runDueSubscriptions() {
	now := time.Now()
	a.mu.RLock()
	var due []string
	for _, sub := range a.subs {
		if sub.IntervalHours <= 0 {
			continue
		}
		if sub.LastAttemptAt == nil || now.Sub(*sub.LastAttemptAt) >= time.Duration(sub.IntervalHours)*time.Hour {
			due = append(due, sub.ID)
		}
	}
	a.mu.RUnlock()
	for _, id := range due {
		select {
		case <-a.stopCh:
			return
		default:
		}
		if _, _, err := a.UpdateSubscription(id, false); err != nil {
			log.Printf("定时更新订阅 %s 失败：%v", id, err)
		}
	}
}

func (a *App) findSubLocked(id string) int {
	for i := range a.subs {
		if a.subs[i].ID == id {
			return i
		}
	}
	return -1
}

func profileUsedBySub(subs []Subscription, profile string, exceptID string) bool {
	for _, s := range subs {
		if s.ID != exceptID && s.Profile == profile {
			return true
		}
	}
	return false
}

func validateSubscriptionURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("请填写订阅链接")
	}
	if len(raw) > 2048 {
		return "", errors.New("订阅链接过长")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("订阅链接必须是有效的 http 或 https 地址")
	}
	return raw, nil
}

func slugifyProfileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '.' || r == '(' || r == ')':
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-_")
	if s == "" {
		s = "subscription"
	}
	rs := []rune(s)
	if len(rs) > 48 {
		rs = rs[:48]
	}
	return string(rs)
}

func (a *App) uniqueProfileNameFor(base string, subs []Subscription, exceptID string) string {
	try := func(cand string) bool {
		return ValidProfileName(cand) && !a.profiles.Exists(cand) && !profileUsedBySub(subs, cand, exceptID)
	}
	if c := base + ".yaml"; try(c) {
		return c
	}
	for i := 2; i < 100; i++ {
		if c := fmt.Sprintf("%s-%d.yaml", base, i); try(c) {
			return c
		}
	}
	return fmt.Sprintf("%s-%s.yaml", base, randomHex(3))
}

func (a *App) newSubscriptionIDLocked() string {
	for {
		id := randomHex(4)
		if a.findSubLocked(id) < 0 {
			return id
		}
	}
}

// SubscriptionInput 是创建 / 更新订阅的入参。
type SubscriptionInput struct {
	Name          string `json:"name"`
	URL           string `json:"url"`
	Profile       string `json:"profile"`
	UserAgent     string `json:"user_agent"`
	IntervalHours *int   `json:"interval_hours"`
}

func normalizeInterval(v *int, def int) (int, error) {
	if v == nil {
		return def, nil
	}
	n := *v
	if n < 0 || n > 24*30 {
		return 0, errors.New("更新间隔必须在 0（手动）到 720 小时之间")
	}
	return n, nil
}

// CreateSubscription 创建订阅记录并立即尝试下载一次。
// 即使首次下载失败，记录也会保留并返回（错误写入 LastError）。
func (a *App) CreateSubscription(in SubscriptionInput) (Subscription, error) {
	rawURL, err := validateSubscriptionURL(in.URL)
	if err != nil {
		return Subscription{}, err
	}
	interval, err := normalizeInterval(in.IntervalHours, 24)
	if err != nil {
		return Subscription{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if u, perr := url.Parse(rawURL); perr == nil {
			name = u.Hostname()
		}
	}
	if len([]rune(name)) > 60 {
		return Subscription{}, errors.New("订阅名称不能超过 60 个字符")
	}
	if name == "" {
		name = "订阅"
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 200 {
		return Subscription{}, errors.New("User-Agent 过长")
	}

	a.mu.Lock()
	profile := strings.TrimSpace(in.Profile)
	if profile == "" {
		profile = a.uniqueProfileNameFor(slugifyProfileName(name), a.subs, "")
	} else {
		if !ValidProfileName(profile) {
			a.mu.Unlock()
			return Subscription{}, errors.New("保存的配置文件名不合法，需以 .yaml 或 .yml 结尾")
		}
		if profileUsedBySub(a.subs, profile, "") {
			a.mu.Unlock()
			return Subscription{}, fmt.Errorf("配置文件 %s 已被其他订阅使用", profile)
		}
	}
	sub := Subscription{
		ID:            a.newSubscriptionIDLocked(),
		Name:          name,
		URL:           rawURL,
		Profile:       profile,
		UserAgent:     ua,
		IntervalHours: interval,
	}
	a.subs = append(a.subs, sub)
	if err := saveSubscriptions(a.paths, a.subs); err != nil {
		a.subs = a.subs[:len(a.subs)-1]
		a.mu.Unlock()
		return Subscription{}, fmt.Errorf("保存订阅失败：%w", err)
	}
	a.mu.Unlock()

	updated, _, _ := a.UpdateSubscription(sub.ID, true)
	return updated, nil
}

// UpdateSubscriptionMeta 修改订阅元数据（不触发下载）。
func (a *App) UpdateSubscriptionMeta(id string, in SubscriptionInput) (Subscription, error) {
	rawURL, err := validateSubscriptionURL(in.URL)
	if err != nil {
		return Subscription{}, err
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 200 {
		return Subscription{}, errors.New("User-Agent 过长")
	}
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) > 60 {
		return Subscription{}, errors.New("订阅名称不能超过 60 个字符")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	idx := a.findSubLocked(id)
	if idx < 0 {
		return Subscription{}, os.ErrNotExist
	}
	cur := a.subs[idx]
	interval, err := normalizeInterval(in.IntervalHours, cur.IntervalHours)
	if err != nil {
		return Subscription{}, err
	}
	if name == "" {
		name = cur.Name
	}
	profile := strings.TrimSpace(in.Profile)
	if profile == "" {
		profile = cur.Profile
	}
	if !ValidProfileName(profile) {
		return Subscription{}, errors.New("保存的配置文件名不合法，需以 .yaml 或 .yml 结尾")
	}
	if profileUsedBySub(a.subs, profile, id) {
		return Subscription{}, fmt.Errorf("配置文件 %s 已被其他订阅使用", profile)
	}
	next := cur
	next.Name = name
	next.UserAgent = ua
	next.IntervalHours = interval
	next.Profile = profile
	if next.URL != rawURL {
		next.URL = rawURL
		// 订阅源变化：清除缓存校验信息，updated_at 仅在成功下载后更新
		next.ETag = ""
		next.LastModified = ""
		next.UpdatedAt = nil
		next.LastStatus = ""
		next.LastError = ""
		next.Upload = 0
		next.Download = 0
		next.Total = 0
		next.Expire = 0
	}
	a.subs[idx] = next
	if err := saveSubscriptions(a.paths, a.subs); err != nil {
		a.subs[idx] = cur
		return Subscription{}, fmt.Errorf("保存订阅失败：%w", err)
	}
	return next, nil
}

// DeleteSubscription 删除订阅记录；deleteProfile 为真时同时删除对应配置文件（无其他订阅引用时）。
func (a *App) DeleteSubscription(id string, deleteProfile bool) ([]string, error) {
	a.mu.Lock()
	idx := a.findSubLocked(id)
	if idx < 0 {
		a.mu.Unlock()
		return nil, os.ErrNotExist
	}
	sub := a.subs[idx]
	a.subs = append(a.subs[:idx], a.subs[idx+1:]...)
	if err := saveSubscriptions(a.paths, a.subs); err != nil {
		a.subs = append(a.subs[:idx], append([]Subscription{sub}, a.subs[idx:]...)...)
		a.mu.Unlock()
		return nil, fmt.Errorf("保存订阅失败：%w", err)
	}
	stillUsed := profileUsedBySub(a.subs, sub.Profile, "")
	activeWas := a.settings.SelectedProfile == sub.Profile
	if deleteProfile && !stillUsed && ValidProfileName(sub.Profile) {
		_ = a.profiles.Delete(sub.Profile)
		if activeWas {
			a.settings.SelectedProfile = ""
			_ = saveSettings(a.paths, a.settings)
		}
	}
	running := a.core.Running()
	a.mu.Unlock()

	var warnings []string
	if deleteProfile && !stillUsed && activeWas && running {
		_ = a.stopCore()
		warnings = append(warnings, "当前配置已删除，内核已停止")
	}
	warnings = a.appendTunWarning(warnings)
	return warnings, nil
}

type downloadResult struct {
	content      []byte
	etag         string
	lastModified string
	upload       int64
	download     int64
	total        int64
	expire       int64
	notModified  bool
}

// parseSubscriptionUserinfo 解析订阅响应头 Subscription-Userinfo，
// 典型格式：upload=123; download=456; total=789; expire=1700000000。
func parseSubscriptionUserinfo(v string) (upload, download, total, expire int64) {
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ',' }) {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil || n < 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "upload":
			upload = n
		case "download":
			download = n
		case "total":
			total = n
		case "expire":
			expire = n
		}
	}
	return
}

func simplifyNetError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		err = ue.Err
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200] + "…"
	}
	return msg
}

// defaultSubscriptionUA 是未指定 User-Agent 时下载订阅使用的默认值。
// 部分订阅源（例如 s1.trojanflare.one）会拦截 clash.meta / curl 等 UA 并返回 403，
// clash-verge 的 UA 能被绝大多数订阅源接受。
const defaultSubscriptionUA = "clash-verge/v2.2.3"

// responseSnippet 从非 200 响应体中提取一小段可读信息（JSON 的 message/error 字段或去标签后的文本），
// 便于在界面里直接说明失败原因（如 UUID Invalid、blocked、订阅已过期等）。
func responseSnippet(body []byte) string {
	txt := strings.TrimSpace(string(body))
	if txt == "" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(body, &m) == nil {
		for _, k := range []string{"message", "error", "msg"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				txt = s
				break
			}
		}
	}
	if strings.Contains(txt, "<") {
		var b strings.Builder
		inTag := false
		for _, r := range txt {
			switch r {
			case '<':
				inTag = true
			case '>':
				inTag = false
			default:
				if !inTag {
					b.WriteRune(r)
				}
			}
		}
		txt = b.String()
	}
	txt = strings.Join(strings.Fields(txt), " ")
	rs := []rune(txt)
	if len(rs) > 90 {
		txt = string(rs[:90]) + "…"
	}
	return txt
}

func (a *App) fetchSubscription(urlStr, ua, etag, lm string, conditional bool) (downloadResult, error) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return downloadResult{}, fmt.Errorf("订阅链接无效：%v", err)
	}
	if ua == "" {
		ua = defaultSubscriptionUA
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	if conditional {
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		if lm != "" {
			req.Header.Set("If-Modified-Since", lm)
		}
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return downloadResult{}, fmt.Errorf("下载失败：%s", simplifyNetError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return downloadResult{notModified: true}, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := fmt.Sprintf("下载失败：服务器返回 HTTP %d", resp.StatusCode)
		if detail := responseSnippet(body); detail != "" {
			msg += "（" + detail + "）"
		}
		if resp.StatusCode == http.StatusForbidden {
			msg += "；该订阅源可能限制了 User-Agent 或订阅已失效，请在“编辑订阅”中尝试更换 User-Agent"
		}
		return downloadResult{}, errors.New(msg)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxConfigSize+1))
	if err != nil {
		return downloadResult{}, fmt.Errorf("读取订阅内容失败：%v", err)
	}
	if len(data) > maxConfigSize {
		return downloadResult{}, fmt.Errorf("订阅内容超过 %d MB 上限", maxConfigSize>>20)
	}
	upload, download, total, expire := parseSubscriptionUserinfo(resp.Header.Get("Subscription-Userinfo"))
	return downloadResult{
		content:      data,
		etag:         resp.Header.Get("ETag"),
		lastModified: resp.Header.Get("Last-Modified"),
		upload:       upload,
		download:     download,
		total:        total,
		expire:       expire,
	}, nil
}

// UpdateSubscription 下载订阅并写入对应配置文件；若它正是当前运行配置则自动重启内核。
// 返回的 error 仅用于网络/内容/写入失败；记录会同步更新 LastError。
func (a *App) UpdateSubscription(id string, force bool) (Subscription, []string, error) {
	a.downloadMu.Lock()
	defer a.downloadMu.Unlock()

	a.mu.RLock()
	idx := a.findSubLocked(id)
	if idx < 0 {
		a.mu.RUnlock()
		return Subscription{}, nil, os.ErrNotExist
	}
	sub := a.subs[idx]
	a.mu.RUnlock()

	now := time.Now().UTC()
	conditional := !force && (sub.ETag != "" || sub.LastModified != "")
	res, err := a.fetchSubscription(sub.URL, sub.UserAgent, sub.ETag, sub.LastModified, conditional)
	if err == nil && !res.notModified {
		if verr := ValidateYAMLConfig(res.content); verr != nil {
			err = fmt.Errorf("订阅内容不是有效的 Clash 配置：%v", verr)
		} else if !ValidProfileName(sub.Profile) {
			err = fmt.Errorf("订阅绑定的配置文件名不合法：%s", sub.Profile)
		} else if werr := a.profiles.Write(sub.Profile, res.content); werr != nil {
			err = fmt.Errorf("写入配置文件失败：%v", werr)
		}
	}

	if err != nil {
		a.mu.Lock()
		if i := a.findSubLocked(id); i >= 0 {
			a.subs[i].LastAttemptAt = &now
			a.subs[i].LastStatus = "error"
			a.subs[i].LastError = err.Error()
			_ = saveSubscriptions(a.paths, a.subs)
			sub = a.subs[i]
		}
		a.mu.Unlock()
		return sub, nil, err
	}

	if res.notModified {
		a.mu.Lock()
		if i := a.findSubLocked(id); i >= 0 {
			a.subs[i].LastAttemptAt = &now
			a.subs[i].LastStatus = "not_modified"
			a.subs[i].LastError = ""
			_ = saveSubscriptions(a.paths, a.subs)
			sub = a.subs[i]
		}
		a.mu.Unlock()
		return sub, nil, nil
	}

	a.mu.Lock()
	if i := a.findSubLocked(id); i >= 0 {
		a.subs[i].LastAttemptAt = &now
		a.subs[i].UpdatedAt = &now
		a.subs[i].LastStatus = "ok"
		a.subs[i].LastError = ""
		a.subs[i].ETag = res.etag
		a.subs[i].LastModified = res.lastModified
		a.subs[i].Upload = res.upload
		a.subs[i].Download = res.download
		a.subs[i].Total = res.total
		a.subs[i].Expire = res.expire
		_ = saveSubscriptions(a.paths, a.subs)
		sub = a.subs[i]
	}
	active := a.settings.SelectedProfile == sub.Profile
	running := a.core.Running()
	a.mu.Unlock()

	var warnings []string
	if active && running {
		if rerr := a.restartCore(); rerr != nil {
			warnings = append(warnings, "配置文件已更新，但内核重载失败："+rerr.Error())
		}
	}
	warnings = a.appendTunWarning(warnings)
	return sub, warnings, nil
}

// coreInputs 返回当前设置、覆写配置、当前配置文件名与其内容。
func (a *App) coreInputs() (Settings, OverwriteConfig, string, []byte, error) {
	a.mu.RLock()
	s := a.settings
	ov := a.overwrite
	a.mu.RUnlock()
	name := s.SelectedProfile
	if name == "" {
		return s, ov, "", nil, errors.New("尚未选择配置文件，请先在“配置文件”页面选择或导入配置")
	}
	content, err := a.profiles.Read(name)
	if err != nil {
		if os.IsNotExist(err) {
			return s, ov, name, nil, fmt.Errorf("当前配置文件 %s 不存在，请重新选择配置", name)
		}
		return s, ov, name, nil, err
	}
	a.mu.RLock()
	enh, hasEnh := a.enhancements[name]
	globalEnh := a.globalEnhancement
	a.mu.RUnlock()
	// 全局增强先执行（全局规则 → 全局覆写 → 全局脚本），随后才是单配置自身增强
	if !globalEnh.IsEmpty() {
		enhanced, gerr := ApplyGlobalEnhancement(name, content, globalEnh)
		if gerr != nil {
			return s, ov, name, nil, fmt.Errorf("应用全局增强失败：%v", gerr)
		}
		content = enhanced
	}
	if hasEnh && !enh.IsEmpty() {
		enhanced, eerr := ApplyProfileEnhancement(name, content, enh)
		if eerr != nil {
			return s, ov, name, nil, fmt.Errorf("应用订阅增强失败：%v", eerr)
		}
		content = enhanced
	}
	return s, ov, name, content, nil
}

// autoStartCore 在服务启动时自动启动 mihomo 内核（当前配置存在时）；失败只记录日志，不阻止 Web 服务启动。
func (a *App) autoStartCore() {
	s, _, _, _, err := a.coreInputs()
	if err != nil {
		log.Printf("内核自动启动跳过：%v", err)
		return
	}
	if a.core.Running() {
		return
	}
	if err := a.startCore(); err != nil {
		log.Printf("内核自动启动失败：%v", err)
		return
	}
	log.Printf("mihomo 内核已自动启动（配置：%s）", s.SelectedProfile)
}

// ensureTunCapsForStart 在启动 mihomo 前确保其内核文件具备 TUN 所需能力（已具备则跳过 helper 调用）。
func (a *App) ensureTunCapsForStart(s Settings) error {
	if !s.TunEnable {
		return nil
	}
	if a.coreHasTunCaps() {
		a.setTunLastError("")
		return nil
	}
	return a.ensureTunCaps()
}

func (a *App) startCore() error {
	s, ov, _, content, err := a.coreInputs()
	if err != nil {
		return err
	}
	if err := a.ensureTunCapsForStart(s); err != nil {
		return err
	}
	if err := a.core.Start(content, s, ov); err != nil {
		return err
	}
	if err := a.applyTProxyRulesFor(s); err != nil {
		_ = a.core.Stop()
		return err
	}
	return nil
}

func (a *App) restartCore() error {
	s, ov, _, content, err := a.coreInputs()
	if err != nil {
		return err
	}
	if err := a.ensureTunCapsForStart(s); err != nil {
		return err
	}
	// 重启期间先清理 TProxy 规则，避免流量被导向尚未就绪的监听端口
	_ = a.clearTProxyRules()
	if err := a.core.Restart(content, s, ov); err != nil {
		return err
	}
	if err := a.applyTProxyRulesFor(s); err != nil {
		_ = a.core.Stop()
		return err
	}
	return nil
}

// stopCore 停止 mihomo（TUN 设备与路由由 mihomo 退出时自行清理；TProxy 规则在此清理）。
func (a *App) stopCore() error {
	_ = a.clearTProxyRules()
	a.setTProxyLastError("")
	return a.core.Stop()
}
