package httpapi

import (
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"io"
	"nesthub/internal/services"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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
		if operation == "regenerate" || operation == "enable" || operation == "disable" {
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
		req, err := s.restoreInput(w, r, tc.TenantID, preview)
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

type backupFile struct {
	Name     string    `json:"fileName"`
	Size     int64     `json:"sizeBytes"`
	Modified time.Time `json:"modifiedAt"`
	relative string
}

// Only use names from a directory scan. Automatic backups take precedence.
func (s *Server) localFiles() ([]backupFile, error) {
	out := []backupFile{}
	root, e := os.Lstat(filepath.Join(s.cfg.Updates.DataPath, "backups"))
	if os.IsNotExist(e) {
		return out, nil
	}
	if e != nil {
		return nil, e
	}
	if !root.IsDir() {
		return out, nil
	}
	seen := map[string]bool{}
	for _, dir := range []string{"auto", "."} {
		path := filepath.Join(s.cfg.Updates.DataPath, "backups", dir)
		info, e := os.Lstat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if !info.IsDir() {
			continue
		}
		entries, e := os.ReadDir(path)
		if e != nil {
			return nil, e
		}
		for _, entry := range entries {
			name := entry.Name()
			if seen[name] || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
				continue
			}
			stat, e := entry.Info()
			if e != nil || !stat.Mode().IsRegular() {
				continue
			}
			seen[name] = true
			out = append(out, backupFile{name, stat.Size(), stat.ModTime().UTC(), filepath.Join(dir, name)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}
func (s *Server) backupFiles(w http.ResponseWriter, r *http.Request) {
	files, e := s.localFiles()
	respond(w, files, e)
}

// Keep upload limits separate from bounded reads confined to the backup root.
func (s *Server) restoreInput(w http.ResponseWriter, r *http.Request, id string, preview bool) (services.RestoreRequest, error) {
	var req services.RestoreRequest
	source := r.URL.Query().Get("sourceTenantId")
	name := chi.URLParam(r, "name")
	if name == "" {
		var raw json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 10<<20))
		if dec.Decode(&raw) != nil || dec.Decode(new(any)) != io.EOF {
			return req, services.BadRequest("备份 JSON 无效或超过 10 MB。")
		}
		return services.DecodeRestore(raw, id, source, preview)
	}
	if !preview {
		if e := decodeJSON(r, &req); e != nil {
			return req, e
		}
		source = req.SourceTenantID
	}
	files, e := s.localFiles()
	if e != nil {
		return req, e
	}
	for _, file := range files {
		if file.Name != name {
			continue
		}
		const limit = 64 << 20
		root, e := os.OpenRoot(filepath.Join(s.cfg.Updates.DataPath, "backups"))
		if e != nil {
			return req, e
		}
		defer root.Close()
		f, e := root.Open(file.relative)
		if e != nil {
			return req, e
		}
		defer f.Close()
		stat, e := f.Stat()
		if e != nil || !stat.Mode().IsRegular() || stat.Size() > limit {
			return req, services.BadRequest("备份文件无效或超过 64 MiB。")
		}
		raw, e := io.ReadAll(io.LimitReader(f, limit+1))
		if e != nil || len(raw) > limit {
			return req, services.BadRequest("读取备份失败或超过 64 MiB。")
		}
		result, e := services.DecodeRestore(raw, id, source, true)
		result.Mode = req.Mode
		result.RestoreSite = req.RestoreSite
		result.RestoreWidgets = req.RestoreWidgets
		result.ShareStrategy = req.ShareStrategy
		return result, e
	}
	return req, services.NotFound("备份文件不存在。")
}
