package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dop251/goja"
	"gopkg.in/yaml.v3"
)

// ProfileEnhancement 是仅作用于单个配置文件 / 订阅的增强配置：
// 节点、代理组、规则的增删改，YAML 覆写合并以及 JS 脚本改写；订阅更新后仍然保留。
type ProfileEnhancement struct {
	ProxiesPrepend []map[string]any  `json:"proxies_prepend,omitempty"`
	ProxiesAppend  []map[string]any  `json:"proxies_append,omitempty"`
	ProxiesDelete  []string          `json:"proxies_delete,omitempty"`
	GroupsPrepend  []map[string]any  `json:"groups_prepend,omitempty"`
	GroupsAppend   []map[string]any  `json:"groups_append,omitempty"`
	GroupsDelete   []string          `json:"groups_delete,omitempty"`
	RulesPrepend   []string          `json:"rules_prepend,omitempty"`
	RulesAppend    []string          `json:"rules_append,omitempty"`
	RulesDelete    []string          `json:"rules_delete,omitempty"`
	RuleSets       []ImportedRuleSet `json:"rule_sets,omitempty"`
	MergeYAML      string            `json:"merge_yaml,omitempty"`
	Script         string            `json:"script,omitempty"`
}

// ImportedRuleSet 是通过“导入规则集”保存到订阅 / 配置增强中的规则集合，可单独删除。
// 应用增强时会按 Mode（prepend / append）把 Rules 合并进 rules_prepend / rules_append。
type ImportedRuleSet struct {
	Name      string   `json:"name"`
	Behavior  string   `json:"behavior,omitempty"`
	Format    string   `json:"format,omitempty"`
	Mode      string   `json:"mode,omitempty"`
	Source    string   `json:"source,omitempty"`
	Rules     []string `json:"rules"`
	CreatedAt string   `json:"created_at,omitempty"`
}

func (e ProfileEnhancement) IsEmpty() bool {
	return len(e.ProxiesPrepend) == 0 && len(e.ProxiesAppend) == 0 && len(e.ProxiesDelete) == 0 &&
		len(e.GroupsPrepend) == 0 && len(e.GroupsAppend) == 0 && len(e.GroupsDelete) == 0 &&
		len(e.RulesPrepend) == 0 && len(e.RulesAppend) == 0 && len(e.RulesDelete) == 0 &&
		len(e.RuleSets) == 0 && strings.TrimSpace(e.MergeYAML) == "" && strings.TrimSpace(e.Script) == ""
}

type enhancementFile struct {
	Profiles map[string]ProfileEnhancement `json:"profiles"`
}

func enhancementsPath(p Paths) string {
	return filepath.Join(p.ConfigDir, "enhancements.json")
}

func loadEnhancements(p Paths) (map[string]ProfileEnhancement, error) {
	data, err := os.ReadFile(enhancementsPath(p))
	if os.IsNotExist(err) {
		return map[string]ProfileEnhancement{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f enhancementFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Profiles == nil {
		f.Profiles = map[string]ProfileEnhancement{}
	}
	return f.Profiles, nil
}

func saveEnhancements(p Paths, enh map[string]ProfileEnhancement) error {
	if enh == nil {
		enh = map[string]ProfileEnhancement{}
	}
	data, err := json.MarshalIndent(enhancementFile{Profiles: enh}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(enhancementsPath(p), append(data, '\n'), 0o600)
}

func (a *App) profileEnhancement(name string) ProfileEnhancement {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.enhancements[name]
}

func toMapList(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func toStringList(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func applyNamedEnhancement(cfg map[string]any, key string, del []string, prepend, appendList []map[string]any) {
	existing := toMapList(cfg[key])
	delSet := map[string]bool{}
	for _, n := range del {
		if n = strings.TrimSpace(n); n != "" {
			delSet[n] = true
		}
	}
	addNames := map[string]bool{}
	for _, list := range [][]map[string]any{prepend, appendList} {
		for _, item := range list {
			if n, _ := item["name"].(string); n != "" {
				addNames[n] = true
			}
		}
	}
	merged := make([]map[string]any, 0, len(existing)+len(prepend)+len(appendList))
	merged = append(merged, prepend...)
	for _, item := range existing {
		name, _ := item["name"].(string)
		if delSet[name] || addNames[name] {
			continue
		}
		merged = append(merged, item)
	}
	merged = append(merged, appendList...)
	if len(merged) > 0 || cfg[key] != nil {
		cfg[key] = merged
	}
}

func applyRulesEnhancement(cfg map[string]any, del, prepend, appendList []string) {
	existing := toStringList(cfg["rules"])
	delSet := map[string]bool{}
	for _, r := range del {
		if r = strings.TrimSpace(r); r != "" {
			delSet[r] = true
		}
	}
	merged := make([]string, 0, len(existing)+len(prepend)+len(appendList))
	for _, r := range prepend {
		if r = strings.TrimSpace(r); r != "" {
			merged = append(merged, r)
		}
	}
	for _, r := range existing {
		if delSet[strings.TrimSpace(r)] {
			continue
		}
		merged = append(merged, r)
	}
	for _, r := range appendList {
		if r = strings.TrimSpace(r); r != "" {
			merged = append(merged, r)
		}
	}
	if len(merged) > 0 || cfg["rules"] != nil {
		cfg["rules"] = merged
	}
}

func deepMergeMap(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				deepMergeMap(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}

func runEnhancementScript(profileName, script string, cfg map[string]any) (map[string]any, error) {
	vm := goja.New()
	if _, err := vm.RunString(script); err != nil {
		return nil, fmt.Errorf("脚本语法错误：%v", err)
	}
	mainVal := vm.Get("main")
	mainFn, ok := goja.AssertFunction(mainVal)
	if !ok {
		return nil, errors.New("脚本必须定义 function main(config, profileName)")
	}
	timer := time.AfterFunc(3*time.Second, func() { vm.Interrupt("执行超时") })
	defer timer.Stop()
	res, err := mainFn(goja.Undefined(), vm.ToValue(cfg), vm.ToValue(profileName))
	if err != nil {
		return nil, fmt.Errorf("脚本执行失败：%v", err)
	}
	exported := res.Export()
	out, ok := exported.(map[string]any)
	if !ok {
		return nil, errors.New("脚本必须返回配置对象")
	}
	return out, nil
}

// ApplyProfileEnhancement 将单个配置的增强应用到原始 YAML 内容上（不修改原始配置文件）。
func ApplyProfileEnhancement(profileName string, content []byte, enh ProfileEnhancement) ([]byte, error) {
	if enh.IsEmpty() {
		return content, nil
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, fmt.Errorf("YAML 解析失败：%v", err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	applyNamedEnhancement(cfg, "proxies", enh.ProxiesDelete, enh.ProxiesPrepend, enh.ProxiesAppend)
	applyNamedEnhancement(cfg, "proxy-groups", enh.GroupsDelete, enh.GroupsPrepend, enh.GroupsAppend)
	prependRules := append([]string{}, enh.RulesPrepend...)
	appendRules := append([]string{}, enh.RulesAppend...)
	for _, rs := range enh.RuleSets {
		if strings.EqualFold(rs.Mode, "append") {
			appendRules = append(appendRules, rs.Rules...)
		} else {
			prependRules = append(prependRules, rs.Rules...)
		}
	}
	applyRulesEnhancement(cfg, enh.RulesDelete, prependRules, appendRules)
	if strings.TrimSpace(enh.MergeYAML) != "" {
		var merge map[string]any
		if err := yaml.Unmarshal([]byte(enh.MergeYAML), &merge); err != nil {
			return nil, fmt.Errorf("扩展覆写配置解析失败：%v", err)
		}
		if merge == nil {
			return nil, errors.New("扩展覆写配置必须是 YAML 映射对象")
		}
		deepMergeMap(cfg, merge)
	}
	if strings.TrimSpace(enh.Script) != "" {
		out, err := runEnhancementScript(profileName, enh.Script, cfg)
		if err != nil {
			return nil, err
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

func parseEnhancementBase(content []byte) (map[string]any, error) {
	var cfg map[string]any
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, fmt.Errorf("YAML 解析失败：%v", err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	proxies := toMapList(cfg["proxies"])
	if proxies == nil {
		proxies = []map[string]any{}
	}
	groups := toMapList(cfg["proxy-groups"])
	if groups == nil {
		groups = []map[string]any{}
	}
	rules := toStringList(cfg["rules"])
	if rules == nil {
		rules = []string{}
	}
	providers := []string{}
	if pm, ok := cfg["proxy-providers"].(map[string]any); ok {
		for name := range pm {
			providers = append(providers, name)
		}
		sort.Strings(providers)
	}
	return map[string]any{"proxies": proxies, "groups": groups, "rules": rules, "providers": providers}, nil
}

// listNetworkInterfaces 返回本机网卡接口名称，供代理组 interface-name 下拉选择。
func listNetworkInterfaces() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}
	}
	out := make([]string, 0, len(ifaces))
	for _, it := range ifaces {
		if it.Name != "" {
			out = append(out, it.Name)
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) handleGetProfileEnhancement(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	content, err := a.profiles.Read(name)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "配置文件不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "读取配置文件失败：%v", err)
		return
	}
	base, err := parseEnhancementBase(content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile":     name,
		"base":        base,
		"enhancement": a.profileEnhancement(name),
		"interfaces":  listNetworkInterfaces(),
	})
}

func (a *App) handlePutProfileEnhancement(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	var in ProfileEnhancement
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	content, err := a.profiles.Read(name)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "配置文件不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "读取配置文件失败：%v", err)
		return
	}
	// 先在原始配置文件上试运行增强，确保语法、脚本与结果 YAML 合法
	testContent, err := ApplyProfileEnhancement(name, content, in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if err := ValidateYAMLConfig(testContent); err != nil {
		writeErr(w, http.StatusBadRequest, "增强后的配置无效：%v", err)
		return
	}
	a.mu.Lock()
	prev, hadPrev := a.enhancements[name]
	if in.IsEmpty() {
		delete(a.enhancements, name)
	} else {
		a.enhancements[name] = in
	}
	if err := saveEnhancements(a.paths, a.enhancements); err != nil {
		if hadPrev {
			a.enhancements[name] = prev
		} else {
			delete(a.enhancements, name)
		}
		a.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "保存订阅增强失败：%v", err)
		return
	}
	active := a.settings.SelectedProfile == name
	running := a.core.Running()
	a.mu.Unlock()

	var warnings []string
	if active && running {
		if rerr := a.restartCore(); rerr != nil {
			warnings = append(warnings, "增强配置已保存，但内核重启失败："+rerr.Error())
		}
	}
	warnings = a.appendTunWarning(warnings)
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": name, "enhancement": in, "warnings": warnings})
}

func (a *App) handleDeleteProfileEnhancement(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !ValidProfileName(name) {
		writeErr(w, http.StatusBadRequest, "配置文件名称不合法")
		return
	}
	a.mu.Lock()
	prev, hadPrev := a.enhancements[name]
	if hadPrev {
		delete(a.enhancements, name)
		if err := saveEnhancements(a.paths, a.enhancements); err != nil {
			a.enhancements[name] = prev
			a.mu.Unlock()
			writeErr(w, http.StatusInternalServerError, "重置订阅增强失败：%v", err)
			return
		}
	}
	active := a.settings.SelectedProfile == name
	running := a.core.Running()
	a.mu.Unlock()

	var warnings []string
	if hadPrev && active && running {
		if rerr := a.restartCore(); rerr != nil {
			warnings = append(warnings, "订阅增强已重置，但内核重启失败："+rerr.Error())
		}
	}
	warnings = a.appendTunWarning(warnings)
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": name, "warnings": warnings})
}

type yamlFormatRequest struct {
	Content string `json:"content"`
	Mode    string `json:"mode"`
}

func setFlowStyle(n *yaml.Node) {
	if n == nil {
		return
	}
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		n.Style |= yaml.FlowStyle
	}
	for _, c := range n.Content {
		setFlowStyle(c)
	}
}

// clearFlowStyle 递归清除节点上的流式样式，确保“压缩”后再次“格式化”可以恢复为多行块式 YAML。
func clearFlowStyle(n *yaml.Node) {
	if n == nil {
		return
	}
	n.Style = n.Style &^ yaml.FlowStyle
	for _, c := range n.Content {
		clearFlowStyle(c)
	}
}

type yamlValidateRequest struct {
	Content string `json:"content"`
	Mode    string `json:"mode"`
}

// handleValidateYAML 为编辑器提供实时 YAML 语法校验：mode=config 校验为合法配置文件，mode=merge 校验为合法映射 / YAML。
func (a *App) handleValidateYAML(w http.ResponseWriter, r *http.Request) {
	var req yamlValidateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	fail := func(msg string) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": msg})
	}
	if mode == "merge" {
		var v any
		if err := yaml.Unmarshal([]byte(req.Content), &v); err != nil {
			fail("YAML 解析失败：" + err.Error())
			return
		}
		if v != nil {
			if _, ok := v.(map[string]any); !ok {
				fail("扩展覆写配置必须是 YAML 映射对象")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if mode == "dns-policy" {
		if _, err := validateNameServerPolicy("DNS 策略", req.Content); err != nil {
			fail(err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if err := ValidateYAMLConfig([]byte(req.Content)); err != nil {
		fail(err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleFormatYAML(w http.ResponseWriter, r *http.Request) {
	var req yamlFormatRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		writeErr(w, http.StatusBadRequest, "配置内容为空")
		return
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(req.Content), &node); err != nil {
		writeErr(w, http.StatusBadRequest, "YAML 解析失败：%v", err)
		return
	}
	if len(node.Content) == 0 {
		writeErr(w, http.StatusBadRequest, "配置内容为空")
		return
	}
	indent := 2
	if req.Mode == "compact" {
		setFlowStyle(&node)
		indent = 0
	} else {
		// 清除上一次压缩留下的流式样式，否则再次格式化仍会输出单行
		clearFlowStyle(&node)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	if indent > 0 {
		enc.SetIndent(indent)
	}
	if err := enc.Encode(&node); err != nil {
		writeErr(w, http.StatusBadRequest, "格式化失败：%v", err)
		return
	}
	_ = enc.Close()
	writeJSON(w, http.StatusOK, map[string]any{"content": buf.String()})
}
