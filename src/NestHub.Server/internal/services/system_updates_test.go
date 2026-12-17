package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nesthub/internal/config"
)

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResponse(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func buildTestUpdateZip(t *testing.T) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"nesthub-server":    "binary-payload",
		"wwwroot/index.html": "<html>ok</html>",
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func buildSignedManifest(t *testing.T, priv ed25519.PrivateKey, tag, rev, rid, pkgURL string, pkgSize int64, pkgSHA string) []byte {
	t.Helper()
	payload := fmt.Sprintf("nesthub-manifest-v1\n%s\n%s\n%s\n%s\n%s\n%d",
		rev, tag, path.Base(pkgURL), pkgURL, pkgSHA, pkgSize)
	sig := ed25519.Sign(priv, []byte(payload))
	pubAt := "2026-12-18T00:00:00Z"
	m := ReleaseManifest{
		Signature:   base64.StdEncoding.EncodeToString(sig),
		Revision:    rev,
		Runtime:     expectedRuntimeTag,
		PublishedAt: &pubAt,
		Packages: map[string]ReleasePackage{
			rid: {
				URL:    pkgURL,
				Size:   pkgSize,
				SHA256: pkgSHA,
			},
		},
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return raw
}

func TestLoadManifestUsesMirrorAndAPIFallback(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BuildRevision: strings.Repeat("a", 40),
		AppLauncher:   true,
		Updates: config.UpdatesConfig{
			Enabled:           true,
			DataPath:          tmpDir,
			ManifestPublicKey: base64.StdEncoding.EncodeToString(pub),
		},
	}
	zipData, zipSHA := buildTestUpdateZip(t)
	newRev := strings.Repeat("b", 40)
	tag := "app-20261218"
	manifestURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/manifest.json"
	pkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/nesthub-linux-x64.zip"

	svc := NewSystemUpdateService(cfg, nil, nil)
	svc.overrideLinux = true
	manifestBytes := buildSignedManifest(t, priv, tag, newRev, svc.rid(), pkgURL, int64(len(zipData)), zipSHA)

	releasesJSON, _ := json.Marshal([]map[string]any{
		{
			"draft":        false,
			"tag_name":     tag,
			"published_at": "2026-12-18T00:00:00Z",
			"assets": []map[string]string{
				{"name": "manifest.json", "browser_download_url": manifestURL},
			},
		},
	})

	primaryMirror := "https://mirror-a.example"
	backupMirror := "https://mirror-b.example"

	var requested []string
	var mu sync.Mutex
	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			mu.Lock()
			requested = append(requested, u)
			mu.Unlock()

			switch {
			// Direct api.github.com fails (simulating evening blockage)
			case strings.HasPrefix(u, "https://api.github.com/repos/sunnyfancore/NestHub/releases"):
				return nil, errors.New("connection reset by peer")
			// Primary mirror returns HTML for API, backup mirror proxies API cleanly
			case strings.HasPrefix(u, primaryMirror+"/https://api.github.com/"):
				return httpResponse(200, []byte("<html>not json</html>")), nil
			case strings.HasPrefix(u, backupMirror+"/https://api.github.com/repos/sunnyfancore/NestHub/releases"):
				return httpResponse(200, releasesJSON), nil
			case strings.HasPrefix(u, backupMirror+"/https://api.github.com/repos/sunnyfancore/NestHub/compare/"):
				return httpResponse(200, []byte(`{"status":"ahead"}`)), nil
			// Direct manifest.json must NOT be needed when primary mirror succeeds
			case u == primaryMirror+"/"+manifestURL:
				return httpResponse(200, manifestBytes), nil
			case u == manifestURL:
				return nil, errors.New("direct github blocked")
			default:
				return httpResponse(502, []byte("bad gateway")), nil
			}
		}),
	}
	svc.customClient = client
	svc.fallbackMirrors = []string{backupMirror, ""}

	if err := svc.SaveNetworkSettings(UpdateNetworkSettings{MirrorUrl: primaryMirror}); err != nil {
		t.Fatalf("save network: %v", err)
	}

	st, err := svc.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !st.HasUpdate || st.LatestRevision != newRev {
		t.Fatalf("unexpected status: hasUpdate=%v latest=%s", st.HasUpdate, st.LatestRevision)
	}

	// Verify manifest.json went through primaryMirror (never bypassed it!)
	usedMirroredManifest := false
	for _, u := range requested {
		if u == primaryMirror+"/"+manifestURL {
			usedMirroredManifest = true
		}
		if u == manifestURL {
			t.Fatalf("manifest.json bypassed configured MirrorUrl and hit direct URL")
		}
	}
	if !usedMirroredManifest {
		t.Fatalf("expected manifest.json to be fetched via %s, got %v", primaryMirror, requested)
	}
}

func TestLoadManifestRejectsTamperedMirrorAndFailsOver(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	_, wrongPriv, _ := ed25519.GenerateKey(nil)

	cfg := &config.Config{
		Updates: config.UpdatesConfig{
			Enabled:           true,
			DataPath:          t.TempDir(),
			ManifestPublicKey: base64.StdEncoding.EncodeToString(pub),
		},
	}
	svc := NewSystemUpdateService(cfg, nil, nil)
	zipData, zipSHA := buildTestUpdateZip(t)
	newRev := strings.Repeat("c", 40)
	tag := "app-20261218"
	manifestURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/manifest.json"
	pkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/nesthub-linux-x64.zip"

	badManifest := buildSignedManifest(t, wrongPriv, tag, newRev, svc.rid(), pkgURL, int64(len(zipData)), zipSHA)
	goodManifest := buildSignedManifest(t, priv, tag, newRev, svc.rid(), pkgURL, int64(len(zipData)), zipSHA)
	releasesJSON, _ := json.Marshal([]map[string]any{
		{
			"draft":        false,
			"tag_name":     tag,
			"published_at": "2026-12-18T00:00:00Z",
			"assets": []map[string]string{
				{"name": "manifest.json", "browser_download_url": manifestURL},
			},
		},
	})

	badMirror := "https://tampered.example"
	goodMirror := "https://healthy.example"
	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch u {
			case "https://api.github.com/repos/sunnyfancore/NestHub/releases?per_page=10":
				return httpResponse(200, releasesJSON), nil
			case badMirror + "/" + manifestURL:
				return httpResponse(200, badManifest), nil
			case goodMirror + "/" + manifestURL:
				return httpResponse(200, goodManifest), nil
			default:
				return httpResponse(502, nil), nil
			}
		}),
	}
	svc.customClient = client
	svc.fallbackMirrors = []string{goodMirror}

	m, err := svc.loadManifest(context.Background(), client, UpdateNetworkSettings{MirrorUrl: badMirror}, 10, true)
	if err != nil {
		t.Fatalf("expected failover to good mirror, got error: %v", err)
	}
	if m == nil || m.Revision != newRev {
		t.Fatalf("unexpected manifest: %+v", m)
	}
}

func TestInstallFailoverAcrossMirrors(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BuildRevision: strings.Repeat("a", 40),
		AppLauncher:   true,
		Updates: config.UpdatesConfig{
			Enabled:  true,
			DataPath: tmpDir,
		},
	}
	zipData, zipSHA := buildTestUpdateZip(t)
	newRev := strings.Repeat("d", 40)
	pkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/app-test/nesthub-linux-x64.zip"

	primary := "https://down.example"
	htmlMirror := "https://html.example"
	corruptMirror := "https://corrupt.example"
	healthy := "https://good.example"

	corruptZip := append([]byte(nil), zipData...)
	corruptZip[len(corruptZip)-1] ^= 0xff // same size & PK header, wrong SHA256

	var shutdownCalled atomic.Bool
	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.String() {
			case primary + "/" + pkgURL:
				return httpResponse(502, []byte("bad gateway")), nil
			case htmlMirror + "/" + pkgURL:
				return httpResponse(200, []byte("<html>rate limited</html>")), nil
			case corruptMirror + "/" + pkgURL:
				return httpResponse(200, corruptZip), nil
			case healthy + "/" + pkgURL:
				return httpResponse(200, zipData), nil
			default:
				return httpResponse(404, nil), nil
			}
		}),
	}

	svc := NewSystemUpdateService(cfg, func() { shutdownCalled.Store(true) }, client)
	svc.overrideLinux = true
	svc.fallbackMirrors = []string{htmlMirror, corruptMirror, healthy}
	if err := svc.SaveNetworkSettings(UpdateNetworkSettings{MirrorUrl: primary}); err != nil {
		t.Fatalf("save network: %v", err)
	}

	manifest := &ReleaseManifest{
		Revision: newRev,
		Runtime:  expectedRuntimeTag,
		Packages: map[string]ReleasePackage{
			svc.rid(): {
				URL:    pkgURL,
				Size:   int64(len(zipData)),
				SHA256: zipSHA,
			},
		},
	}

	svc.install(manifest, time.Now().UTC().Format(time.RFC3339Nano))

	if !shutdownCalled.Load() {
		st := svc.Progress()
		t.Fatalf("expected install to succeed via failover and trigger shutdown; state=%v msg=%v", st.UpdateState, st.UpdateMessage)
	}
	if !fileExists(filepath.Join(svc.Root(), "pending.json")) {
		t.Fatalf("expected pending.json to exist")
	}
	if !fileExists(filepath.Join(svc.Root(), "releases", newRev, "nesthub-server")) {
		t.Fatalf("expected extracted nesthub-server binary")
	}
}

func TestProbeMirrorsSelectsFastestHealthyAndTestNetworkStrict(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		Updates: config.UpdatesConfig{
			Enabled:  true,
			DataPath: tmpDir,
		},
	}
	zipData, zipSHA := buildTestUpdateZip(t)
	newRev := strings.Repeat("e", 40)
	tag := "app-probe"
	manifestURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/manifest.json"
	pkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/nesthub-linux-x64.zip"

	svc := NewSystemUpdateService(cfg, nil, nil)
	pubAt := "2026-12-18T00:00:00Z"
	manifestRaw, _ := json.Marshal(ReleaseManifest{
		Revision:    newRev,
		Runtime:     expectedRuntimeTag,
		PublishedAt: &pubAt,
		Packages: map[string]ReleasePackage{
			svc.rid(): {URL: pkgURL, Size: int64(len(zipData)), SHA256: zipSHA},
		},
	})
	releasesJSON, _ := json.Marshal([]map[string]any{
		{
			"draft":        false,
			"tag_name":     tag,
			"published_at": pubAt,
			"assets": []map[string]string{
				{"name": "manifest.json", "browser_download_url": manifestURL},
			},
		},
	})

	slowMirror := "https://slow.example"
	fastMirror := "https://fast.example"
	badMirror := "https://bad.example"
	htmlMirror := "https://html.example"

	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch u {
			case "https://api.github.com/repos/sunnyfancore/NestHub/releases?per_page=10":
				return httpResponse(200, releasesJSON), nil
			case manifestURL, fastMirror + "/" + manifestURL, slowMirror + "/" + manifestURL:
				return httpResponse(200, manifestRaw), nil
			case slowMirror + "/" + pkgURL:
				time.Sleep(80 * time.Millisecond)
				return httpResponse(206, zipData[:16]), nil
			case fastMirror + "/" + pkgURL:
				time.Sleep(5 * time.Millisecond)
				return httpResponse(206, zipData[:16]), nil
			case htmlMirror + "/" + pkgURL:
				return httpResponse(200, []byte("<html>blocked</html>")), nil
			case badMirror + "/" + pkgURL:
				return httpResponse(503, nil), nil
			default:
				return httpResponse(502, nil), nil
			}
		}),
	}
	svc.customClient = client
	svc.fallbackMirrors = []string{fastMirror}

	// 1. TestNetwork must strictly fail for badMirror even though fallback fastMirror works
	if err := svc.TestNetwork(context.Background(), UpdateNetworkSettings{MirrorUrl: badMirror}); err == nil {
		t.Fatalf("expected TestNetwork to fail for broken mirror, got nil")
	}
	if err := svc.TestNetwork(context.Background(), UpdateNetworkSettings{MirrorUrl: fastMirror}); err != nil {
		t.Fatalf("expected TestNetwork to pass for healthy mirror, got %v", err)
	}

	// 2. ProbeMirrors should return fastMirror as recommended and sort healthy fastest first
	res, err := svc.ProbeMirrors(context.Background(), MirrorProbeRequest{
		Candidates: []UpdateMirrorPreset{
			{Label: "Bad", URL: badMirror},
			{Label: "HTML", URL: htmlMirror},
			{Label: "Slow", URL: slowMirror},
			{Label: "Fast", URL: fastMirror},
		},
	})
	if err != nil {
		t.Fatalf("ProbeMirrors failed: %v", err)
	}
	if res.RecommendedURL == nil || *res.RecommendedURL != fastMirror {
		t.Fatalf("expected recommended=%s, got %v (results=%+v)", fastMirror, res.RecommendedURL, res.Results)
	}
	if len(res.Results) != 4 || !res.Results[0].OK || !res.Results[1].OK || res.Results[2].OK || res.Results[3].OK {
		t.Fatalf("unexpected probe ordering: %+v", res.Results)
	}

	// 3. Reject non-HTTPS candidate URL
	if _, err := svc.ProbeMirrors(context.Background(), MirrorProbeRequest{
		Candidates: []UpdateMirrorPreset{{Label: "Insecure", URL: "http://evil.example"}},
	}); err == nil {
		t.Fatalf("expected non-HTTPS candidate to be rejected")
	}

	_ = os.RemoveAll(tmpDir)
}

func TestCustomWorkerHandlesBothAPIAndManifestWithoutTouchingDirectGitHub(t *testing.T) {
	cfg := &config.Config{
		BuildRevision: strings.Repeat("a", 40),
		AppLauncher:   true,
		Updates: config.UpdatesConfig{
			Enabled:  true,
			DataPath: t.TempDir(),
		},
	}
	zipData, zipSHA := buildTestUpdateZip(t)
	newRev := strings.Repeat("f", 40)
	tag := "app-worker"
	manifestURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/manifest.json"
	pkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + tag + "/nesthub-linux-x64.zip"

	svc := NewSystemUpdateService(cfg, nil, nil)
	svc.overrideLinux = true
	pubAt := "2026-12-18T00:00:00Z"
	manifestRaw, _ := json.Marshal(ReleaseManifest{
		Revision:    newRev,
		Runtime:     expectedRuntimeTag,
		PublishedAt: &pubAt,
		Packages: map[string]ReleasePackage{
			svc.rid(): {URL: pkgURL, Size: int64(len(zipData)), SHA256: zipSHA},
		},
	})
	releasesJSON, _ := json.Marshal([]map[string]any{
		{
			"draft":        false,
			"tag_name":     tag,
			"published_at": pubAt,
			"assets": []map[string]string{
				{"name": "manifest.json", "browser_download_url": manifestURL},
			},
		},
	})

	worker := "https://gh.example.com"
	var directTouched atomic.Bool
	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			if strings.HasPrefix(u, "https://api.github.com/") || strings.HasPrefix(u, "https://github.com/") {
				directTouched.Store(true)
				return nil, errors.New("direct github must not be touched when custom worker succeeds")
			}
			switch u {
			case worker + "/https://api.github.com/repos/sunnyfancore/NestHub/releases?per_page=30":
				return httpResponse(200, releasesJSON), nil
			case worker + "/https://api.github.com/repos/sunnyfancore/NestHub/compare/" + cfg.BuildRevision + "..." + newRev:
				return httpResponse(200, []byte(`{"status":"ahead"}`)), nil
			case worker + "/" + manifestURL:
				return httpResponse(200, manifestRaw), nil
			default:
				return httpResponse(404, nil), nil
			}
		}),
	}
	svc.customClient = client
	svc.fallbackMirrors = []string{""}

	if err := svc.SaveNetworkSettings(UpdateNetworkSettings{MirrorUrl: worker}); err != nil {
		t.Fatalf("save network: %v", err)
	}

	st, err := svc.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check via custom worker failed: %v", err)
	}
	if !st.HasUpdate || st.LatestRevision != newRev {
		t.Fatalf("unexpected status: %+v", st)
	}
	if directTouched.Load() {
		t.Fatalf("expected custom worker to handle API, compare, and manifest without touching direct GitHub")
	}
}

func TestLoadManifestFallsBackToReleasesAtomWhenAPIRateLimited(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	cfg := &config.Config{
		BuildRevision: strings.Repeat("a", 40),
		AppLauncher:   true,
		Updates: config.UpdatesConfig{
			Enabled:           true,
			DataPath:          t.TempDir(),
			ManifestPublicKey: base64.StdEncoding.EncodeToString(pub),
		},
	}
	svc := NewSystemUpdateService(cfg, nil, nil)
	svc.overrideLinux = true

	zipData, zipSHA := buildTestUpdateZip(t)
	olderRev := strings.Repeat("1", 40)
	newerRev := strings.Repeat("9", 40)
	olderTag := "app-" + olderRev
	newerTag := "app-" + newerRev
	newerManifestURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + newerTag + "/manifest.json"
	newerPkgURL := "https://github.com/sunnyfancore/NestHub/releases/download/" + newerTag + "/nesthub-linux-x64.zip"
	newerManifestRaw := buildSignedManifest(t, priv, newerTag, newerRev, svc.rid(), newerPkgURL, int64(len(zipData)), zipSHA)

	atomXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Release notes from NestHub</title>
  <entry>
    <id>tag:github.com,2008:Repository/1214892787/v1.4.0</id>
    <updated>2026-12-18T02:00:00Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/sunnyfancore/NestHub/releases/tag/v1.4.0"/>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1214892787/%s</id>
    <updated>2026-12-17T15:12:56Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/sunnyfancore/NestHub/releases/tag/%s"/>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1214892787/%s</id>
    <updated>2026-12-17T16:14:51Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/sunnyfancore/NestHub/releases/tag/%s"/>
  </entry>
</feed>`, olderTag, olderTag, newerTag, newerTag)

	mirror := "https://ghfast.example"
	client := &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "api.github.com"):
				resp := httpResponse(403, []byte(`{"message":"API rate limit exceeded"}`))
				resp.Header.Set("X-RateLimit-Remaining", "0")
				return resp, nil
			case u == mirror+"/https://github.com/sunnyfancore/NestHub/releases.atom":
				return httpResponse(200, []byte(atomXML)), nil
			case u == mirror+"/"+newerManifestURL:
				return httpResponse(200, newerManifestRaw), nil
			default:
				return httpResponse(502, nil), nil
			}
		}),
	}
	svc.customClient = client
	svc.fallbackMirrors = []string{""}
	if err := svc.SaveNetworkSettings(UpdateNetworkSettings{MirrorUrl: mirror}); err != nil {
		t.Fatalf("save network: %v", err)
	}

	st, err := svc.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("expected Atom fallback to succeed on API 403, got error: %v", err)
	}
	if !st.HasUpdate || st.LatestRevision != newerRev {
		t.Fatalf("expected latest=%s hasUpdate=true, got %+v", newerRev, st)
	}

	// Now simulate both API 403 and Atom unavailable: error should clearly mention rate limit (HTTP 403).
	svc.customClient = &http.Client{
		Transport: updateRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.String(), "api.github.com") {
				resp := httpResponse(403, []byte(`{"message":"API rate limit exceeded"}`))
				resp.Header.Set("X-RateLimit-Remaining", "0")
				return resp, nil
			}
			return httpResponse(503, nil), nil
		}),
	}
	_, err = svc.Check(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "限流") || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected descriptive rate-limit error, got: %v", err)
	}
}
