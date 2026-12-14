package httpapi

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"nesthub/internal/services"
)

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	tenant := GetTenantContext(r.Context()).TenantID
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case "GET":
		v, err := s.keys.List(r.Context(), tenant)
		respond(w, v, err)
	case "POST":
		var req services.KeyRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		v, err := s.keys.Create(r.Context(), tenant, req)
		if err == nil {
			s.audit(r, tenant, "api_key_created")
		}
		respond(w, v, err)
	case "DELETE":
		if err := s.keys.Revoke(r.Context(), tenant, chi.URLParam(r, "id")); err != nil {
			writeError(w, err)
			return
		}
		s.audit(r, tenant, "api_key_revoked")
		w.WriteHeader(204)
	}
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	var req struct{ URL string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.iconSvc.FetchMeta(r.Context(), req.URL)
	respond(w, v, err)
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req struct{ LinkIDs []string }
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	v, err := s.adminSvc.HealthCheck(r.Context(), resolveTargetTenant(r).TenantID, req.LinkIDs)
	respond(w, v, err)
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var req services.BatchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.adminSvc.Batch(r.Context(), resolveTargetTenant(r).TenantID, req, nil)
	respond(w, map[string]int{"affected": n}, err)
}

func (s *Server) handleDuplicates(w http.ResponseWriter, r *http.Request) {
	v, err := s.adminSvc.Duplicates(r.Context(), resolveTargetTenant(r))
	respond(w, v, err)
}

func (s *Server) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req services.MergeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.adminSvc.Batch(r.Context(), resolveTargetTenant(r).TenantID, services.BatchRequest{}, &req)
	respond(w, map[string]int{"removed": n}, err)
}

// Ignore client filenames and MIME types. Reserve space for multipart headers.
func (s *Server) handleIconUpload(w http.ResponseWriter, r *http.Request) {
	const limit = 2 << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(64<<10))
	f, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, services.BadRequest("请选择不超过 2 MB 的图标。"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		writeError(w, services.BadRequest("图标读取失败或超过 2 MB。"))
		return
	}
	ext := services.DetectImageFormat(data)
	if ext == "" {
		if !services.IsSafeSVG(data) {
			writeError(w, services.BadRequest("不支持的图标格式。"))
			return
		}
		ext = "svg"
	}
	name := resolveTargetTenant(r).TenantID + "." + uuid.NewString() + "." + ext
	dir := filepath.Join(s.uploadDir, "icons")
	if err = os.MkdirAll(dir, 0755); err == nil {
		err = os.WriteFile(filepath.Join(dir, name), data, 0644)
	}
	respond(w, map[string]string{"iconUrl": "/uploads/icons/" + name}, err)
}
