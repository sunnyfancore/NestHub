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

type FolderDTO struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   *string   `json:"description"`
	SortOrder     int       `json:"sortOrder"`
	BookmarkCount int       `json:"bookmarkCount"`
	CreatedAt     time.Time `json:"createdAt"`
}

type SaveFolderRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	SortOrder   int     `json:"sortOrder"`
}

type FolderService struct {
	store *db.Store
	cache *cache.PortalCache
}

func NewFolderService(store *db.Store, portalCache *cache.PortalCache) *FolderService {
	return &FolderService{store: store, cache: portalCache}
}

func (s *FolderService) GetList(ctx context.Context, tc *models.TenantContext) ([]FolderDTO, error) {
	// Fetch counts first so no two cursors are open concurrently on SQLite (MaxOpenConns=1)
	counts, err := s.bookmarkCountsByFolder(ctx, tc.TenantID)
	if err != nil {
		return nil, err
	}

	rows, err := s.store.DB.QueryContext(ctx,
		`SELECT id, name, description, sort_order, created_at FROM folders WHERE tenant_id = ? ORDER BY sort_order ASC, name ASC`,
		tc.TenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]FolderDTO, 0)
	for rows.Next() {
		var dto FolderDTO
		var desc sql.NullString
		var createdRaw any
		if err := rows.Scan(&dto.ID, &dto.Name, &desc, &dto.SortOrder, &createdRaw); err != nil {
			return nil, err
		}
		dto.Description = db.NullStringPtr(desc)
		dto.BookmarkCount = counts[dto.ID]
		if c, ok := db.ParseTime(createdRaw); ok {
			dto.CreatedAt = c
		}
		out = append(out, dto)
	}
	return out, rows.Err()
}

func (s *FolderService) Create(ctx context.Context, req SaveFolderRequest, tc *models.TenantContext) (*FolderDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || RuneLen(name) > 80 {
		return nil, BadRequest("目录名称长度需为 1 到 80 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 255 {
		return nil, BadRequest("目录描述不能超过 255 个字符。")
	}

	var dup int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND name = ?`,
		tc.TenantID, name,
	).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, BadRequest("同一租户下已经存在同名目录。")
	}

	id := uuid.NewString()
	desc := TrimToNil(req.Description)
	now := time.Now().UTC()
	if _, err := s.store.DB.ExecContext(ctx,
		`INSERT INTO folders (id, tenant_id, name, description, sort_order, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, tc.TenantID, name, desc, req.SortOrder, s.store.TimeArg(now), s.store.TimeArg(now),
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &FolderDTO{
		ID:            id,
		Name:          name,
		Description:   desc,
		SortOrder:     req.SortOrder,
		BookmarkCount: 0,
		CreatedAt:     now,
	}, nil
}

func (s *FolderService) Update(ctx context.Context, id string, req SaveFolderRequest, tc *models.TenantContext) (*FolderDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || RuneLen(name) > 80 {
		return nil, BadRequest("目录名称长度需为 1 到 80 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 255 {
		return nil, BadRequest("目录描述不能超过 255 个字符。")
	}

	var createdRaw any
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT created_at FROM folders WHERE id = ? AND tenant_id = ? LIMIT 1`,
		id, tc.TenantID,
	).Scan(&createdRaw)
	if err == sql.ErrNoRows {
		return nil, NotFound("目录不存在。")
	}
	if err != nil {
		return nil, err
	}

	var dup int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND id <> ? AND name = ?`,
		tc.TenantID, id, name,
	).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, BadRequest("同一租户下已经存在同名目录。")
	}

	desc := TrimToNil(req.Description)
	now := time.Now().UTC()
	if _, err := s.store.DB.ExecContext(ctx,
		`UPDATE folders SET name = ?, description = ?, sort_order = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
		name, desc, req.SortOrder, s.store.TimeArg(now), id, tc.TenantID,
	); err != nil {
		return nil, err
	}

	var count int
	_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ? AND folder_id = ?`, tc.TenantID, id).Scan(&count)

	s.cache.InvalidateTenant(tc.TenantID)
	createdAt, _ := db.ParseTime(createdRaw)
	return &FolderDTO{
		ID:            id,
		Name:          name,
		Description:   desc,
		SortOrder:     req.SortOrder,
		BookmarkCount: count,
		CreatedAt:     createdAt,
	}, nil
}

func (s *FolderService) Delete(ctx context.Context, id string, tc *models.TenantContext) error {
	var exists int
	if err := s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM folders WHERE id = ? AND tenant_id = ?`, id, tc.TenantID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return NotFound("目录不存在。")
	}
	var childCount int
	if err := s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND parent_id = ?`, tc.TenantID, id).Scan(&childCount); err != nil {
		return err
	}
	if childCount > 0 {
		return BadRequest("请先删除子目录。")
	}
	var linkCount int
	if err := s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ? AND folder_id = ?`, tc.TenantID, id).Scan(&linkCount); err != nil {
		return err
	}
	if linkCount > 0 {
		return BadRequest("该目录下还有书签，请先转移或删除书签。")
	}
	if _, err := s.store.DB.ExecContext(ctx, `DELETE FROM folders WHERE id = ? AND tenant_id = ?`, id, tc.TenantID); err != nil {
		return err
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *FolderService) bookmarkCountsByFolder(ctx context.Context, tenantID string) (map[string]int, error) {
	rows, err := s.store.DB.QueryContext(ctx,
		`SELECT folder_id, COUNT(*) FROM bookmarks WHERE tenant_id = ? AND folder_id IS NOT NULL GROUP BY folder_id`,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var fid string
		var cnt int
		if err := rows.Scan(&fid, &cnt); err != nil {
			return nil, err
		}
		out[fid] = cnt
	}
	return out, rows.Err()
}
