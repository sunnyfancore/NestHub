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
	devices map[string]map[string]sessionEntry
	entries map[string]sessionEntry
	gens    map[string]int64
}

func NewSessionCache(store *db.Store) *SessionCache {
	return &SessionCache{
		store:   store,
		ttl:     10 * time.Second,
		devices: make(map[string]map[string]sessionEntry), entries: make(map[string]sessionEntry),
		gens: make(map[string]int64),
	}
}

func (c *SessionCache) Invalidate(tenantID string) {
	c.mu.Lock()
	c.gens[tenantID]++
	delete(c.devices, tenantID)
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

// ValidDevice checks persisted revocation at most once per TTL. Legacy JWTs
// still undergo the tenant version check in AuthMiddleware.
func (c *SessionCache) ValidDevice(ctx context.Context, id, sid string) bool {
	if sid == "" {
		return true
	}
	now := time.Now()
	c.mu.RLock()
	entry, ok := c.devices[id][sid]
	gen := c.gens[id]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.active
	}
	var seen, exp any
	err := c.store.DB.QueryRowContext(ctx, "SELECT last_seen_at,expires_at FROM user_sessions WHERE tenant_id=? AND id=? AND revoked_at IS NULL", id, sid).Scan(&seen, &exp)
	if err != nil && err != sql.ErrNoRows {
		return false
	}
	expires, _ := db.ParseTime(exp)
	entry = sessionEntry{active: err == nil && expires.After(now), expiresAt: now.Add(c.ttl)}
	if entry.active && expires.Before(entry.expiresAt) {
		entry.expiresAt = expires
	}
	last, _ := db.ParseTime(seen)
	if entry.active && now.Sub(last) > time.Minute {
		_, _ = c.store.DB.ExecContext(ctx, "UPDATE user_sessions SET last_seen_at=? WHERE tenant_id=? AND id=? AND revoked_at IS NULL AND last_seen_at<?", c.store.TimeArg(now), id, sid, c.store.TimeArg(now.Add(-time.Minute)))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gens[id] {
		return false
	}
	if c.devices[id] == nil || len(c.devices[id]) >= 1024 {
		c.devices[id] = map[string]sessionEntry{}
	}
	c.devices[id][sid] = entry
	return entry.active
}
