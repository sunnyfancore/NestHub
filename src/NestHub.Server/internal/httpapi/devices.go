package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"nesthub/internal/db"
	"nesthub/internal/services"
	"net/http"
	"sync"
	"time"
)

// Only active sessions of the authenticated tenant can be listed or revoked.
func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	tc := GetTenantContext(ctx)
	now := s.store.TimeArg(time.Now())
	const active = " WHERE tenant_id=? AND revoked_at IS NULL AND expires_at>?"
	if r.Method == "GET" {
		rows, e := s.store.Read().QueryContext(ctx, "SELECT id,user_agent,ip,created_at,last_seen_at,expires_at FROM user_sessions"+active+" ORDER BY last_seen_at DESC", tc.TenantID, now)
		if e != nil {
			writeError(w, e)
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var sid, ua, ip string
			var created, seen, expires any
			if e = rows.Scan(&sid, &ua, &ip, &created, &seen, &expires); e != nil {
				writeError(w, e)
				return
			}
			out = append(out, map[string]any{"id": sid, "userAgent": ua, "ip": ip, "createdAt": db.NullTimePtr(created), "lastSeenAt": db.NullTimePtr(seen), "expiresAt": db.NullTimePtr(expires), "current": sid == tc.SessionID})
		}
		respond(w, out, rows.Err())
		return
	}
	clause, id := " AND id=?", chi.URLParam(r, "id")
	if r.Method == "POST" {
		clause, id = " AND id<>?", tc.SessionID
	}
	res, e := s.store.DB.ExecContext(ctx, "UPDATE user_sessions SET revoked_at=?"+active+clause, now, tc.TenantID, now, id)
	if e != nil {
		writeError(w, e)
		return
	}
	s.sessionCache.Invalidate(tc.TenantID)
	if r.Method == "DELETE" {
		w.WriteHeader(204)
		return
	}
	n, e := res.RowsAffected()
	respond(w, map[string]int64{"revoked": n}, e)
}

type accountGuard struct {
	sync.Mutex
	entries map[string]attempt
}
type attempt struct {
	failures    int
	until, last time.Time
}

func (g *accountGuard) allow(email string) bool {
	g.Lock()
	defer g.Unlock()
	return !time.Now().Before(g.entries[email].until)
}

// Pause after five failures, doubling up to one minute across IPs.
func (g *accountGuard) finish(email string, failed, success bool) {
	g.Lock()
	defer g.Unlock()
	if success {
		delete(g.entries, email)
		return
	}
	if !failed || email == "" || len(email) > 320 {
		return
	}
	if g.entries == nil {
		g.entries = map[string]attempt{}
	}
	a, ok := g.entries[email]
	if !ok && len(g.entries) >= 16384 {
		for k := range g.entries {
			delete(g.entries, k)
			break
		}
	}
	if time.Since(a.last) > 15*time.Minute {
		a = attempt{}
	}
	a.failures++
	a.last = time.Now()
	if a.failures >= 5 {
		a.until = a.last.Add(min(time.Minute, time.Second<<min(6, a.failures-5)))
	}
	g.entries[email] = a
}

type retryCache struct {
	sync.Mutex
	items map[string]retry
	locks [64]sync.Mutex
}
type retry struct {
	digest  string
	value   *services.PortalLinkDTO
	expires time.Time
}

func payloadDigest(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Serialize identical keys through creation, binding cached responses to the request payload digest.
func (c *retryCache) run(tenant, key string, payload any, create func() (*services.PortalLinkDTO, error)) (*services.PortalLinkDTO, error) {
	if key == "" {
		return create()
	}
	if len(key) < 8 || len(key) > 128 {
		return nil, services.BadRequest("幂等键长度应为 8 到 128。")
	}
	digest := payloadDigest(payload)
	key = tenant + "/" + key
	var hash byte
	for i := range key {
		hash = hash*31 + key[i]
	}
	lock := &c.locks[hash%64]
	lock.Lock()
	defer lock.Unlock()
	c.Lock()
	item := c.items[key]
	c.Unlock()
	if time.Now().Before(item.expires) {
		if item.digest != "" && item.digest != digest {
			return nil, services.Conflict("幂等键已被其他内容使用，请更换后重试。")
		}
		return item.value, nil
	}
	v, err := create()
	if err != nil {
		return nil, err
	}
	c.Lock()
	defer c.Unlock()
	if c.items == nil {
		c.items = map[string]retry{}
	}
	if len(c.items) >= 1024 {
		oldest := ""
		for k, i := range c.items {
			if oldest == "" || i.expires.Before(c.items[oldest].expires) {
				oldest = k
			}
		}
		delete(c.items, oldest)
	}
	c.items[key] = retry{digest: digest, value: v, expires: time.Now().Add(10 * time.Minute)}
	return v, nil
}
func (s *Server) importShare(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password         *string
		TargetCategoryID string
		ImportToken      string
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, err)
			return
		}
	}
	ctx := r.Context()
	share, e := s.shareSvc.ReadForImport(ctx, chi.URLParam(r, "code"), in.Password, in.ImportToken)
	if e != nil {
		writeError(w, e)
		return
	}
	v, e := s.adminSvc.ImportShare(ctx, GetTenantContext(ctx), share, in.TargetCategoryID)
	respond(w, v, e)
}
