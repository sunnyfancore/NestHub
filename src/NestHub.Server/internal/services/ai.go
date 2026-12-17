package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"nesthub/internal/models"
	"nesthub/internal/security"
)

type AIInput struct {
	Enabled      bool   `json:"enabled"`
	ClearAPIKey  bool   `json:"clearApiKey"`
	BaseURL      string `json:"baseUrl"`
	APIKey       string `json:"apiKey"`
	Model        string `json:"model"`
	CustomPrompt string `json:"customPrompt"`
}

var aiClient = security.SafeHTTPClient(25 * time.Second)
var aiMetaClient = security.SafeHTTPClient(5 * time.Second)
var reThinkBlock = regexp.MustCompile(`(?is)<think\b[^>]*>.*?</think\s*>`)

// stripThinkBlocks removes reasoning traces (<think>...</think>) emitted by reasoning models before JSON parsing.
func stripThinkBlocks(raw string) string {
	return strings.TrimSpace(reThinkBlock.ReplaceAllString(raw, ""))
}

// extractJSONPayload strips reasoning traces, optional Markdown fences, and extracts the outermost JSON object if needed.
func extractJSONPayload(raw string) string {
	s := stripJSONFence(stripThinkBlocks(raw))
	if len(s) > 0 && s[0] == '{' && s[len(s)-1] == '}' {
		return s
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return s
}

func splitTagList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p), "#"))
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

func visibleCategoryPaths(visible []models.Folder) map[string]string {
	byID := make(map[string]models.Folder, len(visible))
	for _, f := range visible {
		byID[f.ID] = f
	}
	paths := make(map[string]string, len(visible))
	for _, f := range visible {
		if f.ParentID != nil && *f.ParentID != "" {
			if p, ok := byID[*f.ParentID]; ok {
				paths[f.ID] = p.Name + " / " + f.Name
				continue
			}
		}
		paths[f.ID] = f.Name
	}
	return paths
}

// collectTopTagVocabulary returns the most frequent tags across visible (non-private) bookmarks.
func collectTopTagVocabulary(bookmarks []models.Bookmark, visibleIDs map[string]bool, limit int) []string {
	type tagStat struct {
		label string
		count int
	}
	stats := make(map[string]*tagStat)
	for _, b := range bookmarks {
		if b.FolderID == nil || !visibleIDs[*b.FolderID] || b.Tags == nil {
			continue
		}
		seen := make(map[string]bool)
		for _, t := range splitTagList(*b.Tags) {
			key := strings.ToLower(t)
			if seen[key] {
				continue
			}
			seen[key] = true
			if st, ok := stats[key]; ok {
				st.count++
			} else {
				stats[key] = &tagStat{label: t, count: 1}
			}
		}
	}
	list := make([]tagStat, 0, len(stats))
	for _, st := range stats {
		list = append(list, *st)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].label < list[j].label
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, 0, len(list))
	for _, st := range list {
		out = append(out, st.label)
	}
	return out
}

// fetchWebpageSnippet performs a fast, SSRF-safe best-effort fetch of HTML <title> and <meta description>.
func fetchWebpageSnippet(ctx context.Context, rawURL string) (string, string) {
	if _, err := security.ValidatePublicHTTPURL(rawURL); err != nil {
		return "", ""
	}
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; NestHubMetaBot/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1")
	resp, err := aiMetaClient.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", ""
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "html") && !strings.Contains(ct, "xml") {
		return "", ""
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil || len(buf) == 0 {
		return "", ""
	}
	var m Metadata
	m.parse(string(buf))
	return truncateRunes(m.Title, 120), truncateRunes(m.Description, 300)
}

type aiFallbackKey struct{}

// WithAIFallbackTenant lets a superadmin operating on another tenant (such as the public navigation space)
// reuse their own configured AI credentials when the target tenant has no separate AI config.
func WithAIFallbackTenant(ctx context.Context, tenantID string) context.Context {
	if strings.TrimSpace(tenantID) == "" {
		return ctx
	}
	return context.WithValue(ctx, aiFallbackKey{}, strings.TrimSpace(tenantID))
}

func aiFallbackTenant(ctx context.Context) string {
	v, _ := ctx.Value(aiFallbackKey{}).(string)
	return v
}

func (s *AdminService) loadAIWithMeta(ctx context.Context, tenant string) (AIInput, bool, error) {
	var a AIInput
	e := s.store.Read().QueryRowContext(ctx, `SELECT enabled,COALESCE(base_url,''),COALESCE(api_key,''),COALESCE(model,''),COALESCE(custom_prompt,'') FROM ai_settings WHERE tenant_id=?`, tenant).Scan(&a.Enabled, &a.BaseURL, &a.APIKey, &a.Model, &a.CustomPrompt)
	if e == sql.ErrNoRows {
		e = nil
	}
	if e != nil {
		return a, false, e
	}
	if !a.Enabled && a.BaseURL == "" {
		if fallback := aiFallbackTenant(ctx); fallback != "" && fallback != tenant {
			var fb AIInput
			fe := s.store.Read().QueryRowContext(ctx, `SELECT enabled,COALESCE(base_url,''),COALESCE(api_key,''),COALESCE(model,''),COALESCE(custom_prompt,'') FROM ai_settings WHERE tenant_id=?`, fallback).Scan(&fb.Enabled, &fb.BaseURL, &fb.APIKey, &fb.Model, &fb.CustomPrompt)
			if fe == nil && fb.Enabled && fb.BaseURL != "" && fb.Model != "" {
				return fb, true, nil
			}
		}
	}
	return a, false, nil
}

func (s *AdminService) loadAI(ctx context.Context, tenant string) (AIInput, error) {
	a, _, err := s.loadAIWithMeta(ctx, tenant)
	return a, err
}

// AIConfig 仅返回密钥存在标记，空密钥沿用原值。
func (s *AdminService) AIConfig(ctx context.Context, tenant string, in *AIInput) (any, error) {
	if in != nil {
		// 写入始终针对当前租户自身记录，避免误把超管个人密钥写入或覆盖公共租户。
		var own AIInput
		e := s.store.Read().QueryRowContext(ctx, `SELECT enabled,COALESCE(base_url,''),COALESCE(api_key,''),COALESCE(model,''),COALESCE(custom_prompt,'') FROM ai_settings WHERE tenant_id=?`, tenant).Scan(&own.Enabled, &own.BaseURL, &own.APIKey, &own.Model, &own.CustomPrompt)
		if e != nil && e != sql.ErrNoRows {
			return nil, e
		}
		in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
		in.CustomPrompt = strings.TrimSpace(in.CustomPrompt)
		if (in.BaseURL != "" || in.Enabled) && (!validWebURL(in.BaseURL, 500) || strings.ContainsAny(in.BaseURL, "?#")) || RuneLen(in.Model) > 120 || RuneLen(in.APIKey) > 512 || strings.ContainsAny(in.APIKey, "\r\n") || RuneLen(in.CustomPrompt) > 1000 {
			return nil, BadRequest("AI 服务配置无效。")
		}
		if in.ClearAPIKey {
			in.APIKey = ""
		} else if in.APIKey == "" {
			in.APIKey = own.APIKey
		}
		a := *in
		if _, e = s.store.DB.ExecContext(ctx, `REPLACE INTO ai_settings(tenant_id,enabled,base_url,api_key,model,custom_prompt,updated_at) VALUES(?,?,?,?,?,?,?)`, tenant, a.Enabled, a.BaseURL, a.APIKey, a.Model, a.CustomPrompt, s.store.TimeArg(time.Now())); e != nil {
			return nil, e
		}
		return map[string]any{
			"enabled":      a.Enabled,
			"baseUrl":      a.BaseURL,
			"model":        a.Model,
			"hasApiKey":    a.APIKey != "",
			"customPrompt": a.CustomPrompt,
			"inherited":    false,
		}, nil
	}
	a, inherited, e := s.loadAIWithMeta(ctx, tenant)
	if e != nil {
		return nil, e
	}
	return map[string]any{
		"enabled":      a.Enabled,
		"baseUrl":      a.BaseURL,
		"model":        a.Model,
		"hasApiKey":    a.APIKey != "",
		"customPrompt": a.CustomPrompt,
		"inherited":    inherited,
	}, nil
}

// Chat 仅向所配置服务发送用户输入和非私密分类，返回分类名以数据库为准。
func (s *AdminService) Chat(ctx context.Context, tenant string, in *LinkInput) (any, error) {
	a, e := s.loadAI(ctx, tenant)
	if e != nil {
		return nil, e
	}
	if !a.Enabled && in != nil {
		return nil, Forbidden("AI 功能未启用。")
	}
	if _, e = security.ValidatePublicHTTPURL(a.BaseURL); e != nil || a.Model == "" {
		return nil, BadRequest("请配置可访问的公网服务和模型。")
	}
	names := map[string]string{}
	prompt := "Reply OK"
	tokens := 16
	if in != nil {
		if !validWebURL(in.URL, 1024) || RuneLen(in.Title) > 120 || RuneLen(in.Description) > 500 {
			return nil, BadRequest("链接信息无效。")
		}
		folders, err := loadTenantFolders(ctx, s.store, tenant)
		if err != nil {
			return nil, err
		}
		visible := visibleFolders(folders)
		names = visibleCategoryPaths(visible)
		visibleIDs := make(map[string]bool, len(visible))
		for _, f := range visible {
			visibleIDs[f.ID] = true
		}
		if cid := strings.TrimSpace(in.CategoryID); cid != "" {
			if _, ok := names[cid]; !ok {
				return nil, Forbidden("私密分类下的链接不支持使用外部 AI 整理。")
			}
		}
		if lid := strings.TrimSpace(in.LinkID); lid != "" {
			var folderID sql.NullString
			err = s.store.Read().QueryRowContext(ctx, "SELECT folder_id FROM bookmarks WHERE tenant_id=? AND id=? AND deleted_at IS NULL", tenant, lid).Scan(&folderID)
			if err == sql.ErrNoRows {
				return nil, Forbidden("无法确认链接归属，拒绝使用外部 AI 整理。")
			}
			if err != nil {
				return nil, err
			}
			if !folderID.Valid || folderID.String == "" {
				return nil, Forbidden("无法确认链接归属，拒绝使用外部 AI 整理。")
			}
			if _, ok := names[folderID.String]; !ok {
				return nil, Forbidden("私密分类下的链接不支持使用外部 AI 整理。")
			}
		}

		// 加载站内高频标签（仅非私密），帮助模型统一标签口径。
		var existingTags []string
		if bookmarks, err := loadTenantBookmarks(ctx, s.store, tenant); err == nil {
			existingTags = collectTopTagVocabulary(bookmarks, visibleIDs, 40)
		}

		data := map[string]any{
			"categories":   names,
			"existingTags": existingTags,
			"url":          in.URL,
			"title":        in.Title,
			"description":  in.Description,
		}
		if a.CustomPrompt != "" {
			data["userPreference"] = a.CustomPrompt
		}
		payload, _ := json.Marshal(data)
		prompt = "你是专业书签整理助手。请根据链接与现有分类层级（categories 为 id->路径）、站内常用标签（existingTags）整理该书签：\n" +
			"1. 只返回严格合法的 JSON 对象，不要输出任何额外文字或 Markdown，字符串字段：title（可选，去除营销后缀后的简短干净标题，不超过40字）、description（精炼中文简介，不超过50字）、tags（1-3个逗号分隔短标签，优先复用 existingTags 保持全站统一）、suggestedCategoryId（优先选择最匹配的二级子分类 ID，其次一级分类 ID）、suggestedCategoryName。\n" +
			"2. 若存在 userPreference 请优先遵循用户偏好。\n" +
			"数据：" + string(payload)
		tokens = 768
	}
	reqPayload := map[string]any{
		"model":      a.Model,
		"max_tokens": tokens,
		"messages":   []any{map[string]string{"role": "user", "content": prompt}},
	}
	if in != nil {
		reqPayload["temperature"] = 0.2
	}
	body, _ := json.Marshal(reqPayload)
	req, e := http.NewRequestWithContext(ctx, "POST", a.BaseURL+"/chat/completions", bytes.NewReader(body))
	if e != nil {
		return nil, BadRequest("服务地址错误。")
	}
	req.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	start := time.Now()
	resp, e := aiClient.Do(req)
	var raw struct {
		Choices []struct{ Message struct{ Content string } }
	}
	ok := false
	if e == nil {
		defer resp.Body.Close()
		ok = resp.StatusCode/100 == 2 && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw) == nil && len(raw.Choices) > 0
	}
	if in == nil {
		msg := "连接失败。"
		if ok {
			msg = "连接成功。"
		}
		return map[string]any{"ok": ok, "message": msg, "latencyMs": time.Since(start).Milliseconds()}, nil
	}
	failure := BadGateway("AI 服务返回无效结果。")
	if !ok {
		return nil, failure
	}
	var out struct {
		Title       string  `json:"title,omitempty"`
		Description *string `json:"description"`
		Tags        *string `json:"tags"`
		ID          string  `json:"suggestedCategoryId"`
		Name        string  `json:"suggestedCategoryName"`
	}
	dec := json.NewDecoder(strings.NewReader(stripJSONFence(stripThinkBlocks(raw.Choices[0].Message.Content))))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF || out.Description == nil || out.Tags == nil || RuneLen(*out.Description) > 500 || RuneLen(*out.Tags) > 255 || RuneLen(out.Title) > 120 {
		return nil, failure
	}
	out.Title = strings.TrimSpace(out.Title)
	if _, ok := names[out.ID]; !ok {
		out.ID = ""
	}
	out.Name = names[out.ID]
	return out, nil
}
