package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestApplyProfileEnhancement(t *testing.T) {
	base := []byte(`mode: rule
log-level: info
proxies:
  - name: 原节点
    type: socks5
    server: 127.0.0.1
    port: 1080
  - name: 删除节点
    type: socks5
    server: 127.0.0.1
    port: 1081
proxy-groups:
  - name: 原分组
    type: select
    proxies:
      - 原节点
rules:
  - MATCH,原分组
`)
	enh := ProfileEnhancement{
		ProxiesPrepend: []map[string]any{{"name": "前置节点", "type": "trojan", "server": "example.com", "port": 443}},
		ProxiesAppend:  []map[string]any{{"name": "后置节点", "type": "socks5", "server": "127.0.0.1", "port": 1082}},
		ProxiesDelete:  []string{"删除节点"},
		GroupsPrepend:  []map[string]any{{"name": "前置分组", "type": "select", "proxies": []any{"前置节点", "DIRECT"}}},
		GroupsDelete:   []string{"原分组"},
		RulesPrepend:   []string{"DOMAIN-SUFFIX,prepend.example,DIRECT"},
		RulesAppend:    []string{"DOMAIN-SUFFIX,append.example,DIRECT"},
		RulesDelete:    []string{"MATCH,原分组"},
		MergeYAML:      "unified-delay: true\nhosts:\n  oc-test.local: 127.0.0.1\n",
		Script: `function main(config, profileName) {
  config.extra = { profile: profileName, marker: 's1' };
  return config;
}`,
	}
	out, err := ApplyProfileEnhancement("测试配置.yaml", base, enh)
	if err != nil {
		t.Fatalf("ApplyProfileEnhancement 失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("增强结果不是合法 YAML：%v", err)
	}
	if cfg["unified-delay"] != true {
		t.Errorf("merge_yaml 未生效：%v", cfg["unified-delay"])
	}
	proxies := toMapList(cfg["proxies"])
	if len(proxies) != 3 || proxies[0]["name"] != "前置节点" || proxies[1]["name"] != "原节点" || proxies[2]["name"] != "后置节点" {
		t.Errorf("节点增删改结果不正确：%#v", proxies)
	}
	groups := toMapList(cfg["proxy-groups"])
	if len(groups) != 1 || groups[0]["name"] != "前置分组" {
		t.Errorf("代理组增删改结果不正确：%#v", groups)
	}
	rules := toStringList(cfg["rules"])
	want := []string{"DOMAIN-SUFFIX,prepend.example,DIRECT", "DOMAIN-SUFFIX,append.example,DIRECT"}
	if len(rules) != len(want) || rules[0] != want[0] || rules[1] != want[1] {
		t.Errorf("规则增删改结果不正确：%#v", rules)
	}
	extra, _ := cfg["extra"].(map[string]any)
	if extra["profile"] != "测试配置.yaml" || extra["marker"] != "s1" {
		t.Errorf("扩展脚本未生效：%#v", cfg["extra"])
	}
	if err := ValidateYAMLConfig(out); err != nil {
		t.Errorf("增强后的配置应通过校验：%v", err)
	}

	// 空增强原样返回
	same, err := ApplyProfileEnhancement("测试配置.yaml", base, ProfileEnhancement{})
	if err != nil || !bytes.Equal(same, base) {
		t.Errorf("空增强应原样返回，err=%v", err)
	}
}

func TestApplyProfileEnhancementErrors(t *testing.T) {
	base := []byte("mode: rule\nproxies: []\n")
	cases := []struct {
		name string
		enh  ProfileEnhancement
		want string
	}{
		{"merge 不是映射", ProfileEnhancement{MergeYAML: "- a\n- b\n"}, "扩展覆写配置解析失败"},
		{"merge 语法错误", ProfileEnhancement{MergeYAML: "a: [b"}, "扩展覆写配置解析失败"},
		{"脚本语法错误", ProfileEnhancement{Script: "function main( {"}, "脚本语法错误"},
		{"脚本缺少 main", ProfileEnhancement{Script: "var x = 1;"}, "脚本必须定义 function main"},
		{"脚本返回非对象", ProfileEnhancement{Script: "function main(c, p) { return 123; }"}, "脚本必须返回配置对象"},
		{"脚本执行时抛错", ProfileEnhancement{Script: "function main(c, p) { throw new Error('boom'); }"}, "脚本执行失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ApplyProfileEnhancement("x.yaml", base, tc.enh)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("期望错误包含 %q，实际 %v", tc.want, err)
			}
		})
	}
}

func TestParseEnhancementBaseAndGroupAttributes(t *testing.T) {
	content := []byte(`mode: rule
proxies:
  - name: 节点A
    type: socks5
    server: 127.0.0.1
    port: 1080
proxy-groups:
  - name: 原分组
    type: select
    proxies:
      - 节点A
    use:
      - provider1
proxy-providers:
  provider2:
    type: http
    url: https://example.com/p2.yaml
  provider1:
    type: http
    url: https://example.com/p1.yaml
rules:
  - MATCH,原分组
`)
	base, err := parseEnhancementBase(content)
	if err != nil {
		t.Fatalf("parseEnhancementBase 失败：%v", err)
	}
	providers, ok := base["providers"].([]string)
	if !ok || len(providers) != 2 || providers[0] != "provider1" || providers[1] != "provider2" {
		t.Errorf("代理集合列表解析不正确：%#v", base["providers"])
	}
	groups, _ := base["groups"].([]map[string]any)
	if len(groups) != 1 || groups[0]["name"] != "原分组" {
		t.Errorf("原有代理组解析不正确：%#v", base["groups"])
	}
	if use, _ := groups[0]["use"].([]any); len(use) != 1 || use[0] != "provider1" {
		t.Errorf("原有代理组的 use 应保留：%#v", groups[0]["use"])
	}

	// 新增代理组应保留引入代理组 / 代理集合与全部相关属性
	enh := ProfileEnhancement{
		GroupsAppend: []map[string]any{{
			"name":                "新增自动组",
			"type":                "url-test",
			"proxies":             []any{"节点A", "原分组"},
			"use":                 []any{"provider1"},
			"include-all":         false,
			"include-all-proxies": false,
			"url":                 "https://www.gstatic.com/generate_204",
			"interval":            300,
			"timeout":             5000,
			"tolerance":           50,
			"max-failed-times":    3,
			"lazy":                false,
			"expected-status":     "204",
			"filter":              "(?i)港|hk",
			"exclude-filter":      "(?i)美|日",
			"exclude-type":        "direct|reject",
			"icon":                "https://example.com/icon.png",
			"hidden":              true,
			"disable-udp":         true,
			"default-selected":    "节点A",
			"empty-fallback":      "COMPATIBLE",
		}},
	}
	out, err := ApplyProfileEnhancement("测试.yaml", content, enh)
	if err != nil {
		t.Fatalf("ApplyProfileEnhancement 失败：%v", err)
	}
	if err := ValidateYAMLConfig(out); err != nil {
		t.Errorf("带完整属性的代理组配置应通过校验：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("解析结果 YAML 失败：%v", err)
	}
	outGroups := toMapList(cfg["proxy-groups"])
	var added map[string]any
	for _, g := range outGroups {
		if g["name"] == "新增自动组" {
			added = g
		}
	}
	if added == nil {
		t.Fatalf("未找到新增代理组：%#v", outGroups)
	}
	if added["url"] != "https://www.gstatic.com/generate_204" || added["interval"] != 300 || added["hidden"] != true || added["filter"] != "(?i)港|hk" {
		t.Errorf("代理组属性未完整保留：%#v", added)
	}
	if proxies, _ := added["proxies"].([]any); len(proxies) != 2 {
		t.Errorf("proxies 应保留：%#v", added["proxies"])
	}
	if use, _ := added["use"].([]any); len(use) != 1 || use[0] != "provider1" {
		t.Errorf("use 应保留：%#v", added["use"])
	}
}

func TestEnhancementHandlersLifecycle(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	if _, err := a.profiles.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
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

	// GET base 与空增强
	rec := do("GET", "/api/profiles/config.yaml/enhancement", "")
	if rec.Code != 200 {
		t.Fatalf("GET enhancement 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Profile     string             `json:"profile"`
		Base        map[string]any     `json:"base"`
		Enhancement ProfileEnhancement `json:"enhancement"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	if got.Profile != "config.yaml" || got.Base == nil {
		t.Errorf("base 响应不正确：%+v", got)
	}

	// PUT 合法增强
	payload := `{"proxies_prepend":[{"name":"新增节点","type":"trojan","server":"example.com","port":443}],"rules_append":["DOMAIN-SUFFIX,example.com,DIRECT"],"merge_yaml":"unified-delay: true\n","script":"function main(c,p){return c;}"}`
	rec = do("PUT", "/api/profiles/config.yaml/enhancement", payload)
	if rec.Code != 200 {
		t.Fatalf("PUT enhancement 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if enh := a.profileEnhancement("config.yaml"); len(enh.ProxiesPrepend) != 1 || len(enh.RulesAppend) != 1 || !strings.Contains(enh.MergeYAML, "unified-delay") {
		t.Errorf("增强未写入内存/磁盘：%+v", enh)
	}
	// 重载 enhancements.json
	loaded, err := loadEnhancements(p)
	if err != nil || len(loaded["config.yaml"].ProxiesPrepend) != 1 {
		t.Errorf("增强未持久化：%v %+v", err, loaded)
	}
	// 原始配置文件不被增强修改
	orig, err := a.profiles.Read("config.yaml")
	if err != nil || strings.Contains(string(orig), "新增节点") {
		t.Errorf("原始配置文件不应被直接改写")
	}

	// PUT 非法增强应拒绝且不覆盖已保存内容
	rec = do("PUT", "/api/profiles/config.yaml/enhancement", `{"script":"function main(c,p){return 1;}"}`)
	if rec.Code != 400 {
		t.Errorf("非法增强应 400，实际 %d %s", rec.Code, rec.Body.String())
	}
	if enh := a.profileEnhancement("config.yaml"); len(enh.ProxiesPrepend) != 1 {
		t.Errorf("非法增强不应覆盖原增强：%+v", enh)
	}

	// 重命名配置：增强跟随迁移
	rec = do("PUT", "/api/profiles/config.yaml", `{"new_name":"renamed.yaml"}`)
	if rec.Code != 200 {
		t.Fatalf("重命名失败：%d %s", rec.Code, rec.Body.String())
	}
	if enh := a.profileEnhancement("config.yaml"); len(enh.ProxiesPrepend) != 0 {
		t.Errorf("旧名称增强应被清理：%+v", enh)
	}
	if enh := a.profileEnhancement("renamed.yaml"); len(enh.ProxiesPrepend) != 1 {
		t.Errorf("新名称应继承增强：%+v", enh)
	}

	// DELETE 增强
	rec = do("DELETE", "/api/profiles/renamed.yaml/enhancement", "")
	if rec.Code != 200 {
		t.Fatalf("DELETE enhancement 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if enh := a.profileEnhancement("renamed.yaml"); !enh.IsEmpty() {
		t.Errorf("删除后增强应为空：%+v", enh)
	}
}

func TestFormatYAMLHandler(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	h := a.Handler()
	body := `{"content":"mode: rule\nproxies:\n  - {name: a, type: trojan, server: example.com, port: 443}\nrules:\n  - MATCH,DIRECT\n","mode":"pretty"}`
	req := httptest.NewRequest("POST", "/api/yaml/format", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("格式化应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.Contains(out.Content, "MATCH,DIRECT") || !strings.Contains(out.Content, "\n") {
		t.Errorf("格式化结果不正确：%v %+v", err, out)
	}
	// 先压缩为单行流式 YAML，再点击格式化应恢复为多行块式 YAML
	compactReq := httptest.NewRequest("POST", "/api/yaml/format", strings.NewReader(`{"content":"mode: rule\nproxies:\n  - name: a\n    type: trojan\nrules:\n  - MATCH,DIRECT\n","mode":"compact"}`))
	compactReq.Header.Set("Content-Type", "application/json")
	compactRec := httptest.NewRecorder()
	h.ServeHTTP(compactRec, compactReq)
	if compactRec.Code != 200 {
		t.Fatalf("压缩应 200，实际 %d %s", compactRec.Code, compactRec.Body.String())
	}
	var compactOut struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(compactRec.Body.Bytes(), &compactOut); err != nil || strings.Contains(strings.TrimSpace(compactOut.Content), "\n") {
		t.Fatalf("压缩结果应为单行：%v %q", err, compactOut.Content)
	}
	prettyBody, _ := json.Marshal(map[string]string{"content": compactOut.Content, "mode": "pretty"})
	prettyReq := httptest.NewRequest("POST", "/api/yaml/format", bytes.NewReader(prettyBody))
	prettyReq.Header.Set("Content-Type", "application/json")
	prettyRec := httptest.NewRecorder()
	h.ServeHTTP(prettyRec, prettyReq)
	if prettyRec.Code != 200 {
		t.Fatalf("压缩后格式化应 200，实际 %d %s", prettyRec.Code, prettyRec.Body.String())
	}
	var prettyOut struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(prettyRec.Body.Bytes(), &prettyOut); err != nil {
		t.Fatalf("解析格式化结果失败：%v", err)
	}
	if !strings.Contains(prettyOut.Content, "\n") || !strings.Contains(prettyOut.Content, "MATCH,DIRECT") {
		t.Errorf("压缩后格式化应恢复多行块式 YAML，实际：%q", prettyOut.Content)
	}
	if strings.HasPrefix(strings.TrimSpace(prettyOut.Content), "{") {
		t.Errorf("压缩后格式化仍为流式：%q", prettyOut.Content)
	}
	// 非法 YAML
	req = httptest.NewRequest("POST", "/api/yaml/format", strings.NewReader(`{"content":"a: [b"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Errorf("非法 YAML 格式化应 400，实际 %d", rec.Code)
	}
}

func TestValidateYAMLHandler(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	h := a.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/yaml/validate", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// 合法配置文件
	rec := post(`{"mode":"config","content":"mode: rule\nproxies: []\nrules:\n  - MATCH,DIRECT\n"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("合法配置应通过校验：%d %s", rec.Code, rec.Body.String())
	}
	// 语法错误配置文件：HTTP 200 返回 ok=false + 错误信息
	rec = post(`{"mode":"config","content":"mode: rule\nrules: [a\n"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "YAML 格式无效") {
		t.Errorf("非法配置应返回 ok=false：%d %s", rec.Code, rec.Body.String())
	}
	// 合法 merge 映射 / 注释空内容
	for _, body := range []string{
		`{"mode":"merge","content":"profile:\n  store-selected: true\ndns:\n  use-system-hosts: false\n"}`,
		`{"mode":"merge","content":"# 只有注释\n"}`,
	} {
		rec = post(body)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Errorf("合法 merge 应通过校验：%s -> %d %s", body, rec.Code, rec.Body.String())
		}
	}
	// merge 不是映射应拒绝
	rec = post(`{"mode":"merge","content":"- a\n- b\n"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "必须是 YAML 映射对象") {
		t.Errorf("非映射 merge 应返回 ok=false：%d %s", rec.Code, rec.Body.String())
	}
	// YAML 语法错误 merge
	rec = post(`{"mode":"merge","content":"profile: {store-selected: true\n"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Errorf("非法 merge 应返回 ok=false：%d %s", rec.Code, rec.Body.String())
	}
}

func TestImportedRuleSetsApplied(t *testing.T) {
	base := []byte(`mode: rule
proxies: []
proxy-groups: []
rules:
  - DOMAIN-SUFFIX,base.example,DIRECT
  - MATCH,DIRECT
`)
	enh := ProfileEnhancement{
		RuleSets: []ImportedRuleSet{
			{Name: "front", Mode: "prepend", Rules: []string{"DOMAIN-SUFFIX,imported.example,DIRECT"}},
			{Name: "back", Mode: "append", Rules: []string{"DOMAIN-SUFFIX,appended.example,DIRECT"}},
		},
	}
	if enh.IsEmpty() {
		t.Fatal("仅包含导入规则集的增强不应视为空")
	}
	out, err := ApplyProfileEnhancement("测试.yaml", base, enh)
	if err != nil {
		t.Fatalf("ApplyProfileEnhancement 失败：%v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("解析结果失败：%v", err)
	}
	rules := toStringList(cfg["rules"])
	want := []string{
		"DOMAIN-SUFFIX,imported.example,DIRECT",
		"DOMAIN-SUFFIX,base.example,DIRECT",
		"MATCH,DIRECT",
		"DOMAIN-SUFFIX,appended.example,DIRECT",
	}
	if len(rules) != len(want) {
		t.Fatalf("导入规则集应用结果不正确：%#v", rules)
	}
	for i := range want {
		if rules[i] != want[i] {
			t.Errorf("规则[%d] = %q，期望 %q", i, rules[i], want[i])
		}
	}
	// 删除规则集（不包含 RuleSets）后应不再包含其规则
	out2, err := ApplyProfileEnhancement("测试.yaml", base, ProfileEnhancement{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out2), "imported.example") {
		t.Errorf("删除规则集后不应保留其规则")
	}
}

func TestFetchRuleProviderURLHandler(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("example.com\nexample.org\n"))
	}))
	defer remote.Close()
	p := testPaths(t)
	a := newTestApp(t, p)
	h := a.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/rule-providers/fetch", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := post(`{"url":"` + remote.URL + `/rules.txt"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "example.org") {
		t.Errorf("远程规则集拉取失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec := post(`{"url":"file:///etc/passwd"}`); rec.Code != 400 {
		t.Errorf("非 http(s) 链接应被拒绝：%d %s", rec.Code, rec.Body.String())
	}
}

func TestMonacoVendorAssetsServed(t *testing.T) {
	p := testPaths(t)
	a := newTestApp(t, p)
	h := a.Handler()
	for _, path := range []string{
		"/app/openclash/vendor/monaco/vs/loader.js",
		"/app/openclash/vendor/monaco/vs/editor/editor.main.js",
		"/app/openclash/vendor/monaco/vs/editor/editor.main.css",
		"/app/openclash/vendor/monaco/vs/base/worker/workerMain.js",
		"/app/openclash/vendor/monaco/vs/basic-languages/yaml/yaml.js",
		"/app/openclash/vendor/monaco/vs/nls.messages.zh-cn.js",
	} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("%s 应可访问，实际 %d len=%d", path, rec.Code, rec.Body.Len())
		}
	}
	req := httptest.NewRequest("GET", "/app/openclash/vendor/monaco/vs/loader.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Monaco JS Content-Type 不正确：%q", ct)
	}
	// 目录穿越应拒绝
	req = httptest.NewRequest("GET", "/app/openclash/vendor/../index.html", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == 200 && strings.Contains(rec.Body.String(), "MonacoEnvironment") {
		t.Errorf("vendor 路径不应穿越到其他资源")
	}
}
