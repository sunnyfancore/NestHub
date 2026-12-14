package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"nesthub/internal/services"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) audit(r *http.Request, id, action string) {
	services.RecordAudit(r.Context(), s.store, id, GetTenantContext(r.Context()).Email, action, "")
}
func (s *Server) auditLogs(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil {
		limit = 50
	}
	v, err := services.AuditLogs(r.Context(), s.store, min(200, max(1, limit)))
	respond(w, v, err)
}
func (s *Server) factorHandler(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req struct{ Code, Password string }
		if operation == "enable" || operation == "disable" {
			if err := decodeJSON(r, &req); err != nil {
				writeError(w, err)
				return
			}
		}
		v, err := s.authSvc.TwoFactor(r.Context(), GetTenantContext(r.Context()), operation, req.Code, req.Password)
		respond(w, v, err)
	}
}

// Reject malformed targets before a replace can fall back to the operator's tenant.
func (s *Server) restore(preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tc := resolveTargetTenant(r)
		if raw := strings.TrimSpace(r.URL.Query().Get("targetTenantId")); raw != "" {
			if id, ok := services.NormalizeUUID(raw); !ok || id != tc.TenantID {
				writeError(w, services.BadRequest("目标租户无效。"))
				return
			}
		}
		var raw json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 10<<20))
		if dec.Decode(&raw) != nil || dec.Decode(new(any)) != io.EOF {
			writeError(w, services.BadRequest("备份 JSON 无效或超过 10 MB。"))
			return
		}
		req, err := services.DecodeRestore(raw, tc.TenantID, r.URL.Query().Get("sourceTenantId"), preview)
		if err != nil {
			writeError(w, err)
			return
		}
		v, err := s.adminSvc.Restore(r.Context(), tc, req, preview)
		respond(w, v, err)
	}
}

// ScheduleBackups shares the manual job lock and application data directory.
func (s *Server) ScheduleBackups(ctx context.Context) {
	s.adminSvc.ScheduleBackups(ctx, s.cfg.Updates.DataPath)
}
func (s *Server) backupConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		v, err := s.adminSvc.BackupConfig(r.Context())
		respond(w, v, err)
		return
	}
	var in services.BackupInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.adminSvc.ConfigureBackup(r.Context(), in, r.Method == "POST")
	respond(w, v, err)
}
func (s *Server) runBackup(w http.ResponseWriter, r *http.Request) {
	v, err := s.adminSvc.RunBackup(r.Context(), s.cfg.Updates.DataPath, false)
	respond(w, v, err)
}
