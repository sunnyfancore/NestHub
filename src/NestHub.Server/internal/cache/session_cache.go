package cache

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"nesthub/internal/db"
)

type sessionEntry struct {
	active       bool
	tokenVersion int
	expiresAt    time.Time
}

// SessionCache caches active tenant token versions for 10 seconds with a per-tenant
// generation counter so in-flight DB reads cannot overwrite an explicit invalidation.
type SessionCache struct {
	store   *db.Store
	ttl     time.Duration
	mu      sync.RWMutex
	entries map[string]sessionEntry
	gens    map[string]int64
}

func NewSessionCache(store *db.Store) *SessionCache {
	return &SessionCache{
		store:   store,
		ttl:     10 * time.Second,
		entries: make(map[string]sessionEntry),
		gens:    make(map[string]int64),
	}
}

func (c *SessionCache) Invalidate(tenantID string) {
	c.mu.Lock()
	c.gens[tenantID]++
	delete(c.entries, tenantID)
	c.mu.Unlock()
}

func (c *SessionCache) IsValid(ctx context.Context, tenantID string, tokenVersion int) bool {
	if tenantID == "" || tokenVersion < 0 {
		return false
	}

	now := time.Now()
	c.mu.RLock()
	ent, ok := c.entries[tenantID]
	gen := c.gens[tenantID]
	c.mu.RUnlock()

	if ok && now.Before(ent.expiresAt) {
		return ent.active && ent.tokenVersion == tokenVersion
	}

	var isActiveRaw any
	var dbVersion int
	err := c.store.DB.QueryRowContext(ctx,
		`SELECT is_active, token_version FROM tenants WHERE id = ?`,
		tenantID,
	).Scan(&isActiveRaw, &dbVersion)

	var next sessionEntry
	if err == sql.ErrNoRows {
		next = sessionEntry{active: false, tokenVersion: -1, expiresAt: time.Now().Add(c.ttl)}
	} else if err != nil {
		return false
	} else {
		next = sessionEntry{
			active:       db.ScanBool(isActiveRaw),
			tokenVersion: dbVersion,
			expiresAt:    time.Now().Add(c.ttl),
		}
	}

	c.mu.Lock()
	if c.gens[tenantID] == gen {
		c.entries[tenantID] = next
	}
	c.mu.Unlock()

	return next.active && next.tokenVersion == tokenVersion
}

// ValidDevice checks persisted revocation authoritatively by primary key so
// revoking a device session takes effect immediately across single or multi-instance
// deployments. Legacy JWTs without sid still undergo the tenant token_version check.
func (c *SessionCache) ValidDevice(ctx context.Context, id, sid string) bool {
	if sid == "" {
		return true
	}
	now := time.Now().UTC()
	var seen, exp any
	err := c.store.Read().QueryRowContext(ctx, "SELECT last_seen_at,expires_at FROM user_sessions WHERE tenant_id=? AND id=? AND revoked_at IS NULL", id, sid).Scan(&seen, &exp)
	if err != nil {
		return false
	}
	expires, _ := db.ParseTime(exp)
	if !expires.After(now) {
		return false
	}
	last, _ := db.ParseTime(seen)
	if now.Sub(last) > time.Minute {
		_, _ = c.store.DB.ExecContext(ctx, "UPDATE user_sessions SET last_seen_at=? WHERE tenant_id=? AND id=? AND revoked_at IS NULL AND last_seen_at<?", c.store.TimeArg(now), id, sid, c.store.TimeArg(now.Add(-time.Minute)))
	}
	return true
}
