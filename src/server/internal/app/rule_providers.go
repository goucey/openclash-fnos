package app

import (
	"io"
	"net/http"
	"strings"
	"time"
)

const maxRuleSetImportSize = 8 << 20

type ruleProviderFetchRequest struct {
	URL string `json:"url"`
}

// handleFetchRuleProviderURL 由后端代取远程规则集内容（避免浏览器跨域限制），最多读取 8MiB。
func (a *App) handleFetchRuleProviderURL(w http.ResponseWriter, r *http.Request) {
	var req ruleProviderFetchRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "%s", err.Error())
		return
	}
	u := strings.TrimSpace(req.URL)
	if u == "" {
		writeErr(w, http.StatusBadRequest, "请填写规则集链接")
		return
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		writeErr(w, http.StatusBadRequest, "规则集链接必须以 http:// 或 https:// 开头")
		return
	}
	client := &http.Client{Timeout: 20 * time.Second}
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "规则集链接无效：%v", err)
		return
	}
	httpReq.Header.Set("User-Agent", "clash-verge/v2.2.3")
	resp, err := client.Do(httpReq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "拉取规则集失败：%v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeErr(w, http.StatusBadGateway, "拉取规则集失败：HTTP %d", resp.StatusCode)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRuleSetImportSize+1))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "读取规则集失败：%v", err)
		return
	}
	if len(data) > maxRuleSetImportSize {
		writeErr(w, http.StatusBadRequest, "规则集文件超过 8 MiB 限制")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"content":     string(data),
		"contentType": resp.Header.Get("Content-Type"),
		"size":        len(data),
	})
}
