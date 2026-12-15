package services

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type PortalSiteDTO struct {
	models.SiteOptions
	Title               string                  `json:"title"`
	Subtitle            string                  `json:"subtitle"`
	Description         string                  `json:"description"`
	LogoText            string                  `json:"logoText"`
	LogoUrl             *string                 `json:"logoUrl"`
	SearchPlaceholder   string                  `json:"searchPlaceholder"`
	FooterText          string                  `json:"footerText"`
	ThemeName           string                  `json:"themeName"`
	MobileThemeName     string                  `json:"mobileThemeName"`
	CustomSearchEngines []CustomSearchEngineDTO `json:"customSearchEngines"`
	DefaultSearchEngine *string                 `json:"defaultSearchEngine"`
	LogoMode            string                  `json:"logoMode"`
	ShowBottomDock      bool                    `json:"showBottomDock"`
}

type PortalTenantDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PortalLinkDTO struct {
	MonitorEnabled bool       `json:"monitorEnabled"`
	LastLatencyMs  *int       `json:"lastLatencyMs"`
	ID             string     `json:"id"`
	CategoryID     string     `json:"categoryId"`
	CategoryName   string     `json:"categoryName"`
	Title          string     `json:"title"`
	Url            string     `json:"url"`
	StandbyUrl     *string    `json:"standbyUrl"`
	Description    *string    `json:"description"`
	Tags           *string    `json:"tags"`
	IconUrl        *string    `json:"iconUrl"`
	FontIcon       *string    `json:"fontIcon"`
	IsPinned       bool       `json:"isPinned"`
	SortOrder      int        `json:"sortOrder"`
	ClickCount     int        `json:"clickCount"`
	CheckStatus    int        `json:"checkStatus"`
	LastCheckedAt  *time.Time `json:"lastCheckedAt"`
	LastVisitedAt  *time.Time `json:"lastVisitedAt"`
}

type PortalCategoryDTO struct {
	IsPrivate   bool                `json:"isPrivate"`
	ID          string              `json:"id"`
	ParentID    *string             `json:"parentId"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Icon        *string             `json:"icon"`
	SortOrder   int                 `json:"sortOrder"`
	Links       []PortalLinkDTO     `json:"links"`
	Children    []PortalCategoryDTO `json:"children"`
}

type PortalCategoryOptionDTO struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parentId"`
	Name      string  `json:"name"`
	Level     int     `json:"level"`
	IsPrivate bool    `json:"isPrivate"`
}

type PortalEditorDTO struct {
	CategoryOptions []PortalCategoryOptionDTO `json:"categoryOptions"`
}

type PortalResponse struct {
	HasPrivateCategories bool                `json:"hasPrivateCategories"`
	HasPrivacyPin        bool                `json:"hasPrivacyPin"`
	PrivacyUnlocked      bool                `json:"privacyUnlocked"`
	Site                 PortalSiteDTO       `json:"site"`
	Tenant               PortalTenantDTO     `json:"tenant"`
	IsAuthenticated      bool                `json:"isAuthenticated"`
	CanEdit              bool                `json:"canEdit"`
	FeaturedLinks        []PortalLinkDTO     `json:"featuredLinks"`
	Categories           []PortalCategoryDTO `json:"categories"`
	Editor               *PortalEditorDTO    `json:"editor"`
}

type PortalSearchResultDTO struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Url          string  `json:"url"`
	StandbyUrl   *string `json:"standbyUrl"`
	Description  *string `json:"description"`
	IconUrl      *string `json:"iconUrl"`
	CategoryName string  `json:"categoryName"`
}

type PortalService struct {
	store *db.Store
	cache *cache.PortalCache
}

func NewPortalService(store *db.Store, portalCache *cache.PortalCache) *PortalService {
	return &PortalService{store: store, cache: portalCache}
}

func resolvePortalView(viewer *models.TenantContext, publicView bool) (tenantID string, isAuth bool, canEdit bool) {
	isAuth = viewer != nil
	if publicView || viewer == nil {
		tenantID = models.PublicTenantID
		canEdit = viewer != nil && viewer.IsSuperAdmin
		return
	}
	tenantID = viewer.TenantID
	canEdit = true
	return
}

func (s *PortalService) GetPortal(ctx context.Context, viewer *models.TenantContext, publicView bool) (*cache.PortalLoadResult, error) {
	tenantID, isAuth, canEdit := resolvePortalView(viewer, publicView)

	return s.cache.GetOrBuild(tenantID, publicView, isAuth, canEdit, func() (any, error) {
		return s.buildPortalResponse(ctx, tenantID, isAuth, canEdit, false)
	})
}

func (s *PortalService) buildPortalResponse(ctx context.Context, tenantID string, isAuth, canEdit, unlocked bool) (*PortalResponse, error) {
	// Query 1: Tenant
	var hasPin bool
	var tenantName string
	var isActiveRaw any
	err := s.store.Read().QueryRowContext(ctx,
		`SELECT name, is_active,COALESCE(privacy_pin_hash,'')<>'' FROM tenants WHERE id = ? LIMIT 1`,
		tenantID,
	).Scan(&tenantName, &isActiveRaw, &hasPin)
	if err == sql.ErrNoRows || !db.ScanBool(isActiveRaw) {
		return nil, NotFound("站点不存在或已停用。")
	}
	if err != nil {
		return nil, err
	}

	// Query 2: Latest SiteSetting
	setting, err := loadLatestSiteSetting(ctx, s.store, tenantID)
	if err != nil {
		return nil, err
	}

	// Query 3: Folders ordered by sort_order DESC, name ASC
	folders, err := loadTenantFolders(ctx, s.store, tenantID)
	if err != nil {
		return nil, err
	}

	hasPrivate := false
	for _, f := range folders {
		if f.IsPrivate {
			hasPrivate = true
			break
		}
	}
	if !unlocked {
		folders = visibleFolders(folders)
	}
	// Query 4: Bookmarks ordered by is_pinned DESC, sort_order DESC, title ASC
	bookmarks, err := loadTenantBookmarks(ctx, s.store, tenantID)
	if err != nil {
		return nil, err
	}

	folderNames := make(map[string]string, len(folders))
	for _, f := range folders {
		folderNames[f.ID] = f.Name
	}

	linksByFolder := make(map[string][]PortalLinkDTO)
	featured := make([]PortalLinkDTO, 0)
	for _, b := range bookmarks {
		catID := ""
		catName := ""
		if b.FolderID != nil {
			catID = *b.FolderID
			if _, ok := folderNames[catID]; !ok {
				continue
			}
			catName = folderNames[catID]
		}
		dto := PortalLinkDTO{
			MonitorEnabled: b.MonitorEnabled, LastLatencyMs: b.LastLatencyMs,
			ID:            b.ID,
			CategoryID:    catID,
			CategoryName:  catName,
			Title:         b.Title,
			Url:           b.Url,
			StandbyUrl:    b.StandbyUrl,
			Description:   b.Description,
			Tags:          b.Tags,
			IconUrl:       b.IconUrl,
			FontIcon:      b.FontIcon,
			IsPinned:      b.IsPinned,
			SortOrder:     b.SortOrder,
			ClickCount:    b.ClickCount,
			CheckStatus:   b.CheckStatus,
			LastCheckedAt: b.LastCheckedAt,
			LastVisitedAt: b.LastVisitedAt,
		}
		if catID != "" {
			linksByFolder[catID] = append(linksByFolder[catID], dto)
		}
		if b.IsPinned {
			featured = append(featured, dto)
		}
	}

	// Sort featured: sort_order DESC, click_count DESC, title ASC, take up to 12
	sort.SliceStable(featured, func(i, j int) bool {
		if featured[i].SortOrder != featured[j].SortOrder {
			return featured[i].SortOrder > featured[j].SortOrder
		}
		if featured[i].ClickCount != featured[j].ClickCount {
			return featured[i].ClickCount > featured[j].ClickCount
		}
		return strings.ToLower(featured[i].Title) < strings.ToLower(featured[j].Title)
	})
	if len(featured) > 12 {
		featured = featured[:12]
	}

	// Build 2-level tree
	childrenByParent := make(map[string][]models.Folder)
	var roots []models.Folder
	for _, f := range folders {
		if f.ParentID == nil || *f.ParentID == "" {
			roots = append(roots, f)
		} else {
			childrenByParent[*f.ParentID] = append(childrenByParent[*f.ParentID], f)
		}
	}

	categories := make([]PortalCategoryDTO, 0, len(roots))
	var options []PortalCategoryOptionDTO
	for _, root := range roots {
		rootLinks := linksByFolder[root.ID]
		if rootLinks == nil {
			rootLinks = []PortalLinkDTO{}
		}
		childFolders := childrenByParent[root.ID]
		childDTOs := make([]PortalCategoryDTO, 0, len(childFolders))
		options = append(options, PortalCategoryOptionDTO{
			ID:        root.ID,
			ParentID:  nil,
			Name:      root.Name,
			Level:     0,
			IsPrivate: root.IsPrivate,
		})
		for _, ch := range childFolders {
			chLinks := linksByFolder[ch.ID]
			if chLinks == nil {
				chLinks = []PortalLinkDTO{}
			}
			childDTOs = append(childDTOs, PortalCategoryDTO{
				ID: ch.ID, IsPrivate: ch.IsPrivate,
				ParentID:    ch.ParentID,
				Name:        ch.Name,
				Description: ch.Description,
				Icon:        ch.Icon,
				SortOrder:   ch.SortOrder,
				Links:       chLinks,
				Children:    []PortalCategoryDTO{},
			})
			options = append(options, PortalCategoryOptionDTO{
				ID:        ch.ID,
				ParentID:  ch.ParentID,
				Name:      ch.Name,
				Level:     1,
				IsPrivate: root.IsPrivate || ch.IsPrivate,
			})
		}
		categories = append(categories, PortalCategoryDTO{
			ID: root.ID, IsPrivate: root.IsPrivate,
			ParentID:    nil,
			Name:        root.Name,
			Description: root.Description,
			Icon:        root.Icon,
			SortOrder:   root.SortOrder,
			Links:       rootLinks,
			Children:    childDTOs,
		})
	}

	var editor *PortalEditorDTO
	if canEdit {
		if options == nil {
			options = []PortalCategoryOptionDTO{}
		}
		editor = &PortalEditorDTO{CategoryOptions: options}
	}

	return &PortalResponse{HasPrivacyPin: isAuth && canEdit && hasPin, HasPrivateCategories: isAuth && canEdit && hasPrivate, PrivacyUnlocked: unlocked,
		Site:            mapSiteSetting(setting, tenantName),
		Tenant:          PortalTenantDTO{ID: tenantID, Name: tenantName},
		IsAuthenticated: isAuth,
		CanEdit:         canEdit,
		FeaturedLinks:   featured,
		Categories:      categories,
		Editor:          editor,
	}, nil
}

type searchEntry struct {
	fields [5]string
	result PortalSearchResultDTO
}

// Search 按热度搜索。access 仅在 HTTP 层通过隐私令牌验证时传入 true，使用独立索引。
func (s *PortalService) Search(ctx context.Context, keyword string, viewer *models.TenantContext, publicView bool, access ...bool) ([]PortalSearchResultDTO, error) {
	trimmed := strings.TrimSpace(keyword)
	if trimmed == "" {
		return []PortalSearchResultDTO{}, nil
	}
	tenantID, _, _ := resolvePortalView(viewer, publicView)

	var index any
	var err error
	if len(access) > 0 && access[0] && viewer != nil && !publicView && !viewer.IsAPIKey {
		index, err = s.buildSearchIndex(ctx, tenantID, true)
	} else {
		index, err = s.cache.GetSearchIndex(tenantID, func() (any, error) { return s.buildSearchIndex(ctx, tenantID, false) })
	}
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(trimmed)
	results := make([]PortalSearchResultDTO, 0, 18)
	for _, entry := range index.([]searchEntry) {
		for _, field := range entry.fields {
			if strings.Contains(field, needle) {
				results = append(results, entry.result)
				break
			}
		}
		if len(results) == 18 {
			break
		}
	}
	return results, nil
}

func (s *PortalService) buildSearchIndex(ctx context.Context, tenantID string, unlocked bool) ([]searchEntry, error) {
	folders, err := loadTenantFolders(ctx, s.store, tenantID)
	if err != nil {
		return nil, err
	}
	if !unlocked {
		folders = visibleFolders(folders)
	}
	folderNames := make(map[string]string, len(folders))
	for _, f := range folders {
		folderNames[f.ID] = f.Name
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, tenantID)
	if err != nil {
		return nil, err
	}

	sort.SliceStable(bookmarks, func(i, j int) bool { return bookmarks[i].ClickCount > bookmarks[j].ClickCount })
	entries := make([]searchEntry, 0, len(bookmarks))
	for _, b := range bookmarks {
		catName := ""
		if b.FolderID != nil {
			if _, ok := folderNames[*b.FolderID]; !ok {
				continue
			}
			catName = folderNames[*b.FolderID]
		}
		fields := [5]string{strings.ToLower(b.Title), strings.ToLower(b.Url), strings.ToLower(catName)}
		if b.Description != nil {
			fields[3] = strings.ToLower(*b.Description)
		}
		if b.Tags != nil {
			fields[4] = strings.ToLower(*b.Tags)
		}
		entries = append(entries, searchEntry{fields: fields, result: PortalSearchResultDTO{ID: b.ID, Title: b.Title, Url: b.Url, StandbyUrl: b.StandbyUrl, Description: b.Description, IconUrl: b.IconUrl, CategoryName: catName}})
	}
	return entries, nil
}

// RecordClick persists each click but batches popularity refreshes.
func (s *PortalService) RecordClick(ctx context.Context, linkID string, viewer *models.TenantContext) error {
	now := time.Now().UTC()
	var tenantID string
	var res sql.Result
	var err error

	if viewer == nil {
		tenantID = models.PublicTenantID
		res, err = s.store.DB.ExecContext(ctx,
			`UPDATE bookmarks SET click_count = click_count + 1, last_visited_at = ?, updated_at = ?
			 WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
			s.store.TimeArg(now), s.store.TimeArg(now), linkID, models.PublicTenantID,
		)
	} else {
		// Allow recording clicks on either the viewer's own tenant OR the public tenant
		var ownerTenant string
		qErr := s.store.Read().QueryRowContext(ctx,
			`SELECT tenant_id FROM bookmarks WHERE deleted_at IS NULL AND id = ? AND (tenant_id = ? OR tenant_id = ?) LIMIT 1`,
			linkID, viewer.TenantID, models.PublicTenantID,
		).Scan(&ownerTenant)
		if qErr == sql.ErrNoRows {
			return NotFound("链接不存在。")
		}
		if qErr != nil {
			return qErr
		}
		tenantID = ownerTenant
		res, err = s.store.DB.ExecContext(ctx,
			`UPDATE bookmarks SET click_count = click_count + 1, last_visited_at = ?, updated_at = ?
			 WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
			s.store.TimeArg(now), s.store.TimeArg(now), linkID, ownerTenant,
		)
	}
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return NotFound("链接不存在。")
	}
	s.cache.ScheduleTenantRefresh(tenantID, 30*time.Second)
	return nil
}

func containsCI(haystack, lowerNeedle string) bool {
	if haystack == "" {
		return false
	}
	return strings.Contains(strings.ToLower(haystack), lowerNeedle)
}

func loadTenantFolders(ctx context.Context, store *db.Store, tenantID string) ([]models.Folder, error) {
	rows, err := store.Read().QueryContext(ctx,
		`SELECT id, tenant_id, is_private, parent_id, name, description, icon, sort_order, created_at, updated_at
		 FROM folders WHERE deleted_at IS NULL AND tenant_id = ? ORDER BY sort_order DESC, name ASC`,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Folder, 0)
	for rows.Next() {
		var f models.Folder
		var parentID, desc, icon sql.NullString
		var createdRaw, updatedRaw any
		if err := rows.Scan(&f.ID, &f.TenantID, &f.IsPrivate, &parentID, &f.Name, &desc, &icon, &f.SortOrder, &createdRaw, &updatedRaw); err != nil {
			return nil, err
		}
		f.ParentID = db.NullStringPtr(parentID)
		f.Description = db.NullStringPtr(desc)
		f.Icon = db.NullStringPtr(icon)
		if c, ok := db.ParseTime(createdRaw); ok {
			f.CreatedAt = c
		}
		if u, ok := db.ParseTime(updatedRaw); ok {
			f.UpdatedAt = u
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func loadTenantBookmarks(ctx context.Context, store *db.Store, tenantID string) ([]models.Bookmark, error) {
	return queryBookmarks(ctx, store, "WHERE tenant_id = ? ORDER BY is_pinned DESC, sort_order DESC, title ASC", tenantID)
}

// Only internal SQL fragments are accepted. All user input is bound separately.
func queryBookmarks(ctx context.Context, store *db.Store, clause string, args ...any) ([]models.Bookmark, error) {
	rows, err := store.Read().QueryContext(ctx, `SELECT id, tenant_id, monitor_enabled,last_latency_ms,folder_id, title, url, standby_url, description, tags, icon_url, font_icon,
is_pinned, sort_order, click_count, last_visited_at, check_status, last_checked_at, created_at, updated_at FROM bookmarks WHERE deleted_at IS NULL AND `+strings.TrimPrefix(clause, "WHERE "), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Bookmark, 0)
	for rows.Next() {
		var b models.Bookmark
		var folderID, standby, desc, tags, iconURL, fontIcon sql.NullString
		var isPinnedRaw, lastVisitedRaw, lastCheckedRaw, createdRaw, updatedRaw any
		if err := rows.Scan(
			&b.ID, &b.TenantID, &b.MonitorEnabled, &b.LastLatencyMs, &folderID, &b.Title, &b.Url, &standby, &desc, &tags, &iconURL, &fontIcon,
			&isPinnedRaw, &b.SortOrder, &b.ClickCount, &lastVisitedRaw, &b.CheckStatus, &lastCheckedRaw, &createdRaw, &updatedRaw,
		); err != nil {
			return nil, err
		}
		b.FolderID = db.NullStringPtr(folderID)
		b.StandbyUrl = db.NullStringPtr(standby)
		b.Description = db.NullStringPtr(desc)
		b.Tags = db.NullStringPtr(tags)
		b.IconUrl = db.NullStringPtr(iconURL)
		b.FontIcon = db.NullStringPtr(fontIcon)
		b.IsPinned = db.ScanBool(isPinnedRaw)
		b.LastVisitedAt = db.NullTimePtr(lastVisitedRaw)
		b.LastCheckedAt = db.NullTimePtr(lastCheckedRaw)
		if c, ok := db.ParseTime(createdRaw); ok {
			b.CreatedAt = c
		}
		if u, ok := db.ParseTime(updatedRaw); ok {
			b.UpdatedAt = u
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func loadLatestSiteSetting(ctx context.Context, store *db.Store, tenantID string) (*models.SiteSetting, error) {
	var st models.SiteSetting
	var subtitle, desc, logoText, logoURL, searchPh, footer, theme, mobTheme, searchEng, logoMode sql.NullString
	var showDockRaw, createdRaw, updatedRaw any
	err := store.Read().QueryRowContext(ctx,
		`SELECT COALESCE(wallpaper_mode,'none'),COALESCE(wallpaper_url,''),wallpaper_blur,wallpaper_overlay,COALESCE(intranet_probe_url,''),intranet_auto_switch,allow_submissions,id, tenant_id, title, subtitle, description, logo_text, logo_url, search_placeholder, footer_text,
		        theme_name, mobile_theme_name, default_search_engine, custom_search_engines, logo_mode, show_bottom_dock, created_at, updated_at
		 FROM site_settings WHERE tenant_id = ? ORDER BY updated_at DESC, created_at DESC LIMIT 1`,
		tenantID,
	).Scan(
		&st.WallpaperMode, &st.WallpaperURL, &st.WallpaperBlur, &st.WallpaperOverlay, &st.IntranetProbeURL, &st.IntranetAutoSwitch, &st.AllowSubmissions, &st.ID, &st.TenantID, &st.Title, &subtitle, &desc, &logoText, &logoURL, &searchPh, &footer,
		&theme, &mobTheme, &searchEng, &st.CustomSearchEngines, &logoMode, &showDockRaw, &createdRaw, &updatedRaw,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st.Subtitle = db.NullStringPtr(subtitle)
	st.Description = db.NullStringPtr(desc)
	st.LogoText = db.NullStringPtr(logoText)
	st.LogoUrl = db.NullStringPtr(logoURL)
	st.SearchPlaceholder = db.NullStringPtr(searchPh)
	st.FooterText = db.NullStringPtr(footer)
	st.ThemeName = db.NullStringPtr(theme)
	st.MobileThemeName = db.NullStringPtr(mobTheme)
	st.DefaultSearchEngine = db.NullStringPtr(searchEng)
	st.LogoMode = db.NullStringPtr(logoMode)
	st.ShowBottomDock = db.ScanNullableBool(showDockRaw)
	if c, ok := db.ParseTime(createdRaw); ok {
		st.CreatedAt = c
	}
	if u, ok := db.ParseTime(updatedRaw); ok {
		st.UpdatedAt = u
	}
	return &st, nil
}

func mapSiteSetting(st *models.SiteSetting, tenantName string) PortalSiteDTO {
	title := tenantName
	if st != nil && st.Title != "" {
		title = st.Title
	}
	subtitle := "一个精致的导航门户。"
	if st != nil && st.Subtitle != nil {
		subtitle = *st.Subtitle
	}
	desc := "支持多租户、分类管理、私有链接与前台编辑的导航站解决方案。"
	if st != nil && st.Description != nil {
		desc = *st.Description
	}
	logoText := "N"
	if st != nil && st.LogoText != nil && *st.LogoText != "" {
		logoText = *st.LogoText
	}
	var logoURL *string
	if st != nil {
		logoURL = st.LogoUrl
	}
	searchPh := "搜索链接、书签或分类关键词..."
	if st != nil && st.SearchPlaceholder != nil {
		searchPh = *st.SearchPlaceholder
	}
	footer := "由 " + tenantName + " 驱动"
	if st != nil && st.FooterText != nil {
		footer = *st.FooterText
	}
	theme := "default2"
	if st != nil && st.ThemeName != nil && *st.ThemeName != "" {
		theme = *st.ThemeName
	}
	mobTheme := theme
	if st != nil && st.MobileThemeName != nil && *st.MobileThemeName != "" {
		mobTheme = *st.MobileThemeName
	}
	var defEngine *string
	if st != nil {
		defEngine = st.DefaultSearchEngine
	}
	logoMode := "compact"
	if st != nil && st.LogoMode != nil && *st.LogoMode != "" {
		logoMode = *st.LogoMode
	}
	showDock := true
	if st != nil && st.ShowBottomDock != nil {
		showDock = *st.ShowBottomDock
	}
	overlay := 30
	options := models.SiteOptions{WallpaperMode: "none", WallpaperOverlay: &overlay}
	if st != nil {
		options = st.SiteOptions
	}
	return PortalSiteDTO{SiteOptions: options,
		Title:               title,
		Subtitle:            subtitle,
		Description:         desc,
		LogoText:            logoText,
		LogoUrl:             logoURL,
		SearchPlaceholder:   searchPh,
		FooterText:          footer,
		ThemeName:           theme,
		MobileThemeName:     mobTheme,
		CustomSearchEngines: readEngines(st), DefaultSearchEngine: defEngine,
		LogoMode:       logoMode,
		ShowBottomDock: showDock,
	}
}
