package httpapi_test

import (
	"encoding/json"
	"nesthub/internal/security"
	"nesthub/internal/services"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func decodeWave[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if e := json.Unmarshal(data, &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func TestDeviceLifecycle(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt, other := testSession(t, h, cfg), testSession(t, h, cfg)
	const path = "/api/auth/sessions"
	type device struct {
		ID      string
		Current bool
	}
	list := func(token string) []device {
		return decodeWave[[]device](t, expectJSON(t, h, "GET", path, token, nil, 200))
	}
	if len(list(other)) != 2 {
		t.Fatal("sessions")
	}
	v := decodeWave[services.AuthResponse](t, expectJSON(t, h, "POST", "/api/auth/renew", jwt, nil, 200))
	if len(list(v.Token)) != 2 {
		t.Fatal("renew")
	}
	expectJSON(t, h, "POST", path+"/revoke-others", jwt, nil, 200)
	expectJSON(t, h, "GET", path, other, nil, 401)
	devices := list(jwt)
	if len(devices) != 1 || !devices[0].Current {
		t.Fatal("current")
	}
	expectJSON(t, h, "DELETE", path+"/"+devices[0].ID, jwt, nil, 204)
	expectJSON(t, h, "GET", path, v.Token, nil, 401)
}
func TestDiagnosticsRecovery(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	for _, base := range []string{"", "https://Portal.example.org:8443/"} {
		cfg.App.PublicBaseUrl = base
		req := httptest.NewRequest("GET", "http://internal.example/api/auth/passkeys/diagnostics", nil)
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("X-Forwarded-Host", "spoof.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		diag := decodeWave[payload](t, w.Body.Bytes())
		if diag["httpsReady"] != (base != "") || diag["effectiveRpId"] != map[bool]string{true: "internal.example", false: "portal.example.org"}[base == ""] {
			t.Fatal("origin")
		}
	}
	const path = "/api/auth/2fa/"
	setup := decodeWave[map[string]string](t, expectJSON(t, h, "POST", path+"setup", jwt, nil, 200))
	code := security.TOTP(setup["secret"], time.Now())
	type codes struct{ RecoveryCodes []string }
	old := decodeWave[codes](t, expectJSON(t, h, "POST", path+"enable", jwt, payload{"code": code}, 200))
	expectJSON(t, h, "POST", path+"recovery-codes", jwt, payload{"password": cfg.SuperAdmin.Password, "code": old.RecoveryCodes[0]}, 400)
	fresh := decodeWave[codes](t, expectJSON(t, h, "POST", path+"recovery-codes", jwt, payload{"password": cfg.SuperAdmin.Password, "code": code}, 200))
	if len(fresh.RecoveryCodes) != 8 || reflect.DeepEqual(old, fresh) {
		t.Fatal("replacement")
	}
	expectJSON(t, h, "POST", path+"disable", jwt, payload{"password": cfg.SuperAdmin.Password, "code": old.RecoveryCodes[0]}, 400)
	expectJSON(t, h, "POST", path+"disable", jwt, payload{"password": cfg.SuperAdmin.Password, "code": fresh.RecoveryCodes[0]}, 200)
}
func TestBackupV2AndImport(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	call := func(m, p string, b any) []byte { t.Helper(); return expectJSON(t, h, m, p, jwt, b, 200) }
	const restore = "/api/admin/restore"
	stamp := time.Now().UTC().Truncate(time.Second)
	b := payload{"categories": []payload{{"id": "root", "name": "父"}, {"id": "sub", "parentId": "root", "name": "子"}}, "links": []payload{{"title": "测试", "url": "https://example.org", "categoryId": "sub", "lastVisitedAt": stamp, "fontIcon": "star", "iconUrl": "https://example.org/icon.png", "tags": "foo, bar", "checkStatus": 3, "clickCount": 5}}, "widgets": payload{"noteContent": "笔记", "todos": []payload{{"id": "1", "text": "待办", "done": true}}}, "site": payload{"title": "测试", "customSearchEngines": []payload{{"id": "custom", "name": "搜索", "urlTemplate": "https://example.org?q={q}"}}}}
	opts := payload{"mode": "replace", "restoreWidgets": true, "restoreSite": true, "backup": b}
	call("POST", restore, opts)
	export := func() services.BackupExportDTO {
		return decodeWave[services.BackupExportDTO](t, call("GET", "/api/admin/export", nil))
	}
	first := export()
	if first.SchemaVersion != 2 || first.Widgets.NoteContent != "笔记" || len(first.Widgets.Todos) != 1 || !first.Links[0].LastVisitedAt.Equal(stamp) || len(first.Site.CustomSearchEngines) != 1 {
		t.Fatal("v2")
	}
	share := decodeWave[services.ShareLinkItemDTO](t, call("POST", "/api/shares", payload{"categoryId": first.Links[0].CategoryID, "neverExpires": true}))
	const files = "/api/admin/backup/files"
	call("POST", "/api/admin/backup/run-now", nil)
	names := decodeWave[[]struct{ FileName string }](t, call("GET", files, nil))
	if len(names) != 1 {
		t.Fatal("files")
	}
	f := files + "/" + names[0].FileName
	preview := decodeWave[payload](t, call("POST", f+"/preview", nil))
	if preview["affectedSharesCount"] != 1.0 || preview["widgetsTodoCount"] != 1.0 || preview["hasWidgets"] != true {
		t.Fatal("preview")
	}
	call("PUT", "/api/portal/widgets", payload{"noteContent": "清空"})
	result := decodeWave[payload](t, call("POST", f+"/restore", payload{"mode": "replace", "shareStrategy": "rebind", "restoreSite": true, "restoreWidgets": true}))
	if result["sharesRebound"] != 1.0 || result["widgetsRestored"] != true {
		t.Fatal("rebind")
	}
	second := export()
	if first.Links[0].CategoryID == second.Links[0].CategoryID {
		t.Fatal("uuid")
	}
	for _, v := range []*services.BackupExportDTO{&first, &second} {
		for i := range v.Categories {
			c := &v.Categories[i]
			c.ID = ""
			c.ParentID = nil
			c.UpdatedAt = time.Time{}
		}
		l := &v.Links[0]
		l.ID = ""
		l.CategoryID = ""
		l.UpdatedAt = time.Time{}
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("backup field mismatch")
	}
	public := "/api/shares/public/" + share.ShareCode
	if !strings.Contains(string(call("POST", public+"/access", payload{})), "icon.png") {
		t.Fatal("icon")
	}
	email := "recipient@example.org"
	password := security.RandomBase32(12)
	call("POST", "/api/super/tenants", payload{"name": "收件人", "email": email, "password": password})
	token := decodeWave[services.AuthResponse](t, expectJSON(t, h, "POST", "/api/auth/login", "", payload{"email": email, "password": password}, 200)).Token
	summary := decodeWave[payload](t, expectJSON(t, h, "GET", "/api/dashboard/summary", token, nil, 200))
	if summary["ops"] != nil || summary["backup"] != nil {
		t.Fatal("admin metrics exposed")
	}
	expectJSON(t, h, "GET", files, token, nil, 403)
	expectJSON(t, h, "POST", public+"/import", token, payload{"targetCategoryId": share.CategoryID}, 400)
	for i := 0; i < 2; i++ {
		v := decodeWave[payload](t, expectJSON(t, h, "POST", public+"/import", token, payload{}, 200))
		if v["linksCreated"] != float64(1-i) || v["linksSkipped"] != float64(i) || v["categoriesCreated"] != float64(1-i) {
			t.Fatal("share import")
		}
	}
	if v := decodeWave[payload](t, call("POST", restore, opts)); v["sharesRevoked"] != 1.0 {
		t.Fatal("revoke")
	}
	expectJSON(t, h, "POST", public+"/access", jwt, payload{}, 404)
	if e := os.WriteFile(filepath.Join(cfg.Updates.DataPath, "backups", "large.json"), []byte(strings.Repeat(" ", 11<<20)+`{"categories":[],"links":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	call("POST", files+"/large.json/preview", nil)
	expectJSON(t, h, "POST", files+"/..%2Flarge.json/preview", jwt, nil, 404)
}
func TestLinkRetriesAndDashboard(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	folder := decodeWave[struct{ ID string }](t, expectJSON(t, h, "POST", "/api/categories", jwt, payload{"name": "测试"}, 200))
	body, _ := json.Marshal(payload{"categoryId": folder.ID, "title": "链接", "url": "https://example.org", "tags": "one, two"})
	create := func(key string, want int) string {
		req := httptest.NewRequest("POST", "/api/links", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("X-Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	create("bad", 400)
	if create("retry-123", 200) != create("retry-123", 200) {
		t.Fatal("idempotency")
	}
	for tag, n := range map[string]int{"two": 1, "tw": 0} {
		links := decodeWave[[]payload](t, expectJSON(t, h, "GET", "/api/admin/links?categoryId="+folder.ID+"&tag="+tag+"&keyword=one", jwt, nil, 200))
		if len(links) != n {
			t.Fatal("filters")
		}
	}
	d := decodeWave[payload](t, expectJSON(t, h, "GET", "/api/dashboard/summary", jwt, nil, 200))
	for _, k := range []string{"security", "ops", "backup", "topLinks", "brokenIconCount", "recentBookmarks"} {
		if d[k] == nil {
			t.Fatal(k)
		}
	}
	if d["linkCount"] != d["bookmarkCount"] {
		t.Fatal("counts")
	}
}

func TestAccountCooldownAndKeyRestrictions(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	key := decodeWave[services.CreatedKey](t, expectJSON(t, h, "POST", "/api/api-keys", jwt, payload{"name": "client", "scopes": "write", "expiresInDays": 1}, 200))
	for _, path := range []string{"/api/auth/sessions", "/api/auth/passkeys/diagnostics", "/api/admin/backup/files"} {
		expectJSON(t, h, "GET", path, key.PlainKey, nil, 403)
	}
	expectJSON(t, h, "POST", "/api/auth/2fa/recovery-codes", key.PlainKey, payload{}, 403)
	for i := range 6 {
		req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"missing@example.org","password":"invalid"}`))
		req.RemoteAddr = "192.0.2." + string(rune('1'+i)) + ":1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if (w.Code == 429) != (i == 5) {
			t.Fatal("cooldown", i, w.Code)
		}
	}
}

func TestAuditFixesSecurityAndConsistency(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)

	// P2-6: Reusing X-Idempotency-Key with a different payload must return 409 Conflict.
	folder := decodeWave[struct{ ID string }](t, expectJSON(t, h, "POST", "/api/categories", jwt, payload{"name": "审计分类"}, 200))
	postLink := func(key, title, url string, want int) {
		body, _ := json.Marshal(payload{"categoryId": folder.ID, "title": title, "url": url})
		req := httptest.NewRequest("POST", "/api/links", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("X-Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("idempotency key=%s want=%d got=%d body=%s", key, want, w.Code, w.Body.String())
		}
	}
	postLink("audit-key-0001", "链接A", "https://a.example.org", 200)
	postLink("audit-key-0001", "链接A", "https://a.example.org", 200)
	postLink("audit-key-0001", "链接B", "https://b.example.org", 409)

	// P2-4: max_views=1 share can be viewed once and then imported using its importToken without burning a 2nd view.
	maxOne := 1
	share := decodeWave[services.ShareLinkItemDTO](t, expectJSON(t, h, "POST", "/api/shares", jwt, payload{
		"categoryId": folder.ID, "neverExpires": true, "maxViews": maxOne,
	}, 200))
	pub := "/api/shares/public/" + share.ShareCode
	viewResp := decodeWave[services.PublicShareContentDTO](t, expectJSON(t, h, "POST", pub+"/access", "", payload{}, 200))
	if viewResp.ImportToken == "" {
		t.Fatal("expected importToken on public share access")
	}
	// A second view must now fail (quota=1 exhausted).
	expectJSON(t, h, "POST", pub+"/access", "", payload{}, 404)
	// Direct import without importToken must also fail (quota exhausted).
	expectJSON(t, h, "POST", pub+"/import", jwt, payload{}, 404)
	// Import with valid importToken from the legitimate view must succeed!
	expectJSON(t, h, "POST", pub+"/import", jwt, payload{"importToken": viewResp.ImportToken}, 200)

	// P2-5: Single-tenant backup with embedded tenantId cannot be spoofed via conflicting sourceTenantId (400),
	// and cross-tenant replace restore must force-revoke existing shares even if shareStrategy=rebind.
	share2 := decodeWave[services.ShareLinkItemDTO](t, expectJSON(t, h, "POST", "/api/shares", jwt, payload{
		"categoryId": folder.ID, "neverExpires": true,
	}, 200))
	spoofPayload := payload{
		"mode":           "replace",
		"shareStrategy":  "rebind",
		"sourceTenantId": "spoofed-same-tenant",
		"backup": payload{
			"schemaVersion": 2,
			"tenantId":      "other-source-tenant",
			"categories":    []payload{{"id": "c-other", "name": "审计分类"}},
			"links":         []payload{{"categoryId": "c-other", "title": "他人链接", "url": "https://other.example.org"}},
		},
	}
	expectJSON(t, h, "POST", "/api/admin/restore", jwt, spoofPayload, 400)
	backupPayload := payload{
		"mode":          "replace",
		"shareStrategy": "rebind",
		"backup": payload{
			"schemaVersion": 2,
			"tenantId":      "other-source-tenant",
			"categories":    []payload{{"id": "c-other", "name": "审计分类"}},
			"links":         []payload{{"categoryId": "c-other", "title": "他人链接", "url": "https://other.example.org"}},
		},
	}
	res := decodeWave[payload](t, expectJSON(t, h, "POST", "/api/admin/restore", jwt, backupPayload, 200))
	if res["sharesRevoked"] != 1.0 && res["sharesRevoked"] != 2.0 {
		t.Fatalf("expected cross-tenant replace to revoke existing shares, got %v", res["sharesRevoked"])
	}
	expectJSON(t, h, "POST", "/api/shares/public/"+share2.ShareCode+"/access", "", payload{}, 404)

	// P1-6: Revoking a device session directly in DB (multi-instance simulation without local cache invalidation) must reject immediately.
	expectJSON(t, h, "GET", "/api/auth/sessions", jwt, nil, 200)
	if _, err := store.DB.Exec("UPDATE user_sessions SET revoked_at=?", store.TimeArg(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}
	expectJSON(t, h, "GET", "/api/auth/sessions", jwt, nil, 401)
}
