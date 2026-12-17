package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

// aiOrganizeClient uses the SSRF-safe dialer with a longer timeout suitable for batch/plan completions.
var aiOrganizeClient = security.SafeHTTPClient(90 * time.Second)

// validAIFaIcons mirrors the built-in FontAwesome 4 icons offered by NestHub's category icon picker.
var validAIFaIcons = map[string]bool{
	"fa-star": true, "fa-heart": true, "fa-home": true, "fa-bookmark": true, "fa-folder": true,
	"fa-folder-open": true, "fa-tag": true, "fa-flag": true, "fa-bolt": true, "fa-fire": true,
	"fa-gift": true, "fa-trophy": true, "fa-thumbs-up": true, "fa-bell": true, "fa-cog": true,
	"fa-wrench": true, "fa-search": true, "fa-globe": true, "fa-link": true, "fa-external-link": true,
	"fa-code": true, "fa-terminal": true, "fa-database": true, "fa-server": true, "fa-cloud": true,
	"fa-desktop": true, "fa-laptop": true, "fa-mobile": true, "fa-cube": true, "fa-cubes": true,
	"fa-git": true, "fa-github": true, "fa-linux": true, "fa-windows": true, "fa-android": true,
	"fa-html5": true, "fa-css3": true, "fa-key": true, "fa-lock": true, "fa-shield": true,
	"fa-book": true, "fa-pencil": true, "fa-paint-brush": true, "fa-camera": true, "fa-image": true,
	"fa-file": true, "fa-file-text": true, "fa-download": true, "fa-upload": true, "fa-archive": true,
	"fa-briefcase": true, "fa-building": true, "fa-users": true, "fa-user": true, "fa-envelope": true,
	"fa-bar-chart": true, "fa-line-chart": true, "fa-pie-chart": true, "fa-shopping-cart": true,
	"fa-credit-card": true, "fa-calculator": true, "fa-calendar": true, "fa-clock-o": true, "fa-tasks": true,
	"fa-play": true, "fa-music": true, "fa-film": true, "fa-video-camera": true, "fa-headphones": true,
	"fa-youtube-play": true, "fa-map": true, "fa-compass": true, "fa-magic": true, "fa-coffee": true,
	"fa-gamepad": true, "fa-puzzle-piece": true, "fa-lightbulb-o": true, "fa-rocket": true,
	"fa-bug": true, "fa-sitemap": true, "fa-th-large": true, "fa-list": true,
}

func sanitizeAIFaIcon(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "fa ")
	if !strings.HasPrefix(s, "fa-") {
		s = "fa-" + s
	}
	if validAIFaIcons[s] {
		return s
	}
	return ""
}

// ── Shared AI completion helper ──

func callOrganizeModel(ctx context.Context, cfg AIInput, prompt string, maxTokens int) (string, error) {
	reqBody, _ := json.Marshal(map[string]any{
		"model":       cfg.Model,
		"max_tokens":  maxTokens,
		"temperature": 0.2,
		"messages": []any{
			map[string]string{"role": "user", "content": prompt},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return "", BadRequest("AI 服务地址错误。")
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := aiOrganizeClient.Do(req)
	if err != nil {
		return "", BadGateway("调用 AI 服务失败，请检查网络与接口配置。")
	}
	defer resp.Body.Close()
	var raw struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw) != nil || len(raw.Choices) == 0 {
		return "", BadGateway("AI 服务返回无效响应。")
	}
	return extractJSONPayload(raw.Choices[0].Message.Content), nil
}

func (s *AdminService) requireReadyAI(ctx context.Context, tenant string) (AIInput, error) {
	a, err := s.loadAI(ctx, tenant)
	if err != nil {
		return a, err
	}
	if !a.Enabled {
		return a, Forbidden("AI 功能未启用，请先在「站点设置 → AI 助手」启用并配置 AI 接口。")
	}
	if _, err = security.ValidatePublicHTTPURL(a.BaseURL); err != nil || a.Model == "" {
		return a, BadRequest("请配置可访问的公网 AI 服务和模型。")
	}
	return a, nil
}

func combineCustomPrompt(saved, extra string) string {
	saved = strings.TrimSpace(saved)
	extra = strings.TrimSpace(extra)
	if saved != "" && extra != "" {
		return saved + "\n本次额外要求：" + extra
	}
	if extra != "" {
		return extra
	}
	return saved
}

func extractHostShort(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// ── Bookmark Organizer 2.0 ──

type AIOrganizeOptions struct {
	CleanTitle         bool `json:"cleanTitle"`
	FillDescription    bool `json:"fillDescription"`
	FillTags           bool `json:"fillTags"`
	Recategorize       bool `json:"recategorize"`
	AllowNewCategories bool `json:"allowNewCategories"`
	OnlyMissingMeta    bool `json:"onlyMissingMeta"`
	FetchMeta          bool `json:"fetchMeta"`
}

type AIExtraCategory struct {
	Name     string `json:"name"`
	ParentID string `json:"parentId,omitempty"`
}

type AIOrganizePreviewInput struct {
	LinkIDs         []string          `json:"linkIds"`
	Options         AIOrganizeOptions `json:"options"`
	ExtraCategories []AIExtraCategory `json:"extraCategories,omitempty"`
	CustomPrompt    string            `json:"customPrompt,omitempty"`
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
	NewCategoryParentID string `json:"newCategoryParentId,omitempty"`
	IsNewCategory       bool   `json:"isNewCategory"`
	Reason              string `json:"reason"`
	Changed             bool   `json:"changed"`
}

type AIOrganizePreviewResult struct {
	Items          []AIOrganizeSuggestionDTO `json:"items"`
	SkippedPrivate int                       `json:"skippedPrivate"`
}

type AIOrganizeChangeInput struct {
	ID                  string `json:"id"`
	Title               string `json:"title"`
	Description         string `json:"description"`
	Tags                string `json:"tags"`
	CategoryID          string `json:"categoryId"`
	NewCategoryName     string `json:"newCategoryName"`
	NewCategoryParentID string `json:"newCategoryParentId,omitempty"`
}

type AIOrganizeApplyInput struct {
	Changes      []AIOrganizeChangeInput `json:"changes"`
	AutoSnapshot bool                    `json:"autoSnapshot,omitempty"`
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
	a, err := s.requireReadyAI(ctx, tenant)
	if err != nil {
		return nil, err
	}

	folders, err := loadTenantFolders(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	visible := visibleFolders(folders)
	folderPathByID := visibleCategoryPaths(visible)
	visibleIDs := make(map[string]bool, len(visible))
	rootIDs := make(map[string]bool, len(visible))
	folderIDByLowerName := make(map[string]string, len(visible)*2)
	for _, f := range visible {
		visibleIDs[f.ID] = true
		if f.ParentID == nil || *f.ParentID == "" {
			rootIDs[f.ID] = true
		}
		pathKey := strings.ToLower(strings.TrimSpace(folderPathByID[f.ID]))
		if _, exists := folderIDByLowerName[pathKey]; !exists {
			folderIDByLowerName[pathKey] = f.ID
		}
		nameKey := strings.ToLower(strings.TrimSpace(f.Name))
		if _, exists := folderIDByLowerName[nameKey]; !exists {
			folderIDByLowerName[nameKey] = f.ID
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
		if fid == "" || !visibleIDs[fid] {
			skippedPrivate++
			continue
		}
		targets = append(targets, b)
	}
	if len(targets) == 0 {
		return &AIOrganizePreviewResult{Items: []AIOrganizeSuggestionDTO{}, SkippedPrivate: skippedPrivate}, nil
	}

	// Optional bounded concurrent webpage metadata fetch for links lacking description or with URL-like title.
	fetchedTitle := make(map[string]string)
	fetchedDesc := make(map[string]string)
	if in.Options.FetchMeta {
		var mu sync.Mutex
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, b := range targets {
			curDesc := strings.TrimSpace(derefStr(b.Description))
			if curDesc != "" && !strings.HasPrefix(strings.ToLower(b.Title), "http") {
				continue
			}
			wg.Add(1)
			go func(bk models.Bookmark) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				ft, fd := fetchWebpageSnippet(ctx, bk.Url)
				if ft != "" || fd != "" {
					mu.Lock()
					fetchedTitle[bk.ID] = ft
					fetchedDesc[bk.ID] = fd
					mu.Unlock()
				}
			}(b)
		}
		wg.Wait()
	}

	type promptLink struct {
		ID                 string `json:"id"`
		Title              string `json:"title"`
		URL                string `json:"url"`
		Description        string `json:"description"`
		Tags               string `json:"tags"`
		CategoryID         string `json:"categoryId"`
		FetchedTitle       string `json:"fetchedTitle,omitempty"`
		FetchedDescription string `json:"fetchedDescription,omitempty"`
	}
	promptLinks := make([]promptLink, 0, len(targets))
	for _, b := range targets {
		fid := ""
		if b.FolderID != nil {
			fid = *b.FolderID
		}
		promptLinks = append(promptLinks, promptLink{
			ID:                 b.ID,
			Title:              b.Title,
			URL:                b.Url,
			Description:        derefStr(b.Description),
			Tags:               derefStr(b.Tags),
			CategoryID:         fid,
			FetchedTitle:       fetchedTitle[b.ID],
			FetchedDescription: fetchedDesc[b.ID],
		})
	}

	// Build cross-batch shared extra categories list (sanitized).
	extraCats := make([]AIExtraCategory, 0, len(in.ExtraCategories))
	for _, ec := range in.ExtraCategories {
		name := truncateRunes(ec.Name, 80)
		if name == "" {
			continue
		}
		pid := strings.TrimSpace(ec.ParentID)
		if pid != "" && !rootIDs[pid] {
			pid = ""
		}
		extraCats = append(extraCats, AIExtraCategory{Name: name, ParentID: pid})
		if len(extraCats) >= 30 {
			break
		}
	}

	topTags := collectTopTagVocabulary(allBookmarks, visibleIDs, 50)
	rootSummary := make(map[string]string, len(rootIDs))
	for id := range rootIDs {
		rootSummary[id] = folderPathByID[id]
	}

	data := map[string]any{
		"categories":     folderPathByID,
		"rootCategories": rootSummary,
		"existingTags":   topTags,
		"options":        in.Options,
		"links":          promptLinks,
	}
	if len(extraCats) > 0 {
		data["plannedNewCategories"] = extraCats
	}
	if pref := combineCustomPrompt(a.CustomPrompt, in.CustomPrompt); pref != "" {
		data["userPreference"] = truncateRunes(pref, 1200)
	}
	payload, _ := json.Marshal(data)

	prompt := "你是专业书签导航整理助手。请根据现有分类层级（categories 为 id->路径，形如「一级 / 二级」）、站内已有高频标签（existingTags）与书签列表（links）按 options 要求逐条整理：\n" +
		"1. 仅返回严格合法的 JSON 对象，不要附加解释、思考过程或 Markdown，格式为 {\"items\":[{\"id\":\"\",\"title\":\"\",\"description\":\"\",\"tags\":\"\",\"suggestedCategoryId\":\"\",\"suggestedNewCategory\":\"\",\"suggestedNewParentId\":\"\",\"reason\":\"\"}]}。\n" +
		"2. id 必须与输入完全一致。\n" +
		"3. cleanTitle=true 时去掉冗余营销后缀（如「 - 官方网站 | xxx」），保持简明自然（不超过 40 字）；cleanTitle=false 时原样保留 title。若有 fetchedTitle/fetchedDescription 请优先参考真实网页信息。\n" +
		"4. fillDescription=true 时给出精炼中文简介（不超过 50 字）；fillTags=true 时给出 1-3 个逗号分隔短标签，优先复用 existingTags 保持全站标签口径统一（避免同义词分裂）。onlyMissingMeta=true 时原字段非空则原样保留。\n" +
		"5. recategorize=true 时优先从 categories 选择最精准的 suggestedCategoryId（有合适二级子分类时优先选二级）；若已有 plannedNewCategories 合适请直接复用同名 suggestedNewCategory（及对应 suggestedNewParentId）；仅当现有分类均不合适且 allowNewCategories=true 时才提议简洁中文 suggestedNewCategory（如适合作为某一级分类的子分类，填写对应的 rootCategories ID 到 suggestedNewParentId，并把 suggestedCategoryId 留空）。\n" +
		"6. 若存在 userPreference 请严格遵循用户偏好；reason 不超过 24 字，无改动可留空。\n" +
		"数据：" + string(payload)

	cleaned, err := callOrganizeModel(ctx, a, prompt, 4096)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Items []struct {
			ID                   string `json:"id"`
			Title                string `json:"title"`
			Description          string `json:"description"`
			Tags                 string `json:"tags"`
			SuggestedCategoryID  string `json:"suggestedCategoryId"`
			SuggestedNewCategory string `json:"suggestedNewCategory"`
			SuggestedNewParentID string `json:"suggestedNewParentId"`
			Reason               string `json:"reason"`
		} `json:"items"`
	}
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
		curCatName := folderPathByID[curCatID]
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
				if parts := splitTagList(sugg.Tags); len(parts) > 0 {
					dto.Tags = truncateRunes(strings.Join(parts, ","), 255)
				}
			}
			if in.Options.Recategorize {
				candID := strings.TrimSpace(sugg.SuggestedCategoryID)
				candNew := truncateRunes(sugg.SuggestedNewCategory, 80)
				candParent := strings.TrimSpace(sugg.SuggestedNewParentID)
				if candParent != "" && !rootIDs[candParent] {
					candParent = ""
				}
				if candID != "" && folderPathByID[candID] != "" {
					dto.CategoryID = candID
					dto.CategoryName = folderPathByID[candID]
				} else if candNew != "" {
					lookupKey := strings.ToLower(candNew)
					if candParent != "" {
						lookupKey = strings.ToLower(folderPathByID[candParent] + " / " + candNew)
					}
					if existingID, matched := folderIDByLowerName[lookupKey]; matched {
						dto.CategoryID = existingID
						dto.CategoryName = folderPathByID[existingID]
					} else if candParent == "" && folderIDByLowerName[strings.ToLower(candNew)] != "" {
						existingID := folderIDByLowerName[strings.ToLower(candNew)]
						dto.CategoryID = existingID
						dto.CategoryName = folderPathByID[existingID]
					} else if in.Options.AllowNewCategories {
						dto.CategoryID = ""
						dto.CategoryName = candNew
						dto.NewCategoryParentID = candParent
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

// OrganizeApply atomically applies user-approved AI bookmark changes for visible bookmarks.
func (s *AdminService) OrganizeApply(ctx context.Context, tenant string, in AIOrganizeApplyInput) (map[string]int, error) {
	if len(in.Changes) == 0 || len(in.Changes) > 200 {
		return nil, BadRequest("每次可应用 1 到 200 条整理变更。")
	}
	tx, err := s.tenantWrite(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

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
	rootIDs := make(map[string]bool, len(visible))
	folderByParentAndName := make(map[string]string, len(visible))
	for _, f := range visible {
		visibleIDs[f.ID] = true
		pid := ""
		if f.ParentID != nil && *f.ParentID != "" {
			pid = *f.ParentID
		} else {
			rootIDs[f.ID] = true
		}
		key := pid + "|" + strings.ToLower(strings.TrimSpace(f.Name))
		if _, exists := folderByParentAndName[key]; !exists {
			folderByParentAndName[key] = f.ID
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
		reqNewParent := strings.TrimSpace(ch.NewCategoryParentID)
		if reqNewParent != "" && !rootIDs[reqNewParent] {
			reqNewParent = ""
		}

		if reqFID != "" {
			if !visibleIDs[reqFID] {
				return nil, Forbidden("目标分类不存在或属于私密分类。")
			}
			targetFID = reqFID
		} else if reqNewName != "" {
			key := reqNewParent + "|" + strings.ToLower(reqNewName)
			if existingID, ok := folderByParentAndName[key]; ok {
				targetFID = existingID
			} else {
				newID := uuid.NewString()
				var parentArg any = nil
				if reqNewParent != "" {
					parentArg = reqNewParent
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO folders(id,tenant_id,parent_id,name,is_private,sort_order,created_at,updated_at) VALUES(?,?,?,?,0,100,?,?)", newID, tenant, parentArg, reqNewName, now, now); err != nil {
					return nil, err
				}
				visibleIDs[newID] = true
				if reqNewParent == "" {
					rootIDs[newID] = true
				}
				folderByParentAndName[key] = newID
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
	s.cache.InvalidateTenant(tenant)
	return map[string]int{
		"updated":           updated,
		"categoriesCreated": categoriesCreated,
		"skipped":           skipped,
	}, nil
}

// ── AI Category Architect (自动整理分类结构) ──

type AICategoryPlanOptions struct {
	MergeDuplicates       bool   `json:"mergeDuplicates"`
	BuildHierarchy        bool   `json:"buildHierarchy"`
	OptimizeNamesAndIcons bool   `json:"optimizeNamesAndIcons"`
	ReorderByUsage        bool   `json:"reorderByUsage"`
	CleanEmpty            bool   `json:"cleanEmpty"`
	MaxRootCategories     int    `json:"maxRootCategories"`
	CustomPrompt          string `json:"customPrompt,omitempty"`
}

type AICategoryAction struct {
	Action             string `json:"action"` // create | rename | reparent | merge | reorder | delete_empty
	TempID             string `json:"tempId,omitempty"`
	CategoryID         string `json:"categoryId,omitempty"`
	CategoryName       string `json:"categoryName,omitempty"`
	Name               string `json:"name,omitempty"`
	Icon               string `json:"icon,omitempty"`
	Description        string `json:"description,omitempty"`
	TargetParentID     string `json:"targetParentId,omitempty"`
	TargetParentName   string `json:"targetParentName,omitempty"`
	TargetCategoryID   string `json:"targetCategoryId,omitempty"`
	TargetCategoryName string `json:"targetCategoryName,omitempty"`
	SortOrder          *int   `json:"sortOrder,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

type AICategoryPlanResult struct {
	Summary        string             `json:"summary"`
	Actions        []AICategoryAction `json:"actions"`
	SkippedPrivate int                `json:"skippedPrivate"`
}

type AICategoryApplyInput struct {
	Actions      []AICategoryAction `json:"actions"`
	AutoSnapshot bool               `json:"autoSnapshot,omitempty"`
}

// CategoriesPlan inspects the entire visible category hierarchy and bookmark distribution to propose
// concrete structural reorganizations (create, rename+icon, reparent, merge, reorder, delete_empty).
func (s *AdminService) CategoriesPlan(ctx context.Context, tenant string, opt AICategoryPlanOptions) (*AICategoryPlanResult, error) {
	a, err := s.requireReadyAI(ctx, tenant)
	if err != nil {
		return nil, err
	}
	folders, err := loadTenantFolders(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	visible := visibleFolders(folders)
	skippedPrivate := len(folders) - len(visible)
	if len(visible) == 0 {
		return &AICategoryPlanResult{Summary: "当前没有可整理的非私密分类。", Actions: []AICategoryAction{}, SkippedPrivate: skippedPrivate}, nil
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}

	folderByID := make(map[string]models.Folder, len(visible))
	folderPaths := visibleCategoryPaths(visible)
	hasChildren := make(map[string]bool)
	for _, f := range visible {
		folderByID[f.ID] = f
		if f.ParentID != nil && *f.ParentID != "" {
			hasChildren[*f.ParentID] = true
		}
	}

	type catStats struct {
		count   int
		clicks  int
		samples []string
	}
	statsByID := make(map[string]*catStats, len(visible))
	for _, f := range visible {
		statsByID[f.ID] = &catStats{}
	}
	for _, b := range bookmarks {
		if b.FolderID == nil {
			continue
		}
		st, ok := statsByID[*b.FolderID]
		if !ok {
			continue
		}
		st.count++
		st.clicks += b.ClickCount
		if len(st.samples) < 8 {
			host := extractHostShort(b.Url)
			if host != "" {
				st.samples = append(st.samples, truncateRunes(b.Title, 28)+" ("+host+")")
			} else {
				st.samples = append(st.samples, truncateRunes(b.Title, 32))
			}
		}
	}

	type promptFolder struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		ParentID    string   `json:"parentId"`
		Icon        string   `json:"icon"`
		Description string   `json:"description"`
		SortOrder   int      `json:"sortOrder"`
		HasChildren bool     `json:"hasChildren"`
		LinkCount   int      `json:"linkCount"`
		TotalClicks int      `json:"totalClicks"`
		SampleLinks []string `json:"sampleLinks,omitempty"`
	}
	promptFolders := make([]promptFolder, 0, len(visible))
	for _, f := range visible {
		pid := ""
		if f.ParentID != nil {
			pid = *f.ParentID
		}
		st := statsByID[f.ID]
		promptFolders = append(promptFolders, promptFolder{
			ID:          f.ID,
			Name:        f.Name,
			ParentID:    pid,
			Icon:        derefStr(f.Icon),
			Description: derefStr(f.Description),
			SortOrder:   f.SortOrder,
			HasChildren: hasChildren[f.ID],
			LinkCount:   st.count,
			TotalClicks: st.clicks,
			SampleLinks: st.samples,
		})
	}

	iconChoices := []string{
		"fa-compass", "fa-star", "fa-home", "fa-globe", "fa-briefcase", "fa-code", "fa-terminal",
		"fa-server", "fa-cloud", "fa-database", "fa-wrench", "fa-magic", "fa-rocket", "fa-book",
		"fa-shield", "fa-play", "fa-gamepad", "fa-shopping-cart", "fa-bar-chart", "fa-users",
		"fa-lightbulb-o", "fa-folder", "fa-cube", "fa-cubes", "fa-sitemap", "fa-coffee", "fa-bolt",
	}

	if opt.MaxRootCategories < 0 || opt.MaxRootCategories > 30 {
		opt.MaxRootCategories = 0
	}
	data := map[string]any{
		"options":      opt,
		"allowedIcons": iconChoices,
		"categories":   promptFolders,
	}
	if pref := combineCustomPrompt(a.CustomPrompt, opt.CustomPrompt); pref != "" {
		data["userPreference"] = truncateRunes(pref, 1200)
	}
	payload, _ := json.Marshal(data)

	prompt := "你是资深信息架构师与导航站分类整理专家。请分析用户的现有非私密分类树（categories，含各分类下链接数 linkCount、总点击热度 totalClicks 和样本站点 sampleLinks），按 options 生成一份清晰、克制、实用的分类结构优化方案：\n" +
		"1. 仅返回严格合法的 JSON 对象，不要输出任何思考过程、解释或 Markdown，格式：\n" +
		"{\"summary\":\"一句话概括本次结构优化思路\",\"actions\":[{\"action\":\"create|rename|reparent|merge|reorder|delete_empty\",\"tempId\":\"\",\"categoryId\":\"\",\"name\":\"\",\"icon\":\"\",\"description\":\"\",\"targetParentId\":\"\",\"targetCategoryId\":\"\",\"sortOrder\":0,\"reason\":\"\"}]}\n" +
		"2. 严格遵守系统【最多两级分类】约束：一级分类 parentId=\"\"，二级分类 targetParentId 必须是一级分类的现有 id 或本方案中 action=create 且 targetParentId=\"\" 的 tempId；hasChildren=true 的一级分类禁止 reparent 为二级子分类。\n" +
		"3. 各 action 规则（仅生成 options 允许的类型）：\n" +
		"   - create：仅在需要创建新的一级父分类以收纳零散分类、或拆分过大分类为二级子分类时使用；填写 tempId（如 \"new-1\"）、name、可选 targetParentId、icon（须来自 allowedIcons）、简短 description。\n" +
		"   - rename（optimizeNamesAndIcons=true）：优化不规范名称、补齐/优化 icon（来自 allowedIcons）与简短 description；未变化无需输出。\n" +
		"   - reparent（buildHierarchy=true）：把合适的一级分类归入某个一级父分类（targetParentId），或把不该嵌套的二级分类提升为一级（targetParentId=\"\"）。\n" +
		"   - merge（mergeDuplicates=true）：把重复或过碎分类（categoryId）合并进目标分类（targetCategoryId，可为现有 id 或新 create 的 tempId）。\n" +
		"   - reorder（reorderByUsage=true）：按 totalClicks 热度与日常高频→工作开发→自建工具→资料归档逻辑给分类分配清晰的 sortOrder（数值越大越靠前，例如 900, 800, 700...）。\n" +
		"   - delete_empty（cleanEmpty=true）：仅针对 linkCount=0 且无子分类的空分类输出。\n" +
		"4. 若 maxRootCategories > 0，尽量通过 merge/reparent 将最终一级分类数量控制在该上限以内。\n" +
		"5. 动作数量保持精炼（最多 60 条），不要做无意义的改名或来回折腾；reason 不超过 28 字。\n" +
		"数据：" + string(payload)

	cleaned, err := callOrganizeModel(ctx, a, prompt, 4096)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Summary string             `json:"summary"`
		Actions []AICategoryAction `json:"actions"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, BadGateway("AI 返回的分类整理方案不是有效 JSON，请稍后重试或更换模型。")
	}

	// Track valid created temp IDs (and whether each tempId is a root) for cross-action validation & labeling.
	tempName := make(map[string]string)
	tempIsRoot := make(map[string]bool)
	sanitized := make([]AICategoryAction, 0, len(parsed.Actions))

	// First pass: collect valid creates so subsequent actions can reference their tempId.
	for _, act := range parsed.Actions {
		if strings.TrimSpace(act.Action) != "create" {
			continue
		}
		name := truncateRunes(act.Name, 80)
		if name == "" {
			continue
		}
		tid := strings.TrimSpace(act.TempID)
		if tid == "" {
			tid = "new-" + uuid.NewString()[:8]
		}
		pid := strings.TrimSpace(act.TargetParentID)
		if pid != "" {
			if p, ok := folderByID[pid]; ok && (p.ParentID == nil || *p.ParentID == "") {
				// existing root parent
			} else if tempIsRoot[pid] {
				// newly created root parent
			} else {
				pid = ""
			}
		}
		tempName[tid] = name
		if pid == "" {
			tempIsRoot[tid] = true
		}
		act.Action = "create"
		act.TempID = tid
		act.Name = name
		act.Icon = sanitizeAIFaIcon(act.Icon)
		act.Description = truncateRunes(act.Description, 255)
		act.TargetParentID = pid
		if pid != "" {
			if p, ok := folderByID[pid]; ok {
				act.TargetParentName = p.Name
			} else {
				act.TargetParentName = tempName[pid]
			}
		}
		act.Reason = truncateRunes(act.Reason, 80)
		sanitized = append(sanitized, act)
	}

	mergedAway := make(map[string]bool)
	for _, act := range parsed.Actions {
		kind := strings.TrimSpace(act.Action)
		if kind == "create" {
			continue
		}
		cid := strings.TrimSpace(act.CategoryID)
		src, exists := folderByID[cid]
		if !exists {
			continue
		}
		act.Action = kind
		act.CategoryID = cid
		act.CategoryName = folderPaths[cid]
		act.Reason = truncateRunes(act.Reason, 80)

		switch kind {
		case "rename":
			if !opt.OptimizeNamesAndIcons {
				continue
			}
			act.Name = truncateRunes(act.Name, 80)
			if act.Name == "" {
				act.Name = src.Name
			}
			act.Icon = sanitizeAIFaIcon(act.Icon)
			act.Description = truncateRunes(act.Description, 255)
			if act.Name == src.Name && (act.Icon == "" || act.Icon == derefStr(src.Icon)) && (act.Description == "" || act.Description == derefStr(src.Description)) {
				continue
			}
			sanitized = append(sanitized, act)

		case "reparent":
			if !opt.BuildHierarchy {
				continue
			}
			pid := strings.TrimSpace(act.TargetParentID)
			curPID := ""
			if src.ParentID != nil {
				curPID = *src.ParentID
			}
			if pid == cid || pid == curPID {
				continue
			}
			if pid != "" {
				// A folder that already owns children cannot be nested as a child.
				if hasChildren[cid] {
					continue
				}
				if p, ok := folderByID[pid]; ok && (p.ParentID == nil || *p.ParentID == "") {
					act.TargetParentName = p.Name
				} else if tempIsRoot[pid] {
					act.TargetParentName = tempName[pid]
				} else {
					continue
				}
			}
			act.TargetParentID = pid
			sanitized = append(sanitized, act)

		case "merge":
			if !opt.MergeDuplicates {
				continue
			}
			tid := strings.TrimSpace(act.TargetCategoryID)
			if tid == "" || tid == cid || mergedAway[cid] {
				continue
			}
			if _, ok := folderByID[tid]; ok {
				act.TargetCategoryName = folderPaths[tid]
			} else if tn, ok := tempName[tid]; ok {
				act.TargetCategoryName = tn
			} else {
				continue
			}
			mergedAway[cid] = true
			act.TargetCategoryID = tid
			sanitized = append(sanitized, act)

		case "reorder":
			if !opt.ReorderByUsage || act.SortOrder == nil {
				continue
			}
			v := *act.SortOrder
			if v < 0 {
				v = 0
			} else if v > 9999 {
				v = 9999
			}
			if v == src.SortOrder {
				continue
			}
			act.SortOrder = &v
			sanitized = append(sanitized, act)

		case "delete_empty":
			if !opt.CleanEmpty {
				continue
			}
			st := statsByID[cid]
			if st == nil || st.count > 0 || hasChildren[cid] {
				continue
			}
			sanitized = append(sanitized, act)
		}
		if len(sanitized) >= 80 {
			break
		}
	}

	return &AICategoryPlanResult{
		Summary:        truncateRunes(parsed.Summary, 240),
		Actions:        sanitized,
		SkippedPrivate: skippedPrivate,
	}, nil
}

// CategoriesApply executes user-approved category reorganization actions atomically in one transaction.
// Private folders are strictly untouchable and any deleted/merged folders are soft-deleted into Trash.
func (s *AdminService) CategoriesApply(ctx context.Context, tenant string, in AICategoryApplyInput) (map[string]int, error) {
	if len(in.Actions) == 0 || len(in.Actions) > 100 {
		return nil, BadRequest("每次可应用 1 到 100 条分类调整动作。")
	}
	tx, err := s.tenantWrite(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, "SELECT id,parent_id,name,description,icon,sort_order,is_private FROM folders WHERE tenant_id=? AND deleted_at IS NULL", tenant)
	if err != nil {
		return nil, err
	}
	var allFolders []models.Folder
	for rows.Next() {
		var f models.Folder
		if err = rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Description, &f.Icon, &f.SortOrder, &f.IsPrivate); err != nil {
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
	live := make(map[string]*models.Folder, len(visible))
	for i := range visible {
		f := visible[i]
		live[f.ID] = &f
	}

	isLiveRoot := func(id string) bool {
		f, ok := live[id]
		return ok && (f.ParentID == nil || *f.ParentID == "")
	}
	hasLiveChild := func(id string) bool {
		for _, f := range live {
			if f.ParentID != nil && *f.ParentID == id {
				return true
			}
		}
		return false
	}

	now := s.store.TimeArg(time.Now().UTC())
	tempToReal := make(map[string]string)
	resolveID := func(id string) string {
		id = strings.TrimSpace(id)
		if realID, ok := tempToReal[id]; ok {
			return realID
		}
		return id
	}

	created, renamed, reparented, merged, reordered, deleted, skipped := 0, 0, 0, 0, 0, 0, 0

	// 1. Create root folders first, then child folders (preserving 2-level invariant).
	for pass := 0; pass < 2; pass++ {
		for _, act := range in.Actions {
			if act.Action != "create" {
				continue
			}
			hasParent := strings.TrimSpace(act.TargetParentID) != ""
			if (pass == 0 && hasParent) || (pass == 1 && !hasParent) {
				continue
			}
			name := truncateRunes(act.Name, 80)
			if name == "" {
				skipped++
				continue
			}
			parentID := resolveID(act.TargetParentID)
			if parentID != "" && !isLiveRoot(parentID) {
				parentID = ""
			}
			newID := uuid.NewString()
			icon := sanitizeAIFaIcon(act.Icon)
			desc := truncateRunes(act.Description, 255)
			sortVal := 100
			if act.SortOrder != nil && *act.SortOrder >= 0 && *act.SortOrder <= 9999 {
				sortVal = *act.SortOrder
			}
			var parentArg any = nil
			var parentPtr *string
			if parentID != "" {
				parentArg = parentID
				p := parentID
				parentPtr = &p
			}
			if _, err = tx.ExecContext(ctx,
				"INSERT INTO folders(id,tenant_id,parent_id,name,description,icon,sort_order,is_private,created_at,updated_at) VALUES(?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,0,?,?)",
				newID, tenant, parentArg, name, desc, icon, sortVal, now, now,
			); err != nil {
				return nil, err
			}
			live[newID] = &models.Folder{ID: newID, TenantID: tenant, ParentID: parentPtr, Name: name, SortOrder: sortVal}
			if tid := strings.TrimSpace(act.TempID); tid != "" {
				tempToReal[tid] = newID
			}
			created++
		}
	}

	// 2. Rename / update icon & description.
	for _, act := range in.Actions {
		if act.Action != "rename" {
			continue
		}
		cid := resolveID(act.CategoryID)
		cur, ok := live[cid]
		if !ok {
			skipped++
			continue
		}
		nextName := truncateRunes(act.Name, 80)
		if nextName == "" {
			nextName = cur.Name
		}
		nextIcon := derefStr(cur.Icon)
		if ic := sanitizeAIFaIcon(act.Icon); ic != "" {
			nextIcon = ic
		}
		nextDesc := derefStr(cur.Description)
		if d := truncateRunes(act.Description, 255); d != "" {
			nextDesc = d
		}
		if _, err = tx.ExecContext(ctx,
			"UPDATE folders SET name=?,description=NULLIF(?,''),icon=NULLIF(?,''),updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL",
			nextName, nextDesc, nextIcon, now, tenant, cid,
		); err != nil {
			return nil, err
		}
		cur.Name = nextName
		cur.Icon = &nextIcon
		cur.Description = &nextDesc
		renamed++
	}

	// 3. Merge duplicate/fragmented folders into target (moves all bookmarks & soft-deletes source to Trash).
	for _, act := range in.Actions {
		if act.Action != "merge" {
			continue
		}
		srcID := resolveID(act.CategoryID)
		dstID := resolveID(act.TargetCategoryID)
		if srcID == "" || dstID == "" || srcID == dstID || live[srcID] == nil || live[dstID] == nil {
			skipped++
			continue
		}
		// Move all live bookmarks from source to target.
		if _, err = tx.ExecContext(ctx, "UPDATE bookmarks SET folder_id=?,updated_at=? WHERE tenant_id=? AND folder_id=? AND deleted_at IS NULL", dstID, now, tenant, srcID); err != nil {
			return nil, err
		}
		// Handle any child folders of source safely: re-attach under target if target is a root, else promote to root.
		var newChildParent any = nil
		var newChildParentPtr *string
		if isLiveRoot(dstID) {
			newChildParent = dstID
			p := dstID
			newChildParentPtr = &p
		}
		for _, f := range live {
			if f.ParentID != nil && *f.ParentID == srcID {
				if _, err = tx.ExecContext(ctx, "UPDATE folders SET parent_id=?,updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", newChildParent, now, tenant, f.ID); err != nil {
					return nil, err
				}
				f.ParentID = newChildParentPtr
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE folders SET deleted_at=?,updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", now, now, tenant, srcID); err != nil {
			return nil, err
		}
		delete(live, srcID)
		merged++
	}

	// 4. Reparent folders while strictly enforcing max 2-level depth.
	for _, act := range in.Actions {
		if act.Action != "reparent" {
			continue
		}
		cid := resolveID(act.CategoryID)
		cur, ok := live[cid]
		if !ok {
			skipped++
			continue
		}
		pid := resolveID(act.TargetParentID)
		if pid == cid {
			skipped++
			continue
		}
		var parentArg any = nil
		var parentPtr *string
		if pid != "" {
			if hasLiveChild(cid) || !isLiveRoot(pid) {
				skipped++
				continue
			}
			parentArg = pid
			p := pid
			parentPtr = &p
		}
		if _, err = tx.ExecContext(ctx, "UPDATE folders SET parent_id=?,updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", parentArg, now, tenant, cid); err != nil {
			return nil, err
		}
		cur.ParentID = parentPtr
		reparented++
	}

	// 5. Reorder categories.
	for _, act := range in.Actions {
		if act.Action != "reorder" || act.SortOrder == nil {
			continue
		}
		cid := resolveID(act.CategoryID)
		cur, ok := live[cid]
		if !ok {
			skipped++
			continue
		}
		v := *act.SortOrder
		if v < 0 {
			v = 0
		} else if v > 9999 {
			v = 9999
		}
		if _, err = tx.ExecContext(ctx, "UPDATE folders SET sort_order=?,updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", v, now, tenant, cid); err != nil {
			return nil, err
		}
		cur.SortOrder = v
		reordered++
	}

	// 6. Soft-delete verified empty categories into Trash.
	for _, act := range in.Actions {
		if act.Action != "delete_empty" {
			continue
		}
		cid := resolveID(act.CategoryID)
		if live[cid] == nil || hasLiveChild(cid) {
			skipped++
			continue
		}
		var linkCnt int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM bookmarks WHERE tenant_id=? AND folder_id=? AND deleted_at IS NULL", tenant, cid).Scan(&linkCnt); err != nil {
			return nil, err
		}
		if linkCnt > 0 {
			skipped++
			continue
		}
		if _, err = tx.ExecContext(ctx, "UPDATE folders SET deleted_at=?,updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", now, now, tenant, cid); err != nil {
			return nil, err
		}
		delete(live, cid)
		deleted++
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(tenant)
	return map[string]int{
		"created":    created,
		"renamed":    renamed,
		"reparented": reparented,
		"merged":     merged,
		"reordered":  reordered,
		"deleted":    deleted,
		"skipped":    skipped,
	}, nil
}

// ── AI Tag Normalizer (全站标签规范合并) ──

type AITagPlanInput struct {
	CustomPrompt string `json:"customPrompt,omitempty"`
}

type AITagMergeGroup struct {
	Target        string   `json:"target"`
	Sources       []string `json:"sources"`
	AffectedLinks int      `json:"affectedLinks"`
	Reason        string   `json:"reason"`
}

type AITagPlanResult struct {
	TotalTags int               `json:"totalTags"`
	Groups    []AITagMergeGroup `json:"groups"`
}

type AITagApplyInput struct {
	Groups []struct {
		Target  string   `json:"target"`
		Sources []string `json:"sources"`
	} `json:"groups"`
}

// TagsPlan scans all visible bookmarks' unique tags and asks AI in a single lightweight call to propose
// synonym/case/bilingual merges with real DB-verified affected bookmark counts.
func (s *AdminService) TagsPlan(ctx context.Context, tenant string, in AITagPlanInput) (*AITagPlanResult, error) {
	a, err := s.requireReadyAI(ctx, tenant)
	if err != nil {
		return nil, err
	}
	folders, err := loadTenantFolders(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	visibleIDs := make(map[string]bool)
	for _, f := range visibleFolders(folders) {
		visibleIDs[f.ID] = true
	}
	bookmarks, err := loadTenantBookmarks(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}

	type tagEntry struct {
		Tag   string `json:"tag"`
		Count int    `json:"count"`
	}
	exactCounts := make(map[string]int)
	visibleBookmarks := make([]models.Bookmark, 0, len(bookmarks))
	for _, b := range bookmarks {
		if b.FolderID == nil || !visibleIDs[*b.FolderID] || b.Tags == nil {
			continue
		}
		visibleBookmarks = append(visibleBookmarks, b)
		for _, t := range splitTagList(*b.Tags) {
			exactCounts[t]++
		}
	}
	if len(exactCounts) < 2 {
		return &AITagPlanResult{TotalTags: len(exactCounts), Groups: []AITagMergeGroup{}}, nil
	}

	allTags := make([]tagEntry, 0, len(exactCounts))
	for t, c := range exactCounts {
		allTags = append(allTags, tagEntry{Tag: t, Count: c})
	}
	sort.Slice(allTags, func(i, j int) bool {
		if allTags[i].Count != allTags[j].Count {
			return allTags[i].Count > allTags[j].Count
		}
		return allTags[i].Tag < allTags[j].Tag
	})
	if len(allTags) > 200 {
		allTags = allTags[:200]
	}

	data := map[string]any{"tags": allTags}
	if pref := combineCustomPrompt(a.CustomPrompt, in.CustomPrompt); pref != "" {
		data["userPreference"] = truncateRunes(pref, 1000)
	}
	payload, _ := json.Marshal(data)

	prompt := "你是书签标签规范化专家。请从给定标签列表（tags，含出现次数 count）中找出同义、近义重复、中英混用或大小写不统一的标签并合并为简洁规范的目标标签：\n" +
		"1. 仅返回严格合法的 JSON 对象，不要输出任何思考过程、解释或 Markdown，格式：{\"groups\":[{\"target\":\"标准标签\",\"sources\":[\"待合并旧标签1\",\"待合并旧标签2\"],\"reason\":\"简短理由\"}]}\n" +
		"2. sources 中的每个字符串必须精确来自输入的 tags，且不能与 target 完全相同；不要强行合并语义明显不同的标签。\n" +
		"3. 优先以使用次数更多、更简洁通用的写法作为 target（如 VPS、Docker、AI、OpenWrt）。\n" +
		"4. reason 不超过 20 字。\n" +
		"数据：" + string(payload)

	cleaned, err := callOrganizeModel(ctx, a, prompt, 2400)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Groups []struct {
			Target  string   `json:"target"`
			Sources []string `json:"sources"`
			Reason  string   `json:"reason"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, BadGateway("AI 返回的标签规范结果不是有效 JSON，请稍后重试或更换模型。")
	}

	groups := make([]AITagMergeGroup, 0, len(parsed.Groups))
	usedSource := make(map[string]bool)
	for _, g := range parsed.Groups {
		target := truncateRunes(strings.TrimPrefix(strings.TrimSpace(g.Target), "#"), 40)
		if target == "" {
			continue
		}
		validSources := make([]string, 0, len(g.Sources))
		sourceSet := make(map[string]bool)
		for _, src := range g.Sources {
			src = strings.TrimSpace(src)
			if src == "" || src == target || exactCounts[src] == 0 {
				continue
			}
			low := strings.ToLower(src)
			if usedSource[low] || sourceSet[low] {
				continue
			}
			usedSource[low] = true
			sourceSet[low] = true
			validSources = append(validSources, src)
		}
		if len(validSources) == 0 {
			continue
		}
		affected := 0
		for _, b := range visibleBookmarks {
			for _, t := range splitTagList(*b.Tags) {
				if sourceSet[strings.ToLower(t)] {
					affected++
					break
				}
			}
		}
		if affected == 0 {
			continue
		}
		groups = append(groups, AITagMergeGroup{
			Target:        target,
			Sources:       validSources,
			AffectedLinks: affected,
			Reason:        truncateRunes(g.Reason, 60),
		})
	}

	return &AITagPlanResult{TotalTags: len(exactCounts), Groups: groups}, nil
}

// TagsApply atomically rewrites and deduplicates tags across all visible bookmarks.
func (s *AdminService) TagsApply(ctx context.Context, tenant string, in AITagApplyInput) (map[string]int, error) {
	if len(in.Groups) == 0 || len(in.Groups) > 100 {
		return nil, BadRequest("每次可应用 1 到 100 组标签合并。")
	}
	mapping := make(map[string]string)
	for _, g := range in.Groups {
		target := truncateRunes(strings.TrimPrefix(strings.TrimSpace(g.Target), "#"), 40)
		if target == "" {
			continue
		}
		for _, src := range g.Sources {
			src = strings.TrimSpace(src)
			if src == "" || src == target {
				continue
			}
			mapping[strings.ToLower(src)] = target
		}
	}
	if len(mapping) == 0 {
		return map[string]int{"updated": 0}, nil
	}

	tx, err := s.tenantWrite(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	fRows, err := tx.QueryContext(ctx, "SELECT id,parent_id,is_private FROM folders WHERE tenant_id=? AND deleted_at IS NULL", tenant)
	if err != nil {
		return nil, err
	}
	var allFolders []models.Folder
	for fRows.Next() {
		var f models.Folder
		if err = fRows.Scan(&f.ID, &f.ParentID, &f.IsPrivate); err != nil {
			fRows.Close()
			return nil, err
		}
		allFolders = append(allFolders, f)
	}
	fRows.Close()
	if err = fRows.Err(); err != nil {
		return nil, err
	}
	visibleIDs := make(map[string]bool)
	for _, f := range visibleFolders(allFolders) {
		visibleIDs[f.ID] = true
	}

	bRows, err := tx.QueryContext(ctx, "SELECT id,folder_id,tags FROM bookmarks WHERE tenant_id=? AND deleted_at IS NULL AND tags IS NOT NULL AND tags <> ''", tenant)
	if err != nil {
		return nil, err
	}
	type bkTag struct {
		id   string
		tags string
	}
	var candidates []bkTag
	for bRows.Next() {
		var id string
		var fid *string
		var tags string
		if err = bRows.Scan(&id, &fid, &tags); err != nil {
			bRows.Close()
			return nil, err
		}
		if fid == nil || !visibleIDs[*fid] {
			continue
		}
		candidates = append(candidates, bkTag{id: id, tags: tags})
	}
	bRows.Close()
	if err = bRows.Err(); err != nil {
		return nil, err
	}

	now := s.store.TimeArg(time.Now().UTC())
	updated := 0
	for _, item := range candidates {
		origParts := splitTagList(item.tags)
		if len(origParts) == 0 {
			continue
		}
		nextParts := make([]string, 0, len(origParts))
		seen := make(map[string]bool, len(origParts))
		changed := false
		for _, t := range origParts {
			low := strings.ToLower(t)
			replacement := t
			if mapped, ok := mapping[low]; ok {
				replacement = mapped
				if mapped != t {
					changed = true
				}
			}
			rLow := strings.ToLower(replacement)
			if seen[rLow] {
				changed = true
				continue
			}
			seen[rLow] = true
			nextParts = append(nextParts, replacement)
		}
		if !changed {
			continue
		}
		joined := truncateRunes(strings.Join(nextParts, ","), 255)
		if _, err = tx.ExecContext(ctx, "UPDATE bookmarks SET tags=NULLIF(?,''),updated_at=? WHERE tenant_id=? AND id=? AND deleted_at IS NULL", joined, now, tenant, item.id); err != nil {
			return nil, err
		}
		updated++
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(tenant)
	return map[string]int{"updated": updated}, nil
}
