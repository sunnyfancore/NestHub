package services

import (
	"context"
	"github.com/google/uuid"
	"log/slog"
	"nesthub/internal/db"
	"nesthub/internal/security"
	"time"
)

// RecordAudit accepts only event identifiers, account identity and nonsecret metadata.
func RecordAudit(ctx context.Context, store *db.Store, id, email, action, detail string) {
	if RuneLen(email) > 180 || !IsValidEmail(email) {
		email = ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := store.DB.ExecContext(ctx, `INSERT INTO audit_logs(id,tenant_id,actor_email,action,detail,ip,created_at) VALUES(?,NULLIF(?,''),NULLIF(?,''),?,NULLIF(?,''),NULLIF(?,''),?)`, uuid.NewString(), id, email, action, detail, security.ClientIP(ctx), store.TimeArg(time.Now().UTC()))
	if err != nil {
		slog.Error("安全审计写入失败", "action", action)
	}
}

// AuditLogs returns the newest events first.
func AuditLogs(ctx context.Context, store *db.Store, limit int) ([]map[string]any, error) {
	rows, err := store.Read().QueryContext(ctx, `SELECT id,tenant_id,actor_email,action,detail,ip,created_at FROM audit_logs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, action string
		var tenant, email, detail, ip *string
		var at any
		if err := rows.Scan(&id, &tenant, &email, &action, &detail, &ip, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "tenantId": tenant, "actorEmail": email, "action": action, "detail": detail, "ip": ip, "createdAt": db.NullTimePtr(at)})
	}
	return out, rows.Err()
}
