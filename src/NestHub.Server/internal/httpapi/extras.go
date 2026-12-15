package httpapi

import (
	"context"
	"log"
	"nesthub/internal/services"
	"net/http"
	"time"
)

// ScheduleHealth runs hourly after an initial warmup interval until shutdown so
// container restarts do not immediately trigger outbound probes or mutate check_status.
func (s *Server) ScheduleHealth(ctx context.Context) {
	hours := s.cfg.App.HealthCheckIntervalHours
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
		if err := s.adminSvc.ExpireTrash(ctx); err != nil && ctx.Err() == nil {
			log.Print("回收站清理失败")
		}
		if err := s.adminSvc.CheckDue(ctx, hours); err != nil && ctx.Err() == nil {
			log.Print("书签巡检失败")
		}
	}
}
func (s *Server) widgets(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in *services.Widgets
	if r.Method == "PUT" {
		in = new(services.Widgets)
		if err := decodeJSON(r, in); err != nil {
			writeError(w, err)
			return
		}
	}
	v, err := s.portalSvc.Widgets(r.Context(), GetTenantContext(r.Context()).TenantID, in)
	respond(w, v, err)
}
func (s *Server) saveEngines(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Engines []services.CustomSearchEngineDTO `json:"engines"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	respond(w, in, s.siteSvc.SaveEngines(r.Context(), resolveTargetTenant(r).TenantID, in.Engines))
}
func (s *Server) linkIcons(w http.ResponseWriter, r *http.Request) {
	var in struct{ LinkIDs []string }
	refresh := r.Method == "POST"
	if refresh && r.ContentLength != 0 {
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, err)
			return
		}
	}
	v, err := s.adminSvc.LinkIcons(r.Context(), resolveTargetTenant(r), s.iconSvc, in.LinkIDs, refresh)
	respond(w, v, err)
}
