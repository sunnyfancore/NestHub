package cache

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestRefreshWindowAndCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewPortalCache()
		load := func(id string) bool {
			r, err := c.GetOrBuild(id, false, false, false, func() (any, error) { return id, nil })
			if err != nil {
				t.Fatal(err)
			}
			return r.CacheHit
		}
		load("a")
		load("ab")
		c.ScheduleTenantRefresh("a", 30*time.Second)
		time.Sleep(20 * time.Second)
		c.ScheduleTenantRefresh("a", 30*time.Second)
		if !load("a") {
			t.Fatal("early eviction")
		}
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if load("a") || !load("ab") {
			t.Fatal("wrong deadline or tenant")
		}
		for i := range maxPortalEntries + 10 {
			load(strconv.Itoa(i))
		}
		if len(c.entries) > maxPortalEntries || len(c.tenantGen) > maxPortalEntries {
			t.Fatal("capacity exceeded")
		}
		time.Sleep(c.ttl)
		load("new")
		if len(c.entries) != 1 {
			t.Fatal("expired entries retained")
		}
	})
}
