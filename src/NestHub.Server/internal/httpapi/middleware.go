package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"nesthub/internal/cache"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"nesthub/internal/services"
)

type ctxKey int

const tenantContextKey ctxKey = 1

func GetTenantContext(ctx context.Context) *models.TenantContext {
	tc, _ := ctx.Value(tenantContextKey).(*models.TenantContext)
	return tc
}

func WithTenantContext(ctx context.Context, tc *models.TenantContext) context.Context {
	return context.WithValue(ctx, tenantContextKey, tc)
}

// CORSMiddleware replicates ASP.NET Core WebApp CORS policy exposing ETag and Server-Timing.
func CORSMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	allowAll := false
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o == "*" {
			allowAll = true
		} else if o != "" {
			originSet[strings.ToLower(o)] = struct{}{}
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" {
				_, matched := originSet[strings.ToLower(strings.TrimRight(origin, "/"))]
				// Also allow Chrome extension origins for NestHub quick-save extension
				isExt := strings.HasPrefix(strings.ToLower(origin), "chrome-extension://") ||
					strings.HasPrefix(strings.ToLower(origin), "moz-extension://")
				if allowAll || matched || isExt {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Add("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Requested-With, X-Idempotency-Key, X-Privacy-Token, If-None-Match")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Expose-Headers", "ETag, Server-Timing, Content-Disposition")
				}
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ShareHeadersMiddleware adds privacy/indexing headers for /share SPA routes.
func ShareHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/share" || strings.HasPrefix(p, "/share/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		next.ServeHTTP(w, r)
	})
}

// Restrict credentials before dispatch, including on otherwise public routes.
func keyAllowed(r *http.Request, tc *models.TenantContext) bool {
	p := r.URL.Path
	for _, prefix := range []string{"/api/auth/privacy-pin", "/api/portal/privacy", "/api/admin/ai", "/api/admin/notifications", "/api/auth/sessions", "/api/auth/passkeys", "/api/auth/2fa", "/api/admin/restore", "/api/admin/backup", "/api/auth/change-password", "/api/auth/renew", "/api/super", "/api/security", "/api/system-updates", "/api/api-keys"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return false
		}
	}
	for _, id := range r.URL.Query()["targetTenantId"] {
		if id != "" && id != tc.TenantID {
			return false
		}
	}
	if tc.APIKeyScopes == "write" {
		return true
	}
	switch r.Method {
	case "GET", "HEAD", "OPTIONS":
		return true
	case "POST":
		parts := strings.Split(p, "/")
		return len(parts) == 6 && strings.HasPrefix(p, "/api/portal/links/") && parts[4] != "" && parts[5] == "click"
	}
	return false
}

// AuthMiddleware validates API keys or JWT session versions.
// If an Authorization: Bearer header is present and invalid/revoked, it immediately returns 401.
func AuthMiddleware(jwtSvc *security.JWTService, sessions *cache.SessionCache, keys *services.APIKeys) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if authHeader == "" {
				next.ServeHTTP(w, r)
				return
			}
			if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			rawToken := strings.TrimSpace(authHeader[7:])
			if rawToken == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			if strings.HasPrefix(rawToken, "nh_") {
				tc := keys.Authenticate(r.Context(), rawToken)
				if tc == nil {
					w.WriteHeader(401)
					return
				}
				if !keyAllowed(r, tc) {
					w.WriteHeader(403)
					return
				}
				next.ServeHTTP(w, r.WithContext(WithTenantContext(r.Context(), tc)))
				return
			}
			parsed, err := jwtSvc.ParseToken(rawToken)
			if err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if !strings.EqualFold(parsed.UserID, parsed.TenantID) || parsed.TokenVersion < 0 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if !sessions.IsValid(r.Context(), parsed.TenantID, parsed.TokenVersion) || !sessions.ValidDevice(r.Context(), parsed.TenantID, parsed.SessionID) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			tc := &models.TenantContext{
				SessionID: parsed.SessionID, UserID: parsed.UserID,
				TenantID:     parsed.TenantID,
				DisplayName:  parsed.DisplayName,
				Email:        parsed.Email,
				TenantName:   parsed.TenantName,
				IsSuperAdmin: parsed.IsSuperAdmin,
				TokenVersion: parsed.TokenVersion,
			}
			next.ServeHTTP(w, r.WithContext(WithTenantContext(r.Context(), tc)))
		})
	}
}

func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetTenantContext(r.Context()) == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireSuperAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tc := GetTenantContext(r.Context())
		if tc == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !tc.IsSuperAdmin {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// FixedWindowLimiter implements per-IP fixed-window rate limiting matching ASP.NET Core policies.
type FixedWindowLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	nextSweep time.Time
	buckets   map[string]*rateBucket
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

func NewFixedWindowLimiter(limit int, window time.Duration) *FixedWindowLimiter {
	return &FixedWindowLimiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]*rateBucket),
	}
}

func (l *FixedWindowLimiter) Allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 4096 && !now.Before(l.nextSweep) {
		l.nextSweep = now.Add(time.Minute)
		for k, b := range l.buckets {
			if now.After(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}

	b, ok := l.buckets[key]
	if !ok && len(l.buckets) >= 65536 {
		for k := range l.buckets {
			delete(l.buckets, k)
			break
		}
	}
	if !ok || now.After(b.resetAt) {
		l.buckets[key] = &rateBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

func (l *FixedWindowLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := security.ClientIP(r.Context())
		if ip == "" {
			ip = clientIP(r, nil)
		}
		if !l.Allow(ip) {
			security.Audit(r.Context(), "rate_limited", slog.Int("limit", l.limit))
			w.Header().Set("Retry-After", "60")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "访问过于频繁，请稍后再试。"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requestLog resolves the peer once and logs route templates without parameters.
func requestLog(proxies []string) func(http.Handler) http.Handler {
	var trusted []netip.Prefix
	for _, raw := range proxies {
		v := strings.TrimSpace(raw)
		if prefix, err := netip.ParsePrefix(v); err == nil {
			trusted = append(trusted, prefix)
		} else if ip, err := netip.ParseAddr(v); err == nil {
			ip = ip.Unmap()
			trusted = append(trusted, netip.PrefixFrom(ip, ip.BitLen()))
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx := security.WithClientIP(r.Context(), clientIP(r, trusted))
			rw := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(rw, r.WithContext(ctx))
			status := rw.Status()
			if status == 0 {
				status = http.StatusOK
			}
			security.Audit(ctx, "http_request", slog.String("method", r.Method), slog.String("route", chi.RouteContext(ctx).RoutePattern()), slog.Int("status", status), slog.Int64("duration_us", time.Since(start).Microseconds()))
		})
	}
}

// clientIP walks from the direct peer and stops at the first untrusted hop.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	isTrusted := func(ip netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(ip) {
				return true
			}
		}
		return false
	}
	if !isTrusted(peer) {
		return peer.String()
	}
	chain := r.Header.Values("X-Forwarded-For")
	if len(chain) == 0 {
		if ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil && ip.Zone() == "" {
			return ip.Unmap().String()
		}
		return peer.String()
	}
	hops := strings.Split(strings.Join(chain, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil || ip.Zone() != "" {
			return peer.String()
		}
		peer = ip.Unmap()
		if !isTrusted(peer) {
			break
		}
	}
	return peer.String()
}

// CompressionMiddleware applies Brotli (preferred) or Gzip compression to static assets
// and anonymous GET /api/portal responses (never authenticated API responses).
func CompressionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		isAPI := strings.HasPrefix(p, "/api/")
		isAnonPortal := p == "/api/portal" && strings.TrimSpace(r.Header.Get("Authorization")) == ""
		if isAPI && !isAnonPortal {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/uploads/") || strings.HasPrefix(p, "/downloads/") {
			next.ServeHTTP(w, r)
			return
		}

		ae := strings.ToLower(r.Header.Get("Accept-Encoding"))
		var encoding string
		if strings.Contains(ae, "br") {
			encoding = "br"
		} else if strings.Contains(ae, "gzip") {
			encoding = "gzip"
		} else {
			next.ServeHTTP(w, r)
			return
		}

		cw := &compressResponseWriter{
			ResponseWriter: w,
			encoding:       encoding,
		}
		defer cw.Close()
		next.ServeHTTP(cw, r)
	})
}

type compressResponseWriter struct {
	http.ResponseWriter
	encoding     string
	writer       io.WriteCloser
	decided      bool
	compressible bool
	statusCode   int
}

func (w *compressResponseWriter) decide(status int) {
	if w.decided {
		return
	}
	w.decided = true
	w.statusCode = status

	if status == http.StatusNoContent || status == http.StatusNotModified || status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.Header().Get("Content-Encoding") != "" {
		w.ResponseWriter.WriteHeader(status)
		return
	}

	ct := strings.ToLower(w.Header().Get("Content-Type"))
	if strings.Contains(ct, "application/json") ||
		strings.Contains(ct, "text/") ||
		strings.Contains(ct, "application/javascript") ||
		strings.Contains(ct, "image/svg+xml") {
		w.compressible = true
		w.Header().Del("Content-Length")
		w.Header().Set("Content-Encoding", w.encoding)
		appendVary(w.Header(), "Accept-Encoding")
		if w.encoding == "br" {
			w.writer = brotli.NewWriterLevel(w.ResponseWriter, brotli.DefaultCompression)
		} else {
			w.writer, _ = gzip.NewWriterLevel(w.ResponseWriter, gzip.DefaultCompression)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *compressResponseWriter) WriteHeader(status int) {
	w.decide(status)
}

func (w *compressResponseWriter) Write(p []byte) (int, error) {
	if !w.decided {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(p))
		}
		w.decide(http.StatusOK)
	}
	if w.compressible && w.writer != nil {
		return w.writer.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *compressResponseWriter) Close() {
	if w.writer != nil {
		_ = w.writer.Close()
	}
}

func appendVary(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}
