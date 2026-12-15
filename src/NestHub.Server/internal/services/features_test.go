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
	for _, tc := range []*models.TenantContext{{TenantID: "a"}, {TenantID: "a", IsAPIKey: true}, {TenantID: "b"}} {
		for _, d := range []time.Duration{-time.Minute, time.Minute} {
			token := v.sign("test", "a", time.Now().Add(d).Unix())
			if got := svc.Unlocked(t.Context(), tc, false, token, "test"); got != (tc.TenantID == "a" && !tc.IsAPIKey && d > 0) {
				t.Fatal("invalid token decision")
			}
		}
	}
}
