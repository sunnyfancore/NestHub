package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

type ProfileUserDTO struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type ProfileTenantDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ProfileResponse struct {
	IsSuperAdmin bool              `json:"isSuperAdmin"`
	User         ProfileUserDTO    `json:"user"`
	Tenant       *ProfileTenantDTO `json:"tenant"`
}

type AuthResponse struct {
	Token        string            `json:"token"`
	ExpiresAtUtc time.Time         `json:"expiresAtUtc"`
	IsSuperAdmin bool              `json:"isSuperAdmin"`
	User         ProfileUserDTO    `json:"user"`
	Tenant       *ProfileTenantDTO `json:"tenant"`
}

type LoginRequest struct {
	TotpCode string `json:"totpCode,omitempty"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type ForgotPasswordRequest struct {
	Email string `json:"email"`
}

type ConfirmResetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

type AuthService struct {
	challenges security.Challenges
	store      *db.Store
	jwt        *security.JWTService
	email      *EmailService
	sessions   *cache.SessionCache
}

func NewAuthService(store *db.Store, jwtSvc *security.JWTService, emailSvc *EmailService, sessions *cache.SessionCache) *AuthService {
	return &AuthService{
		store:    store,
		jwt:      jwtSvc,
		email:    emailSvc,
		sessions: sessions,
	}
}

// Login returns a nil response without error only for the second-factor challenge.
func (s *AuthService) Login(ctx context.Context, req LoginRequest) (response *AuthResponse, err error) {
	defer func() {
		if response == nil {
			if err == nil {
				return
			}
			RecordAudit(ctx, s.store, "", strings.TrimSpace(req.Email), "login_failed", "")
			security.Audit(ctx, "login_failed")
			return
		}
		RecordAudit(ctx, s.store, response.Tenant.ID, response.User.Email, "login_success", "")
		security.Audit(ctx, "login_success", slog.String("tenant_id", response.Tenant.ID))
	}()
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !IsValidEmail(email) {
		return nil, BadRequest("邮箱格式不正确。")
	}
	if RuneLen(req.Password) < 6 || RuneLen(req.Password) > 100 {
		return nil, BadRequest("邮箱或密码错误。")
	}

	tenant, err := s.findTenantByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if tenant == nil || tenant.PasswordHash == "" {
		return nil, BadRequest("邮箱或密码错误。")
	}
	if !tenant.IsActive {
		return nil, BadRequest("该账号已被禁用，请联系管理员。")
	}

	ok, needsRehash := security.VerifyPassword(tenant.PasswordHash, req.Password)
	if !ok {
		return nil, BadRequest("邮箱或密码错误。")
	}

	f, err := s.factor(ctx, tenant.ID)
	if err != nil {
		return nil, err
	}
	if f.enabled {
		if strings.TrimSpace(req.TotpCode) == "" {
			return nil, nil
		}
		if err = s.verifyFactor(ctx, tenant.ID, f, req.TotpCode, false); err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC()
	if needsRehash {
		if upgraded, hashErr := security.HashPassword(req.Password); hashErr == nil {
			_, _ = s.store.DB.ExecContext(ctx,
				`UPDATE tenants SET password_hash = ?, last_login_at = ?, updated_at = ? WHERE id = ?`,
				upgraded, s.store.TimeArg(now), s.store.TimeArg(now), tenant.ID,
			)
		}
	} else {
		_, _ = s.store.DB.ExecContext(ctx,
			`UPDATE tenants SET last_login_at = ?, updated_at = ? WHERE id = ?`,
			s.store.TimeArg(now), s.store.TimeArg(now), tenant.ID,
		)
	}

	return s.buildAuthResponse(ctx, tenant, "")
}

func (s *AuthService) RenewToken(ctx context.Context, tc *models.TenantContext) (*AuthResponse, error) {
	if tc == nil {
		return nil, Unauthorized("未登录。")
	}
	tenant, err := s.findTenantByID(ctx, tc.UserID)
	if err != nil {
		return nil, err
	}
	if tenant == nil || !tenant.IsActive || tenant.TokenVersion != tc.TokenVersion {
		return nil, BadRequest("会话已失效，请重新登录。")
	}
	return s.buildAuthResponse(ctx, tenant, tc.SessionID)
}

func (s *AuthService) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) error {
	if strings.TrimSpace(currentPassword) == "" {
		return BadRequest("请输入当前密码。")
	}
	if RuneLen(newPassword) < 6 || RuneLen(newPassword) > 100 {
		return BadRequest("密码长度需为 6 到 100 个字符。")
	}

	tenant, err := s.findTenantByID(ctx, userID)
	if err != nil {
		return err
	}
	if tenant == nil || !tenant.IsActive {
		return BadRequest("账号不存在或已禁用。")
	}
	ok, _ := security.VerifyPassword(tenant.PasswordHash, currentPassword)
	if !ok {
		return BadRequest("当前密码不正确。")
	}

	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	res, err := changeTokenVersion(ctx, s.store, tenant.ID,
		`UPDATE tenants SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ? AND is_active = 1 AND token_version = ?`,
		hash, s.store.TimeArg(now), tenant.ID, tenant.TokenVersion,
	)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff != 1 {
		return BadRequest("账号状态已变更，请重试。")
	}
	s.sessions.Invalidate(tenant.ID)
	RecordAudit(ctx, s.store, tenant.ID, tenant.Email, "password_changed", "")
	security.Audit(ctx, "password_changed", slog.String("tenant_id", tenant.ID))
	return nil
}

func (s *AuthService) RequestPasswordReset(ctx context.Context, email, resetBaseURL string) error {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if !IsValidEmail(normalized) {
		return BadRequest("邮箱格式不正确。")
	}

	configured, err := s.email.IsConfigured(ctx)
	if err != nil {
		return err
	}
	if !configured {
		return BadRequest("邮件服务未配置，请联系管理员重置密码。")
	}

	tenant, err := s.findTenantByEmail(ctx, normalized)
	if err != nil {
		return err
	}
	if tenant == nil || !tenant.IsActive {
		// Prevent email enumeration
		return nil
	}

	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return err
	}
	rawToken := strings.ToUpper(hex.EncodeToString(rawBytes))
	digest := sha256HexUpper(rawToken)
	now := time.Now().UTC()
	expiresAt := now.Add(30 * time.Minute)

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE password_reset_tokens SET is_used = 1 WHERE user_id = ? AND is_used = 0`,
		tenant.ID,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO password_reset_tokens (id, user_id, token, expires_at, is_used, created_at) VALUES (?, ?, ?, ?, 0, ?)`,
		uuid.NewString(), tenant.ID, digest, s.store.TimeArg(expiresAt), s.store.TimeArg(now),
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	return s.email.SendPasswordResetEmail(ctx, tenant.Email, rawToken, resetBaseURL)
}

func (s *AuthService) ConfirmPasswordReset(ctx context.Context, token, newPassword string) error {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return BadRequest("重置链接无效或已过期。")
	}
	if RuneLen(newPassword) < 6 || RuneLen(newPassword) > 100 {
		return BadRequest("密码长度需为 6 到 100 个字符。")
	}

	digest := sha256HexUpper(trimmed)
	now := time.Now().UTC()

	var tokenID, userID string
	var expiresRaw any
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT id, user_id, expires_at FROM password_reset_tokens WHERE token = ? AND is_used = 0 LIMIT 1`,
		digest,
	).Scan(&tokenID, &userID, &expiresRaw)
	if err == sql.ErrNoRows {
		return BadRequest("重置链接无效或已过期。")
	}
	if err != nil {
		return err
	}
	expiresAt, ok := db.ParseTime(expiresRaw)
	if !ok || !expiresAt.After(now) {
		return BadRequest("重置链接无效或已过期。")
	}

	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}

	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Atomically claim the token (guards against concurrent consumption)
	claimRes, err := tx.ExecContext(ctx,
		`UPDATE password_reset_tokens SET is_used = 1 WHERE id = ? AND is_used = 0`,
		tokenID,
	)
	if err != nil {
		return err
	}
	claimed, _ := claimRes.RowsAffected()
	if claimed != 1 {
		return BadRequest("重置链接无效或已过期。")
	}

	// Mark any remaining tokens for this user used
	if _, err := tx.ExecContext(ctx,
		`UPDATE password_reset_tokens SET is_used = 1 WHERE user_id = ? AND is_used = 0`,
		userID,
	); err != nil {
		return err
	}

	updRes, err := tx.ExecContext(ctx,
		`UPDATE tenants SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ? AND is_active = 1`,
		hash, s.store.TimeArg(now), userID,
	)
	if err != nil {
		return err
	}
	aff, _ := updRes.RowsAffected()
	if aff != 1 {
		return BadRequest("账号不存在或已禁用。")
	}

	if err := revokeDevices(ctx, tx, s.store, userID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.sessions.Invalidate(userID)
	RecordAudit(ctx, s.store, userID, "", "password_reset", "")
	security.Audit(ctx, "password_reset", slog.String("tenant_id", userID))
	return nil
}

func (s *AuthService) buildAuthResponse(ctx context.Context, tenant *models.Tenant, sid string) (*AuthResponse, error) {
	renew := sid != ""
	if !renew {
		sid = uuid.NewString()
	}
	token, expiresAt, err := s.jwt.CreateToken(tenant, sid)
	if err != nil {
		return nil, err
	}
	now := s.store.TimeArg(time.Now())
	if renew {
		_, err = s.store.DB.ExecContext(ctx, "UPDATE user_sessions SET last_seen_at=?,expires_at=? WHERE tenant_id=? AND id=? AND revoked_at IS NULL AND expires_at>?", now, s.store.TimeArg(expiresAt), tenant.ID, sid, now)
		if err == nil {
			var found int
			err = s.store.DB.QueryRowContext(ctx, "SELECT 1 FROM user_sessions WHERE tenant_id=? AND id=? AND revoked_at IS NULL AND expires_at>?", tenant.ID, sid, now).Scan(&found)
			if err == sql.ErrNoRows {
				return nil, Unauthorized("会话已失效。")
			}
		}
		s.sessions.Invalidate(tenant.ID)
	} else {
		ua, _ := ctx.Value(agentKey{}).(string)
		var result sql.Result
		result, err = s.store.DB.ExecContext(ctx, `INSERT INTO user_sessions(id,tenant_id,user_agent,ip,created_at,last_seen_at,expires_at)
 SELECT ?,id,?,?,?,?,? FROM tenants WHERE id=? AND token_version=? AND is_active=1`, sid, ua, security.ClientIP(ctx), now, now, s.store.TimeArg(expiresAt), tenant.ID, tenant.TokenVersion)
		if err == nil {
			if n, e := result.RowsAffected(); e != nil {
				return nil, e
			} else if n != 1 {
				return nil, Unauthorized("账号状态已变更。")
			}
			notifyAsync(s.store, "login", tenant.ID, sid, security.ClientIP(ctx), ua)
		}
	}
	if err != nil {
		return nil, err
	}
	displayName := strings.TrimSpace(tenant.DisplayName)
	if displayName == "" {
		displayName = tenant.Name
	}
	return &AuthResponse{
		Token:        token,
		ExpiresAtUtc: expiresAt,
		IsSuperAdmin: tenant.IsSuperAdmin,
		User: ProfileUserDTO{
			ID:          tenant.ID,
			Email:       tenant.Email,
			DisplayName: displayName,
		},
		Tenant: &ProfileTenantDTO{
			ID:   tenant.ID,
			Name: tenant.Name,
		},
	}, nil
}

func (s *AuthService) findTenantByEmail(ctx context.Context, email string) (*models.Tenant, error) {
	row := s.store.Read().QueryRowContext(ctx,
		`SELECT id, name, email, display_name, password_hash, token_version, last_login_at, is_active, is_super_admin, created_at, updated_at
		 FROM tenants WHERE LOWER(email) = ? LIMIT 1`,
		email,
	)
	return scanTenantRow(row)
}

func (s *AuthService) findTenantByID(ctx context.Context, id string) (*models.Tenant, error) {
	row := s.store.Read().QueryRowContext(ctx,
		`SELECT id, name, email, display_name, password_hash, token_version, last_login_at, is_active, is_super_admin, created_at, updated_at
		 FROM tenants WHERE id = ? LIMIT 1`,
		id,
	)
	return scanTenantRow(row)
}

func scanTenantRow(row *sql.Row) (*models.Tenant, error) {
	var t models.Tenant
	var email, displayName, passwordHash sql.NullString
	var lastLoginRaw, createdRaw, updatedRaw any
	var isActiveRaw, isSuperRaw any
	err := row.Scan(
		&t.ID, &t.Name, &email, &displayName, &passwordHash,
		&t.TokenVersion, &lastLoginRaw, &isActiveRaw, &isSuperRaw,
		&createdRaw, &updatedRaw,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.Email = email.String
	t.DisplayName = displayName.String
	t.PasswordHash = passwordHash.String
	t.LastLoginAt = db.NullTimePtr(lastLoginRaw)
	t.IsActive = db.ScanBool(isActiveRaw)
	t.IsSuperAdmin = db.ScanBool(isSuperRaw)
	if c, ok := db.ParseTime(createdRaw); ok {
		t.CreatedAt = c
	}
	if u, ok := db.ParseTime(updatedRaw); ok {
		t.UpdatedAt = u
	}
	return &t, nil
}

func sha256HexUpper(input string) string {
	sum := sha256.Sum256([]byte(input))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

type agentKey struct{}

// WithUserAgent attaches bounded device metadata to login requests.
func WithUserAgent(ctx context.Context, ua string) context.Context {
	runes := []rune(ua)
	return context.WithValue(ctx, agentKey{}, string(runes[:min(len(runes), 255)]))
}

// Keep the device inventory consistent with global JWT invalidation.
func revokeDevices(ctx context.Context, tx *sql.Tx, store *db.Store, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE user_sessions SET revoked_at=? WHERE tenant_id=? AND revoked_at IS NULL", store.TimeArg(time.Now()), id)
	return err
}

// Apply a conditional token version increment and revoke sessions atomically.
func changeTokenVersion(ctx context.Context, store *db.Store, id, query string, args ...any) (sql.Result, error) {
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 1 {
		if err = revokeDevices(ctx, tx, store, id); err != nil {
			return nil, err
		}
	}
	return res, tx.Commit()
}
