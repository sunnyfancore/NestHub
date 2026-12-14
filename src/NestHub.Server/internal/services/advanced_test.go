package services

import (
	"context"
	"fmt"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"path/filepath"
	"testing"
	"time"
)

type fixedIcons struct{}

func (fixedIcons) Discover(context.Context, string) []string {
	return []string{"https://example.org/no", "https://example.org/ok"}
}
func (fixedIcons) LoadImage(_ context.Context, u string) *IconImage {
	if u == "https://example.org/ok" {
		return &IconImage{}
	}
	return nil
}
func TestScheduledAndIcons(t *testing.T) {
	ctx := t.Context()
	store, err := db.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.AutoSync(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		if _, e := store.DB.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	now := store.TimeArg(time.Now())
	for _, id := range []string{models.PublicTenantID, "off"} {
		exec("INSERT INTO tenants(id,name,is_active,created_at,updated_at) VALUES(?,?,?,?,?)", id, id, id != "off", now, now)
	}
	for i := range 64 {
		id := models.PublicTenantID
		if i == 63 {
			id = "off"
		}
		exec("INSERT INTO bookmarks(id,tenant_id,title,url,created_at,updated_at) VALUES(?,?,?,?,?,?)", fmt.Sprint(i), id, "test", fmt.Sprintf("http://127.0.0.1/%d", i), now, now)
	}
	exec("UPDATE bookmarks SET last_checked_at=? WHERE id='1'", now)
	exec("UPDATE bookmarks SET last_checked_at=? WHERE id='2'", store.TimeArg(time.Now().Add(-48*time.Hour)))
	svc := NewAdminService(store, cache.NewPortalCache())
	tc := &models.TenantContext{TenantID: models.PublicTenantID}
	for i, n := range []int{0, 50, 62, 62} {
		h := 24
		if i == 0 {
			h = 0
		}
		if err = svc.CheckDue(ctx, h); err != nil {
			t.Fatal(err)
		}
		var got int
		if err = store.DB.QueryRow("SELECT count(*) FROM bookmarks WHERE check_status=4").Scan(&got); err != nil || got != n {
			t.Fatalf("batch %d got %d %v", i, got, err)
		}
	}
	exec("UPDATE bookmarks SET font_icon='star' WHERE id='1'")
	exec("UPDATE bookmarks SET icon_url='bad' WHERE id='2'")
	exec("UPDATE bookmarks SET icon_url='https://example.org/no' WHERE id='3'")
	v, err := svc.LinkIcons(ctx, tc, fixedIcons{}, nil, false)
	if err != nil || len(v.([]map[string]any)) != 62 {
		t.Fatal(err)
	}
	for _, n := range []int{60, 2, 0} {
		v, err = svc.LinkIcons(ctx, tc, fixedIcons{}, nil, true)
		if err != nil || v.(map[string]int)["updated"] != n {
			t.Fatal(v, err)
		}
	}
	raw, err := svc.archive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req, err := DecodeRestore(raw, "off", tc.TenantID, true)
	if err != nil || len(req.Backup.Links) != 63 {
		t.Fatal(err)
	}
	req.Mode = "merge"
	if _, err = svc.Restore(ctx, tc, req, false); err != nil {
		t.Fatal(err)
	}
}

func TestArrayArchive(t *testing.T) {
	raw := []byte(`{"tenants":[{"tenantId":"z","tenantName":"首个","backup":{"categories":[],"links":[]}},{"tenantId":"a","categories":[],"links":[]}]}`)
	for current, want := range map[string]string{"other": "z", "a": "a"} {
		r, err := DecodeRestore(raw, current, "", true)
		if err != nil || r.SourceTenantID != want || r.Backup.Links == nil || len(r.available) != 2 {
			t.Fatal("array", err)
		}
	}
}
func TestEngineLimits(t *testing.T) {
	good := CustomSearchEngineDTO{ID: "web", Name: "搜索", URLTemplate: "https://example.org/{q}"}
	for _, list := range [][]CustomSearchEngineDTO{{good, good}, make([]CustomSearchEngineDTO, 21), {{ID: "bad!", Name: "搜索", URLTemplate: good.URLTemplate}}, {{ID: "web", URLTemplate: good.URLTemplate}}} {
		if _, err := encodeEngines(list); err == nil {
			t.Fatal("invalid engines")
		}
	}
}
