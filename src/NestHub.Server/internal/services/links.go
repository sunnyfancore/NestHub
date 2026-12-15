package services

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type SavePortalLinkRequest struct {
	MonitorEnabled bool    `json:"monitorEnabled"`
	LastLatencyMs  *int    `json:"lastLatencyMs"`
	CategoryID     string  `json:"categoryId"`
	Title          string  `json:"title"`
	Url            string  `json:"url"`
	StandbyUrl     *string `json:"standbyUrl"`
	Description    *string `json:"description"`
	Tags           *string `json:"tags"`
	IconUrl        *string `json:"iconUrl"`
	FontIcon       *string `json:"fontIcon"`
	IsPinned       bool    `json:"isPinned"`
	SortOrder      int     `json:"sortOrder"`
}

type LinkService struct {
	store *db.Store
	cache *cache.PortalCache
}

func NewLinkService(store *db.Store, portalCache *cache.PortalCache) *LinkService {
	return &LinkService{store: store, cache: portalCache}
}

func (s *LinkService) Create(ctx context.Context, req SavePortalLinkRequest, tc *models.TenantContext) (*PortalLinkDTO, error) {
	catID, ok := NormalizeUUID(req.CategoryID)
	if !ok {
		return nil, BadRequest("所属分类不存在。")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || RuneLen(title) > 120 {
		return nil, BadRequest("链接标题长度需为 1 到 120 个字符。")
	}
	if RuneLen(req.Url) > 1024 {
		return nil, BadRequest("链接地址长度不能超过 1024 个字符。")
	}
	if req.StandbyUrl != nil && RuneLen(*req.StandbyUrl) > 1024 {
		return nil, BadRequest("备用地址长度不能超过 1024 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 500 {
		return nil, BadRequest("链接描述不能超过 500 个字符。")
	}
	if req.Tags != nil && RuneLen(*req.Tags) > 255 {
		return nil, BadRequest("标签不能超过 255 个字符。")
	}
	if req.IconUrl != nil && RuneLen(*req.IconUrl) > 1024 {
		return nil, BadRequest("图标地址不能超过 1024 个字符。")
	}
	if req.FontIcon != nil && RuneLen(*req.FontIcon) > 64 {
		return nil, BadRequest("字体图标不能超过 64 个字符。")
	}

	var catName string
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT name FROM folders WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
		catID, tc.TenantID,
	).Scan(&catName)
	if err == sql.ErrNoRows {
		return nil, BadRequest("所属分类不存在。")
	}
	if err != nil {
		return nil, err
	}

	normURL, err := NormalizeHTTPURL(&req.Url, "链接地址")
	if err != nil {
		return nil, err
	}
	if normURL == nil {
		return nil, BadRequest("链接地址不能为空。")
	}
	normStandby, err := NormalizeHTTPURL(req.StandbyUrl, "备用地址")
	if err != nil {
		return nil, err
	}

	id := uuid.NewString()
	desc := TrimToNil(req.Description)
	tags := TrimToNil(req.Tags)
	iconURL := TrimToNil(req.IconUrl)
	fontIcon := TrimToNil(req.FontIcon)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`INSERT INTO bookmarks (id, tenant_id, folder_id, title, url, standby_url, description, tags, icon_url, font_icon, monitor_enabled, is_pinned, sort_order, click_count, check_status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)`,
		id, tc.TenantID, catID, title, *normURL, normStandby, desc, tags, iconURL, fontIcon, req.MonitorEnabled, boolToInt(req.IsPinned), req.SortOrder, s.store.TimeArg(now), s.store.TimeArg(now),
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &PortalLinkDTO{
		MonitorEnabled: req.MonitorEnabled,
		ID:             id,
		CategoryID:     catID,
		CategoryName:   catName,
		Title:          title,
		Url:            *normURL,
		StandbyUrl:     normStandby,
		Description:    desc,
		Tags:           tags,
		IconUrl:        iconURL,
		FontIcon:       fontIcon,
		IsPinned:       req.IsPinned,
		SortOrder:      req.SortOrder,
		ClickCount:     0,
		CheckStatus:    0,
	}, nil
}

func (s *LinkService) Update(ctx context.Context, id string, req SavePortalLinkRequest, tc *models.TenantContext) (*PortalLinkDTO, error) {
	catID, ok := NormalizeUUID(req.CategoryID)
	if !ok {
		return nil, BadRequest("所属分类不存在。")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || RuneLen(title) > 120 {
		return nil, BadRequest("链接标题长度需为 1 到 120 个字符。")
	}
	if RuneLen(req.Url) > 1024 {
		return nil, BadRequest("链接地址长度不能超过 1024 个字符。")
	}
	if req.StandbyUrl != nil && RuneLen(*req.StandbyUrl) > 1024 {
		return nil, BadRequest("备用地址长度不能超过 1024 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 500 {
		return nil, BadRequest("链接描述不能超过 500 个字符。")
	}
	if req.Tags != nil && RuneLen(*req.Tags) > 255 {
		return nil, BadRequest("标签不能超过 255 个字符。")
	}
	if req.IconUrl != nil && RuneLen(*req.IconUrl) > 1024 {
		return nil, BadRequest("图标地址不能超过 1024 个字符。")
	}
	if req.FontIcon != nil && RuneLen(*req.FontIcon) > 64 {
		return nil, BadRequest("字体图标不能超过 64 个字符。")
	}

	var latency *int
	var clickCount, checkStatus int
	var lastVisitedRaw, lastCheckedRaw any
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT last_latency_ms,click_count, check_status, last_visited_at, last_checked_at FROM bookmarks WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
		id, tc.TenantID,
	).Scan(&latency, &clickCount, &checkStatus, &lastVisitedRaw, &lastCheckedRaw)
	if err == sql.ErrNoRows {
		return nil, NotFound("链接不存在。")
	}
	if err != nil {
		return nil, err
	}

	var catName string
	err = s.store.DB.QueryRowContext(ctx,
		`SELECT name FROM folders WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
		catID, tc.TenantID,
	).Scan(&catName)
	if err == sql.ErrNoRows {
		return nil, BadRequest("所属分类不存在。")
	}
	if err != nil {
		return nil, err
	}

	normURL, err := NormalizeHTTPURL(&req.Url, "链接地址")
	if err != nil {
		return nil, err
	}
	if normURL == nil {
		return nil, BadRequest("链接地址不能为空。")
	}
	normStandby, err := NormalizeHTTPURL(req.StandbyUrl, "备用地址")
	if err != nil {
		return nil, err
	}

	desc := TrimToNil(req.Description)
	tags := TrimToNil(req.Tags)
	iconURL := TrimToNil(req.IconUrl)
	fontIcon := TrimToNil(req.FontIcon)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`UPDATE bookmarks SET folder_id = ?, title = ?, url = ?, standby_url = ?, description = ?, tags = ?, icon_url = ?, font_icon = ?, monitor_enabled = ?, is_pinned = ?, sort_order = ?, updated_at = ?
		 WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
		catID, title, *normURL, normStandby, desc, tags, iconURL, fontIcon, req.MonitorEnabled, boolToInt(req.IsPinned), req.SortOrder, s.store.TimeArg(now), id, tc.TenantID,
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &PortalLinkDTO{
		MonitorEnabled: req.MonitorEnabled,
		ID:             id,
		CategoryID:     catID,
		CategoryName:   catName,
		Title:          title,
		Url:            *normURL,
		StandbyUrl:     normStandby,
		Description:    desc,
		Tags:           tags,
		IconUrl:        iconURL,
		FontIcon:       fontIcon,
		IsPinned:       req.IsPinned,
		SortOrder:      req.SortOrder,
		LastLatencyMs:  latency,
		ClickCount:     clickCount,
		CheckStatus:    checkStatus,
		LastVisitedAt:  db.NullTimePtr(lastVisitedRaw),
		LastCheckedAt:  db.NullTimePtr(lastCheckedRaw),
	}, nil
}

func (s *LinkService) Delete(ctx context.Context, id string, tc *models.TenantContext) error {
	res, err := s.store.DB.ExecContext(ctx,
		`UPDATE bookmarks SET deleted_at = ? WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
		s.store.TimeArg(time.Now()), id, tc.TenantID,
	)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return NotFound("链接不存在。")
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *LinkService) UpdateOrder(ctx context.Context, orderedIDs []string, tc *models.TenantContext) error {
	ids := dedupStrings(orderedIDs)
	if len(ids) == 0 {
		return nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, tc.TenantID)
	for _, id := range ids {
		args = append(args, id)
	}

	rows, err := s.store.DB.QueryContext(ctx,
		`SELECT id, folder_id FROM bookmarks WHERE deleted_at IS NULL AND tenant_id = ? AND id IN (`+placeholders+`)`,
		args...,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	found := 0
	folders := make(map[string]struct{})
	for rows.Next() {
		var id string
		var fid sql.NullString
		if err := rows.Scan(&id, &fid); err != nil {
			return err
		}
		found++
		folders[fid.String] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found != len(ids) {
		return BadRequest("存在无效的链接排序数据。")
	}
	if len(folders) > 1 {
		return BadRequest("只能对同一分类下的链接进行排序。")
	}

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := s.store.TimeArg(time.Now().UTC())
	total := len(ids)
	for i, id := range ids {
		sortOrder := (total - i) * 10
		if _, err := tx.ExecContext(ctx,
			`UPDATE bookmarks SET sort_order = ?, updated_at = ? WHERE deleted_at IS NULL AND id = ? AND tenant_id = ?`,
			sortOrder, now, id, tc.TenantID,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}
