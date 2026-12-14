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
