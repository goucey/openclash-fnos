package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// GlobalEnhancement 是作用于所有订阅与配置的全局增强：规则前置 / 后置 / 排除、
// YAML 递归合并覆写，以及全局 JavaScript 脚本。执行顺序为：全局规则 → 全局覆写 → 全局脚本，
// 之后才会应用单个订阅 / 配置自身的增强。
type GlobalEnhancement struct {
	RulesPrepend []string `json:"rules_prepend,omitempty"`
	RulesAppend  []string `json:"rules_append,omitempty"`
	RulesDelete  []string `json:"rules_delete,omitempty"`
	MergeYAML    string   `json:"merge_yaml,omitempty"`
	Script       string   `json:"script,omitempty"`
}

func (g GlobalEnhancement) IsEmpty() bool {
	return len(g.RulesPrepend) == 0 && len(g.RulesAppend) == 0 && len(g.RulesDelete) == 0 &&
		strings.TrimSpace(g.MergeYAML) == "" && strings.TrimSpace(g.Script) == ""
}

func globalEnhancementPath(p Paths) string {
	return filepath.Join(p.ConfigDir, "global-enhancement.json")
}

func loadGlobalEnhancement(p Paths) (GlobalEnhancement, error) {
	var g GlobalEnhancement
	data, err := os.ReadFile(globalEnhancementPath(p))
	if os.IsNotExist(err) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	if err := json.Unmarshal(data, &g); err != nil {
		return GlobalEnhancement{}, err
	}
	return g, nil
}

func saveGlobalEnhancement(p Paths, g GlobalEnhancement) error {
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(globalEnhancementPath(p), append(data, '\n'), 0o600)
}

func (a *App) getGlobalEnhancement() GlobalEnhancement {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.globalEnhancement
}

// ApplyGlobalEnhancement 将全局增强应用到任意配置内容上（不修改原始配置文件）。
// 顺序：规则增删改 → 全局覆写递归合并 → 全局脚本；单配置增强应在调用本函数之后应用。
func ApplyGlobalEnhancement(profileName string, content []byte, g GlobalEnhancement) ([]byte, error) {
	if g.IsEmpty() {
		return content, nil
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, fmt.Errorf("YAML 解析失败：%v", err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	if len(g.RulesDelete)+len(g.RulesPrepend)+len(g.RulesAppend) > 0 {
		applyRulesEnhancement(cfg, g.RulesDelete, g.RulesPrepend, g.RulesAppend)
	}
	if strings.TrimSpace(g.MergeYAML) != "" {
		var merge map[string]any
		if err := yaml.Unmarshal([]byte(g.MergeYAML), &merge); err != nil {
			return nil, fmt.Errorf("全局扩展覆写配置解析失败：%v", err)
		}
		if merge == nil {
			return nil, errors.New("全局扩展覆写配置必须是 YAML 映射对象")
		}
		deepMergeMap(cfg, merge)
	}
	if strings.TrimSpace(g.Script) != "" {
		out, err := runEnhancementScript(profileName, g.Script, cfg)
		if err != nil {
			return nil, fmt.Errorf("全局扩展脚本：%v", err)
		}
		cfg = out
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func validateGlobalRules(g GlobalEnhancement) error {
	for _, r := range append(append([]string{}, g.RulesPrepend...), g.RulesAppend...) {
		r = strings.TrimSpace(r)
		if r == "" || !strings.Contains(r, ",") {
			return fmt.Errorf("全局规则格式不正确（缺少逗号）：%s", r)
		}
	}
	for _, r := range g.RulesDelete {
		if strings.TrimSpace(r) == "" {
			return errors.New("全局排除规则不能为空")
		}
	}
	return nil
}

func (a *App) validateGlobalEnhancementForActive(in GlobalEnhancement) error {
	if err := validateGlobalRules(in); err != nil {
		return err
	}
	// 始终用最小配置验证语法与脚本，保证没有当前配置时也能发现错误
	minimal := []byte("mode: rule\nproxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n")
	test, err := ApplyGlobalEnhancement("global-check.yaml", minimal, in)
	if err != nil {
		return err
	}
	if err := ValidateYAMLConfig(test); err != nil {
		return fmt.Errorf("全局增强后的配置无效：%v", err)
	}
	a.mu.RLock()
	active := a.settings.SelectedProfile
	a.mu.RUnlock()
	if active == "" {
		return nil
	}
	content, err := a.profiles.Read(active)
	if err != nil {
		return nil
	}
	test, err = ApplyGlobalEnhancement(active, content, in)
	if err != nil {
		return err
	}
	if enh := a.profileEnhancement(active); !enh.IsEmpty() {
		test, err = ApplyProfileEnhancement(active, test, enh)
		if err != nil {
			return err
		}
	}
	if err := ValidateYAMLConfig(test); err != nil {
		return fmt.Errorf("全局增强与当前配置组合后无效：%v", err)
	}
	return nil
}

func (a *App) handleGetGlobalEnhancement(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"global": a.getGlobalEnhancement()})
}

func (a *App) handlePutGlobalEnhancement(w http.ResponseWriter, r *http.Request) {
	var in GlobalEnhancement
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if err := a.validateGlobalEnhancementForActive(in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	warnings := []string{}
	a.mu.Lock()
	prev := a.globalEnhancement
	a.globalEnhancement = in
	if err := saveGlobalEnhancement(a.paths, in); err != nil {
		a.globalEnhancement = prev
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存全局增强失败：%v", err)
		return
	}
	active := a.settings.SelectedProfile
	running := a.core.Running()
	a.mu.Unlock()

	if active != "" && running {
		if rerr := a.restartCore(); rerr != nil {
			warnings = append(warnings, "全局增强已保存，但内核重启失败："+rerr.Error())
		}
	}
	warnings = a.appendTunWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "global": in}, warnings)
}

func (a *App) handleDeleteGlobalEnhancement(w http.ResponseWriter, r *http.Request) {
	warnings := []string{}
	a.mu.Lock()
	if a.globalEnhancement.IsEmpty() {
		a.mu.Unlock()
		writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "global": GlobalEnhancement{}}, warnings)
		return
	}
	a.globalEnhancement = GlobalEnhancement{}
	if err := saveGlobalEnhancement(a.paths, GlobalEnhancement{}); err != nil {
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "清空全局增强失败：%v", err)
		return
	}
	active := a.settings.SelectedProfile
	running := a.core.Running()
	a.mu.Unlock()

	if active != "" && running {
		if rerr := a.restartCore(); rerr != nil {
			warnings = append(warnings, "全局增强已清空，但内核重启失败："+rerr.Error())
		}
	}
	warnings = a.appendTunWarning(warnings)
	writeWarnings(w, http.StatusOK, map[string]any{"ok": true, "global": GlobalEnhancement{}}, warnings)
}
