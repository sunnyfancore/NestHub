package services

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

type AdminTenantDTO struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	DisplayName  *string   `json:"displayName"`
	Email        *string   `json:"email"`
	IsActive     bool      `json:"isActive"`
	IsSuperAdmin bool      `json:"isSuperAdmin"`
	CreatedAt    time.Time `json:"createdAt"`
	LinkCount    int       `json:"linkCount"`
}

type CreateTenantRequest struct {
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	DisplayName *string `json:"displayName"`
	Password    string  `json:"password"`
}

type UpdateTenantRequest struct {
	Name        string  `json:"name"`
	DisplayName *string `json:"displayName"`
}

type ResetTenantPasswordRequest struct {
	NewPassword string `json:"newPassword"`
}

type SuperAdminService struct {
	store    *db.Store
	cache    *cache.PortalCache
	sessions *cache.SessionCache
}

func NewSuperAdminService(store *db.Store, portalCache *cache.PortalCache, sessions *cache.SessionCache) *SuperAdminService {
	return &SuperAdminService{store: store, cache: portalCache, sessions: sessions}
}

func (s *SuperAdminService) GetTenants(ctx context.Context) ([]AdminTenantDTO, error) {
	// DB-grouped bookmark counts per tenant (must complete & close cursor before opening next query on SQLite)
	countRows, err := s.store.Read().QueryContext(ctx, `SELECT tenant_id, COUNT(*) FROM bookmarks WHERE deleted_at IS NULL GROUP BY tenant_id`)
	if err != nil {
		return nil, err
	}
	linkCounts := make(map[string]int)
	for countRows.Next() {
		var tid string
		var cnt int
		if err := countRows.Scan(&tid, &cnt); err != nil {
			_ = countRows.Close()
			return nil, err
		}
		linkCounts[tid] = cnt
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, err
	}
	_ = countRows.Close()

	rows, err := s.store.Read().QueryContext(ctx,
		`SELECT id, name, display_name, email, is_active, is_super_admin, created_at
		 FROM tenants WHERE id <> ? ORDER BY created_at ASC`,
		models.PublicTenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AdminTenantDTO, 0)
	for rows.Next() {
		var dto AdminTenantDTO
		var dn, email sql.NullString
		var isActiveRaw, isSuperRaw, createdRaw any
		if err := rows.Scan(&dto.ID, &dto.Name, &dn, &email, &isActiveRaw, &isSuperRaw, &createdRaw); err != nil {
			return nil, err
		}
		dto.DisplayName = db.NullStringPtr(dn)
		dto.Email = db.NullStringPtr(email)
		dto.IsActive = db.ScanBool(isActiveRaw)
		dto.IsSuperAdmin = db.ScanBool(isSuperRaw)
		if c, ok := db.ParseTime(createdRaw); ok {
			dto.CreatedAt = c
		}
		dto.LinkCount = linkCounts[dto.ID]
		out = append(out, dto)
	}
	return out, rows.Err()
}

func (s *SuperAdminService) CreateTenant(ctx context.Context, req CreateTenantRequest) (*AdminTenantDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, BadRequest("租户名称不能为空。")
	}
	if RuneLen(name) > 120 {
		return nil, BadRequest("租户名称不能超过 120 个字符。")
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		return nil, BadRequest("邮箱不能为空。")
	}
	if !IsValidEmail(email) || RuneLen(email) > 200 {
		return nil, BadRequest("邮箱格式不正确。")
	}
	if req.Password == "" {
		return nil, BadRequest("密码不能为空。")
	}
	if RuneLen(req.Password) < 6 || RuneLen(req.Password) > 100 {
		return nil, BadRequest("密码长度需为 6 到 100 个字符。")
	}
	if req.DisplayName != nil && RuneLen(*req.DisplayName) > 120 {
		return nil, BadRequest("显示名称不能超过 120 个字符。")
	}

	var dup int
	if err := s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE LOWER(email) = ?`, email).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, BadRequest("该邮箱已被使用。")
	}

	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	displayName := name
	if req.DisplayName != nil && strings.TrimSpace(*req.DisplayName) != "" {
		displayName = strings.TrimSpace(*req.DisplayName)
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	nowArg := s.store.TimeArg(now)

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tenants (id, name, email, display_name, password_hash, token_version, is_active, is_super_admin, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, 1, 0, ?, ?)`,
		id, name, email, displayName, hash, nowArg, nowArg,
	); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO site_settings (id, tenant_id, title, subtitle, logo_text, theme_name, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), id, name, "为团队与设备准备的一站式导航门户。", FirstRuneUpper(name), "default2", nowArg, nowArg,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	s.cache.InvalidateTenant(id)
	return &AdminTenantDTO{
		ID:           id,
		Name:         name,
		DisplayName:  &displayName,
		Email:        &email,
		IsActive:     true,
		IsSuperAdmin: false,
		CreatedAt:    now,
		LinkCount:    0,
	}, nil
}

func (s *SuperAdminService) ToggleTenantActive(ctx context.Context, tenantID string) error {
	var isActiveRaw, isSuperRaw any
	err := s.store.Read().QueryRowContext(ctx,
		`SELECT is_active, is_super_admin FROM tenants WHERE id = ? LIMIT 1`,
		tenantID,
	).Scan(&isActiveRaw, &isSuperRaw)
	if err == sql.ErrNoRows {
		return BadRequest("租户不存在。")
	}
	if err != nil {
		return err
	}
	if db.ScanBool(isSuperRaw) {
		return BadRequest("不能禁用超级管理员。")
	}

	currentlyActive := db.ScanBool(isActiveRaw)
	nowArg := s.store.TimeArg(time.Now().UTC())
	var res sql.Result
	if currentlyActive {
		// Deactivating: increment token_version so re-enabling cannot revive old JWTs
		res, err = changeTokenVersion(ctx, s.store, tenantID,
			`UPDATE tenants SET is_active = 0, token_version = token_version + 1, updated_at = ?
			 WHERE id = ? AND is_super_admin = 0 AND is_active = 1`,
			nowArg, tenantID,
		)
	} else {
		res, err = s.store.DB.ExecContext(ctx,
			`UPDATE tenants SET is_active = 1, updated_at = ?
			 WHERE id = ? AND is_super_admin = 0 AND is_active = 0`,
			nowArg, tenantID,
		)
	}
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff != 1 {
		return BadRequest("租户状态已变更，请刷新。")
	}

	security.Audit(ctx, "tenant_active_changed", slog.String("tenant_id", tenantID), slog.Bool("active", !currentlyActive))
	s.sessions.Invalidate(tenantID)
	s.cache.InvalidateTenant(tenantID)
	return nil
}

func (s *SuperAdminService) ResetPassword(ctx context.Context, tenantID, newPassword string) error {
	if newPassword == "" {
		return BadRequest("新密码不能为空。")
	}
	if RuneLen(newPassword) < 6 || RuneLen(newPassword) > 100 {
		return BadRequest("密码长度需为 6 到 100 个字符。")
	}

	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}

	res, err := changeTokenVersion(ctx, s.store, tenantID,
		`UPDATE tenants SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ?`,
		hash, s.store.TimeArg(time.Now().UTC()), tenantID,
	)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff != 1 {
		return BadRequest("租户不存在。")
	}

	security.Audit(ctx, "tenant_password_reset", slog.String("tenant_id", tenantID))
	s.sessions.Invalidate(tenantID)
	return nil
}

func (s *SuperAdminService) UpdateTenant(ctx context.Context, tenantID, name string, displayName *string) error {
	title := strings.TrimSpace(name)
	if title == "" {
		return BadRequest("租户名称不能为空。")
	}
	var exists int
	if err := s.store.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE id = ?`, tenantID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return BadRequest("租户不存在。")
	}

	dn := TrimToNil(displayName)
	nowArg := s.store.TimeArg(time.Now().UTC())

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE tenants SET name = ?, display_name = ?, updated_at = ? WHERE id = ?`,
		title, dn, nowArg, tenantID,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE site_settings SET title = ?, updated_at = ? WHERE tenant_id = ?`,
		title, nowArg, tenantID,
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	s.cache.InvalidateTenant(tenantID)
	return nil
}
