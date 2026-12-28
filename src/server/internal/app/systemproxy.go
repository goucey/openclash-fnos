package app

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"openclash-fnos/server/internal/tunhelper"
)

type systemProxyStateResponse struct {
	Available        bool                                    `json:"available"`
	HelperError      string                                  `json:"helper_error,omitempty"`
	Enabled          bool                                    `json:"enabled"`
	MixedPort        int                                     `json:"mixed_port,omitempty"`
	NoProxy          string                                  `json:"no_proxy,omitempty"`
	ProxyURL         string                                  `json:"proxy_url,omitempty"`
	Files            []string                                `json:"files"`
	Present          map[string]bool                         `json:"present"`
	Entries          map[string][]tunhelper.SystemProxyEntry `json:"entries,omitempty"`
	CurrentMixedPort int                                     `json:"current_mixed_port"`
	Scope            []string                                `json:"scope"`
	AutoFollowPort   bool                                    `json:"auto_follow_port"`
}

func (a *App) helperSystemProxyStatus() (tunhelper.SystemProxyState, error) {
	if _, _, err := a.helperProbe(); err != nil {
		return tunhelper.SystemProxyState{}, err
	}
	resp, err := helperCall(a.helperSocketPath(), "env_proxy_status", nil, 5*time.Second)
	if err != nil {
		return tunhelper.SystemProxyState{}, err
	}
	if resp.Env == nil {
		return tunhelper.SystemProxyState{}, errors.New("opencode-helper 未返回系统代理状态")
	}
	return *resp.Env, nil
}

func (a *App) systemProxyState() systemProxyStateResponse {
	a.mu.RLock()
	mixedPort := a.settings.MixedPort
	scope := append([]string{}, a.settings.SysProxyFiles...)
	autoFollow := a.settings.SysProxyAutoFollowPort
	a.mu.RUnlock()
	if len(scope) == 0 {
		scope = append([]string{}, tunhelper.DefaultSystemProxyPaths...)
	}
	resp := systemProxyStateResponse{
		Files:            append([]string{}, tunhelper.DefaultSystemProxyPaths...),
		Present:          map[string]bool{},
		Entries:          map[string][]tunhelper.SystemProxyEntry{},
		CurrentMixedPort: mixedPort,
		Scope:            scope,
		AutoFollowPort:   autoFollow,
	}
	st, err := a.helperSystemProxyStatus()
	if err != nil {
		resp.HelperError = err.Error()
		return resp
	}
	resp.Available = true
	resp.Enabled = st.Enabled
	resp.MixedPort = st.MixedPort
	resp.NoProxy = st.NoProxy
	resp.ProxyURL = st.ProxyURL
	if len(st.Files) > 0 {
		resp.Files = st.Files
	}
	if st.Present != nil {
		resp.Present = st.Present
	}
	if st.Entries != nil {
		resp.Entries = st.Entries
	}
	return resp
}

func (a *App) handleGetSystemProxy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.systemProxyState())
}

type systemProxyUpdate struct {
	Enable         *bool     `json:"enable"`
	NoProxy        *string   `json:"no_proxy"`
	AutoFollowPort *bool     `json:"auto_follow_port"`
	Files          *[]string `json:"files"`
}

func (a *App) handlePutSystemProxy(w http.ResponseWriter, r *http.Request) {
	var in systemProxyUpdate
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	enable := false
	if in.Enable != nil {
		enable = *in.Enable
	}
	// 未提供 no_proxy 时沿用现有值（若之前未启用则使用默认值）
	noProxy := ""
	if in.NoProxy != nil {
		noProxy = *in.NoProxy
	} else if st, err := a.helperSystemProxyStatus(); err == nil {
		noProxy = st.NoProxy
	}
	if _, err := tunhelper.NormalizeNoProxy(noProxy); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	a.mu.RLock()
	mixedPort := a.settings.MixedPort
	files := append([]string{}, a.settings.SysProxyFiles...)
	autoFollow := a.settings.SysProxyAutoFollowPort
	a.mu.RUnlock()
	if len(files) == 0 {
		files = append([]string{}, tunhelper.DefaultSystemProxyPaths...)
	}
	if in.Files != nil {
		files = []string{}
		seen := map[string]bool{}
		for _, f := range *in.Files {
			f = strings.TrimSpace(f)
			if f == "" || seen[f] {
				continue
			}
			if !containsString(tunhelper.DefaultSystemProxyPaths, f) {
				writeErr(w, http.StatusBadRequest, "系统代理应用范围不支持：%s", f)
				return
			}
			seen[f] = true
			files = append(files, f)
		}
	}
	if enable && len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "系统代理应用范围至少选择一项")
		return
	}
	if in.AutoFollowPort != nil {
		autoFollow = *in.AutoFollowPort
	}
	if _, _, err := a.helperProbe(); err != nil {
		writeErr(w, http.StatusBadRequest, "无法修改系统代理：%s", err.Error())
		return
	}
	resp, err := helperCall(a.helperSocketPath(), "env_proxy_set", tunhelper.SystemProxyParams{
		Enable:    enable,
		MixedPort: mixedPort,
		NoProxy:   noProxy,
		Files:     files,
	}, 10*time.Second)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "写入系统代理环境变量失败：%s", err.Error())
		return
	}
	a.mu.Lock()
	prevSettings := a.settings
	nextSettings := a.settings
	nextSettings.SysProxyFiles = files
	nextSettings.SysProxyAutoFollowPort = autoFollow
	a.settings = nextSettings
	if err := saveSettings(a.paths, nextSettings); err != nil {
		a.settings = prevSettings
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存系统代理设置失败：%v", err)
		return
	}
	a.mu.Unlock()
	state := a.systemProxyState()
	if resp.Env != nil {
		// 用本次写入的直接结果覆盖，避免额外状态读取失败造成误导
		state.Available = true
		state.Enabled = resp.Env.Enabled
		state.MixedPort = resp.Env.MixedPort
		state.NoProxy = resp.Env.NoProxy
		state.ProxyURL = resp.Env.ProxyURL
		if len(resp.Env.Files) > 0 {
			state.Files = resp.Env.Files
		}
		if resp.Env.Present != nil {
			state.Present = resp.Env.Present
		}
		if resp.Env.Entries != nil {
			state.Entries = resp.Env.Entries
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"system": state,
	})
}

// syncSystemProxyPort 在混合代理端口变化且系统代理已启用时，同步更新环境变量中的端口。
// 返回非空字符串表示需要提示给用户的警告。
func (a *App) syncSystemProxyPort() string {
	st, err := a.helperSystemProxyStatus()
	if err != nil || !st.Enabled {
		return ""
	}
	a.mu.RLock()
	mixedPort := a.settings.MixedPort
	autoFollow := a.settings.SysProxyAutoFollowPort
	files := append([]string{}, a.settings.SysProxyFiles...)
	a.mu.RUnlock()
	if !autoFollow || st.MixedPort == mixedPort {
		return ""
	}
	if _, err := helperCall(a.helperSocketPath(), "env_proxy_set", tunhelper.SystemProxyParams{
		Enable:    true,
		MixedPort: mixedPort,
		NoProxy:   st.NoProxy,
		Files:     files,
	}, 10*time.Second); err != nil {
		return fmt.Sprintf("系统代理环境变量端口更新失败（当前仍为 %d）：%v", st.MixedPort, err)
	}
	return ""
}
