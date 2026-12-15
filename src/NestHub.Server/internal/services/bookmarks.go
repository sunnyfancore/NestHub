package services

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type BookmarkDTO struct {
	ID            string     `json:"id"`
	FolderID      *string    `json:"folderId"`
	FolderName    *string    `json:"folderName"`
	Title         string     `json:"title"`
	Url           string     `json:"url"`
	Description   *string    `json:"description"`
	Tags          *string    `json:"tags"`
	IconUrl       *string    `json:"iconUrl"`
	IsPinned      bool       `json:"isPinned"`
	SortOrder     int        `json:"sortOrder"`
	ClickCount    int        `json:"clickCount"`
	LastVisitedAt *time.Time `json:"lastVisitedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type BookmarkFolderOptionDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type BookmarkListResponse struct {
	Items    []BookmarkDTO             `json:"items"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"pageSize"`
	Total    int64                     `json:"total"`
	Folders  []BookmarkFolderOptionDTO `json:"folders"`
}

type SaveBookmarkRequest struct {
	FolderID    *string `json:"folderId"`
	Title       string  `json:"title"`
	Url         string  `json:"url"`
	Description *string `json:"description"`
	Tags        *string `json:"tags"`
	IconUrl     *string `json:"iconUrl"`
	IsPinned    bool    `json:"isPinned"`
	SortOrder   int     `json:"sortOrder"`
}

type BookmarkService struct {
	store *db.Store
	cache *cache.PortalCache
}

func NewBookmarkService(store *db.Store, portalCache *cache.PortalCache) *BookmarkService {
	return &BookmarkService{store: store, cache: portalCache}
}

func (s *BookmarkService) GetPagedList(ctx context.Context, keyword string, folderID *string, page, pageSize int, tc *models.TenantContext) (*BookmarkListResponse, error) {
	if page < 1 || page > 200 {
		return nil, BadRequest("页码需在 1 到 200 之间。")
	}
	if pageSize < 1 || pageSize > 100 {
		return nil, BadRequest("每页数量需在 1 到 100 之间。")
	}

	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(folders, func(i, j int) bool {
		if folders[i].SortOrder != folders[j].SortOrder {
			return folders[i].SortOrder < folders[j].SortOrder
		}
		return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
	})
	folderMap := make(map[string]string, len(folders))
	folderOptions := make([]BookmarkFolderOptionDTO, 0, len(folders))
	for _, f := range folders {
		folderMap[f.ID] = f.Name
		folderOptions = append(folderOptions, BookmarkFolderOptionDTO{ID: f.ID, Name: f.Name})
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}

	kw := strings.ToLower(strings.TrimSpace(keyword))
	filtered := make([]models.Bookmark, 0, len(bookmarks))
	for _, b := range bookmarks {
		if folderID != nil && *folderID != "" {
			if b.FolderID == nil || !strings.EqualFold(*b.FolderID, *folderID) {
				continue
			}
		}
		if kw != "" {
			matched := containsCI(b.Title, kw) ||
				containsCI(b.Url, kw) ||
				(b.Description != nil && containsCI(*b.Description, kw)) ||
				(b.Tags != nil && containsCI(*b.Tags, kw))
			if !matched {
				continue
			}
		}
		filtered = append(filtered, b)
	}

	// Legacy BookmarkService sorts IsPinned DESC, SortOrder ASC
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].IsPinned != filtered[j].IsPinned {
			return filtered[i].IsPinned
		}
		if filtered[i].SortOrder != filtered[j].SortOrder {
			return filtered[i].SortOrder < filtered[j].SortOrder
		}
		return strings.ToLower(filtered[i].Title) < strings.ToLower(filtered[j].Title)
	})

	total := int64(len(filtered))
	start := (page - 1) * pageSize
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}

	items := make([]BookmarkDTO, 0, end-start)
	for _, b := range filtered[start:end] {
		var fname *string
		if b.FolderID != nil {
			if name, ok := folderMap[*b.FolderID]; ok {
				n := name
				fname = &n
			}
		}
		items = append(items, BookmarkDTO{
			ID:            b.ID,
			FolderID:      b.FolderID,
			FolderName:    fname,
			Title:         b.Title,
			Url:           b.Url,
			Description:   b.Description,
			Tags:          b.Tags,
			IconUrl:       b.IconUrl,
			IsPinned:      b.IsPinned,
			SortOrder:     b.SortOrder,
			ClickCount:    b.ClickCount,
			LastVisitedAt: b.LastVisitedAt,
			CreatedAt:     b.CreatedAt,
			UpdatedAt:     b.UpdatedAt,
		})
	}

	return &BookmarkListResponse{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		Folders:  folderOptions,
	}, nil
}

func (s *BookmarkService) Create(ctx context.Context, req SaveBookmarkRequest, tc *models.TenantContext) (*BookmarkDTO, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" || RuneLen(title) > 120 {
		return nil, BadRequest("标题长度需为 1 到 120 个字符。")
	}
	u, err := NormalizeHTTPURL(&req.Url, "书签地址")
	if err != nil {
		return nil, err
	}
	if u == nil || RuneLen(*u) > 1024 {
		return nil, BadRequest("请输入有效的书签地址。")
	}

	var folderID *string
	var folderName *string
	if req.FolderID != nil && strings.TrimSpace(*req.FolderID) != "" {
		fid, ok := NormalizeUUID(*req.FolderID)
		if !ok {
			return nil, BadRequest("选中的目录不存在。")
		}
		var name string
		err := s.store.DB.QueryRowContext(ctx,
			`SELECT name FROM folders WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
			fid, tc.TenantID,
		).Scan(&name)
		if err == sql.ErrNoRows {
			return nil, BadRequest("选中的目录不存在。")
		}
		if err != nil {
			return nil, err
		}
		folderID = &fid
		folderName = &name
	}

	id := uuid.NewString()
	desc := TrimToNil(req.Description)
	tags := TrimToNil(req.Tags)
	iconURL := TrimToNil(req.IconUrl)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`INSERT INTO bookmarks (id, tenant_id, folder_id, title, url, description, tags, icon_url, is_pinned, sort_order, click_count, check_status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)`,
		id, tc.TenantID, folderID, title, *u, desc, tags, iconURL, boolToInt(req.IsPinned), req.SortOrder, s.store.TimeArg(now), s.store.TimeArg(now),
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &BookmarkDTO{
		ID:          id,
		FolderID:    folderID,
		FolderName:  folderName,
		Title:       title,
		Url:         *u,
		Description: desc,
		Tags:        tags,
		IconUrl:     iconURL,
		IsPinned:    req.IsPinned,
		SortOrder:   req.SortOrder,
		ClickCount:  0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func (s *BookmarkService) Update(ctx context.Context, id string, req SaveBookmarkRequest, tc *models.TenantContext) (*BookmarkDTO, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" || RuneLen(title) > 120 {
		return nil, BadRequest("标题长度需为 1 到 120 个字符。")
	}
	u, err := NormalizeHTTPURL(&req.Url, "书签地址")
	if err != nil {
		return nil, err
	}
	if u == nil || RuneLen(*u) > 1024 {
		return nil, BadRequest("请输入有效的书签地址。")
	}

	var clickCount int
	var lastVisitedRaw, createdRaw any
	err = s.store.DB.QueryRowContext(ctx,
		`SELECT click_count, last_visited_at, created_at FROM bookmarks WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
		id, tc.TenantID,
	).Scan(&clickCount, &lastVisitedRaw, &createdRaw)
	if err == sql.ErrNoRows {
		return nil, NotFound("书签不存在。")
	}
	if err != nil {
		return nil, err
	}

	var folderID *string
	var folderName *string
	if req.FolderID != nil && strings.TrimSpace(*req.FolderID) != "" {
		fid, ok := NormalizeUUID(*req.FolderID)
		if !ok {
			return nil, BadRequest("选中的目录不存在。")
		}
		var name string
		err := s.store.DB.QueryRowContext(ctx,
			`SELECT name FROM folders WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
			fid, tc.TenantID,
		).Scan(&name)
		if err == sql.ErrNoRows {
			return nil, BadRequest("选中的目录不存在。")
		}
		if err != nil {
			return nil, err
		}
		folderID = &fid
		folderName = &name
	}

	desc := TrimToNil(req.Description)
	tags := TrimToNil(req.Tags)
	iconURL := TrimToNil(req.IconUrl)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`UPDATE bookmarks SET folder_id = ?, title = ?, url = ?, description = ?, tags = ?, icon_url = ?, is_pinned = ?, sort_order = ?, updated_at = ?
		 WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
		folderID, title, *u, desc, tags, iconURL, boolToInt(req.IsPinned), req.SortOrder, s.store.TimeArg(now), id, tc.TenantID,
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	createdAt, _ := db.ParseTime(createdRaw)
	return &BookmarkDTO{
		ID:            id,
		FolderID:      folderID,
		FolderName:    folderName,
		Title:         title,
		Url:           *u,
		Description:   desc,
		Tags:          tags,
		IconUrl:       iconURL,
		IsPinned:      req.IsPinned,
		SortOrder:     req.SortOrder,
		ClickCount:    clickCount,
		LastVisitedAt: db.NullTimePtr(lastVisitedRaw),
		CreatedAt:     createdAt,
		UpdatedAt:     now,
	}, nil
}

func (s *BookmarkService) Delete(ctx context.Context, id string, tc *models.TenantContext) error {
	res, err := s.store.DB.ExecContext(ctx, `UPDATE bookmarks SET deleted_at = ? WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`, s.store.TimeArg(time.Now()), id, tc.TenantID)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return NotFound("书签不存在。")
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *BookmarkService) Open(ctx context.Context, id string, tc *models.TenantContext) error {
	now := time.Now().UTC()
	res, err := s.store.DB.ExecContext(ctx,
		`UPDATE bookmarks SET click_count = click_count + 1, last_visited_at = ?, updated_at = ? WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
		s.store.TimeArg(now), s.store.TimeArg(now), id, tc.TenantID,
	)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return NotFound("书签不存在。")
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}
