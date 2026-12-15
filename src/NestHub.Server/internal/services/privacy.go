package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"strconv"
	"strings"
	"time"
)

// visibleFolders 仅从非私密根节点向下展开，孤立节点及环默认隐藏。
func visibleFolders(all []models.Folder) []models.Folder {
	children := map[string][]string{}
	for _, f := range all {
		if f.IsPrivate {
			continue
		}
		p := ""
		if f.ParentID != nil {
			p = *f.ParentID
		}
		children[p] = append(children[p], f.ID)
	}
	seen := map[string]bool{}
	q := children[""]
	for len(q) > 0 {
		id := q[0]
		q = q[1:]
		if !seen[id] {
			seen[id] = true
			q = append(q, children[id]...)
		}
	}
	out := []models.Folder{}
	for _, f := range all {
		if seen[f.ID] {
			out = append(out, f)
		}
	}
	return out
}

type PrivacyInput struct{ CurrentPassword, Pin, Password string }
type privacyState struct {
	account, pin string
	version      int
}

func (s *PortalService) privacy(ctx context.Context, id string) (privacyState, error) {
	var v privacyState
	e := s.store.Read().QueryRowContext(ctx, "SELECT COALESCE(password_hash,''),COALESCE(privacy_pin_hash,''),token_version FROM tenants WHERE id=? AND is_active=1", id).Scan(&v.account, &v.pin, &v.version)
	return v, e
}

// PrivacyPin 修改独立密码时始终验证当前账号密码。
func (s *PortalService) PrivacyPin(ctx context.Context, tc *models.TenantContext, in *PrivacyInput) (any, error) {
	v, e := s.privacy(ctx, tc.TenantID)
	if e != nil {
		return nil, e
	}
	if in != nil {
		if ok, _ := security.VerifyPassword(v.account, in.CurrentPassword); !ok {
			return nil, Forbidden("账号密码错误。")
		}
		v.pin = ""
		if in.Pin != "" {
			if RuneLen(in.Pin) < 4 || RuneLen(in.Pin) > 32 {
				return nil, BadRequest("隐私密码长度应为 4 到 32 位。")
			}
			v.pin, e = security.HashPassword(in.Pin)
			if e != nil {
				return nil, e
			}
		}
		if _, e = s.store.DB.ExecContext(ctx, "UPDATE tenants SET privacy_pin_hash=NULLIF(?,'') WHERE id=? AND token_version=?", v.pin, tc.TenantID, v.version); e != nil {
			return nil, e
		}
		s.cache.InvalidateTenant(tc.TenantID)
		RecordAudit(ctx, s.store, tc.TenantID, tc.Email, "privacy_pin_changed", "")
	}
	return map[string]bool{"configured": v.pin != ""}, nil
}

// sign 将签名绑定到当前会话与 PIN 哈希，切换会话、重设 PIN 或更改账号密码均使旧令牌失效。
func (v privacyState) sign(secret, id, sessionID string, exp int64) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "privacy:%s:%s:%d:%d:%s", id, sessionID, v.version, exp, v.pin)
	return strconv.FormatInt(exp, 10) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Unlock 校验独立密码或未设置时的登录密码，并将令牌绑定到当前登录会话。
func (s *PortalService) Unlock(ctx context.Context, tc *models.TenantContext, in PrivacyInput, secret string) (any, error) {
	v, e := s.privacy(ctx, tc.TenantID)
	if e != nil {
		return nil, e
	}
	hash, password := v.pin, in.Pin
	if hash == "" {
		hash, password = v.account, in.Password
	}
	if ok, _ := security.VerifyPassword(hash, password); !ok {
		return nil, Forbidden("解锁密码错误。")
	}
	exp := time.Now().UTC().Add(30 * time.Minute).Truncate(time.Second)
	return map[string]any{"expiresAtUtc": exp, "unlockToken": v.sign(secret, tc.TenantID, tc.SessionID, exp.Unix())}, nil
}

// Unlocked 始终拒绝公开视图、API Key、跨会话和过期令牌。
func (s *PortalService) Unlocked(ctx context.Context, tc *models.TenantContext, public bool, token, secret string) bool {
	if public || tc == nil || tc.IsAPIKey || token == "" || len(token) > 128 {
		return false
	}
	raw, _, _ := strings.Cut(token, ".")
	exp, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || exp <= time.Now().Unix() {
		return false
	}
	v, e := s.privacy(ctx, tc.TenantID)
	return e == nil && tc.TokenVersion == v.version && hmac.Equal([]byte(token), []byte(v.sign(secret, tc.TenantID, tc.SessionID, exp)))
}

// PrivatePortal 仅供通过二次验证的请求直接构建，不使用共享快照。
func (s *PortalService) PrivatePortal(ctx context.Context, tc *models.TenantContext) (any, error) {
	return s.buildPortalResponse(ctx, tc.TenantID, true, true, true)
}
