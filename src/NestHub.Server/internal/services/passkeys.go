package services

import (
	"context"
	"database/sql"
	"encoding/base64"
	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"strings"
	"time"
)

type Passkey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  *time.Time `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	credential string
}

// Passkeys lists metadata without publishing the credential ID or public key.
func (s *AuthService) Passkeys(ctx context.Context, id string) ([]Passkey, error) {
	list := []Passkey{}
	rows, err := s.store.Read().QueryContext(ctx, "SELECT id,name,created_at,last_used_at,credential_id FROM passkeys WHERE tenant_id=? ORDER BY created_at,id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Passkey
		var a, b any
		if err = rows.Scan(&p.ID, &p.Name, &a, &b, &p.credential); err != nil {
			return nil, err
		}
		p.CreatedAt = db.NullTimePtr(a)
		p.LastUsedAt = db.NullTimePtr(b)
		list = append(list, p)
	}
	return list, rows.Err()
}
func userHandle(id string) string { return base64.RawURLEncoding.EncodeToString([]byte(id)) }

// PasskeyOptions uses a JWT tenant for registration, nil for public login.
func (s *AuthService) PasskeyOptions(ctx context.Context, tc *models.TenantContext, email, rp, origin string) (any, error) {
	kind, id := "webauthn.get", ""
	if tc != nil {
		kind, id = "webauthn.create", tc.TenantID
	} else if email = strings.TrimSpace(email); email != "" {
		t, err := s.findTenantByEmail(ctx, strings.ToLower(email))
		if err != nil {
			return nil, err
		}
		id = "unknown"
		if t != nil && t.IsActive {
			id = t.ID
		}
	}
	creds := []map[string]string{}
	if id != "" {
		list, err := s.Passkeys(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			creds = append(creds, map[string]string{"type": "public-key", "id": p.credential})
		}
	}
	ch := s.challenges.Issue(kind, origin, id)
	if ch == "" {
		return nil, BadRequest("请稍后重试。")
	}
	if tc == nil {
		return map[string]any{"challenge": ch, "rpId": rp, "allowCredentials": creds, "userVerification": "preferred", "timeout": 60000}, nil
	}
	return map[string]any{"challenge": ch, "rp": map[string]string{"name": "NestHub", "id": rp},
		"user":               map[string]string{"id": userHandle(id), "name": tc.Email, "displayName": tc.DisplayName},
		"pubKeyCredParams":   []map[string]any{{"type": "public-key", "alg": -7}, {"type": "public-key", "alg": -257}},
		"excludeCredentials": creds, "authenticatorSelection": map[string]string{"residentKey": "preferred", "userVerification": "preferred"}, "timeout": 60000, "attestation": "none"}, nil
}

// RegisterPasskey binds the credential to the same JWT tenant that began creation.
func (s *AuthService) RegisterPasskey(ctx context.Context, tc *models.TenantContext, in security.Credential, rp, origin string) (any, error) {
	_, tenant, ok := s.challenges.Consume(in, "webauthn.create", origin)
	bad := BadRequest("通行密钥注册失败。")
	if !ok || tenant != tc.TenantID {
		return nil, bad
	}
	key, count, ok := in.Registration(rp)
	if !ok {
		return nil, bad
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Passkey"
	}
	if RuneLen(name) > 80 {
		return nil, bad
	}
	now := time.Now().UTC()
	id := uuid.NewString()
	_, err := s.store.DB.ExecContext(ctx, "INSERT INTO passkeys(id,tenant_id,name,credential_id,public_key_cbor,sign_count,created_at) VALUES(?,?,?,?,?,?,?)", id, tenant, name, in.ID, key, count, s.store.TimeArg(now))
	if err != nil {
		return nil, bad
	}
	RecordAudit(ctx, s.store, tenant, tc.Email, "passkey_registered", "")
	return Passkey{ID: id, Name: name, CreatedAt: &now}, nil
}

// DeletePasskey scopes removal to the session owner.
func (s *AuthService) DeletePasskey(ctx context.Context, tc *models.TenantContext, id string) error {
	res, err := s.store.DB.ExecContext(ctx, "DELETE FROM passkeys WHERE tenant_id=? AND id=?", tc.TenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return NotFound("通行密钥不存在。")
	}
	RecordAudit(ctx, s.store, tc.TenantID, tc.Email, "passkey_deleted", "")
	return nil
}

// PasskeyLogin verifies before opening a transaction. Compare-and-swap prevents
// concurrent assertions from rolling the counter back.
func (s *AuthService) PasskeyLogin(ctx context.Context, in security.Credential, rp, origin string) (any, error) {
	bad := Unauthorized("通行密钥验证失败。")
	client, bound, ok := s.challenges.Consume(in, "webauthn.get", origin)
	if !ok {
		return nil, bad
	}
	var id, owner, key string
	var old uint32
	err := s.store.DB.QueryRowContext(ctx, "SELECT id,tenant_id,public_key_cbor,sign_count FROM passkeys WHERE credential_id=?", in.ID).Scan(&id, &owner, &key, &old)
	if err == sql.ErrNoRows {
		return nil, bad
	}
	if err != nil {
		return nil, err
	}
	if bound != "" && bound != owner || in.Response.UserHandle != "" && in.Response.UserHandle != userHandle(owner) {
		return nil, bad
	}
	count, ok := in.Assertion(rp, key, client, old)
	if !ok {
		return nil, bad
	}
	t, err := s.findTenantByID(ctx, owner)
	if err != nil {
		return nil, err
	}
	if t == nil || !t.IsActive {
		return nil, bad
	}
	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.store.TimeArg(time.Now())
	res, err := tx.ExecContext(ctx, "UPDATE passkeys SET sign_count=?,last_used_at=? WHERE id=? AND sign_count=?", count, now, id, old)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		// MySQL can report zero changes for a counterless key used twice in a second.
		var exists int
		if count != 0 || tx.QueryRowContext(ctx, "SELECT 1 FROM passkeys WHERE id=? AND sign_count=0", id).Scan(&exists) != nil {
			return nil, bad
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE tenants SET last_login_at=?,updated_at=? WHERE id=?", now, now, owner); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	RecordAudit(ctx, s.store, owner, t.Email, "passkey_login", "")
	return s.buildAuthResponse(ctx, t, "")
}

// RenamePasskey returns the stored credential even if the name was unchanged.
func (s *AuthService) RenamePasskey(ctx context.Context, tenant, id, name string) (Passkey, error) {
	name = strings.TrimSpace(name)
	if name == "" || RuneLen(name) > 80 {
		return Passkey{}, BadRequest("名称长度应为 1 到 80 个字符。")
	}
	if _, err := s.store.DB.ExecContext(ctx, "UPDATE passkeys SET name=? WHERE tenant_id=? AND id=?", name, tenant, id); err != nil {
		return Passkey{}, err
	}
	items, err := s.Passkeys(ctx, tenant)
	if err != nil {
		return Passkey{}, err
	}
	for _, v := range items {
		if v.ID == id {
			return v, nil
		}
	}
	return Passkey{}, NotFound("通行密钥不存在。")
}
