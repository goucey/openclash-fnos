package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestApplyGlobalEnhancementOrder(t *testing.T) {
	base := []byte(`mode: rule
log-level: info
proxies:
  - name: 节点A
    type: socks5
    server: 127.0.0.1
    port: 1080
proxy-groups:
  - name: 分组A
    type: select
    proxies:
      - 节点A
rules:
  - DOMAIN-SUFFIX,old.example,DIRECT
  - MATCH,分组A
`)
	global := GlobalEnhancement{
		RulesPrepend: []string{"DOMAIN-SUFFIX,prepend.example,DIRECT"},
		RulesAppend:  []string{"DOMAIN-SUFFIX,append.example,DIRECT"},
		RulesDelete:  []string{"DOMAIN-SUFFIX,old.example,DIRECT"},
		MergeYAML:    "unified-delay: true\ndns:\n  enable: true\n",
		Script: `function main(config, profileName) {
  config['global-info'] = {
    name: profileName,
    merged: config['unified-delay'] === true,
    order: 'global'
  };
  return config;
}`,
	}
	out, err := ApplyGlobalEnhancement("测试.yaml", base, global)
	if err != nil {
		t.Fatalf("ApplyGlobalEnhancement 失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("全局增强结果不是合法 YAML：%v", err)
	}
	if cfg["unified-delay"] != true {
		t.Errorf("全局覆写未生效：%v", cfg["unified-delay"])
	}
	rules := toStringList(cfg["rules"])
	wantRules := []string{"DOMAIN-SUFFIX,prepend.example,DIRECT", "MATCH,分组A", "DOMAIN-SUFFIX,append.example,DIRECT"}
	if len(rules) != len(wantRules) {
		t.Fatalf("全局规则结果不正确：%#v", rules)
	}
	for i := range wantRules {
		if rules[i] != wantRules[i] {
			t.Errorf("规则[%d] = %q，期望 %q", i, rules[i], wantRules[i])
		}
	}
	info, _ := cfg["global-info"].(map[string]any)
	if info["name"] != "测试.yaml" || info["merged"] != true {
		t.Errorf("全局脚本应在全局覆写之后执行：%#v", cfg["global-info"])
	}

	// 单配置增强在全局脚本之后执行，可读取全局脚本写入的结果
	profileEnh := ProfileEnhancement{
		RulesPrepend: []string{"DOMAIN,profile.example,DIRECT"},
		Script: `function main(config, profileName) {
  config['profile-saw-global'] = config['global-info'] && config['global-info'].order === 'global';
  return config;
}`,
	}
	final, err := ApplyProfileEnhancement("测试.yaml", out, profileEnh)
	if err != nil {
		t.Fatalf("ApplyProfileEnhancement 失败：%v", err)
	}
	var finalCfg map[string]any
	if err := yaml.Unmarshal(final, &finalCfg); err != nil {
		t.Fatalf("解析最终配置失败：%v", err)
	}
	if finalCfg["profile-saw-global"] != true {
		t.Errorf("单配置增强应在全局增强之后执行：%#v", finalCfg["profile-saw-global"])
	}
	finalRules := toStringList(finalCfg["rules"])
	if len(finalRules) == 0 || finalRules[0] != "DOMAIN,profile.example,DIRECT" {
		t.Errorf("单配置规则未前置：%#v", finalRules)
	}

	// 空全局增强原样返回
	same, err := ApplyGlobalEnhancement("测试.yaml", base, GlobalEnhancement{})
	if err != nil || string(same) != string(base) {
		t.Errorf("空全局增强应原样返回，err=%v", err)
	}
}

func TestGlobalEnhancementHandlers(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	if _, err := a.profiles.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.settings.SelectedProfile = "config.yaml"
	if err := saveSettings(p, a.settings); err != nil {
		a.mu.Unlock()
		t.Fatal(err)
	}
	a.mu.Unlock()
	h := a.Handler()
	do := func(method, path, body string) *httptest.ResponseRecorder {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(method, path, nil)
		} else {
			r = httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// 初始为空
	rec := do("GET", "/api/global-enhancement", "")
	if rec.Code != 200 {
		t.Fatalf("GET 全局增强失败：%d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Global GlobalEnhancement `json:"global"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Global.IsEmpty() {
		t.Errorf("全局增强初始应为空：%v %+v", err, got.Global)
	}

	// 非法全局规则（缺少逗号）
	rec = do("PUT", "/api/global-enhancement", `{"rules_prepend":["INVALID_RULE"]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "全局规则格式不正确") {
		t.Errorf("非法全局规则应 400：%d %s", rec.Code, rec.Body.String())
	}
	// 非法全局覆写
	rec = do("PUT", "/api/global-enhancement", `{"merge_yaml":"- a\n- b\n"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "全局扩展覆写配置解析失败") {
		t.Errorf("非法全局覆写应 400：%d %s", rec.Code, rec.Body.String())
	}
	// 非法全局脚本
	rec = do("PUT", "/api/global-enhancement", `{"script":"function main(c,p){return 123;}"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "脚本必须返回配置对象") {
		t.Errorf("非法全局脚本应 400：%d %s", rec.Code, rec.Body.String())
	}

	// 合法保存
	valid := `{"rules_prepend":["DOMAIN-SUFFIX,global.example,DIRECT"],"rules_delete":["MATCH,DIRECT"],"merge_yaml":"oc-merge-marker: true\n","script":"function main(config, profileName) { config['oc-global-marker'] = profileName; return config; }"}`
	rec = do("PUT", "/api/global-enhancement", valid)
	if rec.Code != 200 {
		t.Fatalf("PUT 全局增强应 200：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("GET", "/api/global-enhancement", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析 GET 响应失败：%v", err)
	}
	if len(got.Global.RulesPrepend) != 1 || len(got.Global.RulesDelete) != 1 || got.Global.MergeYAML == "" || got.Global.Script == "" {
		t.Errorf("全局增强保存结果不完整：%+v", got.Global)
	}
	loaded, err := loadGlobalEnhancement(p)
	if err != nil || len(loaded.RulesPrepend) != 1 || loaded.Script == "" {
		t.Errorf("全局增强未持久化：%v %+v", err, loaded)
	}

	// 运行配置预览应包含全局规则与全局脚本结果
	rec = do("GET", "/api/runtime-config", "")
	if rec.Code != 200 {
		t.Fatalf("runtime-config 应 200：%d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "global.example") || !strings.Contains(body, "oc-global-marker") || !strings.Contains(body, "oc-merge-marker: true") {
		t.Errorf("运行配置未包含全局增强结果：%s", body[:minInt(len(body), 600)])
	}

	// 清空全局增强
	rec = do("DELETE", "/api/global-enhancement", "")
	if rec.Code != 200 {
		t.Fatalf("DELETE 全局增强失败：%d %s", rec.Code, rec.Body.String())
	}
	rec = do("GET", "/api/global-enhancement", "")
	got.Global = GlobalEnhancement{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Global.IsEmpty() {
		t.Errorf("清空后全局增强应为空：%v %+v", err, got.Global)
	}
	rec = do("GET", "/api/runtime-config", "")
	if strings.Contains(rec.Body.String(), "oc-global-marker") {
		t.Errorf("清空全局增强后运行配置不应再包含全局脚本结果")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
