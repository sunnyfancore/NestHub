package httpapi_test

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"nesthub/internal/models"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/config"
	"nesthub/internal/db"
	"nesthub/internal/httpapi"
	"nesthub/internal/security"
	"nesthub/internal/services"
)

func setupTestServer(t *testing.T) (*httpapi.Server, *db.Store, *config.Config, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	uploadDir := filepath.Join(dir, "uploads")
	webRoot := filepath.Join(dir, "wwwroot")
	_ = os.MkdirAll(filepath.Join(webRoot, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(webRoot, "index.html"), []byte("<!doctype html><html><body>NestHub SPA</body></html>"), 0o644)
	_ = os.WriteFile(filepath.Join(webRoot, "assets", "app.js"), []byte("console.log('nesthub');"), 0o644)

	cfg := config.Default()
	cfg.WebRoot = webRoot
	cfg.BuildRevision = strings.Repeat("a", 40)
	cfg.Database = config.DatabaseConfig{
		Provider:          "Sqlite",
		ConnectionString:  "Data Source=" + dbPath,
		AutoSyncStructure: true,
	}
	cfg.SuperAdmin = config.SuperAdminConfig{
		Email:       "admin@test.local",
		Password:    "AdminPass123!",
		DisplayName: "超级管理员",
	}
	cfg.Jwt = config.JwtConfig{
		Issuer:      "NestHub.Api",
		Audience:    "NestHub.Web",
		SecretKey:   "SuperSecretTestKeyAtLeast32BytesLong!!",
		ExpireHours: 24,
	}
	cfg.Updates.DataPath = dir

	store, err := db.Open(cfg.Database)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()
	if err := store.AutoSync(ctx); err != nil {
		t.Fatalf("autosync: %v", err)
	}
	if err := store.Seed(ctx, cfg.SuperAdmin); err != nil {
		t.Fatalf("seed: %v", err)
	}

	portalCache := cache.NewPortalCache()
	sessionCache := cache.NewSessionCache(store)
	srv := httpapi.NewServer(cfg, store, portalCache, sessionCache, uploadDir, nil)
	return srv, store, cfg, srv.Router(), dir
}

func doJSON(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPasswordHasherDotNetInterop(t *testing.T) {
	// 1. Go-generated v3 hash verifies cleanly
	hash, err := security.HashPassword("MySecret@2026")
	if err != nil {
		t.Fatalf("hash error: %v", err)
	}
	if ok, rehash := security.VerifyPassword(hash, "MySecret@2026"); !ok || rehash {
		t.Fatalf("expected v3 verify ok=true rehash=false, got ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := security.VerifyPassword(hash, "WrongPass"); ok {
		t.Fatalf("wrong password accepted")
	}

	// 2. Independently crafted ASP.NET Core Identity v3 hash (HMAC-SHA256, 10000 iterations)
	salt := []byte("0123456789abcdef")
	subkey256, _ := pbkdf2.Key(sha256.New, "legacy-pass", salt, 10000, 32)
	buf := make([]byte, 13+16+32)
	buf[0] = 0x01
	binary.BigEndian.PutUint32(buf[1:5], 1) // HMACSHA256
	binary.BigEndian.PutUint32(buf[5:9], 10000)
	binary.BigEndian.PutUint32(buf[9:13], 16)
	copy(buf[13:29], salt)
	copy(buf[29:], subkey256)
	v3Sha256 := base64.StdEncoding.EncodeToString(buf)
	if ok, rehash := security.VerifyPassword(v3Sha256, "legacy-pass"); !ok || !rehash {
		t.Fatalf("expected legacy v3 sha256 ok=true rehash=true, got ok=%v rehash=%v", ok, rehash)
	}

	// 3. Independently crafted ASP.NET Core Identity v3 hash (HMAC-SHA512, 100000 iterations - .NET 8/9/10 default)
	subkey512, _ := pbkdf2.Key(sha512.New, "dotnet10-pass", salt, 100000, 32)
	buf512 := make([]byte, 13+16+32)
	buf512[0] = 0x01
	binary.BigEndian.PutUint32(buf512[1:5], 2) // HMACSHA512
	binary.BigEndian.PutUint32(buf512[5:9], 100000)
	binary.BigEndian.PutUint32(buf512[9:13], 16)
	copy(buf512[13:29], salt)
	copy(buf512[29:], subkey512)
	v3Sha512 := base64.StdEncoding.EncodeToString(buf512)
	if ok, rehash := security.VerifyPassword(v3Sha512, "dotnet10-pass"); !ok || rehash {
		t.Fatalf("expected .NET 10 v3 sha512 ok=true rehash=false, got ok=%v rehash=%v", ok, rehash)
	}

	// 4. ASP.NET Core Identity v2 hash (marker 0x00, PBKDF2-HMAC-SHA1, 1000 iters)
	subkeyV2, _ := pbkdf2.Key(sha1.New, "v2-password", salt, 1000, 32)
	bufV2 := make([]byte, 1+16+32)
	bufV2[0] = 0x00
	copy(bufV2[1:17], salt)
	copy(bufV2[17:], subkeyV2)
	v2Hash := base64.StdEncoding.EncodeToString(bufV2)
	if ok, rehash := security.VerifyPassword(v2Hash, "v2-password"); !ok || !rehash {
		t.Fatalf("expected v2 hash ok=true rehash=true, got ok=%v rehash=%v", ok, rehash)
	}
}

func TestMySQLDSNParser(t *testing.T) {
	dsn, err := db.BuildMySQLDSN("Server=192.168.8.198;Port=3306;Database=nesthub;User ID=root;Password=p@ss;Charset=utf8mb4;SslMode=None;")
	if err != nil {
		t.Fatalf("BuildMySQLDSN error: %v", err)
	}
	if !strings.Contains(dsn, "root:p@ss@tcp(192.168.8.198:3306)/nesthub") || !strings.Contains(dsn, "parseTime=true") || !strings.Contains(dsn, "tls=false") {
		t.Fatalf("unexpected mysql dsn: %s", dsn)
	}
}

func TestSiteIconParsingAndSSRFGuards(t *testing.T) {
	pageURL, _ := url.Parse("https://example.com/dashboard")
	icons := services.ParseIcons(`
		<base href='/app/'>
		<link HREF='images/apple.png' REL='apple-touch-icon'>
		<link href="/api/branding/icon?v=1&amp;size=32" rel='shortcut icon'>
		<link rel='icon' href='data:image/svg+xml,ignored'>
		<link rel='icon' href='https://user:password@example.com/private.png'>
	`, pageURL)
	if len(icons) != 2 || icons[0] != "https://example.com/api/branding/icon?v=1&size=32" || icons[1] != "https://example.com/app/images/apple.png" {
		t.Fatalf("unexpected parsed icons: %#v", icons)
	}

	privateIPs := []string{"127.0.0.1", "10.0.0.2", "172.31.1.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fc00::1", "fe80::1", "::ffff:192.168.1.1"}
	for _, s := range privateIPs {
		addr := netip.MustParseAddr(s)
		if security.IsPublicAddr(addr) {
			t.Fatalf("private address allowed: %s", s)
		}
	}
	publicIPs := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, s := range publicIPs {
		addr := netip.MustParseAddr(s)
		if !security.IsPublicAddr(addr) {
			t.Fatalf("public address rejected: %s", s)
		}
	}

	iconSvc := services.NewSiteIconService()
	if img := iconSvc.LoadImage(context.Background(), "http://127.0.0.1/favicon.ico"); img != nil {
		t.Fatalf("loopback image allowed")
	}
	if img := iconSvc.LoadImage(context.Background(), "https://user:password@example.com/favicon.ico"); img != nil {
		t.Fatalf("embedded creds image allowed")
	}
	if found := iconSvc.Discover(context.Background(), "http://127.0.0.1/favicon"); len(found) != 0 {
		t.Fatalf("loopback discovery allowed")
	}
}

func TestAuthJWTRevocationAndAtomicPasswordReset(t *testing.T) {
	_, store, _, router, _ := setupTestServer(t)

	// SuperAdmin login
	loginRec := doJSON(t, router, "POST", "/api/auth/login", "", map[string]string{
		"email":    "admin@test.local",
		"password": "AdminPass123!",
	})
	if loginRec.Code != 200 {
		t.Fatalf("admin login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var adminAuth services.AuthResponse
	_ = json.Unmarshal(loginRec.Body.Bytes(), &adminAuth)
	if !adminAuth.IsSuperAdmin || adminAuth.Token == "" {
		t.Fatalf("expected superadmin token")
	}

	// Create tenant
	origPass := "TenantPass123!"
	createRec := doJSON(t, router, "POST", "/api/super/tenants", adminAuth.Token, map[string]string{
		"name":     "会话测试",
		"email":    "session@example.com",
		"password": origPass,
	})
	if createRec.Code != 200 {
		t.Fatalf("create tenant failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var tenant services.AdminTenantDTO
	_ = json.Unmarshal(createRec.Body.Bytes(), &tenant)

	loginTenant := func(pass string) string {
		rec := doJSON(t, router, "POST", "/api/auth/login", "", map[string]string{
			"email":    "session@example.com",
			"password": pass,
		})
		if rec.Code != 200 {
			t.Fatalf("tenant login failed: %d %s", rec.Code, rec.Body.String())
		}
		var ar services.AuthResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &ar)
		return ar.Token
	}

	checkProfile := func(tok string) int {
		return doJSON(t, router, "GET", "/api/profile", tok, nil).Code
	}

	first := loginTenant(origPass)
	if checkProfile(first) != 200 {
		t.Fatalf("first JWT rejected")
	}

	// Change password revokes old JWT
	changedPass := "ChangedPass456!"
	if rec := doJSON(t, router, "POST", "/api/auth/change-password", first, map[string]string{
		"currentPassword": origPass,
		"newPassword":     changedPass,
	}); rec.Code != 200 {
		t.Fatalf("change password failed: %d %s", rec.Code, rec.Body.String())
	}
	if checkProfile(first) != 401 {
		t.Fatalf("stale JWT accepted after password change")
	}

	second := loginTenant(changedPass)
	if checkProfile(second) != 200 {
		t.Fatalf("second JWT rejected")
	}

	// Disable + re-enable tenant keeps old JWT revoked
	if rec := doJSON(t, router, "PATCH", "/api/super/tenants/"+tenant.ID+"/toggle-active", adminAuth.Token, nil); rec.Code != 204 {
		t.Fatalf("disable tenant failed: %d", rec.Code)
	}
	if checkProfile(second) != 401 {
		t.Fatalf("disabled tenant kept session")
	}
	if rec := doJSON(t, router, "PATCH", "/api/super/tenants/"+tenant.ID+"/toggle-active", adminAuth.Token, nil); rec.Code != 204 {
		t.Fatalf("reactivate tenant failed: %d", rec.Code)
	}
	if checkProfile(second) != 401 {
		t.Fatalf("reactivation revived stale JWT")
	}

	third := loginTenant(changedPass)
	if checkProfile(third) != 200 {
		t.Fatalf("third JWT rejected")
	}

	// Admin reset password revokes JWT
	if rec := doJSON(t, router, "PATCH", "/api/super/tenants/"+tenant.ID+"/reset-password", adminAuth.Token, map[string]string{
		"newPassword": origPass,
	}); rec.Code != 204 {
		t.Fatalf("admin reset password failed: %d", rec.Code)
	}
	if checkProfile(third) != 401 {
		t.Fatalf("admin reset left stale JWT")
	}
	fourth := loginTenant(origPass)
	if checkProfile(fourth) != 200 {
		t.Fatalf("fourth JWT rejected")
	}

	// Atomic password reset token: digest rejected, concurrent consume succeeds exactly once
	rawBytes := make([]byte, 32)
	_, _ = rand.Read(rawBytes)
	rawToken := strings.ToUpper(hex.EncodeToString(rawBytes))
	sum := sha256.Sum256([]byte(rawToken))
	digest := strings.ToUpper(hex.EncodeToString(sum[:]))
	now := time.Now().UTC()
	_, err := store.DB.Exec(
		`INSERT INTO password_reset_tokens (id, user_id, token, expires_at, is_used, created_at) VALUES (?, ?, ?, ?, 0, ?)`,
		uuid.NewString(), tenant.ID, digest, store.TimeArg(now.Add(5*time.Minute)), store.TimeArg(now),
	)
	if err != nil {
		t.Fatalf("insert reset token: %v", err)
	}

	// Stored digest must NOT work as raw token
	if rec := doJSON(t, router, "POST", "/api/auth/confirm-reset", "", map[string]string{
		"token":       digest,
		"newPassword": changedPass,
	}); rec.Code != 400 {
		t.Fatalf("stored digest accepted as reset token: %d", rec.Code)
	}

	// 4 concurrent attempts: exactly 1 succeeds
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doJSON(t, router, "POST", "/api/auth/reset-password", "", map[string]string{
				"token":       rawToken,
				"newPassword": changedPass,
			})
			if rec.Code == 200 {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 reset success, got %d", successes)
	}
	if checkProfile(fourth) != 401 {
		t.Fatalf("reset did not revoke prior JWT")
	}
	if checkProfile(loginTenant(changedPass)) != 200 {
		t.Fatalf("login with reset password failed")
	}
}

func TestPortalETagCompressionClicksAndShares(t *testing.T) {
	srv, store, _, router, _ := setupTestServer(t)

	// 1. Anonymous portal with Brotli + ETag + 304
	req := httptest.NewRequest("GET", "/api/portal?publicView=true", nil)
	req.Header.Set("Accept-Encoding", "br, gzip")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("portal get failed: %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if !strings.HasPrefix(etag, `W/"`) {
		t.Fatalf("missing weak ETag: %q", etag)
	}
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("expected brotli on anonymous portal, got %q", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Header().Get("Server-Timing"), "cache;desc=miss") {
		t.Fatalf("expected cache miss timing, got %q", rec.Header().Get("Server-Timing"))
	}
	brBody, err := io.ReadAll(brotli.NewReader(rec.Body))
	if err != nil {
		t.Fatalf("brotli decode failed: %v", err)
	}
	var portal services.PortalResponse
	if err := json.Unmarshal(brBody, &portal); err != nil {
		t.Fatalf("portal json decode failed: %v", err)
	}
	if portal.IsAuthenticated || portal.CanEdit || len(portal.Categories) == 0 {
		t.Fatalf("unexpected anonymous portal payload")
	}

	// Conditional 304
	req304 := httptest.NewRequest("GET", "/api/portal?publicView=true", nil)
	req304.Header.Set("If-None-Match", `"other", `+etag[2:])
	rec304 := httptest.NewRecorder()
	router.ServeHTTP(rec304, req304)
	if rec304.Code != 304 || !strings.Contains(rec304.Header().Get("Server-Timing"), "cache;desc=hit") {
		t.Fatalf("expected 304 cache hit, got %d timing=%q", rec304.Code, rec304.Header().Get("Server-Timing"))
	}

	// Gzip on static SPA asset
	reqGz := httptest.NewRequest("GET", "/assets/app.js", nil)
	reqGz.Header.Set("Accept-Encoding", "gzip")
	recGz := httptest.NewRecorder()
	router.ServeHTTP(recGz, reqGz)
	if recGz.Code != 200 || recGz.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(recGz.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("static asset gzip/cache failed: %d ce=%q cc=%q", recGz.Code, recGz.Header().Get("Content-Encoding"), recGz.Header().Get("Cache-Control"))
	}
	gr, _ := gzip.NewReader(recGz.Body)
	gzBody, _ := io.ReadAll(gr)
	_ = gr.Close()
	if !strings.Contains(string(gzBody), "nesthub") {
		t.Fatalf("unexpected gzipped asset body")
	}

	// Login as superadmin, create category + links + concurrent clicks + share isolation
	loginRec := doJSON(t, router, "POST", "/api/auth/login", "", map[string]string{
		"email":    "admin@test.local",
		"password": "AdminPass123!",
	})
	var auth services.AuthResponse
	_ = json.Unmarshal(loginRec.Body.Bytes(), &auth)

	// Authenticated portal should NOT be compressed (BREACH protection)
	reqAuthPortal := httptest.NewRequest("GET", "/api/portal", nil)
	reqAuthPortal.Header.Set("Authorization", "Bearer "+auth.Token)
	reqAuthPortal.Header.Set("Accept-Encoding", "br, gzip")
	recAuthPortal := httptest.NewRecorder()
	router.ServeHTTP(recAuthPortal, reqAuthPortal)
	if recAuthPortal.Code != 200 || recAuthPortal.Header().Get("Content-Encoding") != "" {
		t.Fatalf("authenticated portal should not be compressed: code=%d ce=%q", recAuthPortal.Code, recAuthPortal.Header().Get("Content-Encoding"))
	}

	catRec := doJSON(t, router, "POST", "/api/categories", auth.Token, map[string]any{
		"name":      "共享分类",
		"sortOrder": 100,
	})
	if catRec.Code != 200 {
		t.Fatalf("create category failed: %d %s", catRec.Code, catRec.Body.String())
	}
	var cat services.PortalCategoryDTO
	_ = json.Unmarshal(catRec.Body.Bytes(), &cat)

	linkRec := doJSON(t, router, "POST", "/api/links", auth.Token, map[string]any{
		"categoryId": cat.ID,
		"title":      "安全站",
		"url":        "https://example.com",
		"fontIcon":   "fa-star",
		"isPinned":   true,
	})
	if linkRec.Code != 200 {
		t.Fatalf("create link failed: %d %s", linkRec.Code, linkRec.Body.String())
	}
	var link services.PortalLinkDTO
	_ = json.Unmarshal(linkRec.Body.Bytes(), &link)

	// Verify 20 concurrent clicks are atomic
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doJSON(t, router, "POST", "/api/portal/links/"+link.ID+"/click", auth.Token, nil)
			if rec.Code != 204 {
				t.Errorf("click failed: %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	var clickCount int
	_ = store.DB.QueryRow(`SELECT click_count FROM bookmarks WHERE id = ?`, link.ID).Scan(&clickCount)
	if clickCount != 20 {
		t.Fatalf("expected 20 clicks, got %d", clickCount)
	}

	// Create password-protected share
	shareRec := doJSON(t, router, "POST", "/api/shares", auth.Token, map[string]any{
		"categoryId": cat.ID,
		"password":   "share1234",
		"note":       "secret-note",
	})
	if shareRec.Code != 200 {
		t.Fatalf("create share failed: %d %s", shareRec.Code, shareRec.Body.String())
	}
	var share services.ShareLinkItemDTO
	_ = json.Unmarshal(shareRec.Body.Bytes(), &share)
	if len(share.ShareCode) != 64 || !share.HasPassword {
		t.Fatalf("invalid share created: %+v", share)
	}

	// Wrong password -> 403
	wrongRec := doJSON(t, router, "POST", "/api/shares/public/"+share.ShareCode+"/access", "", map[string]string{
		"password": "wrong",
	})
	if wrongRec.Code != 403 {
		t.Fatalf("expected 403 for wrong share password, got %d", wrongRec.Code)
	}

	// Right password -> 200, no private note leaked
	okRec := doJSON(t, router, "POST", "/api/shares/public/"+share.ShareCode+"/access", "", map[string]string{
		"password": "share1234",
	})
	if okRec.Code != 200 || strings.Contains(okRec.Body.String(), "secret-note") {
		t.Fatalf("share access failed or leaked note: %d %s", okRec.Code, okRec.Body.String())
	}

	// Legacy share upgrade
	legacyID := uuid.NewString()
	now := store.TimeArg(time.Now().UTC())
	_, _ = store.DB.Exec(
		`INSERT INTO share_links (id, tenant_id, category_id, share_code, password, created_at, updated_at) VALUES (?, ?, ?, 'deadbeef', 'oldpass123', ?, ?)`,
		legacyID, auth.User.ID, cat.ID, now, now,
	)
	if err := srv.ShareService().UpgradeLegacy(context.Background()); err != nil {
		t.Fatalf("upgrade legacy share failed: %v", err)
	}
	var migratedToken string
	var oldPwd *string
	_ = store.DB.QueryRow(`SELECT access_token, password FROM share_links WHERE id = ?`, legacyID).Scan(&migratedToken, &oldPwd)
	if len(migratedToken) != 64 || oldPwd != nil {
		t.Fatalf("legacy share not migrated cleanly: token=%q pwd=%v", migratedToken, oldPwd)
	}

	// Share SPA page sets noindex + no-referrer
	sharePageRec := doJSON(t, router, "GET", "/share/"+share.ShareCode, "", nil)
	if sharePageRec.Code != 200 || sharePageRec.Header().Get("X-Robots-Tag") != "noindex, nofollow" || sharePageRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("share SPA headers missing: code=%d robots=%q ref=%q", sharePageRec.Code, sharePageRec.Header().Get("X-Robots-Tag"), sharePageRec.Header().Get("Referrer-Policy"))
	}
}

func TestLogoUploadSecurityAndBookmarkHTMLRoundTrip(t *testing.T) {
	_, _, _, router, _ := setupTestServer(t)

	loginRec := doJSON(t, router, "POST", "/api/auth/login", "", map[string]string{
		"email":    "admin@test.local",
		"password": "AdminPass123!",
	})
	var auth services.AuthResponse
	_ = json.Unmarshal(loginRec.Body.Bytes(), &auth)

	uploadFile := func(endpoint, field, filename, ct string, data []byte) *httptest.ResponseRecorder {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		h := make(map[string][]string)
		h["Content-Disposition"] = []string{`form-data; name="` + field + `"; filename="` + filename + `"`}
		h["Content-Type"] = []string{ct}
		part, _ := w.CreatePart(h)
		_, _ = part.Write(data)
		_ = w.Close()

		req := httptest.NewRequest("POST", endpoint, &b)
		req.Header.Set("Authorization", "Bearer "+auth.Token)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Unsafe SVG rejected
	badSvg := uploadFile("/api/site/upload-logo", "file", "evil.svg", "image/svg+xml", []byte(`<svg onload="alert(1)"><script>alert(1)</script></svg>`))
	if badSvg.Code != 400 {
		t.Fatalf("unsafe SVG accepted: %d", badSvg.Code)
	}

	// 2. Valid PNG accepted & served with nosniff
	pngData := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	okPng := uploadFile("/api/site/upload-logo", "file", "brand.png", "image/png", pngData)
	if okPng.Code != 200 {
		t.Fatalf("valid PNG rejected: %d %s", okPng.Code, okPng.Body.String())
	}
	var upResp map[string]string
	_ = json.Unmarshal(okPng.Body.Bytes(), &upResp)
	serveRec := doJSON(t, router, "GET", upResp["logoUrl"], "", nil)
	if serveRec.Code != 200 || serveRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("uploaded logo serve failed: %d", serveRec.Code)
	}

	// 3. HTML bookmark import & export
	sampleHTML := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
    <DT><H3>研发工具</H3>
    <DL><p>
        <DT><A HREF="https://go.dev">Go Lang</A>
        <DT><A HREF="https://go.dev">Duplicate</A>
    </DL><p>
</DL><p>`
	impRec := uploadFile("/api/admin/import", "file", "bookmarks.html", "text/html", []byte(sampleHTML))
	if impRec.Code != 200 {
		t.Fatalf("bookmark import failed: %d %s", impRec.Code, impRec.Body.String())
	}
	var impRes services.BookmarkImportResultDTO
	_ = json.Unmarshal(impRec.Body.Bytes(), &impRes)
	if impRes.Total != 2 || impRes.Imported != 1 || impRes.Failed != 1 {
		t.Fatalf("unexpected import counts: %+v", impRes)
	}

	expRec := doJSON(t, router, "GET", "/api/admin/export-bookmarks", auth.Token, nil)
	if expRec.Code != 200 || !strings.Contains(expRec.Body.String(), "https://go.dev") || !strings.Contains(expRec.Body.String(), "研发工具") {
		t.Fatalf("bookmark export failed: %d", expRec.Code)
	}
}

func TestSystemUpdateGuardsAndCopyAll(t *testing.T) {
	// 1. Update URL allowlist + manifest + zip-slip
	if err := services.ValidateUpdateURL("https://evil.example/app.zip"); err == nil {
		t.Fatalf("untrusted update URL allowed")
	}
	if err := services.ValidateUpdateURL("https://github.com/sunnyfancore/NestHub/releases/download/app-test/app.zip"); err != nil {
		t.Fatalf("valid update URL rejected: %v", err)
	}

	goodManifest := &services.ReleaseManifest{
		Revision: strings.Repeat("b", 40),
		Runtime:  "go",
		Packages: map[string]services.ReleasePackage{
			"linux-x64": {
				URL:    "https://github.com/sunnyfancore/NestHub/releases/download/app-test/app.zip",
				Size:   1024,
				SHA256: strings.Repeat("a", 64),
			},
		},
	}
	if err := services.ValidateManifest(goodManifest, "linux-x64"); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	badRuntime := *goodManifest
	badRuntime.Runtime = "net10.0"
	if err := services.ValidateManifest(&badRuntime, "linux-x64"); err == nil {
		t.Fatalf("wrong runtime manifest allowed")
	}

	// Zip-slip rejection & valid extraction
	tmpDir := t.TempDir()
	for _, badEntry := range []string{"../escape", "AppData/nesthub.db", "/abs"} {
		zp := filepath.Join(tmpDir, "bad.zip")
		f, _ := os.Create(zp)
		zw := zip.NewWriter(f)
		_, _ = zw.Create(badEntry)
		_ = zw.Close()
		_ = f.Close()
		if err := services.ExtractUpdatePackage(zp, filepath.Join(tmpDir, "out")); err == nil {
			t.Fatalf("unsafe zip entry %q allowed", badEntry)
		}
	}

	goodZip := filepath.Join(tmpDir, "good.zip")
	f, _ := os.Create(goodZip)
	zw := zip.NewWriter(f)
	for _, name := range []string{"nesthub-server", "wwwroot/index.html"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte("ok"))
	}
	_ = zw.Close()
	_ = f.Close()
	if err := services.ExtractUpdatePackage(goodZip, filepath.Join(tmpDir, "valid")); err != nil {
		t.Fatalf("valid update package rejected: %v", err)
	}

	// 2. 8-table CopyAll SQLite -> SQLite
	srcStore, err := db.OpenSQLite(filepath.Join(tmpDir, "src.db"))
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	defer srcStore.Close()
	dstStore, err := db.OpenSQLite(filepath.Join(tmpDir, "dst.db"))
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	defer dstStore.Close()

	ctx := context.Background()
	_ = srcStore.AutoSync(ctx)
	_ = srcStore.Seed(ctx, config.SuperAdminConfig{Email: "a@b.com", Password: "password123", DisplayName: "Admin"})

	counts, err := db.CopyAll(ctx, srcStore, dstStore)
	if err != nil {
		t.Fatalf("CopyAll failed: %v", err)
	}
	if counts["tenants"] != 2 || counts["folders"] < 5 || counts["bookmarks"] < 20 {
		t.Fatalf("unexpected CopyAll counts: %+v", counts)
	}
}

func TestAllAdminGetEndpointsNoSQLiteDeadlock(t *testing.T) {
	_, _, _, router, _ := setupTestServer(t)

	loginRec := doJSON(t, router, "POST", "/api/auth/login", "", map[string]string{
		"email":    "admin@test.local",
		"password": "AdminPass123!",
	})
	if loginRec.Code != 200 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	var auth services.AuthResponse
	_ = json.Unmarshal(loginRec.Body.Bytes(), &auth)

	endpoints := []string{
		"/api/super/tenants",
		"/api/folders",
		"/api/bookmarks",
		"/api/admin/categories",
		"/api/admin/links",
		"/api/admin/themes",
		"/api/admin/export",
		"/api/admin/export-bookmarks",
		"/api/dashboard/summary",
		"/api/profile",
		"/api/app-info",
		"/api/site",
		"/api/shares",
		"/api/transition",
		"/api/security/smtp",
		"/api/system-updates/progress",
		"/api/system-updates/network",
	}

	for _, ep := range endpoints {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req := httptest.NewRequest("GET", ep, nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+auth.Token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		cancel()
		if rec.Code != 200 {
			t.Fatalf("GET %s failed: status=%d body=%s", ep, rec.Code, rec.Body.String())
		}
	}
}

func TestSQLitePoolIsolation(t *testing.T) {
	_, store, _, _, _ := setupTestServer(t)
	if store.Read() == store.DB || store.Read().Stats().MaxOpenConnections != 4 || store.DB.Stats().MaxOpenConnections != 1 {
		t.Fatal("unexpected pool limits")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE bookmarks SET click_count=click_count+1"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		conn, err := store.Read().Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var n int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM bookmarks").Scan(&n); err != nil || n == 0 {
			t.Fatalf("read during write: %v", err)
		}
		if _, err := conn.ExecContext(ctx, "UPDATE bookmarks SET click_count=0"); err == nil || !strings.Contains(err.Error(), "readonly") {
			t.Fatalf("query_only: %v", err)
		}
	}
	mem, err := db.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if mem.Read() != mem.DB {
		t.Fatal("memory pools differ")
	}
}

func TestPortalClickThrottleAndSearchGeneration(t *testing.T) {
	_, store, _, _, _ := setupTestServer(t)
	c := cache.NewPortalCache()
	defer c.InvalidateAll()
	svc := services.NewPortalService(store, c)
	ctx := t.Context()
	id := models.PublicTenantID
	var link string
	if err := store.DB.QueryRow("SELECT id FROM bookmarks WHERE tenant_id=? LIMIT 1", id).Scan(&link); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE bookmarks SET tags=?, click_count=CASE WHEN id=? THEN 9999 ELSE 0 END WHERE tenant_id=?", "IndexProbe", link, id); err != nil {
		t.Fatal(err)
	}
	search := func() []services.PortalSearchResultDTO {
		hits, err := svc.Search(ctx, "DEXpro", nil, true)
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	if hits := search(); len(hits) == 0 || hits[0].ID != link {
		t.Fatal("expected popular tag match")
	}
	first, err := svc.GetPortal(ctx, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordClick(ctx, link, nil); err != nil {
		t.Fatal(err)
	}
	next, err := svc.GetPortal(ctx, nil, true)
	if err != nil || !next.CacheHit || next.Snapshot != first.Snapshot {
		t.Fatalf("click evicted snapshot: %v", err)
	}
	if _, err := store.DB.Exec("UPDATE bookmarks SET tags=NULL WHERE tenant_id=?", id); err != nil {
		t.Fatal(err)
	}
	if len(search()) == 0 {
		t.Fatal("index was not reused")
	}
	c.InvalidateTenant(id)
	if len(search()) != 0 {
		t.Fatal("index survived invalidation")
	}
}

func TestTrustedProxyRateLimit(t *testing.T) {
	srv, _, cfg, router, _ := setupTestServer(t)
	request := func(h http.Handler, chain string) int {
		r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader("{}"))
		r.RemoteAddr = "127.0.0.1:4000"
		r.Header.Set("X-Forwarded-For", chain)
		r.Header.Set("X-Real-IP", strings.Split(chain, ",")[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 1; i <= 11; i++ {
		status := request(router, "192.0.2."+strconv.Itoa(i))
		if (status == 429) != (i == 11) {
			t.Fatalf("spoofed header attempt %d: %d", i, status)
		}
	}
	cfg.App.TrustedProxies = []string{"127.0.0.1", "10.0.0.0/8"}
	trusted := srv.Router()
	for i := 1; i <= 11; i++ {
		status := request(trusted, "192.0.2."+strconv.Itoa(i)+", 203.0.113.1, 10.1.1.1")
		if (status == 429) != (i == 11) {
			t.Fatalf("proxy attempt %d: %d", i, status)
		}
	}
	if request(trusted, "203.0.113.2, 10.1.1.1") == 429 {
		t.Fatal("distinct clients shared a limit")
	}
}

func testSession(t *testing.T, h http.Handler, cfg *config.Config) string {
	t.Helper()
	rec := doJSON(t, h, "POST", "/api/auth/login", "", services.LoginRequest{Email: cfg.SuperAdmin.Email, Password: cfg.SuperAdmin.Password})
	var auth services.AuthResponse
	if json.Unmarshal(rec.Body.Bytes(), &auth) != nil || auth.Token == "" {
		t.Fatal("login failed")
	}
	return auth.Token
}

func TestAPIKeyAccess(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	const path = "/api/api-keys"
	for _, scope := range []string{"read", "write"} {
		rec := doJSON(t, h, "POST", path, jwt, map[string]any{"name": "client", "scopes": scope, "expiresInDays": 1})
		var k services.CreatedKey
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &k) != nil || len(k.PlainKey) != 67 || !strings.HasPrefix(k.PlainKey, "nh_") || k.KeyPrefix != k.PlainKey[:12] || k.ExpiresAt == nil {
			t.Fatal("key issuance failed")
		}
		var hash string
		digest := sha256.Sum256([]byte(k.PlainKey))
		if store.DB.QueryRow("SELECT key_hash FROM api_keys WHERE id=?", k.ID).Scan(&hash) != nil || hash != hex.EncodeToString(digest[:]) {
			t.Fatal("hash mismatch")
		}
		list := doJSON(t, h, "GET", path, jwt, nil)
		if list.Code != 200 || strings.Contains(list.Body.String(), k.PlainKey) || !strings.Contains(list.Body.String(), k.KeyPrefix) {
			t.Fatal("key list")
		}
		for _, p := range []string{"/api/auth/2fa/status", "/api/admin/restore/preview", "/api/admin/backup/config", "/api/security/audit-logs", path, path + "/" + k.ID, "/api/auth/change-password", "/api/auth/renew", "/api/super/tenants", "/api/security/settings", "/api/system-updates/check", "/api/admin/links?targetTenantId=" + uuid.NewString()} {
			if got := doJSON(t, h, "GET", p, k.PlainKey, nil).Code; got != 403 {
				t.Errorf("%s %d", p, got)
			}
		}
		if got := doJSON(t, h, "GET", "/api/admin/links", k.PlainKey, nil).Code; got != 200 {
			t.Fatal(got)
		}
		want := 403
		if scope == "write" {
			want = 400
		}
		if got := doJSON(t, h, "POST", "/api/links/fetch-meta", k.PlainKey, map[string]string{"url": "http://127.0.0.1"}).Code; got != want {
			t.Fatal(got)
		}
		if got := doJSON(t, h, "POST", "/api/portal/links/"+uuid.NewString()+"/click", k.PlainKey, nil).Code; got == 403 {
			t.Fatal("click refused")
		}
		if scope == "read" {
			if _, err := store.DB.Exec("UPDATE api_keys SET expires_at=? WHERE id=?", store.TimeArg(time.Now().Add(-time.Hour)), k.ID); err != nil {
				t.Fatal(err)
			}
		} else if doJSON(t, h, "DELETE", path+"/"+k.ID, jwt, nil).Code != 204 {
			t.Fatal("revoke")
		}
		if doJSON(t, h, "GET", "/api/admin/links", k.PlainKey, nil).Code != 401 {
			t.Fatal("invalid key accepted")
		}
	}
}

func uploadPart(t *testing.T, h http.Handler, jwt, path string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	m := multipart.NewWriter(&buf)
	f, err := m.CreateFormFile("file", "input")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(data)
	m.WriteField("skipDuplicates", "true")
	m.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+jwt)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLinkTools(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	var tenant string
	if err := store.DB.QueryRow("SELECT id FROM tenants WHERE is_super_admin=1").Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"file:///etc", "https://localhost", "http://[::1]", "http://10.0.0.1"} {
		if doJSON(t, h, "POST", "/api/links/fetch-meta", jwt, map[string]string{"url": raw}).Code != 400 {
			t.Fatal("SSRF validation")
		}
	}
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	now := store.TimeArg(time.Now())
	for i, address := range []string{"https://www.Example.com/a/?utm_test=1&fbclid=1", "https://example.com/a?gclid=1", "http://127.0.0.1"} {
		_, err := store.DB.Exec("INSERT INTO bookmarks(id,tenant_id,title,url,tags,click_count,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)", ids[i], tenant, "link", address, []string{"A,B", "b,C", "D"}[i], i+1, now, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	const p = "/api/admin/links"
	check := doJSON(t, h, "POST", p+"/health-check", jwt, map[string]any{"linkIds": ids[2:]})
	if check.Code != 200 || !strings.Contains(check.Body.String(), `"intranet":1`) {
		t.Fatal(check.Body.String())
	}
	var links []services.AdminLinkItemDTO
	if json.Unmarshal(doJSON(t, h, "GET", p, jwt, nil).Body.Bytes(), &links) != nil {
		t.Fatal("links")
	}
	found := false
	for _, l := range links {
		if l.ID == ids[2] {
			found = l.CheckStatus == 4 && l.LastCheckedAt != nil
		}
	}
	if !found {
		t.Fatal("missing health")
	}
	rec := doJSON(t, h, "GET", p+"/duplicates", jwt, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"normalizedUrl":"https://example.com/a"`) {
		t.Fatal("duplicates")
	}
	rec = uploadPart(t, h, jwt, "/api/admin/import", []byte(`<DT><A HREF="https://example.com/a/">same</A>`))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"imported":0`) {
		t.Fatal(rec.Body.String())
	}
	rec = doJSON(t, h, "POST", p+"/batch", jwt, map[string]any{"action": "delete", "ids": []string{ids[0], uuid.NewString()}})
	if rec.Code != 400 {
		t.Fatal("invalid batch accepted")
	}
	folder := uuid.NewString()
	if _, err := store.DB.Exec("INSERT INTO folders(id,tenant_id,name,created_at,updated_at) VALUES(?,?,?,?,?)", folder, tenant, "test", now, now); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"pin", "unpin", "move", "addTag", "removeTag"} {
		rec = doJSON(t, h, "POST", p+"/batch", jwt, map[string]any{"action": action, "ids": ids, "tag": "test", "categoryId": folder})
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"affected":3`) {
			t.Fatal(action, rec.Body.String())
		}
	}
	rec = doJSON(t, h, "POST", p+"/duplicates/merge", jwt, map[string]any{"keepId": ids[0], "removeIds": ids[1:2]})
	var tags string
	var count int
	if rec.Code != 200 || store.DB.QueryRow("SELECT tags,click_count FROM bookmarks WHERE id=? AND folder_id=?", ids[0], folder).Scan(&tags, &count) != nil || tags != "A,B,C" || count != 3 {
		t.Fatal("merge", rec.Body.String(), tags, count)
	}
	if rec = doJSON(t, h, "POST", p+"/batch", jwt, map[string]any{"action": "delete", "ids": ids[2:]}); rec.Code != 200 {
		t.Fatal("delete")
	}
}

func TestIconUploadAndDiskHit(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	const path = "/api/links/upload-icon"
	for _, bad := range [][]byte{[]byte("<svg><script/></svg>"), make([]byte, (2<<20)+1)} {
		if uploadPart(t, h, jwt, path, bad).Code != 400 {
			t.Fatal("invalid upload")
		}
	}
	data := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")
	rec := uploadPart(t, h, jwt, path, data)
	var result struct{ IconURL string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || !strings.HasPrefix(result.IconURL, "/uploads/icons/") {
		t.Fatal(rec.Body.String())
	}
	if !bytes.Equal(doJSON(t, h, "GET", result.IconURL, "", nil).Body.Bytes(), data) {
		t.Fatal("uploaded file")
	}
	dir := t.TempDir()
	key := "https://example.invalid/favicon.svg"
	hash := sha256.Sum256([]byte(key))
	base := filepath.Join(dir, hex.EncodeToString(hash[:]))
	meta, _ := json.Marshal(map[string]any{"ContentType": "image/svg+xml", "ExpiresAt": time.Now().Add(time.Hour), "Digest": sha256.Sum256(data)})
	if os.WriteFile(base, data, 0600) != nil || os.WriteFile(base+".json", meta, 0600) != nil {
		t.Fatal("cache fixture")
	}
	img := services.NewSiteIconService(dir).LoadImage(t.Context(), key)
	if img == nil || !bytes.Equal(img.Bytes, data) {
		t.Fatal("disk cache miss")
	}
}

// Verify responses without printing sensitive payloads on failure.
func expectJSON(t *testing.T, h http.Handler, method, path, jwt string, body any, status int) []byte {
	t.Helper()
	rec := doJSON(t, h, method, path, jwt, body)
	if rec.Code != status {
		t.Fatalf("%s %s: got %d, want %d", method, path, rec.Code, status)
	}
	return rec.Body.Bytes()
}

func TestRestoreTransaction(t *testing.T) {
	_, store, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	const path = "/api/admin/restore"
	parent := "root"
	title := "恢复后的导航"
	b := services.BackupExportDTO{Site: &services.BackupSiteDTO{Title: &title}, Categories: []services.AdminCategoryItemDTO{{ID: "child", Name: "子", ParentID: &parent}, {ID: parent, Name: "父"}}, Links: []services.AdminLinkItemDTO{{CategoryID: "child", Title: "链接", Url: "https://example.org/a/"}}}
	post := func(mode string, status int) string {
		return string(expectJSON(t, h, "POST", path, jwt, services.RestoreRequest{Mode: mode, Backup: b, RestoreSite: true}, status))
	}
	if !strings.Contains(post("replace", 200), `"siteUpdated":true`) {
		t.Fatal("site")
	}
	b.Links[0].Url = "https://EXAMPLE.org/a"
	preview := expectJSON(t, h, "POST", path+"/preview", jwt, b, 200)
	if !bytes.Contains(preview, []byte(`"duplicateLinks":1`)) {
		t.Fatal("preview")
	}
	b.Links = append(b.Links, services.AdminLinkItemDTO{Title: "新增", Url: "https://example.org/b"})
	result := post("merge", 200)
	for _, part := range []string{`"categoriesCreated":0`, `"linksCreated":1`, `"linksSkipped":1`} {
		if !strings.Contains(result, part) {
			t.Fatal(part)
		}
	}
	export := func() []byte { return expectJSON(t, h, "GET", "/api/admin/export", jwt, nil, 200) }
	before := export()
	var saved services.BackupExportDTO
	if json.Unmarshal(before, &saved) != nil || saved.Site == nil || *saved.Site.Title != title || len(saved.Links) != 2 || len(saved.Categories) != 2 {
		t.Fatal("export")
	}
	var fid, pid string
	for _, c := range saved.Categories {
		if c.Name == "父" {
			pid = c.ID
		}
	}
	for _, c := range saved.Categories {
		if c.ParentID != nil && *c.ParentID == pid {
			fid = c.ID
		}
	}
	if fid == "" || fid == "child" || pid == parent || saved.Links[0].CategoryID != fid && saved.Links[1].CategoryID != fid {
		t.Fatal("remap")
	}
	if _, err := store.DB.Exec("CREATE TRIGGER fail_restore BEFORE INSERT ON bookmarks BEGIN SELECT RAISE(ABORT,'rollback'); END"); err != nil {
		t.Fatal(err)
	}
	post("replace", 500)
	if !bytes.Equal(before, export()) {
		t.Fatal("rollback")
	}
	b.Links[0].Url = "javascript:alert(1)"
	post("replace", 400)
	expectJSON(t, h, "POST", path+"/preview", jwt, b, 400)
	b.Categories[1].ParentID = &parent
	b.Links = []services.AdminLinkItemDTO{}
	post("replace", 400)
}

func TestBackupWebDAV(t *testing.T) {
	_, _, cfg, h, dir := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	const base = "/api/admin/backup/"
	password := uuid.NewString()
	calls := make(chan string, 5)
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "test" || p != password {
			w.WriteHeader(401)
			return
		}
		calls <- r.Method + " " + r.URL.Path
		if r.Method == "PUT" {
			var archive struct {
				Tenants map[string]services.BackupExportDTO
			}
			if json.NewDecoder(r.Body).Decode(&archive) != nil || len(archive.Tenants) < 2 || archive.Tenants[models.PublicTenantID].Links == nil {
				t.Error("archive")
			}
		}
	}))
	defer dav.Close()
	input := map[string]any{"enabled": true, "intervalHours": 24, "keepLocalCount": 1, "webdavUrl": dav.URL, "webdavPath": "a/b", "webdavUsername": "test", "webdavPassword": password}
	expectJSON(t, h, "PUT", base+"config", jwt, input, 200)
	delete(input, "webdavPassword")
	expectJSON(t, h, "POST", base+"webdav-test", jwt, input, 200)
	folder := filepath.Join(dir, "backups", "auto")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(folder, "nesthub-backup-20200101-000000.json")
	if err := os.WriteFile(old, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var res struct {
		FileName         string
		UploadedToWebdav bool
	}
	if json.Unmarshal(expectJSON(t, h, "POST", base+"run-now", jwt, nil, 200), &res) != nil || !res.UploadedToWebdav {
		t.Fatal("upload")
	}
	for _, want := range []string{"OPTIONS /", "MKCOL /a", "MKCOL /a/b", "PUT /a/b/" + res.FileName} {
		select {
		case got := <-calls:
			if got != want {
				t.Fatal(got)
			}
		default:
			t.Fatal(want)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, res.FileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("retention")
	}
	config := string(expectJSON(t, h, "GET", base+"config", jwt, nil, 200))
	if strings.Contains(config, password) || !strings.Contains(config, `"lastStatus":"success"`) {
		t.Fatal("config")
	}
	input["intervalHours"] = 0
	expectJSON(t, h, "PUT", base+"config", jwt, input, 400)
}

func TestShareViewLimit(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	var folder struct{ ID string }
	rec := doJSON(t, h, "POST", "/api/categories", jwt, map[string]string{"name": "访问限制"})
	if json.Unmarshal(rec.Body.Bytes(), &folder) != nil || folder.ID == "" {
		t.Fatal("category", rec.Code)
	}
	req := map[string]any{"categoryId": folder.ID, "maxViews": 0}
	expectJSON(t, h, "POST", "/api/shares", jwt, req, 400)
	req["maxViews"] = 3
	var share services.ShareLinkItemDTO
	rec = doJSON(t, h, "POST", "/api/shares", jwt, req)
	if json.Unmarshal(rec.Body.Bytes(), &share) != nil || share.ShareCode == "" {
		t.Fatal("share", rec.Code)
	}
	path := "/api/shares/public/" + share.ShareCode
	results := make(chan int, 12)
	for range 12 {
		go func() { results <- doJSON(t, h, "POST", path+"/access", "", nil).Code }()
	}
	success := 0
	for range 12 {
		switch status := <-results; status {
		case 200:
			success++
		case 404:
		default:
			t.Fatal(status)
		}
	}
	if success != 3 {
		t.Fatal(success)
	}
	expectJSON(t, h, "GET", path, "", nil, 404)
	var list []services.ShareLinkItemDTO
	if json.Unmarshal(expectJSON(t, h, "GET", "/api/shares", jwt, nil, 200), &list) != nil || len(list) != 1 || list[0].ViewCount != 3 || list[0].LastViewedAt == nil {
		t.Fatal("share stats")
	}
}

func TestFactorAndAudit(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	const path = "/api/auth/2fa/"
	var setup struct{ Secret, OtpauthUrl string }
	if json.Unmarshal(expectJSON(t, h, "POST", path+"setup", jwt, nil, 200), &setup) != nil || !strings.HasPrefix(setup.OtpauthUrl, "otpauth://totp/NestHub:") {
		t.Fatal("setup")
	}
	code := security.TOTP(setup.Secret, time.Now())
	var enabled struct{ RecoveryCodes []string }
	if json.Unmarshal(expectJSON(t, h, "POST", path+"enable", jwt, map[string]string{"code": code}, 200), &enabled) != nil || len(enabled.RecoveryCodes) != 8 {
		t.Fatal("codes")
	}
	expectJSON(t, h, "POST", path+"setup", jwt, nil, 400)
	login := func(code string, status int) string {
		return string(expectJSON(t, h, "POST", "/api/auth/login", "", services.LoginRequest{Email: cfg.SuperAdmin.Email, Password: cfg.SuperAdmin.Password, TotpCode: code}, status))
	}
	if strings.TrimSpace(login("", 200)) != `{"requiresTotp":true}` {
		t.Fatal("challenge")
	}
	login("bad", 400)
	if !strings.Contains(login(code, 200), `"token"`) {
		t.Fatal("token")
	}
	recovery := enabled.RecoveryCodes[0]
	attempts := make(chan int, 2)
	for range 2 {
		go func() {
			attempts <- doJSON(t, h, "POST", "/api/auth/login", "", services.LoginRequest{Email: cfg.SuperAdmin.Email, Password: cfg.SuperAdmin.Password, TotpCode: recovery}).Code
		}()
	}
	a, b := <-attempts, <-attempts
	if min(a, b) != 200 || max(a, b) != 400 {
		t.Fatal("concurrent recovery", a, b)
	}
	login(recovery, 400)
	if !bytes.Contains(expectJSON(t, h, "GET", path+"status", jwt, nil, 200), []byte(`"recoveryCodesRemaining":7`)) {
		t.Fatal("remaining")
	}
	expectJSON(t, h, "POST", path+"disable", jwt, map[string]string{"password": cfg.SuperAdmin.Password, "code": enabled.RecoveryCodes[1]}, 200)
	if !strings.Contains(login("", 200), `"token"`) {
		t.Fatal("disabled")
	}
	events := string(expectJSON(t, h, "GET", "/api/security/audit-logs?limit=50", jwt, nil, 200))
	for _, event := range []string{"login_success", "login_failed", "2fa_enabled", "2fa_disabled"} {
		if !strings.Contains(events, event) {
			t.Fatal(event)
		}
	}
	for _, s := range []string{setup.Secret, recovery, cfg.SuperAdmin.Password} {
		if strings.Contains(events, s) {
			t.Fatal("sensitive event")
		}
	}
}

func TestScheduledBackup(t *testing.T) {
	_, store, _, _, dir := setupTestServer(t)
	svc := services.NewAdminService(store, cache.NewPortalCache())
	ctx := context.Background()
	check := func(due bool) {
		t.Helper()
		v, err := svc.RunBackup(ctx, dir, true)
		if err != nil || (v != nil) != due {
			t.Fatal("schedule", due, err)
		}
	}
	check(false)
	_, err := svc.ConfigureBackup(ctx, services.BackupInput{BackupConfig: services.BackupConfig{Enabled: true, Interval: 1, Keep: 2}}, false)
	if err != nil {
		t.Fatal(err)
	}
	check(true)
	check(false)
	if _, err = store.DB.Exec("UPDATE backup_settings SET last_run_at=?", store.TimeArg(time.Now().Add(-2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	check(true)
}

func TestServeSPAPrecompressed(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{
		"index.html": "home", "index.html.br": "home-br",
		"sw.js": "worker", "sw.js.br": "worker-br", "sw.js.gz": "worker-gz",
		"manifest.webmanifest": "{}", "manifest.webmanifest.gz": "manifest-gz",
		"plain.css": "body{}",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := httpapi.CompressionMiddleware(httpapi.ServeSPA(root))
	for _, tc := range []struct{ path, accept, coding, typ, body string }{
		{"/sw.js", "gzip, br", "br", "application/javascript", "worker-br"},
		{"/sw.js", "gzip", "gzip", "application/javascript", "worker-gz"},
		{"/sw.js", "br;q=0, gzip", "gzip", "application/javascript", "worker-gz"},
		{"/sw.js", "br;q=0", "", "application/javascript", "worker"},
		{"/manifest.webmanifest", "br, gzip", "gzip", "application/manifest+json", "manifest-gz"},
		{"/manifest.webmanifest", "", "", "application/manifest+json", "{}"},
		{"/dashboard", "br", "br", "text/html", "home-br"},
	} {
		t.Run(tc.path+" "+tc.accept, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			hdr := rec.Header()
			if rec.Code != 200 || hdr.Get("Content-Type") != tc.typ+"; charset=utf-8" || hdr.Get("Content-Encoding") != tc.coding || hdr.Get("Vary") != "Accept-Encoding" || hdr.Get("Cache-Control") != "no-cache" || rec.Body.String() != tc.body {
				t.Fatalf("status %d headers %v body %q", rec.Code, hdr, rec.Body.String())
			}
		})
	}
	req := httptest.NewRequest("GET", "/plain.css", nil)
	req.Header.Set("Accept-Encoding", "br;q=0, gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal(rec.Header())
	}
	gz, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	body, err := io.ReadAll(gz)
	if err != nil || string(body) != "body{}" {
		t.Fatalf("dynamic gzip: %q, %v", body, err)
	}
}
