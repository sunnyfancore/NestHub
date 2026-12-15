package httpapi_test

import (
	"encoding/json"
	"nesthub/internal/cache"
	"nesthub/internal/models"
	"nesthub/internal/services"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type object = map[string]any

func field(t *testing.T, b []byte, key string) string {
	t.Helper()
	var obj object
	if json.Unmarshal(b, &obj) != nil {
		t.Fatal("invalid JSON")
	}
	v, ok := obj[key].(string)
	if !ok || v == "" {
		t.Fatal("missing", key)
	}
	return v
}
func TestPrivacyAndTrash(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		return expectJSON(t, h, method, "/api/"+path, jwt, body, status)
	}
	root := field(t, call("POST", "categories", object{"name": "HiddenRoot", "isPrivate": true}, 200), "id")
	child := field(t, call("POST", "categories", object{"name": "HiddenChild", "parentId": root}, 200), "id")
	link := field(t, call("POST", "links", object{"title": "HiddenLink", "url": "https://example.org/private", "categoryId": child, "isPinned": true}, 200), "id")
	share := field(t, call("POST", "shares", object{"categoryId": child}, 200), "shareCode")
	expectJSON(t, h, "GET", "/api/shares/public/"+share, "", nil, 404)
	expectJSON(t, h, "POST", "/api/shares/public/"+share+"/access", "", nil, 404)
	call("PUT", "auth/privacy-pin", object{"currentPassword": cfg.SuperAdmin.Password, "pin": "1234"}, 200)
	call("POST", "portal/privacy/unlock", object{"pin": "wrong"}, 403)
	unlock := field(t, call("POST", "portal/privacy/unlock", object{"pin": "1234"}, 200), "unlockToken")
	check := func(path, token string, want bool) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+jwt)
		r.Header.Set("X-Privacy-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "HiddenLink") != want || (!want && strings.Contains(w.Body.String(), "HiddenChild")) || want && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("privacy mismatch", path, w.Code)
		}
	}
	for _, path := range []string{"portal", "portal/search?keyword=Hidden"} {
		check(path, "", false)
		check(path, unlock, true)
		check(path, unlock+"x", false)
		check(path, "", false)
	}
	check("portal?publicView=true", unlock, false)
	if raw := string(call("GET", "admin/export", nil, 200)); strings.Contains(strings.ToLower(raw), "privacypin") || !strings.Contains(raw, `"isPrivate":true`) {
		t.Fatal("backup privacy")
	}
	next := cfg.SuperAdmin.Password + "x"
	call("POST", "auth/change-password", object{"currentPassword": cfg.SuperAdmin.Password, "newPassword": next}, 200)
	cfg.SuperAdmin.Password = next
	jwt = testSession(t, h, cfg)
	check("portal", unlock, false)
	call("DELETE", "categories/"+root, nil, 204)
	for _, p := range []string{"admin/categories", "admin/links", "admin/export", "dashboard/summary", "shares"} {
		if strings.Contains(string(call("GET", p, nil, 200)), "Hidden") {
			t.Fatal("deleted record", p)
		}
	}
	if !strings.Contains(string(call("GET", "admin/trash", nil, 200)), "HiddenLink") {
		t.Fatal("trash empty")
	}
	if strings.Contains(string(call("GET", "admin/trash?targetTenantId="+models.PublicTenantID, nil, 200)), "HiddenLink") {
		t.Fatal("cross tenant trash")
	}
	sel := object{"linkIds": []string{link}}
	call("DELETE", "admin/trash?targetTenantId="+models.PublicTenantID, sel, 200)
	if !strings.Contains(string(call("POST", "admin/trash/restore", sel, 200)), `"categoriesRestored":2`) {
		t.Fatal("parent chain")
	}
	if !strings.Contains(string(call("GET", "admin/links", nil, 200)), "HiddenLink") {
		t.Fatal("restore")
	}
	call("DELETE", "bookmarks/"+link, nil, 204)
	if !strings.Contains(string(call("DELETE", "admin/trash", sel, 200)), `"linksPurged":1`) {
		t.Fatal("physical delete")
	}
	call("DELETE", "folders/"+root, nil, 204)
	if _, e := store.DB.Exec("UPDATE folders SET deleted_at=? WHERE id=?", store.TimeArg(time.Now().Add(-31*24*time.Hour)), child); e != nil {
		t.Fatal(e)
	}
	if e := services.NewAdminService(store, cache.NewPortalCache()).ExpireTrash(t.Context()); e != nil {
		t.Fatal(e)
	}
	if raw := string(call("GET", "admin/trash", nil, 200)); strings.Contains(raw, child) || !strings.Contains(raw, root) {
		t.Fatal("expiry")
	}
	call("DELETE", "admin/trash", object{"purgeAll": true}, 200)
}
func TestSiteMonitorAndBackup(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		return expectJSON(t, h, method, "/api/"+path, jwt, body, status)
	}
	for _, bad := range []object{{"wallpaperMode": "bad"}, {"wallpaperBlur": 31}, {"wallpaperOverlay": 86}, {"wallpaperUrl": "/uploads/../x"}, {"intranetProbeUrl": "http://user@host"}} {
		bad["title"] = "test"
		call("PUT", "site", bad, 400)
	}
	for _, b := range [][]byte{[]byte("<svg/>"), make([]byte, (5<<20)+1)} {
		if uploadPart(t, h, jwt, "/api/site/upload-wallpaper", b).Code != 400 {
			t.Fatal("invalid image accepted")
		}
	}
	rec := uploadPart(t, h, jwt, "/api/site/upload-wallpaper", []byte("GIF89a"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/uploads/wallpaper-") {
		t.Fatal("wallpaper", rec.Code)
	}
	site := object{"title": "site", "wallpaperMode": "custom", "wallpaperBlur": 15, "wallpaperOverlay": 0, "wallpaperUrl": field(t, rec.Body.Bytes(), "url"), "intranetAutoSwitch": true, "intranetProbeUrl": "http://192.168.1.1/", "allowSubmissions": true}
	call("PUT", "site", site, 200)
	cat := field(t, call("POST", "categories", object{"name": "monitor", "isPrivate": true}, 200), "id")
	id := field(t, call("POST", "links", object{"title": "probe", "categoryId": cat, "url": "http://127.0.0.1/", "monitorEnabled": true}, 200), "id")
	call("POST", "portal/links/probe", object{"ids": make([]string, 21)}, 400)
	r := call("POST", "portal/links/probe", object{"ids": []string{id, "absent"}}, 200)
	if !strings.Contains(string(r), `"checkStatus":4`) {
		t.Fatal("probe result")
	}
	var ms int
	if e := store.DB.QueryRow("SELECT last_latency_ms FROM bookmarks WHERE id=? AND last_checked_at IS NOT NULL", id).Scan(&ms); e != nil {
		t.Fatal(e)
	}
	backup := call("GET", "admin/export", nil, 200)
	call("POST", "admin/restore", object{"mode": "replace", "restoreSite": true, "backup": json.RawMessage(backup)}, 200)
	for _, v := range []string{`"wallpaperOverlay":0`, `"intranetAutoSwitch":true`, `"wallpaperBlur":15`, `"allowSubmissions":true`, `"monitorEnabled":true`, `"isPrivate":true`, `"lastLatencyMs":`} {
		if !strings.Contains(string(call("GET", "admin/export", nil, 200)), v) {
			t.Fatal("roundtrip", v)
		}
	}
}
func TestBatchAndSubmissions(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		return expectJSON(t, h, method, "/api/"+path, jwt, body, status)
	}
	batch := object{"newCategoryName": "tabs", "links": []object{{"url": "https://example.com/a/", "title": "A"}, {"url": "https://www.example.com/a?utm_source=x", "title": "B"}}}
	raw := call("POST", "admin/links/batch-create", batch, 200)
	cat := field(t, raw, "categoryId")
	if !strings.Contains(string(raw), `"created":1`) || !strings.Contains(string(call("POST", "admin/links/batch-create", batch, 200)), `"skipped":2`) {
		t.Fatal("duplicate")
	}
	call("POST", "admin/links/batch-create", object{"categoryId": cat, "links": make([]object, 101)}, 400)
	tenant := field(t, call("GET", "admin/export", nil, 200), "tenantId")
	submit := func(status int) []byte {
		t.Helper()
		return expectJSON(t, h, http.MethodPost, "/api/portal/submissions", "", object{"tenantId": tenant, "title": "visitor", "url": "https://example.org/submission"}, status)
	}
	submit(403)
	call("PUT", "site", object{"title": "site", "allowSubmissions": true}, 200)
	id := field(t, submit(200), "id")
	if !strings.Contains(string(call("GET", "dashboard/summary", nil, 200)), `"pendingSubmissionCount":1`) {
		t.Fatal("pending count")
	}
	path := "admin/submissions/" + id
	call("POST", path+"/approve", object{"categoryId": "missing"}, 400)
	call("POST", path+"/approve", object{"categoryId": cat, "title": "reviewed"}, 200)
	call("POST", path+"/approve", object{"categoryId": cat}, 404)
	if !strings.Contains(string(call("GET", "admin/links", nil, 200)), "reviewed") {
		t.Fatal("approval")
	}
	call("DELETE", path, nil, 200)
	id = field(t, submit(200), "id")
	call("POST", "admin/submissions/"+id+"/reject", nil, 200)
	if !strings.Contains(string(call("GET", "admin/submissions?status=rejected", nil, 200)), id) {
		t.Fatal("rejected")
	}
	submit(200)
	submit(200)
	submit(429)
}
func TestConfigRedaction(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	for _, item := range []struct {
		path, key, flag string
		input           object
	}{
		{"ai", "apiKey", "hasApiKey", object{"enabled": true, "baseUrl": "https://example.com/v1", "model": "m", "apiKey": "secret-marker"}},
		{"notifications", "webhookUrl", "hasWebhookUrl", object{"webhookUrl": "https://example.com/path/secret-marker", "webhookType": "generic"}}} {
		p := "/api/admin/" + item.path + "/config"
		expectJSON(t, h, "GET", p, "", nil, 401)
		for i := range 2 {
			expectJSON(t, h, "PUT", p, jwt, item.input, 200)
			delete(item.input, item.key)
			raw := string(expectJSON(t, h, "GET", p, jwt, nil, 200))
			if strings.Contains(raw, "secret-marker") || !strings.Contains(raw, `"`+item.flag+`":true`) {
				t.Fatal("config", i)
			}
		}
	}
	expectJSON(t, h, "PUT", "/api/admin/notifications/config", jwt, object{"webhookUrl": "http://127.0.0.1"}, 400)
	expectJSON(t, h, "PUT", "/api/admin/ai/config", jwt, object{"baseUrl": "file:///tmp"}, 400)
}
func TestFeatureKeyScopes(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	for _, scope := range []string{"read", "write"} {
		var k services.CreatedKey
		if json.Unmarshal(expectJSON(t, h, "POST", "/api/api-keys", jwt, object{"name": "tabs", "scopes": scope}, 200), &k) != nil {
			t.Fatal("key creation")
		}
		for _, path := range []string{"/api/auth/privacy-pin", "/api/portal/privacy/unlock", "/api/admin/ai/config", "/api/admin/notifications/config"} {
			expectJSON(t, h, "GET", path, k.PlainKey, nil, 403)
		}
		want := 403
		if scope == "write" {
			want = 200
		}
		expectJSON(t, h, "POST", "/api/admin/links/batch-create", k.PlainKey, object{"newCategoryName": "tabs", "links": []object{{"title": "tab", "url": "https://example.com"}}}, want)
	}
}

func TestPublicPortalPrivacyAndShareRevocation(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	target := "?targetTenantId=" + models.PublicTenantID
	post := func(path string, body object) string {
		t.Helper()
		return field(t, expectJSON(t, h, "POST", "/api/"+path+target, jwt, body, 200), "id")
	}
	root := post("categories", object{"name": "RestrictedPublic", "isPrivate": true})
	child := post("categories", object{"name": "RestrictedChild", "parentId": root})
	post("links", object{"title": "RestrictedLink", "url": "https://example.com", "isPinned": true, "categoryId": child})
	for _, path := range []string{"/api/portal", "/api/portal/search?keyword=Restricted"} {
		if strings.Contains(string(expectJSON(t, h, "GET", path, "", nil, 200)), "Restricted") {
			t.Fatal("public privacy")
		}
	}
	expectJSON(t, h, "POST", "/api/portal/privacy/unlock", jwt, object{"password": cfg.SuperAdmin.Password}, 200)
	id := field(t, expectJSON(t, h, "POST", "/api/categories", jwt, object{"name": "share"}, 200), "id")
	code := field(t, expectJSON(t, h, "POST", "/api/shares", jwt, object{"categoryId": id}, 200), "shareCode")
	expectJSON(t, h, "DELETE", "/api/categories/"+id, jwt, nil, 204)
	expectJSON(t, h, "POST", "/api/admin/trash/restore", jwt, object{"categoryIds": []string{id}}, 200)
	expectJSON(t, h, "GET", "/api/shares/public/"+code, "", nil, 404)
}
