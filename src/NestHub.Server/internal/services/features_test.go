package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mockService 将测试请求交给本地 HTTP 处理器，不放宽生产拨号策略。
func mockService(t *testing.T, c *http.Client, handler http.HandlerFunc) {
	old := c.Transport
	t.Cleanup(func() { c.Transport = old })
	c.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler(w, r)
		return w.Result(), nil
	})
}
func TestBingSingleFlight(t *testing.T) {
	var calls atomic.Int32
	mockService(t, bingClient, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "www.bing.com" || r.URL.Query().Get("mkt") != "zh-CN" {
			t.Error("endpoint")
		}
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, `{"images":[{"url":"/a.jpg","title":"Title","copyright":"author"}]}`)
		case 2:
			fmt.Fprint(w, `{"images":[{"url":"//evil.example"}]}`)
		default:
			w.WriteHeader(500)
		}
	})
	s := &SiteSettingService{}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			v, e := s.BingWallpaper(t.Context())
			if e != nil || v.(bingImage).URL != "https://www.bing.com/a.jpg" {
				t.Error("image")
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || time.Until(s.bing.expires) < 5*time.Hour {
		t.Fatal("cache")
	}
	s.bing.expires = time.Now().Add(-time.Hour)
	for range 2 {
		_, e := s.BingWallpaper(t.Context())
		if se, ok := AsStatusError(e); !ok || se.Code != 503 {
			t.Fatal("unsafe response")
		}
	}
}
func featureStore(t *testing.T) *db.Store {
	t.Helper()
	s, e := db.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	if e = s.AutoSync(t.Context()); e != nil {
		t.Fatal(e)
	}
	now := s.TimeArg(time.Now())
	if _, e = s.DB.Exec("INSERT INTO tenants(id,name,created_at,updated_at) VALUES('a','a',?,?)", now, now); e != nil {
		t.Fatal(e)
	}
	return s
}
func TestChatValidation(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now())
	for _, id := range []string{"visible", "secret"} {
		if _, e := store.DB.Exec("INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES(?,'a',?,?,?,?)", id, id, id == "secret", now, now); e != nil {
			t.Fatal(e)
		}
	}
	a := AIInput{Enabled: true, BaseURL: "https://example.org/v1", Model: "test", APIKey: "fixture"}
	if _, e := svc.AIConfig(ctx, "a", &a); e != nil {
		t.Fatal(e)
	}
	content := `{"description":"short","tags":"tag","suggestedCategoryId":"visible","suggestedCategoryName":"fake"}`
	mockService(t, aiClient, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" || strings.Contains(string(b), "secret") {
			t.Error("request")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
	})
	if test, e := svc.Chat(ctx, "a", nil); e != nil || !test.(map[string]any)["ok"].(bool) {
		t.Fatal("test")
	}
	l := &LinkInput{URL: "https://example.org"}
	v, e := svc.Chat(ctx, "a", l)
	b, _ := json.Marshal(v)
	if e != nil || !strings.Contains(string(b), `"suggestedCategoryName":"visible"`) {
		t.Fatal("category mapping")
	}
	for _, bad := range []string{content + " trailing", "{}", `{"tags":"x","description":"y","extra":1}`} {
		content = bad
		if _, e = svc.Chat(ctx, "a", l); e == nil {
			t.Error("invalid AI output accepted")
		}
	}
	a.ClearAPIKey = true
	if _, e = svc.AIConfig(ctx, "a", &a); e != nil {
		t.Fatal(e)
	}
	if got, e := svc.loadAI(ctx, "a"); e != nil || got.APIKey != "" {
		t.Fatal("clear")
	}
}
func TestNotificationFormats(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	var received map[string]any
	var path string
	mockService(t, notificationClient, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		received = nil
		if json.NewDecoder(r.Body).Decode(&received) != nil {
			t.Error("payload")
		}
	})
	for typ, key := range map[string]string{"generic": "message", "bark": "body", "wecom": "markdown", "feishu": "content", "telegram": "chat_id"} {
		n := NotificationInput{WebhookType: typ, WebhookURL: "https://example.org/token", TelegramChatID: "test"}
		if _, e := svc.Notifications(t.Context(), &n); e != nil {
			t.Fatal(e)
		}
		if v, e := svc.TestNotification(t.Context()); e != nil || !v.(map[string]any)["ok"].(bool) || received[key] == nil || typ == "telegram" && path != "/token/sendMessage" {
			t.Fatal(typ)
		}
	}
}
func TestPrivateTreeAndTokens(t *testing.T) {
	parent, child := "private", "child"
	all := []models.Folder{{ID: parent, IsPrivate: true}, {ID: child, ParentID: &parent}, {ID: "deep", ParentID: &child}, {ID: "public"}}
	if v := visibleFolders(all); len(v) != 1 || v[0].ID != "public" {
		t.Fatal("descendant leak")
	}
	s := featureStore(t)
	if _, e := s.DB.Exec("UPDATE tenants SET password_hash='fixture' WHERE id='a'"); e != nil {
		t.Fatal(e)
	}
	svc := NewPortalService(s, cache.NewPortalCache())
	v, e := svc.privacy(context.Background(), "a")
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []*models.TenantContext{
		{TenantID: "a", SessionID: "sess-1"},
		{TenantID: "a", SessionID: "sess-2"},
		{TenantID: "a", SessionID: "sess-1", IsAPIKey: true},
		{TenantID: "b", SessionID: "sess-1"},
	} {
		for _, d := range []time.Duration{-time.Minute, time.Minute} {
			token := v.sign("test", "a", "sess-1", time.Now().Add(d).Unix())
			want := tc.TenantID == "a" && tc.SessionID == "sess-1" && !tc.IsAPIKey && d > 0
			if got := svc.Unlocked(t.Context(), tc, false, token, "test"); got != want {
				t.Fatalf("invalid token decision for %+v (d=%v): got %v want %v", tc, d, got, want)
			}
		}
	}
}

func TestChatRejectsPrivateContext(t *testing.T) {
	store := featureStore(t)
	svc := NewAdminService(store, cache.NewPortalCache())
	ctx := t.Context()
	now := store.TimeArg(time.Now())
	if _, e := store.DB.Exec("INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES('pub','a','Public',0,?,?),('priv','a','Secret',1,?,?),('privchild','a','SecretChild',0,?,?)", now, now, now, now, now, now); e != nil {
		t.Fatal(e)
	}
	if _, e := store.DB.Exec("UPDATE folders SET parent_id='priv' WHERE id='privchild'"); e != nil {
		t.Fatal(e)
	}
	if _, e := store.DB.Exec("INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,created_at,updated_at) VALUES('bpriv','a','privchild','Vault','https://vault.example',?,?),('bnocat','a',NULL,'Unassigned','https://nocat.example',?,?)", now, now, now, now); e != nil {
		t.Fatal(e)
	}
	a := AIInput{Enabled: true, BaseURL: "https://example.org/v1", Model: "test", APIKey: "fixture"}
	if _, e := svc.AIConfig(ctx, "a", &a); e != nil {
		t.Fatal(e)
	}
	called := false
	mockService(t, aiClient, func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(500)
	})
	for _, in := range []*LinkInput{
		{URL: "https://vault.example", CategoryID: "priv"},
		{URL: "https://vault.example", CategoryID: "privchild"},
		{URL: "https://vault.example", LinkID: "bpriv"},
		{URL: "https://nocat.example", LinkID: "bnocat"},
		{URL: "https://missing.example", LinkID: "nonexistent-link"},
	} {
		_, e := svc.Chat(ctx, "a", in)
		if se, ok := AsStatusError(e); !ok || se.Code != 403 {
			t.Fatalf("expected 403 for private AI input %+v, got %v", in, e)
		}
	}
	if called {
		t.Fatal("external AI endpoint should not be called for private category or link")
	}
}

func TestTrashRestoreIsolationAndOrphanPrivacy(t *testing.T) {
	store := featureStore(t)
	c := cache.NewPortalCache()
	svc := NewAdminService(store, c)
	ctx := t.Context()
	t1 := store.TimeArg(time.Now().UTC().Add(-2 * time.Hour))
	t0 := store.TimeArg(time.Now().UTC().Add(-3 * time.Hour))
	if _, e := store.DB.Exec("INSERT INTO folders(id,tenant_id,name,is_private,created_at,updated_at) VALUES('pub','a','Public',0,?,?),('f1','a','Work',0,?,?)", t0, t0, t0, t0); e != nil {
		t.Fatal(e)
	}
	if _, e := store.DB.Exec("INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,deleted_at,created_at,updated_at) VALUES('l-old','a','f1','OldDeleted','https://old.example',?,?,?),('l-cur','a','f1','Current','https://cur.example',NULL,?,?)", t1, t0, t0, t0, t0); e != nil {
		t.Fatal(e)
	}
	// Soft-delete f1 -> l-cur gets f1's deleted_at, l-old keeps its earlier t1.
	if e := trashFolder(ctx, store, c, "a", "f1"); e != nil {
		t.Fatal(e)
	}
	// Restore f1 -> only l-cur should be restored; l-old must stay in trash.
	res, e := svc.ChangeTrash(ctx, "a", TrashSelection{CategoryIDs: []string{"f1"}}, false)
	if e != nil {
		t.Fatal(e)
	}
	counts := res.(map[string]int64)
	if counts["categoriesRestored"] != 1 || counts["linksRestored"] != 1 {
		t.Fatalf("expected 1 category + 1 cascade link restored, got %+v", counts)
	}
	var oldDel any
	if e = store.Read().QueryRowContext(ctx, "SELECT deleted_at FROM bookmarks WHERE id='l-old'").Scan(&oldDel); e != nil || oldDel == nil {
		t.Fatalf("independently deleted link should remain in trash, got deleted_at=%v err=%v", oldDel, e)
	}
	// Orphan link restore: delete folder f1 and purge it, leaving an orphaned deleted link pointing to missing folder 'missing-folder'.
	if _, e := store.DB.Exec("INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,deleted_at,created_at,updated_at) VALUES('l-orphan','a','missing-folder','Secret','https://secret.example',?,?,?)", t1, t0, t0); e != nil {
		t.Fatal(e)
	}
	if _, e = svc.ChangeTrash(ctx, "a", TrashSelection{LinkIDs: []string{"l-orphan"}}, false); e != nil {
		t.Fatal(e)
	}
	var restoredFolder string
	var isPriv bool
	if e = store.Read().QueryRowContext(ctx, "SELECT b.folder_id, f.is_private FROM bookmarks b JOIN folders f ON f.id=b.folder_id WHERE b.id='l-orphan' AND b.deleted_at IS NULL").Scan(&restoredFolder, &isPriv); e != nil {
		t.Fatal(e)
	}
	if restoredFolder == "pub" || !isPriv {
		t.Fatalf("orphan link must restore to private recovery folder, got folder=%s isPrivate=%v", restoredFolder, isPriv)
	}
}
