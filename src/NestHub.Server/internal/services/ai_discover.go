package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

// cnBlockedHosts is a deterministic safety net for cn_only mode so sites inaccessible
// in mainland China are filtered out even if an LLM accidentally includes them.
var cnBlockedHosts = []string{
	"google.com", "google.com.hk", "googleapis.com", "youtube.com", "youtu.be",
	"openai.com", "chatgpt.com", "claude.ai", "anthropic.com", "perplexity.ai",
	"gemini.google.com", "x.com", "twitter.com", "facebook.com", "fb.com",
	"instagram.com", "threads.net", "reddit.com", "medium.com", "telegram.org",
	"t.me", "discord.com", "discord.gg", "wikipedia.org", "wikimedia.org",
	"twitch.tv", "pinterest.com", "quora.com", "tumblr.com", "dropbox.com",
	"whatsapp.com", "vimeo.com", "soundcloud.com", "spotify.com", "netflix.com",
	"huggingface.co", "poe.com", "vercel.app", "blogspot.com", "wordpress.com",
}

var placeholderHosts = map[string]bool{
	"example.com": true, "example.org": true, "example.net": true, "localhost": true,
}

func isBlockedForCN(host string) bool {
	host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	if host == "" {
		return true
	}
	for _, blocked := range cnBlockedHosts {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return true
		}
	}
	return false
}

func normalizeDiscoverURL(raw string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	path := strings.TrimRight(u.Path, "/")
	norm := host + path
	if u.RawQuery != "" {
		norm += "?" + u.RawQuery
	}
	return norm, host
}

func probeDiscoverReachable(ctx context.Context, rawURL string) string {
	if _, err := security.ValidatePublicHTTPURL(rawURL); err != nil {
		return "unreachable"
	}
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tryMethod := func(method string) (int, error) {
		req, err := http.NewRequestWithContext(c, method, rawURL, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; NestHubCheck/1.0)")
		resp, err := aiMetaClient.Do(req)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	}
	code, err := tryMethod(http.MethodHead)
	if err == nil && code >= 200 && code < 400 {
		return "ok"
	}
	if err != nil || code == http.StatusMethodNotAllowed || code == http.StatusForbidden || code == http.StatusBadRequest {
		code, err = tryMethod(http.MethodGet)
		if err == nil && code >= 200 && code < 400 {
			return "ok"
		}
		// Many domestic portals return 403/418 anti-bot to headless Go User-Agent even though reachable.
		if err == nil && (code == http.StatusForbidden || code == 418) {
			return "ok"
		}
	}
	return "unreachable"
}

type AIDiscoverPlanInput struct {
	Region          string   `json:"region"`          // cn_only | global | overseas
	Topics          []string `json:"topics"`          // selected themes
	Count           int      `json:"count"`           // 5..50
	CategoryMode    string   `json:"categoryMode"`    // auto_create | existing_only
	VerifyReachable bool     `json:"verifyReachable"` // optional live probe
	CustomPrompt    string   `json:"customPrompt,omitempty"`
}

type AIDiscoverItemDTO struct {
	Title               string `json:"title"`
	URL                 string `json:"url"`
	Description         string `json:"description"`
	Tags                string `json:"tags"`
	CategoryID          string `json:"categoryId,omitempty"`
	CategoryName        string `json:"categoryName"`
	CategoryIcon        string `json:"categoryIcon,omitempty"`
	NewCategoryParentID string `json:"newCategoryParentId,omitempty"`
	IsNewCategory       bool   `json:"isNewCategory"`
	ReachStatus         string `json:"reachStatus"` // ok | unreachable | unchecked
	Reason              string `json:"reason,omitempty"`
}

type AIDiscoverPlanResult struct {
	Summary         string              `json:"summary"`
	Items           []AIDiscoverItemDTO `json:"items"`
	FilteredBlocked int                 `json:"filteredBlocked"`
	SkippedExisting int                 `json:"skippedExisting"`
}

type AIDiscoverApplyItem struct {
	Title               string `json:"title"`
	URL                 string `json:"url"`
	Description         string `json:"description"`
	Tags                string `json:"tags"`
	CategoryID          string `json:"categoryId,omitempty"`
	NewCategoryName     string `json:"newCategoryName,omitempty"`
	NewCategoryIcon     string `json:"newCategoryIcon,omitempty"`
	NewCategoryParentID string `json:"newCategoryParentId,omitempty"`
}

type AIDiscoverApplyInput struct {
	Items []AIDiscoverApplyItem `json:"items"`
}

// DiscoverPlan asks AI to curate popular, real, high-value websites tailored to region
// (e.g. cn_only for mainland China direct access) and topics, deduplicated against existing bookmarks.
func (s *AdminService) DiscoverPlan(ctx context.Context, tenant string, in AIDiscoverPlanInput) (*AIDiscoverPlanResult, error) {
	a, err := s.requireReadyAI(ctx, tenant)
	if err != nil {
		return nil, err
	}

	region := strings.TrimSpace(in.Region)
	if region != "cn_only" && region != "global" && region != "overseas" {
		region = "cn_only"
	}
	count := in.Count
	if count < 5 {
		count = 20
	} else if count > 50 {
		count = 50
	}
	catMode := strings.TrimSpace(in.CategoryMode)
	if catMode != "existing_only" {
		catMode = "auto_create"
	}

	topics := make([]string, 0, len(in.Topics))
	for _, t := range in.Topics {
		t = truncateRunes(t, 40)
		if t != "" {
			topics = append(topics, t)
		}
		if len(topics) >= 12 {
			break
		}
	}
	if len(topics) == 0 {
		topics = []string{"日常效率与办公", "AI 大模型与智能体", "编程开发与云服务", "设计与创意素材", "实用在线工具", "学习文档与知识库"}
	}

	folders, err := loadTenantFolders(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	visible := visibleFolders(folders)
	folderPathByID := visibleCategoryPaths(visible)
	visibleIDs := make(map[string]bool, len(visible))
	rootIDs := make(map[string]bool, len(visible))
	rootSummary := make(map[string]string)
	folderIDByLower := make(map[string]string, len(visible)*2)
	for _, f := range visible {
		visibleIDs[f.ID] = true
		if f.ParentID == nil || *f.ParentID == "" {
			rootIDs[f.ID] = true
			rootSummary[f.ID] = f.Name
		}
		folderIDByLower[strings.ToLower(folderPathByID[f.ID])] = f.ID
		if _, ok := folderIDByLower[strings.ToLower(f.Name)]; !ok {
			folderIDByLower[strings.ToLower(f.Name)] = f.ID
		}
	}
	if catMode == "existing_only" && len(visible) == 0 {
		return nil, BadRequest("当前空间尚无任何分类，请选择「自动规划分类并收录」。")
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	existingNorm := make(map[string]bool, len(bookmarks))
	existingHosts := make(map[string]bool, len(bookmarks))
	existingHostSample := make([]string, 0, 120)
	for _, b := range bookmarks {
		norm, host := normalizeDiscoverURL(b.Url)
		if norm != "" {
			existingNorm[norm] = true
		}
		if host != "" && !existingHosts[host] {
			existingHosts[host] = true
			if len(existingHostSample) < 120 {
				existingHostSample = append(existingHostSample, host)
			}
		}
	}
	topTags := collectTopTagVocabulary(bookmarks, visibleIDs, 40)

	regionRule := "【纯国内直连模式】严格只推荐中国大陆网络环境下可直接顺畅访问、口碑好、长期稳定运营的中文主流网站（例如：DeepSeek、Kimi、豆包、通义千问、掘金、语雀、飞书、腾讯文档、阿里云、腾讯云、Bilibili、知乎、豆瓣、Gitee、菜鸟教程、即时设计、蓝湖、百度网盘、阿里云盘、12306、企查查等）。严禁包含任何中国大陆无法直接访问的海外网站（绝对禁止 Google、YouTube、ChatGPT/OpenAI、Claude、X/Twitter、Reddit、Medium、Telegram、Discord、Wikipedia、Instagram、Facebook、HuggingFace 等）！"
	if region == "global" {
		regionRule = "【全球热门中英精选】兼顾国内外公认最实用、口碑最好的主流站点（如 GitHub、Cloudflare、DeepSeek、ChatGPT、MDN、Figma、Bilibili、知乎、Vercel 等）。"
	} else if region == "overseas" {
		regionRule = "【海外精选模式】重点推荐国际主流优质效率工具、开发者服务、AI 平台与设计资源站点（如 GitHub、Cloudflare、ChatGPT、Claude、Vercel、Linear、Figma、Product Hunt、Hacker News 等）。"
	}

	catRule := "优先复用现有分类（categories 中的 id）；当现有分类不够覆盖所选主题时，提议简洁规范的中文新分类（填写 newCategoryName 与内置图标 categoryIcon，可选填归属的一级父分类 newCategoryParentId，并把 categoryId 留空），全套新分类控制在 3-8 个以内避免过碎。"
	if catMode == "existing_only" {
		catRule = "严格仅从现有 categories 中选择最匹配的 categoryId，禁止创建新分类（newCategoryName 留空）。"
	}

	iconChoices := []string{
		"fa-compass", "fa-star", "fa-globe", "fa-briefcase", "fa-code", "fa-terminal",
		"fa-server", "fa-cloud", "fa-database", "fa-wrench", "fa-magic", "fa-rocket",
		"fa-book", "fa-paint-brush", "fa-play", "fa-lightbulb-o", "fa-shield", "fa-bolt",
	}

	data := map[string]any{
		"region":           region,
		"topics":           topics,
		"targetCount":      count,
		"categoryMode":     catMode,
		"categories":       folderPathByID,
		"rootCategories":   rootSummary,
		"existingTags":     topTags,
		"existingDomains":  existingHostSample,
		"allowedIcons":     iconChoices,
		"isPublicNavSpace": tenant == models.PublicTenantID,
	}
	if pref := combineCustomPrompt(a.CustomPrompt, in.CustomPrompt); pref != "" {
		data["userPreference"] = truncateRunes(pref, 1200)
	}
	payload, _ := json.Marshal(data)

	prompt := "你是资深互联网导航站主编。请根据给定地区策略、主题方向（topics）与数量（targetCount），为导航站精选真实存在、官网地址准确、高频实用的热门优质网站并完成分类：\n" +
		"1. 仅返回严格合法的 JSON 对象，不要附加思考过程、解释或 Markdown，格式：\n" +
		"{\"summary\":\"一句话概括本次收录方案\",\"items\":[{\"title\":\"简短站点名\",\"url\":\"https://准确官网地址\",\"description\":\"精炼中文简介（不超过40字）\",\"tags\":\"1-3个逗号分隔标签\",\"categoryId\":\"\",\"newCategoryName\":\"\",\"categoryIcon\":\"fa-xxx\",\"newCategoryParentId\":\"\",\"reason\":\"推荐理由（不超过20字）\"}]}\n" +
		"2. 地区与网络要求：" + regionRule + "\n" +
		"3. 分类策略：" + catRule + "\n" +
		"4. 严禁编造虚假域名或占位地址；每个 url 必须是你确信真实可访问的官方首页 HTTPS 地址；尽量避开 existingDomains 中已收录的域名，避免重复推荐。\n" +
		"5. 标签优先复用 existingTags 保持全站统一；若存在 userPreference 请严格遵循。\n" +
		"数据：" + string(payload)

	cleaned, err := callOrganizeModel(ctx, a, prompt, 4800)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Summary string `json:"summary"`
		Items   []struct {
			Title               string `json:"title"`
			URL                 string `json:"url"`
			Description         string `json:"description"`
			Tags                string `json:"tags"`
			CategoryID          string `json:"categoryId"`
			NewCategoryName     string `json:"newCategoryName"`
			CategoryIcon        string `json:"categoryIcon"`
			NewCategoryParentID string `json:"newCategoryParentId"`
			Reason              string `json:"reason"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, BadGateway("AI 返回的热门站点结果不是有效 JSON，请稍后重试或调小生成数量。")
	}

	items := make([]AIDiscoverItemDTO, 0, len(parsed.Items))
	seenNorm := make(map[string]bool)
	filteredBlocked := 0
	skippedExisting := 0

	for _, raw := range parsed.Items {
		title := truncateRunes(raw.Title, 120)
		rawURL := strings.TrimSpace(raw.URL)
		if title == "" || !validWebURL(rawURL, 1024) {
			continue
		}
		if _, err := security.ValidatePublicHTTPURL(rawURL); err != nil {
			continue
		}
		norm, host := normalizeDiscoverURL(rawURL)
		if norm == "" || placeholderHosts[host] {
			continue
		}
		if region == "cn_only" && isBlockedForCN(host) {
			filteredBlocked++
			continue
		}
		if existingNorm[norm] || seenNorm[norm] {
			skippedExisting++
			continue
		}
		seenNorm[norm] = true

		catID := strings.TrimSpace(raw.CategoryID)
		catName := ""
		isNew := false
		newParent := strings.TrimSpace(raw.NewCategoryParentID)
		if newParent != "" && !rootIDs[newParent] {
			newParent = ""
		}

		if catID != "" && folderPathByID[catID] != "" {
			catName = folderPathByID[catID]
			newParent = ""
		} else if catMode == "auto_create" {
			candName := truncateRunes(raw.NewCategoryName, 80)
			if candName == "" {
				candName = "精选推荐"
			}
			lookup := strings.ToLower(candName)
			if newParent != "" {
				lookup = strings.ToLower(folderPathByID[newParent] + " / " + candName)
			}
			if existID, ok := folderIDByLower[lookup]; ok {
				catID = existID
				catName = folderPathByID[existID]
				newParent = ""
			} else if newParent == "" && folderIDByLower[strings.ToLower(candName)] != "" {
				existID := folderIDByLower[strings.ToLower(candName)]
				catID = existID
				catName = folderPathByID[existID]
			} else {
				catID = ""
				catName = candName
				isNew = true
			}
		} else {
			// existing_only fallback to first visible folder if AI omitted valid id.
			catID = visible[0].ID
			catName = folderPathByID[catID]
			newParent = ""
		}

		tags := strings.Join(splitTagList(raw.Tags), ",")
		items = append(items, AIDiscoverItemDTO{
			Title:               title,
			URL:                 rawURL,
			Description:         truncateRunes(raw.Description, 500),
			Tags:                truncateRunes(tags, 255),
			CategoryID:          catID,
			CategoryName:        catName,
			CategoryIcon:        sanitizeAIFaIcon(raw.CategoryIcon),
			NewCategoryParentID: newParent,
			IsNewCategory:       isNew,
			ReachStatus:         "unchecked",
			Reason:              truncateRunes(raw.Reason, 60),
		})
	}

	if in.VerifyReachable && len(items) > 0 {
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i := range items {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				items[idx].ReachStatus = probeDiscoverReachable(ctx, items[idx].URL)
			}(i)
		}
		wg.Wait()
	}

	return &AIDiscoverPlanResult{
		Summary:         truncateRunes(parsed.Summary, 240),
		Items:           items,
		FilteredBlocked: filteredBlocked,
		SkippedExisting: skippedExisting,
	}, nil
}

// DiscoverApply atomically creates approved categories (1st/2nd level) and inserts approved popular sites,
// deduplicating against existing bookmarks in the tenant.
func (s *AdminService) DiscoverApply(ctx context.Context, tenant string, in AIDiscoverApplyInput) (map[string]int, error) {
	if len(in.Items) == 0 || len(in.Items) > 100 {
		return nil, BadRequest("每次可收录 1 到 100 个推荐站点。")
	}

	tx, err := s.tenantWrite(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	fRows, err := tx.QueryContext(ctx, "SELECT id,parent_id,name,is_private FROM folders WHERE tenant_id=? AND deleted_at IS NULL", tenant)
	if err != nil {
		return nil, err
	}
	var allFolders []models.Folder
	for fRows.Next() {
		var f models.Folder
		if err = fRows.Scan(&f.ID, &f.ParentID, &f.Name, &f.IsPrivate); err != nil {
			fRows.Close()
			return nil, err
		}
		allFolders = append(allFolders, f)
	}
	fRows.Close()
	if err = fRows.Err(); err != nil {
		return nil, err
	}

	visible := visibleFolders(allFolders)
	visibleIDs := make(map[string]bool, len(visible))
	rootIDs := make(map[string]bool, len(visible))
	folderByKey := make(map[string]string, len(visible))
	for _, f := range visible {
		visibleIDs[f.ID] = true
		pid := ""
		if f.ParentID != nil && *f.ParentID != "" {
			pid = *f.ParentID
		} else {
			rootIDs[f.ID] = true
		}
		folderByKey[pid+"|"+strings.ToLower(strings.TrimSpace(f.Name))] = f.ID
	}

	bRows, err := tx.QueryContext(ctx, "SELECT url FROM bookmarks WHERE tenant_id=? AND deleted_at IS NULL", tenant)
	if err != nil {
		return nil, err
	}
	existingNorm := make(map[string]bool)
	for bRows.Next() {
		var u string
		if err = bRows.Scan(&u); err != nil {
			bRows.Close()
			return nil, err
		}
		if norm, _ := normalizeDiscoverURL(u); norm != "" {
			existingNorm[norm] = true
		}
	}
	bRows.Close()
	if err = bRows.Err(); err != nil {
		return nil, err
	}

	now := s.store.TimeArg(time.Now().UTC())
	created := 0
	categoriesCreated := 0
	skippedDuplicates := 0

	for _, item := range in.Items {
		title := truncateRunes(item.Title, 120)
		rawURL := strings.TrimSpace(item.URL)
		if title == "" || !validWebURL(rawURL, 1024) {
			skippedDuplicates++
			continue
		}
		norm, _ := normalizeDiscoverURL(rawURL)
		if norm == "" || existingNorm[norm] {
			skippedDuplicates++
			continue
		}

		targetFID := strings.TrimSpace(item.CategoryID)
		if targetFID != "" {
			if !visibleIDs[targetFID] {
				return nil, Forbidden("目标分类不存在或属于私密分类。")
			}
		} else {
			newName := truncateRunes(item.NewCategoryName, 80)
			if newName == "" {
				newName = "精选推荐"
			}
			parentID := strings.TrimSpace(item.NewCategoryParentID)
			if parentID != "" && !rootIDs[parentID] {
				parentID = ""
			}
			key := parentID + "|" + strings.ToLower(newName)
			if existID, ok := folderByKey[key]; ok {
				targetFID = existID
			} else {
				newID := uuid.NewString()
				icon := sanitizeAIFaIcon(item.NewCategoryIcon)
				var parentArg any = nil
				if parentID != "" {
					parentArg = parentID
				}
				if _, err = tx.ExecContext(ctx,
					"INSERT INTO folders(id,tenant_id,parent_id,name,icon,sort_order,is_private,created_at,updated_at) VALUES(?,?,?,?,NULLIF(?,''),100,0,?,?)",
					newID, tenant, parentArg, newName, icon, now, now,
				); err != nil {
					return nil, err
				}
				visibleIDs[newID] = true
				if parentID == "" {
					rootIDs[newID] = true
				}
				folderByKey[key] = newID
				targetFID = newID
				categoriesCreated++
			}
		}

		desc := truncateRunes(item.Description, 500)
		tags := truncateRunes(strings.Join(splitTagList(item.Tags), ","), 255)
		newLinkID := uuid.NewString()
		if _, err = tx.ExecContext(ctx,
			"INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,description,tags,is_pinned,sort_order,click_count,check_status,monitor_enabled,created_at,updated_at) VALUES(?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),0,100,0,0,0,?,?)",
			newLinkID, tenant, targetFID, title, rawURL, desc, tags, now, now,
		); err != nil {
			return nil, err
		}
		existingNorm[norm] = true
		created++
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(tenant)
	return map[string]int{
		"created":           created,
		"categoriesCreated": categoriesCreated,
		"skippedDuplicates": skippedDuplicates,
	}, nil
}
