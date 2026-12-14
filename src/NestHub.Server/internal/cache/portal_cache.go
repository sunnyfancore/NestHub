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

type portalEntry struct {
	snapshot  *PortalSnapshot
	expiresAt time.Time
}

type PortalCache struct {
	mu           sync.RWMutex
	entries      map[string]portalEntry
	tenantGen    map[string]int64
	globalGen    atomic.Int64
	flight       singleflight.Group
	ttl          time.Duration
}

func NewPortalCache() *PortalCache {
	return &PortalCache{
		entries:   make(map[string]portalEntry),
		tenantGen: make(map[string]int64),
		ttl:       5 * time.Minute,
	}
}

func (c *PortalCache) InvalidateTenant(tenantID string) {
	c.mu.Lock()
	c.tenantGen[tenantID]++
	// Prune old entries for this tenant opportunistically
	for k := range c.entries {
		if len(k) > len(tenantID) && k[:len(tenantID)] == tenantID {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
}

func (c *PortalCache) InvalidateAll() {
	c.globalGen.Add(1)
	c.mu.Lock()
	c.entries = make(map[string]portalEntry)
	c.mu.Unlock()
}

func (c *PortalCache) cacheKey(tenantID string, publicView, isAuth, canEdit bool) string {
	g := c.globalGen.Load()
	c.mu.RLock()
	tg := c.tenantGen[tenantID]
	c.mu.RUnlock()
	return fmt.Sprintf("%s|%d|%d|%t|%t|%t", tenantID, g, tg, publicView, isAuth, canEdit)
}

// GetOrBuild returns a cached portal JSON snapshot or coalesces concurrent cold reads via singleflight.
func (c *PortalCache) GetOrBuild(
	tenantID string,
	publicView, isAuth, canEdit bool,
	loader func() (any, error),
) (*PortalLoadResult, error) {
	key := c.cacheKey(tenantID, publicView, isAuth, canEdit)

	now := time.Now()
	c.mu.RLock()
	if ent, ok := c.entries[key]; ok && now.Before(ent.expiresAt) {
		c.mu.RUnlock()
		return &PortalLoadResult{
			Snapshot: ent.snapshot,
			CacheHit: true,
			DBMillis: 0,
		}, nil
	}
	c.mu.RUnlock()

	type sfOutcome struct {
		snapshot *PortalSnapshot
		dbMillis float64
		ownerCh  chan struct{}
	}

	var isLeader atomic.Bool
	v, err, shared := c.flight.Do(key, func() (any, error) {
		isLeader.Store(true)
		start := time.Now()
		data, loadErr := loader()
		dbMs := float64(time.Since(start).Microseconds()) / 1000.0
		if loadErr != nil {
			return nil, loadErr
		}
		payload, marshalErr := json.Marshal(data)
		if marshalErr != nil {
			return nil, marshalErr
		}
		sum := sha256.Sum256(payload)
		etag := `W/"` + stringsToUpperHex(sum[:]) + `"`
		snap := &PortalSnapshot{
			Payload: payload,
			ETag:    etag,
		}

		// Store only if cache key is still valid (no invalidation happened mid-flight)
		if c.cacheKey(tenantID, publicView, isAuth, canEdit) == key {
			c.mu.Lock()
			c.entries[key] = portalEntry{
				snapshot:  snap,
				expiresAt: time.Now().Add(c.ttl),
			}
			c.mu.Unlock()
		}
		return &sfOutcome{snapshot: snap, dbMillis: dbMs}, nil
	})
	if err != nil {
		return nil, err
	}

	out := v.(*sfOutcome)
	// The singleflight leader experiences a cache miss; coalesced followers experience a hit.
	hit := !isLeader.Load() && shared
	dbMs := out.dbMillis
	if hit {
		dbMs = 0
	}
	return &PortalLoadResult{
		Snapshot: out.snapshot,
		CacheHit: hit,
		DBMillis: dbMs,
	}, nil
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
