package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------- 通用辅助 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, format string, args ...any) {
	writeJSON(w, status, map[string]any{"error": fmt.Sprintf(format, args...)})
}

func writeWarnings(w http.ResponseWriter, status int, payload map[string]any, warnings []string) {
	if warnings == nil {
		warnings = []string{}
	}
	payload["warnings"] = warnings
	writeJSON(w, status, payload)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	const limit = maxConfigSize + (2 << 20)
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体不能为空")
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return errors.New("请求内容过大")
		}
		return fmt.Errorf("请求格式无效：%v", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

// ---------- 健康检查 / 状态 ----------

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": a.version})
}

type statusResponse struct {
	AppVersion          string     `json:"app_version"`
	Core                CoreStatus `json:"core"`
	Settings            Settings   `json:"settings"`
	ActiveProfileExists bool       `json:"active_profile_exists"`
	ProfilesDir         string     `json:"profiles_dir"`
	ProfilesCount       int        `json:"profiles_count"`
	SubscriptionCount   int        `json:"subscription_count"`
	SubscriptionErrors  int        `json:"subscription_errors"`
	UptimeSeconds       int64      `json:"uptime_seconds"`
	System              string     `json:"system"`
	Arch                string     `json:"arch"`
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	subCount := len(a.subs)
	subErrors := 0
	for _, sub := range a.subs {
		if sub.LastStatus == "error" {
			subErrors++
		}
	}
	a.mu.RUnlock()

	profiles, _ := a.profiles.List()
	activeExists := s.SelectedProfile != "" && a.profiles.Exists(s.SelectedProfile)

	resp := statusResponse{
		AppVersion:          a.version,
		Core:                a.core.Status(),
		Settings:            s.Public(),
		ActiveProfileExists: activeExists,
		ProfilesDir:         a.paths.ProfilesDir,
		ProfilesCount:       len(profiles),
		SubscriptionCount:   subCount,
		SubscriptionErrors:  subErrors,
		UptimeSeconds:       int64(time.Since(a.startedAt).Seconds()),
	}
	resp.System, resp.Arch = systemInfo()
	writeJSON(w, http.StatusOK, resp)
}

// ---------- 设置 ----------

func (a *App) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings.Public()
	a.mu.RUnlock()
	writeJSON(w, http.StatusOK, s)
}

func (a *App) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var up SettingsUpdate
	if err := decodeJSON(w, r, &up); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}

	a.mu.Lock()
	next, err := ApplySettingsUpdate(a.settings, up)
	if err != nil {
		a.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	prev := a.settings
	a.settings = next
	if err := saveSettings(a.paths, next); err != nil {
		a.settings = prev
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存设置失败：%v", err)
		return
	}
	a.mu.Unlock()
	portSettingsChanged := prev.MixedPort != next.MixedPort || prev.MixedPortEnabled != next.MixedPortEnabled ||
		prev.SocksPort != next.SocksPort || prev.SocksPortEnabled != next.SocksPortEnabled ||
		prev.HTTPPort != next.HTTPPort || prev.HTTPPortEnabled != next.HTTPPortEnabled
	if prev.Mode != next.Mode || portSettingsChanged || prev.SelectedProfile != next.SelectedProfile || RuntimeSettingsChanged(prev, next) {
		a.invalidateEgressCache()
	}

	warnings := []string{}
	if a.core.Running() {
		if RuntimeSettingsChanged(prev, next) {
			if err := a.restartCore(); err != nil {
				warnings = append(warnings, "设置已保存，但内核重启失败："+err.Error())
			}
		} else if prev.Mode != next.Mode {
			// 代理模式支持热切换，不重启内核
			if err := a.core.PatchConfig(map[string]any{"mode": next.Mode}); err != nil {
				warnings = append(warnings, "设置已保存，但代理模式热切换失败，请重启内核："+err.Error())
			}
		}
	}
	if prev.MixedPort != next.MixedPort {
		if msg := a.syncSystemProxyPort(); msg != "" {
			warnings = append(warnings, msg)
		}
	}
	warnings = a.appendTunWarning(warnings)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": next.Public(),
		"warnings": warnings,
	})
}

// ---------- 内核控制 ----------

func (a *App) handleCoreStart(w http.ResponseWriter, r *http.Request) {
	if err := a.startCore(); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	warnings := a.appendTunWarning([]string{})
	warnings = a.appendTProxyWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "core": a.core.Status()}, warnings)
}

func (a *App) handleCoreStop(w http.ResponseWriter, r *http.Request) {
	if err := a.stopCore(); err != nil {
		writeErr(w, http.StatusInternalServerError, "%s", err.Error())
		return
	}
	warnings := a.appendTunWarning([]string{})
	warnings = a.appendTProxyWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "core": a.core.Status()}, warnings)
}

func (a *App) handleCoreRestart(w http.ResponseWriter, r *http.Request) {
	if err := a.restartCore(); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	warnings := a.appendTunWarning([]string{})
	warnings = a.appendTProxyWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "core": a.core.Status()}, warnings)
}

// ---------- 配置文件 ----------

func (a *App) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	infos, err := a.profiles.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取配置目录失败：%v", err)
		return
	}
	a.mu.RLock()
	selected := a.settings.SelectedProfile
	subByProfile := map[string]string{}
	for _, sub := range a.subs {
		subByProfile[sub.Profile] = sub.ID
	}
	a.mu.RUnlock()

	out := make([]ProfileInfo, 0, len(infos))
	for _, info := range infos {
		info.Active = info.Name == selected
		info.SubscriptionID = subByProfile[info.Name]
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profiles":     out,
		"profiles_dir": a.paths.ProfilesDir,
	})
}

type profileCreateRequest struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

func (a *App) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var req profileCreateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法：需以 .yaml 或 .yml 结尾，不能包含路径分隔符")
		return
	}
	if a.profiles.Exists(name) {
		writeErr(w, http.StatusConflict, "同名配置文件已存在：%s", name)
		return
	}
	if err := ValidateYAMLConfig([]byte(req.Content)); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if err := a.profiles.Write(name, []byte(req.Content)); err != nil {
		writeErr(w, http.StatusInternalServerError, "写入配置文件失败：%v", err)
		return
	}
	var out ProfileInfo
	if files, lerr := a.profiles.List(); lerr == nil {
		for _, f := range files {
			if f.Name == name {
				out = f
				break
			}
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "profile": out})
}

func (a *App) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	content, err := a.profiles.Read(name)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "配置文件不存在：%s", name)
			return
		}
		writeErr(w, http.StatusInternalServerError, "读取配置文件失败：%v", err)
		return
	}
	a.mu.RLock()
	active := a.settings.SelectedProfile == name
	subID := ""
	for _, sub := range a.subs {
		if sub.Profile == name {
			subID = sub.ID
			break
		}
	}
	a.mu.RUnlock()

	var updated time.Time
	if st, serr := os.Stat(filepath.Join(a.paths.ProfilesDir, name)); serr == nil {
		updated = st.ModTime()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":            name,
		"content":         string(content),
		"size":            len(content),
		"updated_at":      updated,
		"active":          active,
		"subscription_id": subID,
	})
}

type profileUpdateRequest struct {
	Content *string `json:"content"`
	NewName *string `json:"new_name"`
}

func (a *App) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	if !a.profiles.Exists(name) {
		writeErr(w, http.StatusNotFound, "配置文件不存在：%s", name)
		return
	}
	var req profileUpdateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if req.Content == nil && req.NewName == nil {
		writeErr(w, http.StatusBadRequest, "请提供要保存的内容或新名称")
		return
	}
	if req.Content != nil && req.NewName != nil {
		writeErr(w, http.StatusBadRequest, "保存内容与重命名请分两次请求")
		return
	}

	warnings := []string{}
	curName := name

	if req.NewName != nil {
		newName := strings.TrimSpace(*req.NewName)
		if !ValidProfileName(newName) {
			writeErr(w, http.StatusBadRequest, "新文件名不合法：需以 .yaml 或 .yml 结尾，不能包含路径分隔符")
			return
		}
		if newName == name {
			writeErr(w, http.StatusBadRequest, "新文件名与原文件名相同")
			return
		}
		if a.profiles.Exists(newName) {
			writeErr(w, http.StatusConflict, "目标配置文件已存在：%s", newName)
			return
		}
		if err := a.profiles.Rename(name, newName); err != nil {
			if os.IsNotExist(err) {
				writeErr(w, http.StatusNotFound, "配置文件不存在：%s", name)
				return
			}
			writeErr(w, http.StatusInternalServerError, "重命名失败：%v", err)
			return
		}
		a.mu.Lock()
		active := false
		if a.settings.SelectedProfile == name {
			a.settings.SelectedProfile = newName
			active = true
			if err := saveSettings(a.paths, a.settings); err != nil {
				warnings = append(warnings, "保存设置失败："+err.Error())
			}
		}
		subsChanged := false
		for i := range a.subs {
			if a.subs[i].Profile == name {
				a.subs[i].Profile = newName
				subsChanged = true
			}
		}
		if subsChanged {
			if err := saveSubscriptions(a.paths, a.subs); err != nil {
				warnings = append(warnings, "更新订阅绑定失败："+err.Error())
			}
		}
		if enh, ok := a.enhancements[name]; ok {
			delete(a.enhancements, name)
			a.enhancements[newName] = enh
			if err := saveEnhancements(a.paths, a.enhancements); err != nil {
				warnings = append(warnings, "更新订阅增强绑定失败："+err.Error())
			}
		}
		running := a.core.Running()
		a.mu.Unlock()
		curName = newName
		if active && running {
			if err := a.restartCore(); err != nil {
				warnings = append(warnings, "已重命名，但内核重启失败："+err.Error())
			}
		}
	}

	if req.Content != nil {
		content := []byte(*req.Content)
		if err := ValidateYAMLConfig(content); err != nil {
			writeErr(w, http.StatusBadRequest, "%s", err.Error())
			return
		}
		if err := a.profiles.Write(curName, content); err != nil {
			writeErr(w, http.StatusInternalServerError, "写入配置文件失败：%v", err)
			return
		}
		a.mu.RLock()
		active := a.settings.SelectedProfile == curName
		running := a.core.Running()
		a.mu.RUnlock()
		if active && running {
			if err := a.restartCore(); err != nil {
				warnings = append(warnings, "内容已保存，但内核重启失败："+err.Error())
			}
		}
	}

	warnings = a.appendTunWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "name": curName}, warnings)
}

func (a *App) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	if !a.profiles.Exists(name) {
		writeErr(w, http.StatusNotFound, "配置文件不存在：%s", name)
		return
	}
	if err := a.profiles.Delete(name); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除配置文件失败：%v", err)
		return
	}
	warnings := []string{}
	a.mu.Lock()
	wasActive := a.settings.SelectedProfile == name
	if wasActive {
		a.settings.SelectedProfile = ""
		if err := saveSettings(a.paths, a.settings); err != nil {
			warnings = append(warnings, "保存设置失败："+err.Error())
		}
	}
	if _, ok := a.enhancements[name]; ok {
		delete(a.enhancements, name)
		if err := saveEnhancements(a.paths, a.enhancements); err != nil {
			warnings = append(warnings, "清理订阅增强失败："+err.Error())
		}
	}
	running := a.core.Running()
	a.mu.Unlock()
	if wasActive && running {
		_ = a.stopCore()
		warnings = append(warnings, "当前配置已删除，内核已停止，请选择其他配置后重新启动")
	}
	warnings = a.appendTunWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true}, warnings)
}

func (a *App) handleActivateProfile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	if !a.profiles.Exists(name) {
		writeErr(w, http.StatusNotFound, "配置文件不存在：%s", name)
		return
	}
	a.mu.Lock()
	changed := a.settings.SelectedProfile != name
	if changed {
		a.settings.SelectedProfile = name
		if err := saveSettings(a.paths, a.settings); err != nil {
			a.mu.Unlock()
			writeErr(w, http.StatusInternalServerError, "保存设置失败：%v", err)
			return
		}
	}
	running := a.core.Running()
	a.mu.Unlock()

	warnings := []string{}
	restarted := false
	if changed && running {
		if err := a.restartCore(); err != nil {
			warnings = append(warnings, "已切换配置，但内核重启失败："+err.Error())
		} else {
			restarted = true
		}
	}
	warnings = a.appendTunWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{
		"ok":        true,
		"active":    name,
		"restarted": restarted,
	}, warnings)
}

// ---------- 订阅 ----------

func (a *App) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	subs := make([]Subscription, len(a.subs))
	copy(subs, a.subs)
	a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": subs})
}

func (a *App) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var in SubscriptionInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	sub, err := a.CreateSubscription(in)
	if err != nil {
		if strings.Contains(err.Error(), "已被其他订阅使用") {
			writeErr(w, http.StatusConflict, "%s", err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	// 下载失败时 LastError 非空，但订阅记录已创建（HTTP 201）
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "subscription": sub})
}

func (a *App) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in SubscriptionInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	sub, err := a.UpdateSubscriptionMeta(id, in)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "订阅不存在")
			return
		}
		if strings.Contains(err.Error(), "已被其他订阅使用") {
			writeErr(w, http.StatusConflict, "%s", err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": sub})
}

func (a *App) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleteProfile := r.URL.Query().Get("delete_profile") == "1" || r.URL.Query().Get("delete_profile") == "true"
	warnings, err := a.DeleteSubscription(id, deleteProfile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "订阅不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "%s", err.Error())
		return
	}
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true}, warnings)
}

func (a *App) handleUpdateSubscriptionNow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sub, warnings, err := a.UpdateSubscription(id, true)
	if warnings == nil {
		warnings = []string{}
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "订阅不存在")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           false,
			"error":        err.Error(),
			"subscription": sub,
			"warnings":     warnings,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"subscription": sub,
		"warnings":     warnings,
	})
}

// ---------- 日志 / 运行配置预览 ----------

func (a *App) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source := q.Get("source")
	if source == "" {
		source = "core"
	}
	lines := 200
	if v := q.Get("lines"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			lines = n
		}
	}
	if lines < 10 {
		lines = 10
	}
	if lines > 2000 {
		lines = 2000
	}
	var file string
	switch source {
	case "core":
		file = a.coreLogPath()
	case "server":
		file = a.serverLogPath()
	default:
		writeErr(w, http.StatusBadRequest, "日志来源仅支持 core 或 server")
		return
	}
	out, err := tailFile(file, lines, 512<<10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取日志失败：%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": source, "lines": out})
}

func (a *App) handleRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	s, ov, name, content, err := a.coreInputs()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	cfg, err := BuildRuntimeConfig(content, s, ov, a.paths.ControllerSocket())
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	masked := string(cfg)
	if s.Secret != "" {
		masked = strings.ReplaceAll(masked, s.Secret, "******")
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": name, "config": masked})
}
