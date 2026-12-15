package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFeatureUpgradeAndCopy(t *testing.T) {
	ctx := t.Context()
	open := func() *Store {
		s, e := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { s.Close() })
		if e = s.AutoSync(ctx); e != nil {
			t.Fatal(e)
		}
		return s
	}
	src := open()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := src.DB.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	now := src.TimeArg(time.Now())
	exec("INSERT INTO tenants(id,name,created_at,updated_at) VALUES('a','a',?,?)", now, now)
	exec("INSERT INTO folders(id,tenant_id,name,created_at,updated_at) VALUES('f','a','f',?,?)", now, now)
	exec("INSERT INTO bookmarks(id,tenant_id,title,url,created_at,updated_at) VALUES('b','a','b','https://example.org',?,?)", now, now)
	exec("INSERT INTO site_settings(id,tenant_id,title,created_at,updated_at) VALUES('s','a','test',?,?)", now, now)
	for table, cols := range map[string][]string{"tenants": {"privacy_pin_hash"}, "bookmarks": {"deleted_at", "monitor_enabled", "last_latency_ms"}, "folders": {"deleted_at", "is_private"}, "site_settings": {"wallpaper_mode", "wallpaper_url", "wallpaper_blur", "wallpaper_overlay", "intranet_probe_url", "intranet_auto_switch", "allow_submissions"}} {
		for _, col := range cols {
			exec("ALTER TABLE " + table + " DROP COLUMN " + col)
		}
	}
	for _, name := range []string{"ai_settings", "notification_settings", "link_submissions"} {
		exec("DROP TABLE " + name)
	}
	if _, e := CopyAll(ctx, src, open()); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := src.AutoSync(ctx); e != nil {
			t.Fatal(e)
		}
	}
	exec("UPDATE tenants SET privacy_pin_hash='hash'")
	exec("UPDATE folders SET is_private=1,deleted_at=?", now)
	exec("UPDATE bookmarks SET monitor_enabled=1,last_latency_ms=79,deleted_at=?", now)
	exec("UPDATE site_settings SET intranet_auto_switch=1,allow_submissions=1")
	exec("INSERT INTO ai_settings(tenant_id,updated_at) VALUES('a',?)", now)
	exec("INSERT INTO notification_settings(id,updated_at) VALUES('global',?)", now)
	exec("INSERT INTO link_submissions(id,tenant_id,title,url,created_at) VALUES('p','a','title','https://example.org',?)", now)
	dst := open()
	counts, e := CopyAll(ctx, src, dst)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"ai_settings", "notification_settings", "link_submissions"} {
		if counts[name] != 1 {
			t.Fatal(name)
		}
	}
	for _, condition := range []string{"tenants WHERE privacy_pin_hash='hash'", "folders WHERE deleted_at IS NOT NULL AND is_private=1", "bookmarks WHERE deleted_at IS NOT NULL AND monitor_enabled=1 AND last_latency_ms=79", "site_settings WHERE wallpaper_overlay=30 AND wallpaper_mode='none' AND intranet_auto_switch=1 AND allow_submissions=1"} {
		var n int
		if e = dst.DB.QueryRow("SELECT COUNT(*) FROM " + condition).Scan(&n); e != nil || n != 1 {
			t.Fatal(condition, e)
		}
	}
}
