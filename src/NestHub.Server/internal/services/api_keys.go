package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type APIKeys struct {
	Store    *db.Store
	updating sync.Map
}
type KeyRequest struct {
	Name, Scopes  string
	ExpiresInDays *int
}
type KeyInfo struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	KeyPrefix string     `json:"keyPrefix"`
	Scopes    string     `json:"scopes"`
	ExpiresAt *time.Time `json:"expiresAt"`
	CreatedAt time.Time  `json:"createdAt"`
}
type CreatedKey struct {
	KeyInfo
	PlainKey string `json:"plainKey"`
}
type ListedKey struct {
	KeyInfo
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func keyHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Create only returns the plaintext credential at issuance.
func (s *APIKeys) Create(ctx context.Context, tenant string, r KeyRequest) (*CreatedKey, error) {
	r.Name = strings.TrimSpace(r.Name)
	if r.Scopes == "" {
		r.Scopes = "write"
	}
	if r.Name == "" || RuneLen(r.Name) > 80 || (r.Scopes != "read" && r.Scopes != "write") {
		return nil, BadRequest("密钥名称或权限无效。")
	}
	now := time.Now().UTC()
	var expires *time.Time
	if d := r.ExpiresInDays; d != nil {
		if *d < 1 || *d > 3000000 || now.AddDate(0, 0, *d).Year() > 9999 {
			return nil, BadRequest("有效期无效。")
		}
		t := now.AddDate(0, 0, *d)
		expires = &t
	}
	var b [32]byte
	rand.Read(b[:])
	token := "nh_" + hex.EncodeToString(b[:])
	k := KeyInfo{uuid.NewString(), r.Name, token[:12], r.Scopes, expires, now}
	_, err := s.Store.DB.ExecContext(ctx, `INSERT INTO api_keys(id,tenant_id,name,key_prefix,key_hash,scopes,expires_at,created_at) VALUES(?,?,?,?,?,?,?,?)`, k.ID, tenant, k.Name, k.KeyPrefix, keyHash(token), k.Scopes, s.Store.NullableTimeArg(expires), s.Store.TimeArg(now))
	if err != nil {
		return nil, err
	}
	return &CreatedKey{k, token}, nil
}

// List excludes revoked keys and never selects hashes.
func (s *APIKeys) List(ctx context.Context, tenant string) ([]ListedKey, error) {
	rows, err := s.Store.Read().QueryContext(ctx, "SELECT id,name,key_prefix,scopes,expires_at,last_used_at,created_at FROM api_keys WHERE tenant_id=? AND revoked_at IS NULL ORDER BY created_at DESC", tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ListedKey{}
	for rows.Next() {
		var k ListedKey
		var exp, last, created any
		if err = rows.Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.Scopes, &exp, &last, &created); err != nil {
			return nil, err
		}
		k.ExpiresAt = db.NullTimePtr(exp)
		k.LastUsedAt = db.NullTimePtr(last)
		k.CreatedAt, _ = db.ParseTime(created)
		out = append(out, k)
	}
	return out, rows.Err()
}

// Revoke restricts the update to the JWT owner.
func (s *APIKeys) Revoke(ctx context.Context, tenant, id string) error {
	_, err := s.Store.DB.ExecContext(ctx, "UPDATE api_keys SET revoked_at=? WHERE tenant_id=? AND id=? AND revoked_at IS NULL", s.Store.TimeArg(time.Now().UTC()), tenant, id)
	return err
}

// Authenticate deliberately omits super admin privileges. Scan ends before any write.
func (s *APIKeys) Authenticate(ctx context.Context, token string) *models.TenantContext {
	var id string
	var exp, last any
	tc := &models.TenantContext{IsAPIKey: true}
	err := s.Store.Read().QueryRowContext(ctx, `SELECT k.id,k.tenant_id,k.scopes,k.expires_at,k.last_used_at,t.name,COALESCE(t.display_name,''),COALESCE(t.email,'')
 FROM api_keys k JOIN tenants t ON k.tenant_id=t.id WHERE k.key_hash=? AND k.revoked_at IS NULL AND t.is_active=1`, keyHash(token)).Scan(&id, &tc.TenantID, &tc.APIKeyScopes, &exp, &last, &tc.TenantName, &tc.DisplayName, &tc.Email)
	now := time.Now().UTC()
	if err != nil || (tc.APIKeyScopes != "read" && tc.APIKeyScopes != "write") {
		return nil
	}
	if expiry, ok := db.ParseTime(exp); exp != nil && (!ok || !expiry.After(now)) {
		return nil
	}
	tc.UserID = tc.TenantID
	if used, _ := db.ParseTime(last); now.Sub(used) >= time.Minute {
		if _, busy := s.updating.LoadOrStore(id, true); !busy {
			go func() {
				defer s.updating.Delete(id)
				c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_, _ = s.Store.DB.ExecContext(c, "UPDATE api_keys SET last_used_at=? WHERE id=? AND (last_used_at IS NULL OR last_used_at<?)", s.Store.TimeArg(now), id, s.Store.TimeArg(now.Add(-time.Minute)))
			}()
		}
	}
	return tc
}
