package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

// aiOrganizeClient uses the SSRF-safe dialer with a longer timeout suitable for 15-20 link batch completions.
var aiOrganizeClient = security.SafeHTTPClient(60 * time.Second)

type AIOrganizeOptions struct {
	CleanTitle         bool `json:"cleanTitle"`
	FillDescription    bool `json:"fillDescription"`
	FillTags           bool `json:"fillTags"`
	Recategorize       bool `json:"recategorize"`
	AllowNewCategories bool `json:"allowNewCategories"`
	OnlyMissingMeta    bool `json:"onlyMissingMeta"`
}

type AIOrganizePreviewInput struct {
	LinkIDs []string          `json:"linkIds"`
	Options AIOrganizeOptions `json:"options"`
}

type AIOrganizeSuggestionDTO struct {
	ID                  string `json:"id"`
	URL                 string `json:"url"`
	CurrentTitle        string `json:"currentTitle"`
	CurrentDescription  string `json:"currentDescription"`
	CurrentTags         string `json:"currentTags"`
	CurrentCategoryID   string `json:"currentCategoryId"`
	CurrentCategoryName string `json:"currentCategoryName"`
	Title               string `json:"title"`
	Description         string `json:"description"`
	Tags                string `json:"tags"`
	CategoryID          string `json:"categoryId"`
	CategoryName        string `json:"categoryName"`
	IsNewCategory       bool   `json:"isNewCategory"`
	Reason              string `json:"reason"`
	Changed             bool   `json:"changed"`
}

type AIOrganizePreviewResult struct {
	Items          []AIOrganizeSuggestionDTO `json:"items"`
	SkippedPrivate int                       `json:"skippedPrivate"`
}

type AIOrganizeChangeInput struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	Tags            string `json:"tags"`
	CategoryID      string `json:"categoryId"`
	NewCategoryName string `json:"newCategoryName"`
}

type AIOrganizeApplyInput struct {
	Changes []AIOrganizeChangeInput `json:"changes"`
}

// stripJSONFence removes optional Markdown ```json ... ``` wrappers or surrounding prose that some models emit.
func stripJSONFence(raw string) string {
	s := strings.TrimSpace(raw)
	if start := strings.Index(s, "```"); start >= 0 {
		rest := s[start+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	return s
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || RuneLen(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max]))
}

// OrganizePreview analyzes up to 20 visible (non-private) bookmarks via the tenant's BYOK AI model
// and returns a dry-run diff preview without mutating the database.
func (s *AdminService) OrganizePreview(ctx context.Context, tenant string, in AIOrganizePreviewInput) (*AIOrganizePreviewResult, error) {
	if len(in.LinkIDs) == 0 || len(in.LinkIDs) > 20 {
		return nil, BadRequest("每批可分析 1 到 20 条书签。")
	}
	a, err := s.loadAI(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !a.Enabled {
		return nil, Forbidden("AI 功能未启用，请先在「站点设置」启用并配置 AI 接口。")
	}
	if _, err = security.ValidatePublicHTTPURL(a.BaseURL); err != nil || a.Model == "" {
		return nil, BadRequest("请配置可访问的公网 AI 服务和模型。")
	}

	folders, err := loadTenantFolders(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	visible := visibleFolders(folders)
	folderNameByID := make(map[string]string, len(visible))
	folderIDByLowerName := make(map[string]string, len(visible))
	for _, f := range visible {
		folderNameByID[f.ID] = f.Name
		key := strings.ToLower(strings.TrimSpace(f.Name))
		if _, exists := folderIDByLowerName[key]; !exists {
			folderIDByLowerName[key] = f.ID
		}
	}

	allBookmarks, err := loadTenantBookmarks(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]models.Bookmark, len(allBookmarks))
	for _, b := range allBookmarks {
		byID[b.ID] = b
	}

	seenReq := make(map[string]bool, len(in.LinkIDs))
	targets := make([]models.Bookmark, 0, len(in.LinkIDs))
	skippedPrivate := 0
	for _, id := range in.LinkIDs {
		id = strings.TrimSpace(id)
		if id == "" || seenReq[id] {
			continue
		}
		seenReq[id] = true
		b, ok := byID[id]
		if !ok {
			continue
		}
		fid := ""
		if b.FolderID != nil {
			fid = *b.FolderID
		}
		if fid == "" || folderNameByID[fid] == "" {
			skippedPrivate++
			continue
		}
		targets = append(targets, b)
	}
	if len(targets) == 0 {
		return &AIOrganizePreviewResult{Items: []AIOrganizeSuggestionDTO{}, SkippedPrivate: skippedPrivate}, nil
	}

	type promptLink struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
		CategoryID  string `json:"categoryId"`
	}
	promptLinks := make([]promptLink, 0, len(targets))
	for _, b := range targets {
		fid := ""
		if b.FolderID != nil {
			fid = *b.FolderID
		}
		promptLinks = append(promptLinks, promptLink{
			ID:          b.ID,
			Title:       b.Title,
			URL:         b.Url,
			Description: derefStr(b.Description),
			Tags:        derefStr(b.Tags),
			CategoryID:  fid,
		})
	}

	payload, _ := json.Marshal(map[string]any{
		"categories": folderNameByID,
		"options":    in.Options,
		"links":      promptLinks,
	})

	prompt := "你是专业书签导航整理助手。请根据提供的现有分类（categories）与书签列表（links）按 options 要求逐条整理：\n" +
		"1. 仅返回严格合法的 JSON 对象，不要附加任何解释或 Markdown，格式为 {\"items\":[{\"id\":\"\",\"title\":\"\",\"description\":\"\",\"tags\":\"\",\"suggestedCategoryId\":\"\",\"suggestedNewCategory\":\"\",\"reason\":\"\"}]}。\n" +
		"2. id 必须与输入完全一致。\n" +
		"3. cleanTitle=true 时去掉营销后缀（如「 - 官方网站 | xxx」），保持简明自然（不超过 40 字）；cleanTitle=false 时原样保留 title。\n" +
		"4. fillDescription=true 时给出精炼中文简介（不超过 50 字）；fillTags=true 时给出 1-3 个逗号分隔短标签。onlyMissingMeta=true 时若原字段非空则原样保留。\n" +
		"5. recategorize=true 时优先从 categories 选择最匹配的 suggestedCategoryId；仅当现有分类均明显不合适且 allowNewCategories=true 时才填写简洁中文 suggestedNewCategory（并把 suggestedCategoryId 留空）。\n" +
		"6. reason 用不超过 20 字说明调整理由，若无需改动可留空。\n" +
		"数据：" + string(payload)

	reqBody, _ := json.Marshal(map[string]any{
		"model":      a.Model,
		"max_tokens": 2400,
		"messages": []any{
			map[string]string{"role": "user", "content": prompt},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return nil, BadRequest("AI 服务地址错误。")
	}
	req.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	resp, err := aiOrganizeClient.Do(req)
	if err != nil {
		return nil, BadGateway("调用 AI 服务失败，请检查网络与接口配置。")
	}
	defer resp.Body.Close()
	var raw struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&raw) != nil || len(raw.Choices) == 0 {
		return nil, BadGateway("AI 服务返回无效响应。")
	}

	var parsed struct {
		Items []struct {
			ID                   string `json:"id"`
			Title                string `json:"title"`
			Description          string `json:"description"`
			Tags                 string `json:"tags"`
			SuggestedCategoryID  string `json:"suggestedCategoryId"`
			SuggestedNewCategory string `json:"suggestedNewCategory"`
			Reason               string `json:"reason"`
		} `json:"items"`
	}
	cleaned := stripJSONFence(raw.Choices[0].Message.Content)
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, BadGateway("AI 返回的整理结果不是有效 JSON，请稍后重试或更换模型。")
	}

	suggestedByID := make(map[string]int, len(parsed.Items))
	for idx, item := range parsed.Items {
		if _, exists := suggestedByID[item.ID]; !exists {
			suggestedByID[item.ID] = idx
		}
	}

	out := make([]AIOrganizeSuggestionDTO, 0, len(targets))
	for _, b := range targets {
		curCatID := ""
		if b.FolderID != nil {
			curCatID = *b.FolderID
		}
		curCatName := folderNameByID[curCatID]
		curDesc := strings.TrimSpace(derefStr(b.Description))
		curTags := strings.TrimSpace(derefStr(b.Tags))

		dto := AIOrganizeSuggestionDTO{
			ID:                  b.ID,
			URL:                 b.Url,
			CurrentTitle:        b.Title,
			CurrentDescription:  curDesc,
			CurrentTags:         curTags,
			CurrentCategoryID:   curCatID,
			CurrentCategoryName: curCatName,
			Title:               b.Title,
			Description:         curDesc,
			Tags:                curTags,
			CategoryID:          curCatID,
			CategoryName:        curCatName,
		}

		if idx, ok := suggestedByID[b.ID]; ok {
			sugg := parsed.Items[idx]
			if in.Options.CleanTitle {
				if nextTitle := truncateRunes(sugg.Title, 120); nextTitle != "" {
					dto.Title = nextTitle
				}
			}
			if in.Options.FillDescription && (!in.Options.OnlyMissingMeta || curDesc == "") {
				if nextDesc := truncateRunes(sugg.Description, 500); nextDesc != "" {
					dto.Description = nextDesc
				}
			}
			if in.Options.FillTags && (!in.Options.OnlyMissingMeta || curTags == "") {
				if nextTags := truncateRunes(sugg.Tags, 255); nextTags != "" {
					dto.Tags = nextTags
				}
			}
			if in.Options.Recategorize {
				candID := strings.TrimSpace(sugg.SuggestedCategoryID)
				candNew := truncateRunes(sugg.SuggestedNewCategory, 80)
				if candID != "" && folderNameByID[candID] != "" {
					dto.CategoryID = candID
					dto.CategoryName = folderNameByID[candID]
				} else if candNew != "" {
					if existingID, matched := folderIDByLowerName[strings.ToLower(candNew)]; matched {
						dto.CategoryID = existingID
						dto.CategoryName = folderNameByID[existingID]
					} else if in.Options.AllowNewCategories {
						dto.CategoryID = ""
						dto.CategoryName = candNew
						dto.IsNewCategory = true
					}
				}
			}
			dto.Reason = truncateRunes(sugg.Reason, 80)
		}

		dto.Changed = dto.Title != dto.CurrentTitle ||
			dto.Description != dto.CurrentDescription ||
			dto.Tags != dto.CurrentTags ||
			dto.IsNewCategory ||
			dto.CategoryID != dto.CurrentCategoryID
		out = append(out, dto)
	}

	return &AIOrganizePreviewResult{
		Items:          out,
		SkippedPrivate: skippedPrivate,
	}, nil
}

// OrganizeApply atomically applies user-approved AI organization changes for visible bookmarks.
func (s *AdminService) OrganizeApply(ctx context.Context, tenant string, in AIOrganizeApplyInput) (map[string]int, error) {
	if len(in.Changes) == 0 || len(in.Changes) > 200 {
		return nil, BadRequest("每次可应用 1 到 200 条整理变更。")
	}
	tx, err := s.tenantWrite(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Load all tenant folders inside the transaction to verify visibility & deduplicate new folders.
	rows, err := tx.QueryContext(ctx, "SELECT id,parent_id,name,is_private FROM folders WHERE tenant_id=? AND deleted_at IS NULL", tenant)
	if err != nil {
		return nil, err
	}
	var allFolders []models.Folder
	for rows.Next() {
		var f models.Folder
		if err = rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.IsPrivate); err != nil {
			rows.Close()
			return nil, err
		}
		allFolders = append(allFolders, f)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}

	visible := visibleFolders(allFolders)
	visibleIDs := make(map[string]bool, len(visible))
	rootByLowerName := make(map[string]string, len(visible))
	for _, f := range visible {
		visibleIDs[f.ID] = true
		if f.ParentID == nil || *f.ParentID == "" {
			key := strings.ToLower(strings.TrimSpace(f.Name))
			if _, exists := rootByLowerName[key]; !exists {
				rootByLowerName[key] = f.ID
			}
		}
	}

	now := s.store.TimeArg(time.Now().UTC())
	updated := 0
	categoriesCreated := 0
	skipped := 0
	seen := make(map[string]bool, len(in.Changes))

	for _, ch := range in.Changes {
		id := strings.TrimSpace(ch.ID)
		if id == "" || seen[id] {
			skipped++
			continue
		}
		seen[id] = true

		var currentFolder *string
		var currentTitle string
		err = tx.QueryRowContext(ctx, "SELECT folder_id,title FROM bookmarks WHERE tenant_id=? AND id=? AND deleted_at IS NULL", tenant, id).Scan(&currentFolder, &currentTitle)
		if err != nil {
			skipped++
			continue
		}
		curFID := ""
		if currentFolder != nil {
			curFID = *currentFolder
		}
		// Never touch bookmarks belonging to private or orphaned/non-visible categories.
		if curFID == "" || !visibleIDs[curFID] {
			skipped++
			continue
		}

		nextTitle := truncateRunes(ch.Title, 120)
		if nextTitle == "" {
			nextTitle = currentTitle
		}
		nextDesc := truncateRunes(ch.Description, 500)
		nextTags := truncateRunes(ch.Tags, 255)

		targetFID := curFID
		reqFID := strings.TrimSpace(ch.CategoryID)
		reqNewName := truncateRunes(ch.NewCategoryName, 80)
		if reqFID != "" {
			if !visibleIDs[reqFID] {
				return nil, Forbidden("目标分类不存在或属于私密分类。")
			}
			targetFID = reqFID
		} else if reqNewName != "" {
			key := strings.ToLower(reqNewName)
			if existingID, ok := rootByLowerName[key]; ok {
				targetFID = existingID
			} else {
				newID := uuid.NewString()
				if _, err = tx.ExecContext(ctx, "INSERT INTO folders(id,tenant_id,parent_id,name,is_private,sort_order,created_at,updated_at) VALUES(?,?,NULL,?,0,0,?,?)", newID, tenant, reqNewName, now, now); err != nil {
					return nil, err
				}
				visibleIDs[newID] = true
				rootByLowerName[key] = newID
				targetFID = newID
				categoriesCreated++
			}
		}

		res, err := tx.ExecContext(ctx, "UPDATE bookmarks SET folder_id=?,title=?,description=NULLIF(?,''),tags=NULLIF(?,''),updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", targetFID, nextTitle, nextDesc, nextTags, now, tenant, id)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated++
		} else {
			skipped++
		}
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if updated > 0 || categoriesCreated > 0 {
		s.cache.InvalidateTenant(tenant)
	}
	return map[string]int{
		"updated":           updated,
		"categoriesCreated": categoriesCreated,
		"skipped":           skipped,
	}, nil
}
