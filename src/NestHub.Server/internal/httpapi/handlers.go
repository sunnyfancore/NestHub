package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"nesthub/internal/cache"
	"nesthub/internal/config"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"nesthub/internal/services"
)

type Server struct {
	loginGuard    accountGuard
	retries       retryCache
	cfg           *config.Config
	keys          *services.APIKeys
	store         *db.Store
	jwtSvc        *security.JWTService
	portalCache   *cache.PortalCache
	sessionCache  *cache.SessionCache
	authSvc       *services.AuthService
	emailSvc      *services.EmailService
	portalSvc     *services.PortalService
	categorySvc   *services.CategoryService
	linkSvc       *services.LinkService
	bookmarkSvc   *services.BookmarkService
	folderSvc     *services.FolderService
	siteSvc       *services.SiteSettingService
	adminSvc      *services.AdminService
	superAdminSvc *services.SuperAdminService
	shareSvc      *services.ShareService
	transitionSvc *services.TransitionService
	iconSvc       *services.SiteIconService
	updateSvc     *services.SystemUpdateService
	uploadDir     string
}

func NewServer(
	cfg *config.Config,
	store *db.Store,
	portalCache *cache.PortalCache,
	sessionCache *cache.SessionCache,
	uploadDir string,
	shutdownFn func(),
) *Server {
	jwtSvc := security.NewJWTService(cfg.Jwt)
	emailSvc := services.NewEmailService(store)
	shareSvc := services.NewShareService(store)
	shareSvc.SetSigningKey(cfg.Jwt.SecretKey)
	return &Server{
		cfg:           cfg,
		store:         store,
		keys:          &services.APIKeys{Store: store},
		jwtSvc:        jwtSvc,
		portalCache:   portalCache,
		sessionCache:  sessionCache,
		authSvc:       services.NewAuthService(store, jwtSvc, emailSvc, sessionCache),
		emailSvc:      emailSvc,
		portalSvc:     services.NewPortalService(store, portalCache),
		categorySvc:   services.NewCategoryService(store, portalCache),
		linkSvc:       services.NewLinkService(store, portalCache),
		bookmarkSvc:   services.NewBookmarkService(store, portalCache),
		folderSvc:     services.NewFolderService(store, portalCache),
		siteSvc:       services.NewSiteSettingService(store, portalCache, uploadDir),
		adminSvc:      services.NewAdminService(store, portalCache),
		superAdminSvc: services.NewSuperAdminService(store, portalCache, sessionCache),
		shareSvc:      shareSvc,
		transitionSvc: services.NewTransitionService(store),
		iconSvc:       services.NewSiteIconService(filepath.Join(cfg.Updates.DataPath, "cache", "icons")),
		updateSvc:     services.NewSystemUpdateService(cfg, shutdownFn, nil),
		uploadDir:     uploadDir,
	}
}

func (s *Server) ShareService() *services.ShareService {
	return s.shareSvc
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(requestLog(s.cfg.App.TrustedProxies))
	r.Use(middleware.Recoverer)
	r.Use(CORSMiddleware(s.cfg.Cors.AllowedOrigins))
	r.Use(ShareHeadersMiddleware)
	r.Use(CompressionMiddleware)
	r.Use(AuthMiddleware(s.jwtSvc, s.sessionCache, s.keys))

	authLoginLimiter := NewFixedWindowLimiter(10, time.Minute)
	authResetLimiter := NewFixedWindowLimiter(5, time.Minute)
	sharePublicLimiter := NewFixedWindowLimiter(20, time.Minute)

	s.featureRoutes(r, authLoginLimiter.Middleware, authResetLimiter.Middleware)
	// Health endpoints
	r.Get("/health", s.handleHealth)
	r.Get("/health/version", s.handleHealthVersion)
	r.Get("/api/health", s.handleAPIHealth)

	// Portal (public + optional auth)
	r.Route("/api/portal", func(r chi.Router) {
		r.Get("/", s.handlePortalGet)
		r.Get("/search", s.handlePortalSearch)
		r.Post("/links/{id}/click", s.handlePortalClick)
	})

	// Site Icons (public SSRF-guarded)
	r.Route("/api/site-icons", func(r chi.Router) {
		r.Get("/", s.handleSiteIconsDiscover)
		r.Get("/image", s.handleSiteIconsImage)
	})

	// Auth
	r.Route("/api/auth", func(r chi.Router) {
		r.With(authLoginLimiter.Middleware).Post("/passkeys/login/options", s.passkey("login-options"))
		r.With(authLoginLimiter.Middleware).Post("/passkeys/login/verify", s.passkey("login"))
		r.With(authLoginLimiter.Middleware).Post("/login", s.handleAuthLogin)
		r.With(authResetLimiter.Middleware).Post("/forgot-password", s.handleAuthForgotPassword)
		r.With(authResetLimiter.Middleware).Post("/request-reset", s.handleAuthForgotPassword)
		r.With(authResetLimiter.Middleware).Post("/reset-password", s.handleAuthResetPassword)
		r.With(authResetLimiter.Middleware).Post("/confirm-reset", s.handleAuthResetPassword)

		r.Group(func(r chi.Router) {
			r.Use(RequireAuth)
			r.Get("/sessions", s.sessions)
			r.Delete("/sessions/{id}", s.sessions)
			r.Post("/sessions/revoke-others", s.sessions)
			r.With(authLoginLimiter.Middleware).Post("/2fa/recovery-codes", s.factorHandler("regenerate"))
			r.Get("/passkeys/diagnostics", s.passkey("diagnostics"))
			r.Patch("/passkeys/{id}", s.passkey("rename"))
			r.Get("/passkeys", s.passkey("list"))
			r.Delete("/passkeys/{id}", s.passkey("delete"))
			r.Post("/passkeys/register/options", s.passkey("register-options"))
			r.Post("/passkeys/register/verify", s.passkey("register"))
			r.Get("/2fa/status", s.factorHandler("status"))
			r.Post("/2fa/setup", s.factorHandler("setup"))
			r.With(authLoginLimiter.Middleware).Post("/2fa/enable", s.factorHandler("enable"))
			r.With(authLoginLimiter.Middleware).Post("/2fa/disable", s.factorHandler("disable"))
			r.Post("/renew", s.handleAuthRenew)
			r.Post("/change-password", s.handleAuthChangePassword)
		})
	})

	// Shares (public + authenticated)
	r.Route("/api/shares", func(r chi.Router) {
		r.With(sharePublicLimiter.Middleware).Get("/public/{code}", s.handleSharePublicInfo)
		r.With(sharePublicLimiter.Middleware).Post("/public/{code}/access", s.handleSharePublicAccess)

		r.Group(func(r chi.Router) {
			r.Use(RequireAuth)
			r.With(sharePublicLimiter.Middleware).Post("/public/{code}/import", s.importShare)
			r.Get("/", s.handleShareList)
			r.Post("/", s.handleShareCreate)
			r.Delete("/{id}", s.handleShareDelete)
		})
	})

	// Authenticated APIs
	r.Group(func(r chi.Router) {
		r.Use(RequireAuth)

		r.Get("/api/portal/widgets", s.widgets)
		r.Put("/api/portal/widgets", s.widgets)
		r.Put("/api/site/search-engines", s.saveEngines)
		r.Get("/api/admin/links/broken-icons", s.linkIcons)
		r.Post("/api/admin/links/refresh-icons", s.linkIcons)
		r.Get("/api/api-keys", s.handleKeys)
		r.Post("/api/api-keys", s.handleKeys)
		r.Delete("/api/api-keys/{id}", s.handleKeys)
		r.With(NewFixedWindowLimiter(30, time.Minute).Middleware).Post("/api/links/fetch-meta", s.handleMeta)
		r.Post("/api/links/upload-icon", s.handleIconUpload)
		r.Post("/api/admin/links/health-check", s.handleCheck)
		r.Post("/api/admin/links/batch", s.handleBatch)
		r.Get("/api/admin/links/duplicates", s.handleDuplicates)
		r.Post("/api/admin/links/duplicates/merge", s.handleMerge)

		// Profile, AppInfo, Dashboard
		r.Get("/api/profile", s.handleProfile)
		r.Get("/api/app-info", s.handleAppInfo)
		r.Get("/api/dashboard/summary", s.handleDashboardSummary)

		// Admin
		r.Route("/api/admin", func(r chi.Router) {
			r.Get("/categories", s.handleAdminCategories)
			r.Get("/links", s.handleAdminLinks)
			r.Get("/themes", s.handleAdminThemes)
			r.Post("/import", s.handleAdminImport)
			r.Route("/backup", func(r chi.Router) {
				r.Use(RequireSuperAdmin)
				r.Get("/files", s.backupFiles)
				r.Post("/files/{name}/preview", s.restore(true))
				r.Post("/files/{name}/restore", s.restore(false))
				r.Get("/config", s.backupConfig)
				r.Put("/config", s.backupConfig)
				r.Post("/webdav-test", s.backupConfig)
				r.Post("/run-now", s.runBackup)
			})
			r.Post("/restore", s.restore(false))
			r.Post("/restore/preview", s.restore(true))
			r.Get("/export", s.handleAdminExport)
			r.Get("/export-bookmarks", s.handleAdminExportBookmarks)
		})

		// Categories
		r.Route("/api/categories", func(r chi.Router) {
			r.Post("/", s.handleCategoryCreate)
			r.Put("/{id}", s.handleCategoryUpdate)
			r.Delete("/{id}", s.handleCategoryDelete)
			r.Post("/sort", s.handleCategorySort)
		})

		// Links
		r.Route("/api/links", func(r chi.Router) {
			r.Post("/", s.handleLinkCreate)
			r.Put("/{id}", s.handleLinkUpdate)
			r.Delete("/{id}", s.handleLinkDelete)
			r.Post("/sort", s.handleLinkSort)
		})

		// Legacy Bookmarks
		r.Route("/api/bookmarks", func(r chi.Router) {
			r.Get("/", s.handleBookmarksList)
			r.Post("/", s.handleBookmarksCreate)
			r.Put("/{id}", s.handleBookmarksUpdate)
			r.Delete("/{id}", s.handleBookmarksDelete)
			r.Post("/{id}/open", s.handleBookmarksOpen)
		})

		// Legacy Folders
		r.Route("/api/folders", func(r chi.Router) {
			r.Get("/", s.handleFoldersList)
			r.Post("/", s.handleFoldersCreate)
			r.Put("/{id}", s.handleFoldersUpdate)
			r.Delete("/{id}", s.handleFoldersDelete)
		})

		// Site Settings
		r.Route("/api/site", func(r chi.Router) {
			r.Get("/", s.handleSiteGet)
			r.Put("/", s.handleSiteUpdate)
			r.Patch("/search-engine", s.handleSiteSearchEngine)
			r.Patch("/theme", s.handleSiteTheme)
			r.Post("/upload-logo", s.handleSiteUploadLogo)
		})

		// Transition
		r.Route("/api/transition", func(r chi.Router) {
			r.Get("/", s.handleTransitionGet)
			r.Put("/", s.handleTransitionUpdate)
		})

		// SuperAdmin-only routes
		r.Group(func(r chi.Router) {
			r.Use(RequireSuperAdmin)

			r.Route("/api/super/tenants", func(r chi.Router) {
				r.Get("/", s.handleSuperTenantsList)
				r.Post("/", s.handleSuperTenantsCreate)
				r.Put("/{id}", s.handleSuperTenantsUpdate)
				r.Patch("/{id}/toggle-active", s.handleSuperTenantsToggleActive)
				r.Patch("/{id}/reset-password", s.handleSuperTenantsResetPassword)
			})

			r.Route("/api/security", func(r chi.Router) {
				r.Get("/audit-logs", s.auditLogs)
				r.Get("/smtp", s.handleSmtpGet)
				r.Put("/smtp", s.handleSmtpUpdate)
				r.Post("/smtp/test", s.handleSmtpTest)
			})

			r.Route("/api/system-updates", func(r chi.Router) {
				r.Get("/", s.handleUpdatesCheck)
				r.Post("/", s.handleUpdatesApply)
				r.Get("/progress", s.handleUpdatesProgress)
				r.Get("/network", s.handleUpdatesNetworkGet)
				r.Put("/network", s.handleUpdatesNetworkSave)
				r.Post("/network/test", s.handleUpdatesNetworkTest)
				r.Post("/network/probe", s.handleUpdatesNetworkProbe)
			})
		})
	})

	// Static uploads & SPA
	r.Handle("/uploads/*", ServeUploads(s.uploadDir))
	r.NotFound(ServeSPA(s.cfg.WebRoot).ServeHTTP)

	return r
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	if se, ok := services.AsStatusError(err); ok {
		writeJSON(w, se.Code, map[string]string{"message": se.Message})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "服务器内部错误。"})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4*1024*1024))
	if err := dec.Decode(dst); err != nil {
		return services.BadRequest("请求体 JSON 格式无效。")
	}
	return nil
}

func resolveTargetTenant(r *http.Request) *models.TenantContext {
	tc := GetTenantContext(r.Context())
	if tc == nil {
		return nil
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("targetTenantId")); raw != "" && tc.IsSuperAdmin {
		if id, ok := services.NormalizeUUID(raw); ok {
			return tc.WithTenant(id)
		}
	}
	return tc
}

func parseRouteUUID(r *http.Request, param string) (string, bool) {
	return services.NormalizeUUID(chi.URLParam(r, param))
}

func parseQueryBool(r *http.Request, key string) bool {
	v := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key)))
	return v == "true" || v == "1"
}

func ifNoneMatchMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "" || etag == "" {
		return false
	}
	target := stripWeakPrefix(etag)
	for _, part := range strings.Split(header, ",") {
		p := strings.TrimSpace(part)
		if p == "*" {
			return true
		}
		if stripWeakPrefix(p) == target {
			return true
		}
	}
	return false
}

func stripWeakPrefix(tag string) string {
	tag = strings.TrimSpace(tag)
	if strings.HasPrefix(tag, "W/") || strings.HasPrefix(tag, "w/") {
		return strings.TrimSpace(tag[2:])
	}
	return tag
}

// --- Health ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("Unhealthy"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("Healthy"))
}

func (s *Server) handleHealthVersion(w http.ResponseWriter, r *http.Request) {
	rev := s.cfg.BuildRevision
	if rev == "" {
		rev = "local"
	}
	writeJSON(w, http.StatusOK, map[string]string{"revision": rev})
}

func (s *Server) handleAPIHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "NestHub.Api",
		"utcNow":  time.Now().UTC(),
	})
}

// --- Portal ---

func (s *Server) handlePortalGet(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	publicView := parseQueryBool(r, "publicView")
	viewer := GetTenantContext(r.Context())

	appendVary(w.Header(), "X-Privacy-Token")
	if s.portalSvc.Unlocked(r.Context(), viewer, publicView, r.Header.Get("X-Privacy-Token"), s.cfg.Jwt.SecretKey) {
		w.Header().Set("Cache-Control", "no-store")
		v, e := s.portalSvc.PrivatePortal(r.Context(), viewer)
		respond(w, v, e)
		return
	}
	res, err := s.portalSvc.GetPortal(r.Context(), viewer, publicView)
	if err != nil {
		writeError(w, err)
		return
	}

	totalMs := float64(time.Since(start).Microseconds()) / 1000.0
	cacheDesc := "miss"
	if res.CacheHit {
		cacheDesc = "hit"
	}

	w.Header().Set("ETag", res.Snapshot.ETag)
	w.Header().Set("Cache-Control", "private, no-cache")
	appendVary(w.Header(), "Authorization")
	appendVary(w.Header(), "Accept-Encoding")
	w.Header().Set("Server-Timing", fmt.Sprintf("cache;desc=%s, db;dur=%.2f, total;dur=%.2f", cacheDesc, res.DBMillis, totalMs))

	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), res.Snapshot.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Snapshot.Payload)
}

func (s *Server) handlePortalSearch(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("keyword") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "缺少搜索关键词。"})
		return
	}
	kw := r.URL.Query().Get("keyword")
	publicView := parseQueryBool(r, "publicView")
	viewer := GetTenantContext(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	res, err := s.portalSvc.Search(r.Context(), kw, viewer, publicView, s.portalSvc.Unlocked(r.Context(), viewer, publicView, r.Header.Get("X-Privacy-Token"), s.cfg.Jwt.SecretKey))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePortalClick(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "链接不存在。"})
		return
	}
	if err := s.portalSvc.RecordClick(r.Context(), id, GetTenantContext(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Site Icons ---

func (s *Server) handleSiteIconsDiscover(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("url") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "缺少目标网址。"})
		return
	}
	icons := s.iconSvc.Discover(r.Context(), r.URL.Query().Get("url"))
	w.Header().Set("Cache-Control", "private, max-age=600")
	writeJSON(w, http.StatusOK, icons)
}

func (s *Server) handleSiteIconsImage(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("url") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "缺少图标网址。"})
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")

	img := s.iconSvc.LoadImage(r.Context(), r.URL.Query().Get("url"))
	if img == nil {
		w.Header().Set("Cache-Control", "private, max-age=600")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=43200")
	w.Header().Set("Content-Type", img.ContentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(img.Bytes)
}

// --- Auth ---

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req services.LoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !s.loginGuard.allow(email) {
		writeJSON(w, 429, map[string]string{"message": "登录尝试过多，请稍后再试。"})
		return
	}
	res, err := s.authSvc.Login(services.WithUserAgent(r.Context(), r.UserAgent()), req)
	s.loginGuard.finish(email, err != nil, res != nil)
	if err != nil {
		writeError(w, err)
		return
	}
	if res == nil {
		writeJSON(w, 200, map[string]bool{"requiresTotp": true})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAuthRenew(w http.ResponseWriter, r *http.Request) {
	res, err := s.authSvc.RenewToken(r.Context(), GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAuthChangePassword(w http.ResponseWriter, r *http.Request) {
	var req services.ChangePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	tc := GetTenantContext(r.Context())
	if err := s.authSvc.ChangePassword(r.Context(), tc.UserID, req.CurrentPassword, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "密码已修改。"})
}

func (s *Server) handleAuthForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req services.ForgotPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(s.cfg.App.PublicBaseUrl), "/")
	if baseURL == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		baseURL = scheme + "://" + r.Host
	}
	if err := s.authSvc.RequestPasswordReset(r.Context(), req.Email, baseURL+"/reset-password"); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "如果该邮箱已注册，您将收到一封重置密码的邮件。"})
}

func (s *Server) handleAuthResetPassword(w http.ResponseWriter, r *http.Request) {
	var req services.ConfirmResetPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.authSvc.ConfirmPasswordReset(r.Context(), req.Token, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "密码已重置，请使用新密码登录。"})
}

// --- Profile, AppInfo, Dashboard ---

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	res, err := s.adminSvc.GetProfile(r.Context(), GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAppInfo(w http.ResponseWriter, r *http.Request) {
	res, err := s.adminSvc.GetAppInfo(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	res, err := s.adminSvc.GetDashboardSummary(r.Context(), resolveTargetTenant(r), s.iconSvc)
	if err != nil {
		writeError(w, err)
		return
	}
	if res.Ops != nil {
		res.Ops["iconCacheFiles"], res.Ops["iconCacheBytes"] = s.iconSvc.Stats()
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Admin ---

func (s *Server) handleAdminCategories(w http.ResponseWriter, r *http.Request) {
	res, err := s.adminSvc.GetCategories(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminLinks(w http.ResponseWriter, r *http.Request) {
	var catID *string
	if raw := strings.TrimSpace(r.URL.Query().Get("categoryId")); raw != "" {
		if id, ok := services.NormalizeUUID(raw); ok {
			catID = &id
		}
	}
	res, err := s.adminSvc.GetLinks(r.Context(), resolveTargetTenant(r), r.URL.Query().Get("keyword"), catID, r.URL.Query().Get("tag"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminThemes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.adminSvc.GetThemes())
}

func (s *Server) handleAdminImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10_000_000)
	if err := r.ParseMultipartForm(10_000_000); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "请选择要导入的书签文件。"})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "请选择要导入的书签文件。"})
		return
	}
	defer file.Close()

	var catID *string
	if raw := strings.TrimSpace(r.FormValue("categoryId")); raw != "" {
		catID = &raw
	}
	res, err := s.adminSvc.ImportBookmarksHTML(r.Context(), catID, file, resolveTargetTenant(r), strings.EqualFold(r.FormValue("skipDuplicates"), "true"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminExport(w http.ResponseWriter, r *http.Request) {
	res, err := s.adminSvc.ExportJSON(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminExportBookmarks(w http.ResponseWriter, r *http.Request) {
	htmlStr, err := s.adminSvc.ExportBookmarkHTML(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	fileName := fmt.Sprintf("bookmarks_%s.html", time.Now().UTC().Format("20060102"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%s; filename*=UTF-8''%s`, fileName, fileName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(htmlStr))
}

// --- Categories ---

func (s *Server) handleCategoryCreate(w http.ResponseWriter, r *http.Request) {
	var req services.SavePortalCategoryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.categorySvc.Create(r.Context(), req, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCategoryUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "分类不存在。"})
		return
	}
	var req services.SavePortalCategoryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.categorySvc.Update(r.Context(), id, req, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCategoryDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "分类不存在。"})
		return
	}
	if err := s.categorySvc.Delete(r.Context(), id, resolveTargetTenant(r)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCategorySort(w http.ResponseWriter, r *http.Request) {
	var req services.SortRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.categorySvc.UpdateOrder(r.Context(), req.OrderedIDs, resolveTargetTenant(r)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Links ---

func (s *Server) handleLinkCreate(w http.ResponseWriter, r *http.Request) {
	var req services.SavePortalLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if values := r.Header.Values("X-Idempotency-Key"); len(values) > 1 || len(values) == 1 && values[0] == "" {
		writeError(w, services.BadRequest("幂等键无效。"))
		return
	}
	tc := resolveTargetTenant(r)
	create := func() (*services.PortalLinkDTO, error) { return s.linkSvc.Create(r.Context(), req, tc) }
	res, err := s.retries.run(tc.TenantID, r.Header.Get("X-Idempotency-Key"), req, create)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLinkUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "链接不存在。"})
		return
	}
	var req services.SavePortalLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.linkSvc.Update(r.Context(), id, req, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLinkDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "链接不存在。"})
		return
	}
	if err := s.linkSvc.Delete(r.Context(), id, resolveTargetTenant(r)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLinkSort(w http.ResponseWriter, r *http.Request) {
	var req services.SortRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.linkSvc.UpdateOrder(r.Context(), req.OrderedIDs, resolveTargetTenant(r)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Legacy Bookmarks ---

func (s *Server) handleBookmarksList(w http.ResponseWriter, r *http.Request) {
	page := 1
	if p := strings.TrimSpace(r.URL.Query().Get("page")); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			page = n
		}
	}
	pageSize := 12
	if ps := strings.TrimSpace(r.URL.Query().Get("pageSize")); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil {
			pageSize = n
		}
	}
	var folderID *string
	if raw := strings.TrimSpace(r.URL.Query().Get("folderId")); raw != "" {
		if id, ok := services.NormalizeUUID(raw); ok {
			folderID = &id
		}
	}
	res, err := s.bookmarkSvc.GetPagedList(r.Context(), r.URL.Query().Get("keyword"), folderID, page, pageSize, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBookmarksCreate(w http.ResponseWriter, r *http.Request) {
	var req services.SaveBookmarkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.bookmarkSvc.Create(r.Context(), req, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBookmarksUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "书签不存在。"})
		return
	}
	var req services.SaveBookmarkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.bookmarkSvc.Update(r.Context(), id, req, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBookmarksDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "书签不存在。"})
		return
	}
	if err := s.bookmarkSvc.Delete(r.Context(), id, GetTenantContext(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBookmarksOpen(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "书签不存在。"})
		return
	}
	if err := s.bookmarkSvc.Open(r.Context(), id, GetTenantContext(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Legacy Folders ---

func (s *Server) handleFoldersList(w http.ResponseWriter, r *http.Request) {
	res, err := s.folderSvc.GetList(r.Context(), GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFoldersCreate(w http.ResponseWriter, r *http.Request) {
	var req services.SaveFolderRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.folderSvc.Create(r.Context(), req, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFoldersUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "目录不存在。"})
		return
	}
	var req services.SaveFolderRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.folderSvc.Update(r.Context(), id, req, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFoldersDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "目录不存在。"})
		return
	}
	if err := s.folderSvc.Delete(r.Context(), id, GetTenantContext(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Site Settings ---

func (s *Server) handleSiteGet(w http.ResponseWriter, r *http.Request) {
	res, err := s.siteSvc.Get(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSiteUpdate(w http.ResponseWriter, r *http.Request) {
	var req services.SaveSiteSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.siteSvc.Update(r.Context(), req, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSiteSearchEngine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SearchEngine string `json:"searchEngine"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	engine, err := s.siteSvc.UpdateSearchEngine(r.Context(), req.SearchEngine, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"searchEngine": engine})
}

func (s *Server) handleSiteTheme(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ThemeName string `json:"themeName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	tc := GetTenantContext(r.Context())
	if err := s.siteSvc.UpdateTheme(r.Context(), req.ThemeName, tc); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"themeName": strings.TrimSpace(req.ThemeName),
		"tenantId":  tc.TenantID,
	})
}

func (s *Server) handleSiteUploadLogo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5_000_000)
	if err := r.ParseMultipartForm(5_000_000); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "请选择图片文件。"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "请选择图片文件。"})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 5_000_001))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "读取图片文件失败。"})
		return
	}
	ct := header.Header.Get("Content-Type")
	logoURL, err := s.siteSvc.UploadLogo(r.Context(), header.Filename, ct, data, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logoUrl": logoURL})
}

// --- Shares ---

func (s *Server) handleSharePublicInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.Header().Set("Pragma", "no-cache")
	res, err := s.shareSvc.GetPublicInfo(r.Context(), chi.URLParam(r, "code"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSharePublicAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.Header().Set("Pragma", "no-cache")
	var req services.ReadShareRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	res, err := s.shareSvc.Read(r.Context(), chi.URLParam(r, "code"), req.Password)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleShareList(w http.ResponseWriter, r *http.Request) {
	res, err := s.shareSvc.GetList(r.Context(), GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleShareCreate(w http.ResponseWriter, r *http.Request) {
	var req services.SaveShareLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.shareSvc.Create(r.Context(), req, GetTenantContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleShareDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "分享记录不存在。"})
		return
	}
	if err := s.shareSvc.Delete(r.Context(), id, GetTenantContext(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Transition ---

func (s *Server) handleTransitionGet(w http.ResponseWriter, r *http.Request) {
	res, err := s.transitionSvc.Get(r.Context(), resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTransitionUpdate(w http.ResponseWriter, r *http.Request) {
	var req services.SaveTransitionSettingRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.transitionSvc.Update(r.Context(), req, resolveTargetTenant(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- SuperAdmin ---

func (s *Server) handleSuperTenantsList(w http.ResponseWriter, r *http.Request) {
	res, err := s.superAdminSvc.GetTenants(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSuperTenantsCreate(w http.ResponseWriter, r *http.Request) {
	var req services.CreateTenantRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.superAdminSvc.CreateTenant(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSuperTenantsUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "租户不存在。"})
		return
	}
	var req services.UpdateTenantRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.superAdminSvc.UpdateTenant(r.Context(), id, req.Name, req.DisplayName); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSuperTenantsToggleActive(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "租户不存在。"})
		return
	}
	if err := s.superAdminSvc.ToggleTenantActive(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	s.audit(r, id, "tenant_active_changed")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSuperTenantsResetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := parseRouteUUID(r, "id")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "租户不存在。"})
		return
	}
	var req services.ResetTenantPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.superAdminSvc.ResetPassword(r.Context(), id, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	s.audit(r, id, "tenant_password_reset")
	w.WriteHeader(http.StatusNoContent)
}

// --- Security / SMTP ---

func (s *Server) handleSmtpGet(w http.ResponseWriter, r *http.Request) {
	res, err := s.emailSvc.GetSmtpConfig(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSmtpUpdate(w http.ResponseWriter, r *http.Request) {
	var req services.UpdateSmtpRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.emailSvc.SaveSmtpConfig(r.Context(), req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "SMTP 配置已保存。"})
}

func (s *Server) handleSmtpTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.emailSvc.SendTestEmail(r.Context(), req.Email); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "测试邮件已发送。"})
}

// --- System Updates ---

func (s *Server) handleUpdatesNetworkGet(w http.ResponseWriter, r *http.Request) {
	res, err := s.updateSvc.GetNetworkSettings()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdatesNetworkSave(w http.ResponseWriter, r *http.Request) {
	var req services.UpdateNetworkSettings
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.updateSvc.SaveNetworkSettings(req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "下载网络已保存，立即生效。"})
}

func (s *Server) handleUpdatesNetworkTest(w http.ResponseWriter, r *http.Request) {
	var req services.UpdateNetworkSettings
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.updateSvc.TestNetwork(r.Context(), req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "GitHub 版本查询、校验清单与应用包连接正常。"})
}

func (s *Server) handleUpdatesNetworkProbe(w http.ResponseWriter, r *http.Request) {
	var req services.MirrorProbeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := s.updateSvc.ProbeMirrors(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	force := parseQueryBool(r, "force")
	res, err := s.updateSvc.Check(r.Context(), force)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdatesProgress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.updateSvc.Progress())
}

func (s *Server) handleUpdatesApply(w http.ResponseWriter, r *http.Request) {
	if err := s.updateSvc.Apply(r.Context()); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"message": "更新请求已发送，应用可能短暂断开，请等待恢复。"})
}
