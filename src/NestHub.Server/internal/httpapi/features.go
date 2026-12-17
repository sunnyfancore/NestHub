package httpapi

import (
	"context"
	"github.com/go-chi/chi/v5"
	"nesthub/internal/models"
	"nesthub/internal/services"
	"net/http"
	"time"
)

// withInput 在进入业务逻辑前统一检查 JSON 请求体。
func withInput[T any](fn func(*http.Request, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		if e := decodeJSON(r, &in); e != nil {
			writeError(w, e)
			return
		}
		v, e := fn(r, in)
		respond(w, v, e)
	}
}
func (s *Server) wallpaper(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	file, _, e := r.FormFile("file")
	if e != nil {
		writeError(w, services.BadRequest("请选择有效壁纸。"))
		return
	}
	defer file.Close()
	v, e := s.siteSvc.UploadWallpaper(file)
	respond(w, v, e)
}

// featureRoutes 将公开、账号和超管操作分别挂载到对应的鉴权及限流中间件。
func (s *Server) featureRoutes(r chi.Router, login, reset func(http.Handler) http.Handler) {
	r.Get("/api/portal/wallpaper/bing", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.siteSvc.BingWallpaper(r.Context())
		respond(w, v, e)
	})
	r.With(reset).Post("/api/portal/submissions", withInput(func(r *http.Request, in services.SubmissionInput) (any, error) {
		tenant := in.TenantID
		if tenant == "" {
			tenant = r.URL.Query().Get("tenantId")
		}
		if parseQueryBool(r, "publicView") {
			tenant = models.PublicTenantID
		} else if tenant == "" {
			tenant = models.PublicTenantID
			if tc := GetTenantContext(r.Context()); tc != nil {
				tenant = tc.TenantID
			}
		}
		return s.adminSvc.Submit(r.Context(), tenant, in)
	}))
	r.Group(func(r chi.Router) {
		r.Use(RequireAuth)
		limit := NewFixedWindowLimiter(20, time.Minute)
		r.Post("/api/site/upload-wallpaper", s.wallpaper)
		r.Get("/api/auth/privacy-pin", func(w http.ResponseWriter, r *http.Request) {
			v, e := s.portalSvc.PrivacyPin(r.Context(), GetTenantContext(r.Context()), nil)
			respond(w, v, e)
		})
		r.With(login).Put("/api/auth/privacy-pin", withInput(func(r *http.Request, in services.PrivacyInput) (any, error) {
			return s.portalSvc.PrivacyPin(r.Context(), GetTenantContext(r.Context()), &in)
		}))
		r.With(login).Post("/api/portal/privacy/unlock", withInput(func(r *http.Request, in services.PrivacyInput) (any, error) {
			return s.portalSvc.Unlock(r.Context(), GetTenantContext(r.Context()), in, s.cfg.Jwt.SecretKey)
		}))
		r.With(limit.Middleware).Post("/api/portal/links/probe", withInput(func(r *http.Request, in struct{ IDs []string }) (any, error) {
			tc := GetTenantContext(r.Context())
			tenant := tc.TenantID
			if parseQueryBool(r, "publicView") && tc.IsSuperAdmin {
				tenant = models.PublicTenantID
			}
			return s.adminSvc.Probe(r.Context(), tenant, in.IDs)
		}))
		r.Get("/api/admin/trash", func(w http.ResponseWriter, r *http.Request) {
			v, e := s.adminSvc.Trash(r.Context(), resolveTargetTenant(r).TenantID)
			respond(w, v, e)
		})
		change := withInput(func(r *http.Request, in services.TrashSelection) (any, error) {
			return s.adminSvc.ChangeTrash(r.Context(), resolveTargetTenant(r).TenantID, in, r.Method == "DELETE")
		})
		r.Delete("/api/admin/trash", change)
		r.Post("/api/admin/trash/restore", change)
		r.Post("/api/admin/links/batch-create", withInput(func(r *http.Request, in services.BatchCreateInput) (any, error) {
			return s.adminSvc.BatchCreate(r.Context(), resolveTargetTenant(r).TenantID, in)
		}))
		r.Get("/api/admin/submissions", func(w http.ResponseWriter, r *http.Request) {
			v, e := s.adminSvc.Submissions(r.Context(), resolveTargetTenant(r).TenantID, r.URL.Query().Get("status"))
			respond(w, v, e)
		})
		r.Post("/api/admin/submissions/{id}/approve", withInput(func(r *http.Request, in services.ApprovalInput) (any, error) {
			return s.adminSvc.ReviewSubmission(r.Context(), resolveTargetTenant(r).TenantID, chi.URLParam(r, "id"), "approved", in)
		}))
		review := func(w http.ResponseWriter, r *http.Request) {
			action := "rejected"
			if r.Method == "DELETE" {
				action = "delete"
			}
			v, e := s.adminSvc.ReviewSubmission(r.Context(), resolveTargetTenant(r).TenantID, chi.URLParam(r, "id"), action, services.ApprovalInput{})
			respond(w, v, e)
		}
		r.Post("/api/admin/submissions/{id}/reject", review)
		r.Delete("/api/admin/submissions/{id}", review)
		aiCtx := func(r *http.Request) (context.Context, string) {
			caller := GetTenantContext(r.Context())
			target := resolveTargetTenant(r)
			ctx := r.Context()
			if caller != nil && target != nil && caller.IsSuperAdmin && caller.TenantID != target.TenantID {
				ctx = services.WithAIFallbackTenant(ctx, caller.TenantID)
			}
			return ctx, target.TenantID
		}
		r.Get("/api/admin/ai/config", func(w http.ResponseWriter, r *http.Request) {
			ctx, tid := aiCtx(r)
			v, e := s.adminSvc.AIConfig(ctx, tid, nil)
			respond(w, v, e)
		})
		r.Put("/api/admin/ai/config", withInput(func(r *http.Request, in services.AIInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.AIConfig(ctx, tid, &in)
		}))
		r.With(limit.Middleware).Post("/api/admin/ai/test", func(w http.ResponseWriter, r *http.Request) {
			ctx, tid := aiCtx(r)
			v, e := s.adminSvc.Chat(ctx, tid, nil)
			respond(w, v, e)
		})
		r.With(limit.Middleware).Post("/api/admin/ai/suggest", withInput(func(r *http.Request, in services.LinkInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.Chat(ctx, tid, &in)
		}))
		organizeLimit := NewFixedWindowLimiter(40, time.Minute)
		r.With(organizeLimit.Middleware).Post("/api/admin/ai/organize/preview", withInput(func(r *http.Request, in services.AIOrganizePreviewInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.OrganizePreview(ctx, tid, in)
		}))
		r.With(limit.Middleware).Post("/api/admin/ai/organize/apply", withInput(func(r *http.Request, in services.AIOrganizeApplyInput) (any, error) {
			ctx, tid := aiCtx(r)
			snap := ""
			if in.AutoSnapshot {
				snap, _ = s.adminSvc.SavePreAISnapshot(ctx, s.cfg.Updates.DataPath)
			}
			res, err := s.adminSvc.OrganizeApply(ctx, tid, in)
			if err != nil {
				return nil, err
			}
			out := make(map[string]any, len(res)+1)
			for k, v := range res {
				out[k] = v
			}
			if snap != "" {
				out["snapshotFile"] = snap
			}
			return out, nil
		}))
		r.With(organizeLimit.Middleware).Post("/api/admin/ai/categories/plan", withInput(func(r *http.Request, in services.AICategoryPlanOptions) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.CategoriesPlan(ctx, tid, in)
		}))
		r.With(limit.Middleware).Post("/api/admin/ai/categories/apply", withInput(func(r *http.Request, in services.AICategoryApplyInput) (any, error) {
			ctx, tid := aiCtx(r)
			snap := ""
			if in.AutoSnapshot {
				snap, _ = s.adminSvc.SavePreAISnapshot(ctx, s.cfg.Updates.DataPath)
			}
			res, err := s.adminSvc.CategoriesApply(ctx, tid, in)
			if err != nil {
				return nil, err
			}
			out := make(map[string]any, len(res)+1)
			for k, v := range res {
				out[k] = v
			}
			if snap != "" {
				out["snapshotFile"] = snap
			}
			return out, nil
		}))
		r.With(organizeLimit.Middleware).Post("/api/admin/ai/tags/plan", withInput(func(r *http.Request, in services.AITagPlanInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.TagsPlan(ctx, tid, in)
		}))
		r.With(limit.Middleware).Post("/api/admin/ai/tags/apply", withInput(func(r *http.Request, in services.AITagApplyInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.TagsApply(ctx, tid, in)
		}))
		r.With(organizeLimit.Middleware).Post("/api/admin/ai/discover/plan", withInput(func(r *http.Request, in services.AIDiscoverPlanInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.DiscoverPlan(ctx, tid, in)
		}))
		r.With(limit.Middleware).Post("/api/admin/ai/discover/apply", withInput(func(r *http.Request, in services.AIDiscoverApplyInput) (any, error) {
			ctx, tid := aiCtx(r)
			return s.adminSvc.DiscoverApply(ctx, tid, in)
		}))
		r.With(RequireSuperAdmin).Get("/api/admin/notifications/config", func(w http.ResponseWriter, r *http.Request) {
			v, e := s.adminSvc.Notifications(r.Context(), nil)
			respond(w, v, e)
		})
		r.With(RequireSuperAdmin).Put("/api/admin/notifications/config", withInput(func(r *http.Request, in services.NotificationInput) (any, error) {
			return s.adminSvc.Notifications(r.Context(), &in)
		}))
		r.With(RequireSuperAdmin, limit.Middleware).Post("/api/admin/notifications/test", func(w http.ResponseWriter, r *http.Request) {
			v, e := s.adminSvc.TestNotification(r.Context())
			respond(w, v, e)
		})
	})
}
