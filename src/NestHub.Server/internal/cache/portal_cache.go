package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

type PortalSnapshot struct {
	Payload []byte
	ETag    string
}

type PortalLoadResult struct {
	Snapshot *PortalSnapshot
	CacheHit bool
	DBMillis float64
}

const maxPortalEntries = 256

type portalEntry struct {
	tenant    string
	value     any
	expiresAt time.Time
}

type PortalCache struct {
	hits, misses atomic.Uint64
	mu           sync.RWMutex
	entries      map[string]portalEntry
	tenantGen    map[string]uint64
	nextGen      uint64
	pending      map[string]*time.Timer
	flight       singleflight.Group
	ttl          time.Duration
}

func NewPortalCache() *PortalCache {
	return &PortalCache{entries: make(map[string]portalEntry), tenantGen: make(map[string]uint64), pending: make(map[string]*time.Timer), ttl: 5 * time.Minute}
}

// ScheduleTenantRefresh coalesces clicks without extending the first click's deadline.
func (c *PortalCache) ScheduleTenantRefresh(id string, delay time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A cold tenant has no cached or in-flight data to refresh.
	if c.tenantGen[id] == 0 || c.pending[id] != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pending[id] == timer {
			c.invalidateLocked(id)
		}
	})
	c.pending[id] = timer
}

// InvalidateTenant discards all views and the search index immediately.
func (c *PortalCache) InvalidateTenant(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalidateLocked(id)
}

func (c *PortalCache) invalidateLocked(id string) {
	if timer := c.pending[id]; timer != nil {
		timer.Stop()
		delete(c.pending, id)
	}
	delete(c.tenantGen, id)
	for key, e := range c.entries {
		if e.tenant == id {
			delete(c.entries, key)
		}
	}
}

// InvalidateAll also prevents in-flight loaders from repopulating old data.
func (c *PortalCache) InvalidateAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, timer := range c.pending {
		timer.Stop()
	}
	clear(c.pending)
	clear(c.entries)
	clear(c.tenantGen)
}

// load shares versioning, coalescing and eviction between snapshots and search.
func (c *PortalCache) load(id, view string, loader func() (any, error)) (any, bool, error) {
	c.mu.Lock()
	gen := c.tenantGen[id]
	if gen == 0 {
		if len(c.tenantGen) >= maxPortalEntries {
			for old := range c.tenantGen {
				c.invalidateLocked(old)
				break
			}
		}
		c.nextGen++
		gen = c.nextGen
		c.tenantGen[id] = gen
	}
	key := fmt.Sprintf("%d|%s", gen, view)
	ent, ok := c.entries[key]
	c.mu.Unlock()
	if ok && time.Now().Before(ent.expiresAt) {
		c.hits.Add(1)
		return ent.value, true, nil
	}
	var leader atomic.Bool
	v, err, _ := c.flight.Do(key, func() (any, error) {
		c.mu.RLock()
		ent, ok := c.entries[key]
		c.mu.RUnlock()
		if ok && time.Now().Before(ent.expiresAt) {
			return ent.value, nil
		}
		leader.Store(true)

		value, err := loader()
		if err != nil {
			return nil, err
		}

		c.mu.Lock()
		defer c.mu.Unlock()
		if c.tenantGen[id] == gen {
			now := time.Now()
			var oldest string
			for k, e := range c.entries {
				if !now.Before(e.expiresAt) {
					delete(c.entries, k)
					continue
				}
				if oldest == "" || e.expiresAt.Before(c.entries[oldest].expiresAt) {
					oldest = k
				}
			}
			if len(c.entries) >= maxPortalEntries {
				delete(c.entries, oldest)
			}
			c.entries[key] = portalEntry{tenant: id, value: value, expiresAt: now.Add(c.ttl)}
		}
		return value, nil
	})
	if err != nil {
		return nil, false, err
	}
	if leader.Load() {
		c.misses.Add(1)
	} else {
		c.hits.Add(1)
	}
	return v, !leader.Load(), nil
}

// GetSearchIndex caches an immutable tenant index under the portal generation.
func (c *PortalCache) GetSearchIndex(id string, loader func() (any, error)) (any, error) {
	result, _, err := c.load(id, "search", loader)
	return result, err
}

// GetOrBuild caches serialized portal views with their weak ETags.
func (c *PortalCache) GetOrBuild(tenantID string, publicView, isAuth, canEdit bool, loader func() (any, error)) (*PortalLoadResult, error) {
	view := fmt.Sprintf("%t|%t|%t", publicView, isAuth, canEdit)
	var dbMillis float64
	result, hit, err := c.load(tenantID, view, func() (any, error) {
		start := time.Now()
		data, err := loader()
		dbMillis = float64(time.Since(start).Microseconds()) / 1000
		if err != nil {
			return nil, err
		}
		payload, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(payload)
		return &PortalSnapshot{Payload: payload, ETag: `W/"` + stringsToUpperHex(sum[:]) + `"`}, nil
	})
	if err != nil {
		return nil, err
	}
	return &PortalLoadResult{Snapshot: result.(*PortalSnapshot), CacheHit: hit, DBMillis: dbMillis}, nil
}

func stringsToUpperHex(b []byte) string {
	dst := make([]byte, hex.EncodedLen(len(b)))
	hex.Encode(dst, b)
	for i := range dst {
		if dst[i] >= 'a' && dst[i] <= 'f' {
			dst[i] -= 32
		}
	}
	return string(dst)
}

// Hits includes shared loads served by another caller.
func (c *PortalCache) Hits() uint64 { return c.hits.Load() }

// Misses counts successful cache builds.
func (c *PortalCache) Misses() uint64 { return c.misses.Load() }
