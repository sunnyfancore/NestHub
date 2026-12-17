package services

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"nesthub/internal/cache"
	"nesthub/internal/models"
)

func TestExtractJSONPayloadWithThinkAndFence(t *testing.T) {
	raw := "<think>先分析一下分类结构...</think>\n```json\n{\"summary\":\"ok\",\"actions\":[]}\n```\n说明完成"
	got := extractJSONPayload(raw)
	if got != `{"summary":"ok","actions":[]}` {
		t.Fatalf("unexpected extracted json: %q", got)
	}
}

func TestAICategoriesPlanAndApply(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now().UTC())

	// Seed visible folders + one private folder.
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := store.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO folders(id,tenant_id,parent_id,name,sort_order,is_private,created_at,updated_at) VALUES('f-vps','a',NULL,'VPS主机',50,0,?,?)`, now, now)
	exec(`INSERT INTO folders(id,tenant_id,parent_id,name,sort_order,is_private,created_at,updated_at) VALUES('f-srv','a',NULL,'服务器',40,0,?,?)`, now, now)
	exec(`INSERT INTO folders(id,tenant_id,parent_id,name,sort_order,is_private,created_at,updated_at) VALUES('f-docker','a',NULL,'Docker',30,0,?,?)`, now, now)
	exec(`INSERT INTO folders(id,tenant_id,parent_id,name,sort_order,is_private,created_at,updated_at) VALUES('f-empty','a',NULL,'临时空目录',10,0,?,?)`, now, now)
	exec(`INSERT INTO folders(id,tenant_id,parent_id,name,sort_order,is_private,created_at,updated_at) VALUES('f-secret','a',NULL,'私密Vault',99,1,?,?)`, now, now)

	exec(`INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,click_count,created_at,updated_at) VALUES('b-1','a','f-vps','Vultr','https://vultr.com','VPS主机',12,?,?)`, now, now)
	exec(`INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,click_count,created_at,updated_at) VALUES('b-2','a','f-srv','PVE','https://pve.local','服务器',8,?,?)`, now, now)
	exec(`INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,click_count,created_at,updated_at) VALUES('b-3','a','f-docker','Docker Hub','https://hub.docker.com','Docker',5,?,?)`, now, now)
	exec(`INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,click_count,created_at,updated_at) VALUES('b-sec','a','f-secret','Secret','https://secret.example','绝密',1,?,?)`, now, now)

	cfg := AIInput{
		Enabled:      true,
		BaseURL:      "https://example.org/v1",
		Model:        "deepseek-r1",
		APIKey:       "key-1",
		CustomPrompt: "一级分类不超过 6 个",
	}
	resCfg, err := svc.AIConfig(ctx, "a", &cfg)
	if err != nil {
		t.Fatalf("AIConfig: %v", err)
	}
	if resCfg.(map[string]any)["customPrompt"] != "一级分类不超过 6 个" {
		t.Fatalf("customPrompt not saved: %#v", resCfg)
	}

	var capturedPrompt string
	mockService(t, aiOrganizeClient, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedPrompt = string(body)
		reply := `<think>分析现有分类并建立清晰的两级结构</think>
{"summary":"建立「自建与运维」父分类，合并重复服务器分类，归拢 Docker 为子分类并清理空目录。",
"actions":[
  {"action":"create","tempId":"new-ops","name":"自建与运维","icon":"fa-server","description":"服务器与容器工具","sortOrder":900,"reason":"统一运维入口"},
  {"action":"merge","categoryId":"f-srv","targetCategoryId":"f-vps","reason":"与 VPS 主机重复"},
  {"action":"rename","categoryId":"f-vps","name":"云主机","icon":"fa-cloud","description":"VPS 与服务器管理","reason":"名称更清晰"},
  {"action":"reparent","categoryId":"f-vps","targetParentId":"new-ops","reason":"归入自建与运维"},
  {"action":"reparent","categoryId":"f-docker","targetParentId":"new-ops","reason":"归入自建与运维"},
  {"action":"reorder","categoryId":"f-docker","sortOrder":800,"reason":"按热度排序"},
  {"action":"delete_empty","categoryId":"f-empty","reason":"无书签空分类"},
  {"action":"delete_empty","categoryId":"f-secret","reason":"不应触碰私密"}
]}`
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": reply}}},
		})
	})

	plan, err := svc.CategoriesPlan(ctx, "a", AICategoryPlanOptions{
		MergeDuplicates:       true,
		BuildHierarchy:        true,
		OptimizeNamesAndIcons: true,
		ReorderByUsage:        true,
		CleanEmpty:            true,
		MaxRootCategories:     6,
	})
	if err != nil {
		t.Fatalf("CategoriesPlan: %v", err)
	}
	if strings.Contains(capturedPrompt, "私密Vault") || strings.Contains(capturedPrompt, "Secret") {
		t.Fatalf("private category leaked to AI prompt")
	}
	if !strings.Contains(capturedPrompt, "一级分类不超过 6 个") {
		t.Fatalf("custom prompt missing from AI request")
	}
	if plan.SkippedPrivate != 1 {
		t.Fatalf("expected skippedPrivate=1, got %d", plan.SkippedPrivate)
	}
	// f-secret action must have been filtered out.
	for _, a := range plan.Actions {
		if a.CategoryID == "f-secret" {
			t.Fatalf("private folder action was not filtered out")
		}
	}

	applied, err := svc.CategoriesApply(ctx, "a", AICategoryApplyInput{Actions: plan.Actions})
	if err != nil {
		t.Fatalf("CategoriesApply: %v", err)
	}
	if applied["created"] != 1 || applied["merged"] != 1 || applied["renamed"] != 1 || applied["reparented"] != 2 || applied["reordered"] != 1 || applied["deleted"] != 1 {
		t.Fatalf("unexpected apply stats: %#v", applied)
	}

	// Verify bookmark b-2 was moved from f-srv -> f-vps, and f-srv & f-empty are soft-deleted while f-secret is untouched.
	var b2Folder string
	if err := store.DB.QueryRowContext(ctx, "SELECT folder_id FROM bookmarks WHERE id='b-2'").Scan(&b2Folder); err != nil || b2Folder != "f-vps" {
		t.Fatalf("expected b-2 moved to f-vps, got %q (err=%v)", b2Folder, err)
	}
	var vpsParent, vpsName, vpsIcon string
	if err := store.DB.QueryRowContext(ctx, "SELECT COALESCE(parent_id,''),name,COALESCE(icon,'') FROM folders WHERE id='f-vps'").Scan(&vpsParent, &vpsName, &vpsIcon); err != nil {
		t.Fatalf("query f-vps: %v", err)
	}
	if vpsParent == "" || vpsName != "云主机" || vpsIcon != "fa-cloud" {
		t.Fatalf("unexpected f-vps state: parent=%q name=%q icon=%q", vpsParent, vpsName, vpsIcon)
	}
	var secretDeleted *string
	if err := store.DB.QueryRowContext(ctx, "SELECT deleted_at FROM folders WHERE id='f-secret'").Scan(&secretDeleted); err != nil || secretDeleted != nil {
		t.Fatalf("private folder must remain intact")
	}
}

func TestAITagsPlanAndApply(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now().UTC())

	store.DB.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES('f-pub','a','工具',0,?,?)`, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES('f-priv','a','私密',1,?,?)`, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,created_at,updated_at) VALUES('l1','a','f-pub','Site1','https://a.example','VPS主机,云服务器,运维',?,?)`, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,created_at,updated_at) VALUES('l2','a','f-pub','Site2','https://b.example','VPS,VPS主机',?,?)`, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,created_at,updated_at) VALUES('l3','a','f-priv','Priv','https://c.example','VPS主机',?,?)`, now, now)

	svc.AIConfig(ctx, "a", &AIInput{Enabled: true, BaseURL: "https://example.org/v1", Model: "test"})
	mockService(t, aiOrganizeClient, func(w http.ResponseWriter, r *http.Request) {
		reply := `{"groups":[{"target":"VPS","sources":["VPS主机","云服务器"],"reason":"统一简短标签"}]}`
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": reply}}},
		})
	})

	plan, err := svc.TagsPlan(ctx, "a", AITagPlanInput{})
	if err != nil {
		t.Fatalf("TagsPlan: %v", err)
	}
	if len(plan.Groups) != 1 || plan.Groups[0].AffectedLinks != 2 {
		t.Fatalf("unexpected tag plan: %#v", plan)
	}

	applyIn := AITagApplyInput{}
	applyIn.Groups = append(applyIn.Groups, struct {
		Target  string   `json:"target"`
		Sources []string `json:"sources"`
	}{Target: "VPS", Sources: []string{"VPS主机", "云服务器"}})

	res, err := svc.TagsApply(ctx, "a", applyIn)
	if err != nil {
		t.Fatalf("TagsApply: %v", err)
	}
	if res["updated"] != 2 {
		t.Fatalf("expected 2 updated, got %#v", res)
	}

	var t1, t2, t3 string
	store.DB.QueryRowContext(ctx, "SELECT tags FROM bookmarks WHERE id='l1'").Scan(&t1)
	store.DB.QueryRowContext(ctx, "SELECT tags FROM bookmarks WHERE id='l2'").Scan(&t2)
	store.DB.QueryRowContext(ctx, "SELECT tags FROM bookmarks WHERE id='l3'").Scan(&t3)
	if t1 != "VPS,运维" || t2 != "VPS" || t3 != "VPS主机" {
		t.Fatalf("unexpected rewritten tags: l1=%q l2=%q l3=%q", t1, t2, t3)
	}
}

func TestAIOrganize2ChildCategoryCreation(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now().UTC())

	store.DB.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,parent_id,name,is_private,created_at,updated_at) VALUES('root-dev','a',NULL,'开发工具',0,?,?)`, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,created_at,updated_at) VALUES('b1','a','root-dev','DeepSeek - 官方网站','https://deepseek.com','',?,?)`, now, now)

	svc.AIConfig(ctx, "a", &AIInput{Enabled: true, BaseURL: "https://example.org/v1", Model: "test"})
	mockService(t, aiOrganizeClient, func(w http.ResponseWriter, r *http.Request) {
		reply := `<think>归为开发工具下的 AI 子分类</think>{"items":[{"id":"b1","title":"DeepSeek","description":"国产大语言模型平台","tags":"AI,大模型","suggestedCategoryId":"","suggestedNewCategory":"AI 助手","suggestedNewParentId":"root-dev","reason":"清理后缀并归入二级子分类"}]}`
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": reply}}},
		})
	})

	prev, err := svc.OrganizePreview(ctx, "a", AIOrganizePreviewInput{
		LinkIDs: []string{"b1"},
		Options: AIOrganizeOptions{CleanTitle: true, FillDescription: true, FillTags: true, Recategorize: true, AllowNewCategories: true},
	})
	if err != nil {
		t.Fatalf("OrganizePreview: %v", err)
	}
	if len(prev.Items) != 1 || !prev.Items[0].IsNewCategory || prev.Items[0].NewCategoryParentID != "root-dev" {
		t.Fatalf("unexpected preview: %#v", prev.Items)
	}

	applied, err := svc.OrganizeApply(ctx, "a", AIOrganizeApplyInput{
		Changes: []AIOrganizeChangeInput{{
			ID:                  "b1",
			Title:               prev.Items[0].Title,
			Description:         prev.Items[0].Description,
			Tags:                prev.Items[0].Tags,
			NewCategoryName:     prev.Items[0].CategoryName,
			NewCategoryParentID: prev.Items[0].NewCategoryParentID,
		}},
	})
	if err != nil {
		t.Fatalf("OrganizeApply: %v", err)
	}
	if applied["updated"] != 1 || applied["categoriesCreated"] != 1 {
		t.Fatalf("unexpected apply: %#v", applied)
	}

	var parentID, folderName string
	if err := store.DB.QueryRowContext(ctx, `SELECT COALESCE(f.parent_id,''), f.name FROM bookmarks b JOIN folders f ON b.folder_id=f.id WHERE b.id='b1'`).Scan(&parentID, &folderName); err != nil {
		t.Fatalf("verify child folder: %v", err)
	}
	if parentID != "root-dev" || folderName != "AI 助手" {
		t.Fatalf("expected child folder under root-dev named AI 助手, got parent=%q name=%q", parentID, folderName)
	}
}

func TestAIDiscoverCNOnlyAndPublicInheritance(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now().UTC())

	publicID := "00000000-0000-0000-0000-000000000001"
	adminID := "a"
	if _, err := store.DB.ExecContext(ctx, `INSERT INTO tenants(id,name,created_at,updated_at) VALUES(?,'公共导航',?,?)`, publicID, now, now); err != nil {
		t.Fatalf("seed public tenant: %v", err)
	}
	store.DB.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,parent_id,name,is_private,created_at,updated_at) VALUES('pub-dev',?,NULL,'开发工具',0,?,?)`, publicID, now, now)
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,tags,created_at,updated_at) VALUES('pub-b1',?,'pub-dev','掘金','https://juejin.cn','前端',?,?)`, publicID, now, now)

	// SuperAdmin configures AI only in personal tenant; public tenant has none.
	if _, err := svc.AIConfig(ctx, adminID, &AIInput{
		Enabled:      true,
		BaseURL:      "https://example.org/v1",
		Model:        "deepseek-chat",
		APIKey:       "super-key",
		CustomPrompt: "偏好免费工具",
	}); err != nil {
		t.Fatalf("AIConfig admin: %v", err)
	}

	pubCtx := WithAIFallbackTenant(ctx, adminID)
	pubCfg, err := svc.AIConfig(pubCtx, publicID, nil)
	if err != nil {
		t.Fatalf("AIConfig public fallback: %v", err)
	}
	cfgMap := pubCfg.(map[string]any)
	if !cfgMap["enabled"].(bool) || !cfgMap["inherited"].(bool) || cfgMap["model"] != "deepseek-chat" {
		t.Fatalf("expected inherited superadmin AI config, got %#v", cfgMap)
	}

	mockService(t, aiOrganizeClient, func(w http.ResponseWriter, r *http.Request) {
		reply := `<think>推荐国内直连网站</think>{"summary":"精选国内热门开发与 AI 网站","items":[
  {"title":"Google","url":"https://www.google.com","description":"海外搜索","tags":"搜索","newCategoryName":"搜索引擎","categoryIcon":"fa-search","reason":"测试拦截"},
  {"title":"稀土掘金","url":"https://juejin.cn/","description":"已有重复","tags":"技术","categoryId":"pub-dev","reason":"应去重"},
  {"title":"DeepSeek","url":"https://chat.deepseek.com","description":"国产开源大模型对话平台","tags":"AI,大模型","newCategoryName":"AI 工具","categoryIcon":"fa-magic","reason":"国内直连好用"},
  {"title":"Gitee","url":"https://gitee.com","description":"国内代码托管平台","tags":"Git,代码","categoryId":"pub-dev","reason":"国内稳定托管"}
]}`
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": reply}}},
		})
	})

	plan, err := svc.DiscoverPlan(pubCtx, publicID, AIDiscoverPlanInput{
		Region:       "cn_only",
		Topics:       []string{"AI 大模型", "编程开发"},
		Count:        15,
		CategoryMode: "auto_create",
	})
	if err != nil {
		t.Fatalf("DiscoverPlan: %v", err)
	}
	if plan.FilteredBlocked != 1 {
		t.Fatalf("expected 1 blocked overseas site filtered in cn_only mode, got %d", plan.FilteredBlocked)
	}
	if plan.SkippedExisting != 1 {
		t.Fatalf("expected 1 existing duplicate skipped, got %d", plan.SkippedExisting)
	}
	if len(plan.Items) != 2 {
		t.Fatalf("expected 2 curated domestic sites, got %#v", plan.Items)
	}

	applyItems := make([]AIDiscoverApplyItem, 0, len(plan.Items))
	for _, it := range plan.Items {
		applyItems = append(applyItems, AIDiscoverApplyItem{
			Title:           it.Title,
			URL:             it.URL,
			Description:     it.Description,
			Tags:            it.Tags,
			CategoryID:      it.CategoryID,
			NewCategoryName: func() string { if it.IsNewCategory { return it.CategoryName }; return "" }(),
			NewCategoryIcon: it.CategoryIcon,
		})
	}
	applied, err := svc.DiscoverApply(pubCtx, publicID, AIDiscoverApplyInput{Items: applyItems})
	if err != nil {
		t.Fatalf("DiscoverApply: %v", err)
	}
	if applied["created"] != 2 || applied["categoriesCreated"] != 1 {
		t.Fatalf("unexpected DiscoverApply result: %#v", applied)
	}

	// Idempotent re-apply must skip duplicates.
	again, err := svc.DiscoverApply(pubCtx, publicID, AIDiscoverApplyInput{Items: applyItems})
	if err != nil || again["created"] != 0 || again["skippedDuplicates"] != 2 {
		t.Fatalf("expected duplicate skip on re-apply, got %#v (err=%v)", again, err)
	}
}

func TestHealthCheckBrowserHeadersAndWAFStatus(t *testing.T) {
	var seenUA string
	var statusToReturn int
	mockService(t, healthClient, func(w http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		w.WriteHeader(statusToReturn)
	})

	for _, aliveCode := range []int{200, 401, 403, 418, 429} {
		statusToReturn = aliveCode
		if got := probe(t.Context(), "https://example.org/app"); got != 1 {
			t.Fatalf("HTTP %d should be treated as alive (1), got %d", aliveCode, got)
		}
		if !strings.Contains(seenUA, "Mozilla/5.0") {
			t.Fatalf("expected browser User-Agent, got %q", seenUA)
		}
	}
	for _, brokenCode := range []int{404, 410, 500, 503} {
		statusToReturn = brokenCode
		if got := probe(t.Context(), "https://example.org/dead"); got != 3 {
			t.Fatalf("HTTP %d should be treated as broken (3), got %d", brokenCode, got)
		}
	}
}

func TestPreAISnapshotAndBrokenIconCalibration(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now().UTC())

	store.DB.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES('f1','a','工具',0,?,?)`, now, now)
	// Link with empty icon_url (uses auto proxy icon -> should count as autoIconCount, NOT brokenIconCount).
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,created_at,updated_at) VALUES('l-auto','a','f1','GitHub','https://github.com',?,?)`, now, now)
	// Link with invalid icon_url -> MUST count as brokenIconCount=1.
	store.DB.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,icon_url,created_at,updated_at) VALUES('l-bad','a','f1','Bad','https://example.org','javascript:alert(1)',?,?)`, now, now)

	summary, err := svc.GetDashboardSummary(ctx, &models.TenantContext{TenantID: "a", UserID: "a", TenantName: "a"})
	if err != nil {
		t.Fatalf("GetDashboardSummary: %v", err)
	}
	if summary.AutoIconCount != 1 || summary.BrokenIconCount != 1 {
		t.Fatalf("expected autoIconCount=1 brokenIconCount=1, got auto=%d broken=%d", summary.AutoIconCount, summary.BrokenIconCount)
	}

	snapDir := t.TempDir()
	file, err := svc.SavePreAISnapshot(ctx, snapDir)
	if err != nil || !strings.HasPrefix(file, "nesthub-backup-") {
		t.Fatalf("SavePreAISnapshot failed: file=%q err=%v", file, err)
	}
}


