package httpapi

import (
	"github.com/go-chi/chi/v5"
	"nesthub/internal/security"
	"nesthub/internal/services"
	"net/http"
	"net/url"
	"strings"
)

// Prefer configured origin behind TLS proxies. Never trust forwarded host headers.
func (s *Server) passkey(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		tc := GetTenantContext(ctx)
		if strings.HasPrefix(op, "login") {
			tc = nil
		} else if tc == nil || tc.IsAPIKey {
			writeError(w, services.Forbidden("需要登录会话。"))
			return
		}
		switch op {
		case "rename":
			var in struct{ Name string }
			if e := decodeJSON(r, &in); e != nil {
				writeError(w, e)
				return
			}
			v, e := s.authSvc.RenamePasskey(ctx, tc.TenantID, chi.URLParam(r, "id"), in.Name)
			respond(w, v, e)
			return
		case "list":
			v, e := s.authSvc.Passkeys(ctx, tc.TenantID)
			respond(w, v, e)
			return
		case "delete":
			if err := s.authSvc.DeletePasskey(ctx, tc, chi.URLParam(r, "id")); err != nil {
				writeError(w, err)
				return
			}
			w.WriteHeader(204)
			return
		}
		base := strings.TrimSpace(s.cfg.App.PublicBaseUrl)
		if base == "" {
			base = "https://" + r.Host
			if r.TLS == nil {
				base = "http://" + r.Host
			}
		}
		u, err := url.Parse(base)
		ready := !(err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1"))
		if op == "diagnostics" {
			rp, origin, hint := "", "", ""
			if err == nil && u.User == nil && u.Hostname() != "" {
				rp = strings.ToLower(u.Hostname())
				origin = u.Scheme + "://" + strings.ToLower(u.Host)
			}
			if !ready {
				hint = "请配置 HTTPS 站点地址 App__PublicBaseUrl。"
			}
			public := strings.TrimSpace(s.cfg.App.PublicBaseUrl)
			writeJSON(w, 200, map[string]any{"publicBaseUrl": public, "effectiveOrigin": origin, "effectiveRpId": rp, "httpsReady": ready, "usingPublicBaseUrl": public != "", "hint": hint})
			return
		}
		if !ready {
			writeError(w, services.BadRequest("请配置 HTTPS 站点地址。"))
			return
		}
		rp, origin := strings.ToLower(u.Hostname()), u.Scheme+"://"+strings.ToLower(u.Host)
		if strings.HasSuffix(op, "-options") {
			var body struct{ Email string }
			if tc == nil && r.ContentLength != 0 {
				if err = decodeJSON(r, &body); err != nil {
					writeError(w, err)
					return
				}
			}
			v, e := s.authSvc.PasskeyOptions(ctx, tc, body.Email, rp, origin)
			respond(w, v, e)
			return
		}
		var in security.Credential
		if err = decodeJSON(r, &in); err != nil {
			writeError(w, err)
			return
		}
		if tc == nil {
			v, e := s.authSvc.PasskeyLogin(services.WithUserAgent(ctx, r.UserAgent()), in, rp, origin)
			respond(w, v, e)
			return
		}
		v, e := s.authSvc.RegisterPasskey(ctx, tc, in, rp, origin)
		respond(w, v, e)
	}
}
