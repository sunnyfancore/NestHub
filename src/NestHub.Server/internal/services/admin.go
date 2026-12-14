package services

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"io"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type AdminCategoryItemDTO struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ParentID    *string   `json:"parentId"`
	ParentName  *string   `json:"parentName"`
	Description *string   `json:"description"`
	Icon        *string   `json:"icon"`
	SortOrder   int       `json:"sortOrder"`
	LinkCount   int       `json:"linkCount"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type AdminLinkItemDTO struct {
	CheckStatus   int        `json:"checkStatus"`
	LastCheckedAt *time.Time `json:"lastCheckedAt"`
	ID            string     `json:"id"`
	CategoryID    string     `json:"categoryId"`
	CategoryName  string     `json:"categoryName"`
	Title         string     `json:"title"`
	Url           string     `json:"url"`
	StandbyUrl    *string    `json:"standbyUrl"`
	Description   *string    `json:"description"`
	Tags          *string    `json:"tags"`
	IconUrl       *string    `json:"iconUrl"`
	FontIcon      *string    `json:"fontIcon"`
	IsPinned      bool       `json:"isPinned"`
	SortOrder     int        `json:"sortOrder"`
	ClickCount    int        `json:"clickCount"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type AdminThemeOptionDTO struct {
	Name          string `json:"name"`
	Title         string `json:"title"`
	Version       string `json:"version"`
	Description   string `json:"description"`
	ScreenshotUrl string `json:"screenshotUrl"`
	Installed     bool   `json:"installed"`
}

type BookmarkImportResultDTO struct {
	Total    int `json:"total"`
	Imported int `json:"imported"`
	Failed   int `json:"failed"`
}

type BackupSiteDTO struct {
	Title               *string `json:"title"`
	Subtitle            *string `json:"subtitle"`
	Description         *string `json:"description"`
	LogoText            *string `json:"logoText"`
	LogoUrl             *string `json:"logoUrl"`
	SearchPlaceholder   *string `json:"searchPlaceholder"`
	FooterText          *string `json:"footerText"`
	ThemeName           *string `json:"themeName"`
	MobileThemeName     *string `json:"mobileThemeName"`
	DefaultSearchEngine *string `json:"defaultSearchEngine"`
	LogoMode            *string `json:"logoMode"`
	ShowBottomDock      *bool   `json:"showBottomDock"`
}

type BackupExportDTO struct {
	Site       *BackupSiteDTO         `json:"site"`
	Categories []AdminCategoryItemDTO `json:"categories"`
	Links      []AdminLinkItemDTO     `json:"links"`
}

type RecentBookmarkDTO struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Url        string    `json:"url"`
	FolderName *string   `json:"folderName"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type DashboardSummaryDTO struct {
	TenantName      string              `json:"tenantName"`
	BookmarkCount   int                 `json:"bookmarkCount"`
	FolderCount     int                 `json:"folderCount"`
	PinnedCount     int                 `json:"pinnedCount"`
	RecentBookmarks []RecentBookmarkDTO `json:"recentBookmarks"`
}

type AppInfoDTO struct {
	RuntimeVersion string `json:"runtimeVersion"`
	AppVersion     string `json:"appVersion"`
	CategoryCount  int    `json:"categoryCount"`
	LinkCount      int    `json:"linkCount"`
	TenantName     string `json:"tenantName"`
}

type AdminService struct {
	backupMu sync.Mutex
	store    *db.Store
	cache    *cache.PortalCache
}

func NewAdminService(store *db.Store, portalCache *cache.PortalCache) *AdminService {
	return &AdminService{store: store, cache: portalCache}
}

func (s *AdminService) GetCategories(ctx context.Context, tc *models.TenantContext) ([]AdminCategoryItemDTO, error) {
	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}

	rows, err := s.store.Read().QueryContext(ctx,
		`SELECT folder_id, COUNT(*) FROM bookmarks WHERE tenant_id = ? AND folder_id IS NOT NULL GROUP BY folder_id`,
		tc.TenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	directCounts := make(map[string]int)
	for rows.Next() {
		var fid string
		var cnt int
		if err := rows.Scan(&fid, &cnt); err != nil {
			return nil, err
		}
		directCounts[fid] = cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	folderMap := make(map[string]models.Folder, len(folders))
	childrenMap := make(map[string][]string)
	for _, f := range folders {
		folderMap[f.ID] = f
		if f.ParentID != nil && *f.ParentID != "" {
			childrenMap[*f.ParentID] = append(childrenMap[*f.ParentID], f.ID)
		}
	}

	out := make([]AdminCategoryItemDTO, 0, len(folders))
	for _, f := range folders {
		var parentName *string
		if f.ParentID != nil {
			if p, ok := folderMap[*f.ParentID]; ok {
				pn := p.Name
				parentName = &pn
			}
		}
		linkCount := directCounts[f.ID]
		for _, childID := range childrenMap[f.ID] {
			linkCount += directCounts[childID]
		}
		out = append(out, AdminCategoryItemDTO{
			ID:          f.ID,
			Name:        f.Name,
			ParentID:    f.ParentID,
			ParentName:  parentName,
			Description: f.Description,
			Icon:        f.Icon,
			SortOrder:   f.SortOrder,
			LinkCount:   linkCount,
			UpdatedAt:   f.UpdatedAt,
		})
	}
	return out, nil
}

func (s *AdminService) GetLinks(ctx context.Context, tc *models.TenantContext, keyword string, categoryID *string) ([]AdminLinkItemDTO, error) {
	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	folderNames := make(map[string]string, len(folders))
	for _, f := range folders {
		folderNames[f.ID] = f.Name
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}

	// AdminService orders by SortOrder DESC, Title ASC
	sort.SliceStable(bookmarks, func(i, j int) bool {
		if bookmarks[i].SortOrder != bookmarks[j].SortOrder {
			return bookmarks[i].SortOrder > bookmarks[j].SortOrder
		}
		return strings.ToLower(bookmarks[i].Title) < strings.ToLower(bookmarks[j].Title)
	})

	kw := strings.ToLower(strings.TrimSpace(keyword))
	out := make([]AdminLinkItemDTO, 0, len(bookmarks))
	for _, b := range bookmarks {
		if categoryID != nil && *categoryID != "" {
			if b.FolderID == nil || !strings.EqualFold(*b.FolderID, *categoryID) {
				continue
			}
		}
		if kw != "" {
			matched := containsCI(b.Title, kw) ||
				containsCI(b.Url, kw) ||
				(b.Description != nil && containsCI(*b.Description, kw))
			if !matched {
				continue
			}
		}
		catID := "00000000-0000-0000-0000-000000000000"
		catName := ""
		if b.FolderID != nil {
			catID = *b.FolderID
			catName = folderNames[catID]
		}
		out = append(out, AdminLinkItemDTO{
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
			UpdatedAt:     b.UpdatedAt,
		})
	}
	return out, nil
}

func (s *AdminService) GetThemes() []AdminThemeOptionDTO {
	return []AdminThemeOptionDTO{
		{Name: "default2", Title: "经典 · 简洁导航", Version: "1.5.0", Description: "高保真经典版：精细建筑网格底纹、悬浮圆角白侧栏、居中极简搜索与立体白色分类面板。", ScreenshotUrl: "", Installed: true},
		{Name: "ocean", Title: "海洋 · 蔚蓝顶栏", Version: "1.5.0", Description: "蔚蓝透感粘性顶栏与胶囊分类筛选，海潮下划线标题与轻盈悬浮卡片，清爽开阔。", ScreenshotUrl: "", Installed: true},
		{Name: "liquid", Title: "流光 · 液态玻璃", Version: "1.5.0", Description: "液态毛玻璃粘性顶栏与冰透悬浮卡片，柔和高光描边与极光流动氛围，清透灵动。", ScreenshotUrl: "", Installed: true},
		{Name: "paper", Title: "纸笺 · 温润书卷", Version: "1.5.0", Description: "暖色宣纸顶栏流，衬线排版、双线书卷章节标题与棕金纸面卡片，温润雅致。", ScreenshotUrl: "", Installed: true},
		{Name: "launchpad", Title: "起始页 · 沉浸桌面", Version: "1.5.0", Description: "沉浸式桌面起始页：大时钟问候、磨砂搜索栏、居中应用图标墙与底部悬浮毛玻璃 Dock。", ScreenshotUrl: "", Installed: true},
		{Name: "sunset", Title: "晚霞 · 暮光桌面", Version: "1.5.0", Description: "暖杏暮霞渐变与柔光微尘，大时钟与磨砂图标展示区搭配底部悬浮 Dock，支持日暮双模式。", ScreenshotUrl: "", Installed: true},
		{Name: "neon", Title: "霓虹 · 未来暗夜", Version: "1.5.0", Description: "暗夜赛博桌面起始页：荧光大时钟、霓虹描边应用图标与悬浮能量 Dock，未来感十足。", ScreenshotUrl: "", Installed: true},
		{Name: "blackgold", Title: "曜金 · 黑金桌面", Version: "1.5.0", Description: "曜石黑与香槟金桌面起始页：衬线金辉时钟、精致细线图标墙与天鹅绒质感悬浮 Dock。", ScreenshotUrl: "", Installed: true},
		{Name: "sakura", Title: "樱糖 · 二次元粉色", Version: "1.5.0", Description: "高保真樱糖原版：柔粉星芒侧栏、满屏落星夜空、奶油大圆角面板与轻盈糖果卡片，支持日夜双模式。", ScreenshotUrl: "", Installed: true},
		{Name: "workspace", Title: "效率台 · 无框工作台", Version: "1.5.0", Description: "深石板靛蓝侧栏工作台，精炼搜索栏搭配卡片/磁贴/列表三视图切换与置顶快捷条。", ScreenshotUrl: "", Installed: true},
		{Name: "directory", Title: "网址簿 · 极简目录", Version: "1.5.0", Description: "清爽蓝调无框目录工作台，锐利双色标题线与三视图切换，适合海量网址高效检索。", ScreenshotUrl: "", Installed: true},
		{Name: "lime", Title: "青柠 · 清新效率台", Version: "1.5.0", Description: "深石墨绿侧栏衬托高对比青柠亮色高亮，支持卡片/磁贴/列表三视图切换与暗色模式。", ScreenshotUrl: "", Installed: true},
	}
}

func (s *AdminService) ExportJSON(ctx context.Context, tc *models.TenantContext) (*BackupExportDTO, error) {
	setting, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	cats, err := s.GetCategories(ctx, tc)
	if err != nil {
		return nil, err
	}
	links, err := s.GetLinks(ctx, tc, "", nil)
	if err != nil {
		return nil, err
	}

	var site *BackupSiteDTO
	if setting != nil {
		t := setting.Title
		site = &BackupSiteDTO{
			Title:               &t,
			Subtitle:            setting.Subtitle,
			Description:         setting.Description,
			LogoText:            setting.LogoText,
			LogoUrl:             setting.LogoUrl,
			SearchPlaceholder:   setting.SearchPlaceholder,
			FooterText:          setting.FooterText,
			ThemeName:           setting.ThemeName,
			MobileThemeName:     setting.MobileThemeName,
			DefaultSearchEngine: setting.DefaultSearchEngine,
			LogoMode:            setting.LogoMode,
			ShowBottomDock:      setting.ShowBottomDock,
		}
	}
	return &BackupExportDTO{
		Site:       site,
		Categories: cats,
		Links:      links,
	}, nil
}

func (s *AdminService) ExportBookmarkHTML(ctx context.Context, tc *models.TenantContext) (string, error) {
	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return "", err
	}
	bookmarks, err := loadTenantBookmarks(ctx, s.store, tc.TenantID)
	if err != nil {
		return "", err
	}
	return GenerateBookmarksHTML(folders, bookmarks), nil
}

var (
	reFolderH3 = regexp.MustCompile(`(?i)<DT><H3[^>]*>(.*?)</H3>`)
	reLinkA    = regexp.MustCompile(`(?i)<A[^>]*HREF="([^"]+)"[^>]*>(.*?)</A>`)
	reIconAttr = regexp.MustCompile(`(?i)ICON="([^"]+)"`)
	reHtmlTags = regexp.MustCompile(`<.*?>`)
)

func (s *AdminService) ImportBookmarksHTML(ctx context.Context, categoryID *string, r io.Reader, tc *models.TenantContext, skipDuplicates bool) (*BookmarkImportResultDTO, error) {
	var rootParentID *string
	if categoryID != nil && strings.TrimSpace(*categoryID) != "" {
		cid, ok := NormalizeUUID(*categoryID)
		if !ok {
			return nil, BadRequest("导入目标分类不存在。")
		}
		var exists int
		if err := s.store.Read().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM folders WHERE id = ? AND tenant_id = ?`,
			cid, tc.TenantID,
		).Scan(&exists); err != nil {
			return nil, err
		}
		if exists == 0 {
			return nil, BadRequest("导入目标分类不存在。")
		}
		rootParentID = &cid
	}

	rawBytes, err := io.ReadAll(io.LimitReader(r, 10_000_001))
	if err != nil {
		return nil, err
	}
	if len(rawBytes) == 0 {
		return nil, BadRequest("请选择要导入的书签文件。")
	}

	lines := strings.Split(string(rawBytes), "\n")
	now := time.Now().UTC()

	var folderStack []string
	var foldersToInsert []models.Folder
	var linksToInsert []models.Bookmark
	seenURLs := make(map[string]struct{})
	if skipDuplicates {
		bookmarks, err := loadTenantBookmarks(ctx, s.store, tc.TenantID)
		if err != nil {
			return nil, err
		}
		for _, b := range bookmarks {
			seenURLs[normalizedURL(b.Url)] = struct{}{}
		}
	}
	sortOrder := 0
	total, imported, failed := 0, 0, 0

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		if m := reFolderH3.FindStringSubmatch(line); m != nil {
			name := strings.TrimSpace(html.UnescapeString(m[1]))
			if name != "" {
				fid := uuid.NewString()
				var parentID *string
				if len(folderStack) > 0 {
					p := folderStack[len(folderStack)-1]
					parentID = &p
				} else {
					parentID = rootParentID
				}
				var icon *string
				if im := reIconAttr.FindStringSubmatch(line); im != nil {
					iv := strings.TrimSpace(html.UnescapeString(im[1]))
					if iv != "" {
						icon = &iv
					}
				}
				sortOrder += 10
				foldersToInsert = append(foldersToInsert, models.Folder{
					ID:        fid,
					TenantID:  tc.TenantID,
					ParentID:  parentID,
					Name:      name,
					Icon:      icon,
					SortOrder: sortOrder,
					CreatedAt: now,
					UpdatedAt: now,
				})
				folderStack = append(folderStack, fid)
			}
			continue
		}

		if strings.HasPrefix(strings.ToUpper(line), "</DL>") {
			if len(folderStack) > 0 {
				folderStack = folderStack[:len(folderStack)-1]
			}
			continue
		}

		if m := reLinkA.FindStringSubmatch(line); m != nil {
			total++
			linkURL := html.UnescapeString(strings.TrimSpace(m[1]))
			rawTitle := reHtmlTags.ReplaceAllString(m[2], "")
			title := html.UnescapeString(strings.TrimSpace(rawTitle))
			if strings.TrimSpace(linkURL) == "" || strings.TrimSpace(title) == "" {
				failed++
				continue
			}
			key := linkURL
			if skipDuplicates {
				key = normalizedURL(linkURL)
			}
			if _, dup := seenURLs[key]; dup {
				failed++
				continue
			}

			var fid *string
			if len(folderStack) > 0 {
				p := folderStack[len(folderStack)-1]
				fid = &p
			} else {
				fid = rootParentID
			}
			var iconURL *string
			if im := reIconAttr.FindStringSubmatch(line); im != nil {
				iv := strings.TrimSpace(html.UnescapeString(im[1]))
				iconURL = &iv
			}

			sortOrder += 10
			linksToInsert = append(linksToInsert, models.Bookmark{
				ID:        uuid.NewString(),
				TenantID:  tc.TenantID,
				FolderID:  fid,
				Title:     title,
				Url:       linkURL,
				IconUrl:   iconURL,
				SortOrder: sortOrder,
				CreatedAt: now,
				UpdatedAt: now,
			})
			seenURLs[key] = struct{}{}
			imported++
		}
	}

	// Reverse sort orders to match descending display order
	if len(foldersToInsert) > 0 {
		maxSort := 0
		for _, f := range foldersToInsert {
			if f.SortOrder > maxSort {
				maxSort = f.SortOrder
			}
		}
		maxSort += 10
		for i := range foldersToInsert {
			foldersToInsert[i].SortOrder = maxSort - foldersToInsert[i].SortOrder
		}
	}
	if len(linksToInsert) > 0 {
		maxSort := 0
		for _, l := range linksToInsert {
			if l.SortOrder > maxSort {
				maxSort = l.SortOrder
			}
		}
		maxSort += 10
		for i := range linksToInsert {
			linksToInsert[i].SortOrder = maxSort - linksToInsert[i].SortOrder
		}
	}

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	nowArg := s.store.TimeArg(now)
	for _, f := range foldersToInsert {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO folders (id, tenant_id, parent_id, name, icon, sort_order, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, f.TenantID, f.ParentID, f.Name, f.Icon, f.SortOrder, nowArg, nowArg,
		); err != nil {
			return nil, err
		}
	}
	for _, l := range linksToInsert {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO bookmarks (id, tenant_id, folder_id, title, url, icon_url, is_pinned, sort_order, click_count, check_status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, 0, ?, 0, 0, ?, ?)`,
			l.ID, l.TenantID, l.FolderID, l.Title, l.Url, l.IconUrl, l.SortOrder, nowArg, nowArg,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &BookmarkImportResultDTO{
		Total:    total,
		Imported: imported,
		Failed:   failed,
	}, nil
}

func (s *AdminService) GetDashboardSummary(ctx context.Context, tc *models.TenantContext) (*DashboardSummaryDTO, error) {
	var bookmarkCount, folderCount, pinnedCount int
	_ = s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ?`, tc.TenantID).Scan(&bookmarkCount)
	_ = s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM folders WHERE tenant_id = ?`, tc.TenantID).Scan(&folderCount)
	_ = s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ? AND is_pinned = 1`, tc.TenantID).Scan(&pinnedCount)

	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	folderNames := make(map[string]string, len(folders))
	for _, f := range folders {
		folderNames[f.ID] = f.Name
	}

	rows, err := s.store.Read().QueryContext(ctx,
		`SELECT id, title, url, folder_id, updated_at FROM bookmarks WHERE tenant_id = ? ORDER BY updated_at DESC LIMIT 6`,
		tc.TenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	recent := make([]RecentBookmarkDTO, 0, 6)
	for rows.Next() {
		var dto RecentBookmarkDTO
		var fid sql.NullString
		var updatedRaw any
		if err := rows.Scan(&dto.ID, &dto.Title, &dto.Url, &fid, &updatedRaw); err != nil {
			return nil, err
		}
		if fid.Valid {
			if n, ok := folderNames[fid.String]; ok {
				name := n
				dto.FolderName = &name
			}
		}
		if u, ok := db.ParseTime(updatedRaw); ok {
			dto.UpdatedAt = u
		}
		recent = append(recent, dto)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &DashboardSummaryDTO{
		TenantName:      tc.TenantName,
		BookmarkCount:   bookmarkCount,
		FolderCount:     folderCount,
		PinnedCount:     pinnedCount,
		RecentBookmarks: recent,
	}, nil
}

func (s *AdminService) GetProfile(ctx context.Context, tc *models.TenantContext) (*ProfileResponse, error) {
	var name string
	var email, displayName sql.NullString
	var isSuperRaw any
	err := s.store.Read().QueryRowContext(ctx,
		`SELECT name, email, display_name, is_super_admin FROM tenants WHERE id = ? LIMIT 1`,
		tc.UserID,
	).Scan(&name, &email, &displayName, &isSuperRaw)
	if err == sql.ErrNoRows {
		return nil, NotFound("账号不存在。")
	}
	if err != nil {
		return nil, err
	}
	dn := strings.TrimSpace(displayName.String)
	if dn == "" {
		dn = name
	}
	return &ProfileResponse{
		IsSuperAdmin: !tc.IsAPIKey && db.ScanBool(isSuperRaw),
		User: ProfileUserDTO{
			ID:          tc.UserID,
			Email:       email.String,
			DisplayName: dn,
		},
		Tenant: &ProfileTenantDTO{
			ID:   tc.UserID,
			Name: name,
		},
	}, nil
}

func (s *AdminService) GetAppInfo(ctx context.Context, tc *models.TenantContext) (*AppInfoDTO, error) {
	var tenantName string
	err := s.store.Read().QueryRowContext(ctx, `SELECT name FROM tenants WHERE id = ? LIMIT 1`, tc.TenantID).Scan(&tenantName)
	if err == sql.ErrNoRows {
		return nil, NotFound("租户不存在。")
	}
	if err != nil {
		return nil, err
	}
	var catCount, linkCount int
	_ = s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM folders WHERE tenant_id = ?`, tc.TenantID).Scan(&catCount)
	_ = s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ?`, tc.TenantID).Scan(&linkCount)

	return &AppInfoDTO{
		RuntimeVersion: runtime.Version(),
		AppVersion:     "2.0.0",
		CategoryCount:  catCount,
		LinkCount:      linkCount,
		TenantName:     tenantName,
	}, nil
}

func GenerateBookmarksHTML(folders []models.Folder, bookmarks []models.Bookmark) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n")
	b.WriteString("<!-- This is an automatically generated file.\n")
	b.WriteString("     It will be read and overwritten.\n")
	b.WriteString("     DO NOT EDIT! -->\n")
	b.WriteString("<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n")
	b.WriteString("<TITLE>Bookmarks</TITLE>\n")
	b.WriteString("<H1>Bookmarks</H1>\n")
	b.WriteString("<DL><p>\n")

	var roots []models.Folder
	childrenByParent := make(map[string][]models.Folder)
	for _, f := range folders {
		if f.ParentID == nil || *f.ParentID == "" {
			roots = append(roots, f)
		} else {
			childrenByParent[*f.ParentID] = append(childrenByParent[*f.ParentID], f)
		}
	}
	sortFoldersDesc := func(list []models.Folder) {
		sort.SliceStable(list, func(i, j int) bool { return list[i].SortOrder > list[j].SortOrder })
	}
	sortFoldersDesc(roots)
	for k := range childrenByParent {
		sortFoldersDesc(childrenByParent[k])
	}

	linksByFolder := make(map[string][]models.Bookmark)
	for _, l := range bookmarks {
		if l.FolderID != nil && *l.FolderID != "" {
			linksByFolder[*l.FolderID] = append(linksByFolder[*l.FolderID], l)
		}
	}
	for k := range linksByFolder {
		list := linksByFolder[k]
		sort.SliceStable(list, func(i, j int) bool { return list[i].SortOrder > list[j].SortOrder })
		linksByFolder[k] = list
	}

	var writeFolder func(f models.Folder, depth int)
	writeFolder = func(f models.Folder, depth int) {
		indent := strings.Repeat(" ", depth*4)
		addDate := f.CreatedAt.UTC().Unix()
		lastMod := f.UpdatedAt.UTC().Unix()
		iconAttr := ""
		if f.Icon != nil && strings.TrimSpace(*f.Icon) != "" {
			iconAttr = fmt.Sprintf(` ICON="%s"`, escapeAttr(*f.Icon))
		}
		fmt.Fprintf(&b, "%s<DT><H3 ADD_DATE=\"%d\" LAST_MODIFIED=\"%d\"%s>%s</H3>\n", indent, addDate, lastMod, iconAttr, escapeHTML(f.Name))
		fmt.Fprintf(&b, "%s<DL><p>\n", indent)
		for _, ch := range childrenByParent[f.ID] {
			writeFolder(ch, depth+1)
		}
		for _, l := range linksByFolder[f.ID] {
			linkDate := l.CreatedAt.UTC().Unix()
			lIcon := ""
			if l.IconUrl != nil && strings.TrimSpace(*l.IconUrl) != "" {
				lIcon = fmt.Sprintf(` ICON="%s"`, escapeAttr(*l.IconUrl))
			}
			fmt.Fprintf(&b, "%s    <DT><A HREF=\"%s\" ADD_DATE=\"%d\"%s>%s</A>\n", indent, escapeAttr(l.Url), linkDate, lIcon, escapeHTML(l.Title))
		}
		fmt.Fprintf(&b, "%s</DL><p>\n", indent)
	}

	for _, r := range roots {
		writeFolder(r, 1)
	}
	b.WriteString("</DL><p>\n")
	return b.String()
}

func escapeHTML(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func escapeAttr(s string) string {
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
