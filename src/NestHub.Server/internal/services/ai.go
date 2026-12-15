package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"nesthub/internal/security"
	"net/http"
	"strings"
	"time"
)

type AIInput struct {
	Enabled, ClearAPIKey   bool
	BaseURL, APIKey, Model string
}

var aiClient = security.SafeHTTPClient(20 * time.Second)

func (s *AdminService) loadAI(ctx context.Context, tenant string) (AIInput, error) {
	var a AIInput
	e := s.store.Read().QueryRowContext(ctx, `SELECT enabled,COALESCE(base_url,''),COALESCE(api_key,''),COALESCE(model,'') FROM ai_settings WHERE tenant_id=?`, tenant).Scan(&a.Enabled, &a.BaseURL, &a.APIKey, &a.Model)
	if e == sql.ErrNoRows {
		e = nil
	}
	return a, e
}

// AIConfig 仅返回密钥存在标记，空密钥沿用原值。
func (s *AdminService) AIConfig(ctx context.Context, tenant string, in *AIInput) (any, error) {
	a, e := s.loadAI(ctx, tenant)
	if e != nil {
		return nil, e
	}
	if in != nil {
		in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
		if (in.BaseURL != "" || in.Enabled) && (!validWebURL(in.BaseURL, 500) || strings.ContainsAny(in.BaseURL, "?#")) || RuneLen(in.Model) > 120 || RuneLen(in.APIKey) > 512 || strings.ContainsAny(in.APIKey, "\r\n") {
			return nil, BadRequest("AI 服务配置无效。")
		}
		if in.ClearAPIKey {
			in.APIKey = ""
		} else if in.APIKey == "" {
			in.APIKey = a.APIKey
		}
		a = *in
		_, e = s.store.DB.ExecContext(ctx, `REPLACE INTO ai_settings(tenant_id,enabled,base_url,api_key,model,updated_at) VALUES(?,?,?,?,?,?)`, tenant, a.Enabled, a.BaseURL, a.APIKey, a.Model, s.store.TimeArg(time.Now()))
		if e != nil {
			return nil, e
		}
	}
	return map[string]any{"enabled": a.Enabled, "baseUrl": a.BaseURL, "model": a.Model, "hasApiKey": a.APIKey != ""}, nil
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
	tokens := 4
	if in != nil {
		if !validWebURL(in.URL, 1024) || RuneLen(in.Title) > 120 || RuneLen(in.Description) > 500 {
			return nil, BadRequest("链接信息无效。")
		}
		folders, err := loadTenantFolders(ctx, s.store, tenant)
		if err != nil {
			return nil, err
		}
		for _, f := range visibleFolders(folders) {
			names[f.ID] = f.Name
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
		payload, _ := json.Marshal(map[string]any{"categories": names, "url": in.URL, "title": in.Title, "description": in.Description})
		prompt = "根据链接生成简短简介、逗号分隔标签、分类 ID 和名称。只返回 JSON 对象，字符串字段 description,tags,suggestedCategoryId,suggestedCategoryName。数据：" + string(payload)
		tokens = 512
	}
	body, _ := json.Marshal(map[string]any{"model": a.Model, "max_tokens": tokens, "messages": []any{map[string]string{"role": "user", "content": prompt}}})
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
		Description *string `json:"description"`
		Tags        *string `json:"tags"`
		ID          string  `json:"suggestedCategoryId"`
		Name        string  `json:"suggestedCategoryName"`
	}
	dec := json.NewDecoder(strings.NewReader(stripJSONFence(raw.Choices[0].Message.Content)))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF || out.Description == nil || out.Tags == nil || RuneLen(*out.Description) > 500 || RuneLen(*out.Tags) > 255 {
		return nil, failure
	}
	if _, ok := names[out.ID]; !ok {
		out.ID = ""
	}
	out.Name = names[out.ID]
	return out, nil
}
