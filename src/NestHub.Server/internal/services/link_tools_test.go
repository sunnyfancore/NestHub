package services

import (
	"encoding/json"
	"io"
	"nesthub/internal/models"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHealthResponses(t *testing.T) {
	old := healthClient.Transport
	defer func() { healthClient.Transport = old }()
	healthClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		code := map[string]int{"/ok": 200, "/redirect": 302, "/broken": 404, "/fallback": 405}[r.URL.Path]
		if r.Method == "GET" {
			if r.Header.Get("Range") != "bytes=0-0" || r.URL.Path != "/fallback" {
				t.Error("unexpected GET")
			}
			code = 206
		}
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})
	const base = "https://example.com"
	for path, want := range map[string]int{"/ok": 1, "/redirect": 2, "/broken": 3, "/fallback": 1} {
		if got := probe(t.Context(), base+path); got != want {
			t.Errorf("%s got %d", path, got)
		}
	}
	standby := base + "/ok"
	if checkBookmark(t.Context(), &models.Bookmark{Url: base + "/broken", StandbyUrl: &standby}) != 4 {
		t.Error("standby ignored")
	}
}

func TestMetadataAndStaleRefresh(t *testing.T) {
	s := NewSiteIconService(t.TempDir())
	var calls atomic.Int32
	release := make(chan struct{})
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		ct := "text/html"
		data := `<title> A &amp; B </title><meta content="说明" property="og:description"><link rel="icon" href="/icon">`
		if r.URL.Path == "/icon" {
			calls.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			ct = "image/png"
			data = "new"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	const url = "https://example.com/icon"
	meta, err := s.FetchMeta(t.Context(), "https://example.com")
	if err != nil || meta.Title != "A & B" || meta.Description != "说明" || len(meta.Icons) == 0 || meta.Icons[0] != url {
		t.Fatal(meta, err)
	}
	s.writeDisk(url, &IconImage{ContentType: "image/png", Bytes: []byte("old")})
	path := s.diskPath(url) + ".json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m iconMeta
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m.ExpiresAt = time.Now().Add(-time.Hour)
	raw, _ = json.Marshal(m)
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		img := s.LoadImage(t.Context(), url)
		if img == nil || string(img.Bytes) != "old" {
			t.Fatal("stale image unavailable")
		}
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if img, ok := s.getCachedImage(url); ok && img != nil && string(img.Bytes) == "new" && calls.Load() == 1 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("refresh failed", calls.Load())
}
