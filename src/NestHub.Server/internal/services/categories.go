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

type SavePortalCategoryRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
	ParentID    *string `json:"parentId"`
	SortOrder   int     `json:"sortOrder"`
}

type SortRequest struct {
	OrderedIDs []string `json:"orderedIds"`
}

type CategoryService struct {
	store *db.Store
	cache *cache.PortalCache
}

func NewCategoryService(store *db.Store, portalCache *cache.PortalCache) *CategoryService {
	return &CategoryService{store: store, cache: portalCache}
}

func (s *CategoryService) validateParent(ctx context.Context, tenantID string, selfID *string, parentID *string) (*string, error) {
	if parentID == nil || strings.TrimSpace(*parentID) == "" {
		return nil, nil
	}
	pid, ok := NormalizeUUID(*parentID)
	if !ok {
		return nil, BadRequest("父级分类不存在。")
	}
	if selfID != nil && strings.EqualFold(pid, *selfID) {
		return nil, BadRequest("分类不能设置自己为父级。")
	}

	var parentParent sql.NullString
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT parent_id FROM folders WHERE id = ? AND tenant_id = ? LIMIT 1`,
		pid, tenantID,
	).Scan(&parentParent)
	if err == sql.ErrNoRows {
		return nil, BadRequest("父级分类不存在。")
	}
	if err != nil {
		return nil, err
	}
	if parentParent.Valid && strings.TrimSpace(parentParent.String) != "" {
		return nil, BadRequest("仅允许选择顶级分类作为父级。")
	}
	return &pid, nil
}

func (s *CategoryService) Create(ctx context.Context, req SavePortalCategoryRequest, tc *models.TenantContext) (*PortalCategoryDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || RuneLen(name) > 80 {
		return nil, BadRequest("分类名称长度需为 1 到 80 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 255 {
		return nil, BadRequest("分类描述不能超过 255 个字符。")
	}
	if req.Icon != nil && RuneLen(*req.Icon) > 64 {
		return nil, BadRequest("分类图标不能超过 64 个字符。")
	}

	parentID, err := s.validateParent(ctx, tc.TenantID, nil, req.ParentID)
	if err != nil {
		return nil, err
	}

	dup, err := s.hasDuplicateName(ctx, tc.TenantID, nil, parentID, name)
	if err != nil {
		return nil, err
	}
	if dup {
		return nil, BadRequest("同级分类中已存在相同名称。")
	}

	id := uuid.NewString()
	desc := TrimToNil(req.Description)
	icon := TrimToNil(req.Icon)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`INSERT INTO folders (id, tenant_id, parent_id, name, description, icon, sort_order, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, tc.TenantID, parentID, name, desc, icon, req.SortOrder, s.store.TimeArg(now), s.store.TimeArg(now),
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &PortalCategoryDTO{
		ID:          id,
		ParentID:    parentID,
		Name:        name,
		Description: desc,
		Icon:        icon,
		SortOrder:   req.SortOrder,
		Links:       []PortalLinkDTO{},
		Children:    []PortalCategoryDTO{},
	}, nil
}

func (s *CategoryService) Update(ctx context.Context, id string, req SavePortalCategoryRequest, tc *models.TenantContext) (*PortalCategoryDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || RuneLen(name) > 80 {
		return nil, BadRequest("分类名称长度需为 1 到 80 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 255 {
		return nil, BadRequest("分类描述不能超过 255 个字符。")
	}
	if req.Icon != nil && RuneLen(*req.Icon) > 64 {
		return nil, BadRequest("分类图标不能超过 64 个字符。")
	}

	var exists int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM folders WHERE id = ? AND tenant_id = ?`,
		id, tc.TenantID,
	).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, NotFound("分类不存在。")
	}

	parentID, err := s.validateParent(ctx, tc.TenantID, &id, req.ParentID)
	if err != nil {
		return nil, err
	}

	if parentID != nil {
		var childCount int
		if err := s.store.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND parent_id = ?`,
			tc.TenantID, id,
		).Scan(&childCount); err != nil {
			return nil, err
		}
		if childCount > 0 {
			return nil, BadRequest("该分类下还有子分类，不能设置父级分类。")
		}
	}

	dup, err := s.hasDuplicateName(ctx, tc.TenantID, &id, parentID, name)
	if err != nil {
		return nil, err
	}
	if dup {
		return nil, BadRequest("同级分类中已存在相同名称。")
	}

	desc := TrimToNil(req.Description)
	icon := TrimToNil(req.Icon)
	now := time.Now().UTC()

	if _, err := s.store.DB.ExecContext(ctx,
		`UPDATE folders SET name = ?, parent_id = ?, description = ?, icon = ?, sort_order = ?, updated_at = ?
		 WHERE id = ? AND tenant_id = ?`,
		name, parentID, desc, icon, req.SortOrder, s.store.TimeArg(now), id, tc.TenantID,
	); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return &PortalCategoryDTO{
		ID:          id,
		ParentID:    parentID,
		Name:        name,
		Description: desc,
		Icon:        icon,
		SortOrder:   req.SortOrder,
		Links:       []PortalLinkDTO{},
		Children:    []PortalCategoryDTO{},
	}, nil
}

func (s *CategoryService) Delete(ctx context.Context, id string, tc *models.TenantContext) error {
	var exists int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM folders WHERE id = ? AND tenant_id = ?`,
		id, tc.TenantID,
	).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return NotFound("分类不存在。")
	}

	var childCount int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND parent_id = ?`,
		tc.TenantID, id,
	).Scan(&childCount); err != nil {
		return err
	}
	if childCount > 0 {
		return BadRequest("请先删除子分类。")
	}

	var linkCount int
	if err := s.store.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bookmarks WHERE tenant_id = ? AND folder_id = ?`,
		tc.TenantID, id,
	).Scan(&linkCount); err != nil {
		return err
	}
	if linkCount > 0 {
		return BadRequest("请先删除或迁移该分类下的链接。")
	}

	if _, err := s.store.DB.ExecContext(ctx,
		`DELETE FROM folders WHERE id = ? AND tenant_id = ?`,
		id, tc.TenantID,
	); err != nil {
		return err
	}

	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *CategoryService) UpdateOrder(ctx context.Context, orderedIDs []string, tc *models.TenantContext) error {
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
		`SELECT id, parent_id FROM folders WHERE tenant_id = ? AND id IN (`+placeholders+`)`,
		args...,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	found := 0
	parents := make(map[string]struct{})
	for rows.Next() {
		var id string
		var pid sql.NullString
		if err := rows.Scan(&id, &pid); err != nil {
			return err
		}
		found++
		parents[pid.String] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found != len(ids) {
		return BadRequest("存在无效的分类排序数据。")
	}
	if len(parents) > 1 {
		return BadRequest("只能对同级分类进行排序。")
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
			`UPDATE folders SET sort_order = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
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

func (s *CategoryService) hasDuplicateName(ctx context.Context, tenantID string, excludeID, parentID *string, name string) (bool, error) {
	var query string
	var args []any
	if parentID == nil {
		query = `SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND parent_id IS NULL AND name = ?`
		args = []any{tenantID, name}
	} else {
		query = `SELECT COUNT(*) FROM folders WHERE tenant_id = ? AND parent_id = ? AND name = ?`
		args = []any{tenantID, *parentID, name}
	}
	if excludeID != nil {
		query += ` AND id <> ?`
		args = append(args, *excludeID)
	}
	var count int
	if err := s.store.DB.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func dedupStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
