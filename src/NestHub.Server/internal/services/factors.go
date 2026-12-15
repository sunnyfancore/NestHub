package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"net/url"
	"strings"
	"time"
)

type factor struct {
	enabled     bool
	secret, raw string
	hashes      []string
}

func (s *AuthService) factor(ctx context.Context, id string) (factor, error) {
	var f factor
	err := s.store.Read().QueryRowContext(ctx, `SELECT totp_enabled,COALESCE(totp_secret,''),COALESCE(totp_recovery_hashes,'') FROM tenants WHERE id=?`, id).Scan(&f.enabled, &f.secret, &f.raw)
	if err == nil && f.raw != "" {
		err = json.Unmarshal([]byte(f.raw), &f.hashes)
	}
	return f, err
}

func factorError() error { return BadRequest("两步验证码无效。") }

func requireChange(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return factorError()
	}
	return nil
}

// Compare the original hash array on write so concurrent logins cannot reuse a code.
func (s *AuthService) verifyFactor(ctx context.Context, id string, f factor, code string, disable bool) error {
	if !f.enabled {
		return factorError()
	}
	code = strings.TrimSpace(code)
	valid := security.VerifyTOTP(f.secret, code, time.Now())
	if !valid {
		raw := strings.ToUpper(strings.ReplaceAll(code, "-", ""))
		if len(raw) != 8 {
			return factorError()
		}
		for i, h := range f.hashes {
			if sha256HexUpper(raw) == h {
				f.hashes = append(f.hashes[:i], f.hashes[i+1:]...)
				valid = true
				break
			}
		}
		if !valid {
			return factorError()
		}
	} else if !disable {
		return nil
	}
	if disable {
		return requireChange(s.store.DB.ExecContext(ctx, `UPDATE tenants SET totp_enabled=0,totp_secret=NULL,totp_recovery_hashes=NULL WHERE id=? AND totp_enabled=1 AND totp_secret=? AND totp_recovery_hashes=?`, id, f.secret, f.raw))
	}
	data, _ := json.Marshal(f.hashes)
	return requireChange(s.store.DB.ExecContext(ctx, `UPDATE tenants SET totp_recovery_hashes=? WHERE id=? AND totp_enabled=1 AND totp_secret=? AND totp_recovery_hashes=?`, string(data), id, f.secret, f.raw))
}

// TwoFactor manages the authenticated account's pending secret and active factor.
func (s *AuthService) TwoFactor(ctx context.Context, tc *models.TenantContext, operation, code, password string) (any, error) {
	id := tc.UserID
	f, err := s.factor(ctx, id)
	if err != nil {
		return nil, err
	}
	switch operation {
	case "status":
		return map[string]any{"enabled": f.enabled, "recoveryCodesRemaining": len(f.hashes)}, nil
	case "setup":
		if f.enabled {
			return nil, BadRequest("两步验证已开启。")
		}
		secret := security.RandomBase32(20)
		err = requireChange(s.store.DB.ExecContext(ctx, `UPDATE tenants SET totp_secret=? WHERE id=? AND totp_enabled=0`, secret, id))
		return map[string]string{"secret": secret, "otpauthUrl": "otpauth://totp/NestHub:" + url.PathEscape(tc.Email) + "?secret=" + secret + "&issuer=NestHub"}, err
	case "enable", "regenerate":
		reset := operation == "regenerate"
		if f.enabled != reset || !security.VerifyTOTP(f.secret, code, time.Now()) {
			return nil, factorError()
		}
		if reset {
			tenant, e := s.findTenantByID(ctx, id)
			if e != nil {
				return nil, e
			}
			if tenant == nil {
				return nil, factorError()
			}
			if ok, _ := security.VerifyPassword(tenant.PasswordHash, password); !ok {
				return nil, BadRequest("密码错误。")
			}
		}
		codes, hashes := make([]string, 8), make([]string, 8)
		for i := range codes {
			raw := security.RandomBase32(5)
			codes[i] = raw[:4] + "-" + raw[4:]
			hashes[i] = sha256HexUpper(raw)
		}
		data, _ := json.Marshal(hashes)
		event := "2fa_enabled"
		if reset {
			event = "2fa_recovery_regenerated"
			err = requireChange(s.store.DB.ExecContext(ctx, `UPDATE tenants SET totp_recovery_hashes=? WHERE id=? AND totp_enabled=1 AND totp_secret=? AND totp_recovery_hashes=? AND token_version=?`, string(data), id, f.secret, f.raw, tc.TokenVersion))
		} else {
			err = requireChange(s.store.DB.ExecContext(ctx, `UPDATE tenants SET totp_enabled=1,totp_recovery_hashes=? WHERE id=? AND totp_enabled=0 AND totp_secret=?`, string(data), id, f.secret))
		}
		if err != nil {
			return nil, err
		}
		RecordAudit(ctx, s.store, id, tc.Email, event, "")
		return map[string]any{"recoveryCodes": codes}, nil
	case "disable":
		tenant, err := s.findTenantByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if tenant == nil {
			return nil, factorError()
		}
		if ok, _ := security.VerifyPassword(tenant.PasswordHash, password); !ok {
			return nil, BadRequest("密码错误。")
		}
		if err = s.verifyFactor(ctx, id, f, code, true); err != nil {
			return nil, err
		}
		RecordAudit(ctx, s.store, id, tc.Email, "2fa_disabled", "")
		return map[string]string{"message": "已关闭两步验证。"}, nil
	}
	return nil, factorError()
}
