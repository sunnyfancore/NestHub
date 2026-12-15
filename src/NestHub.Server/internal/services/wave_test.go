package services

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

func TestManifestSignature(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	key := base64.StdEncoding.EncodeToString(pub)
	p := ReleasePackage{URL: "https://example.org/x.tar", SHA256: strings.Repeat("f", 64), Size: 42}
	m := ReleaseManifest{Revision: strings.Repeat("a", 40), Packages: map[string]ReleasePackage{"linux": p}}
	check := func(want bool) {
		t.Helper()
		if (verifyManifest(key, m, "app-a", "linux") == nil) != want {
			t.Fatal("signature")
		}
	}
	check(false)
	raw := "nesthub-manifest-v1\n" + m.Revision + "\napp-a\nx.tar\nhttps://example.org/x.tar\n" + p.SHA256 + "\n42"
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(raw)))
	check(true)
	if verifyManifest(key, m, "app-b", "linux") == nil || verifyManifest("invalid", m, "app-a", "linux") == nil {
		t.Fatal("tag/key")
	}
	for _, edit := range []func(*ReleasePackage){func(q *ReleasePackage) { q.Size++ }, func(q *ReleasePackage) { q.URL += "x" }, func(q *ReleasePackage) { q.SHA256 = strings.Repeat("c", 64) }} {
		q := p
		edit(&q)
		m.Packages["linux"] = q
		check(false)
	}
	if verifyManifest("", m, "", "linux") != nil {
		t.Fatal("legacy")
	}
}
func TestDiskWatermarks(t *testing.T) {
	dir := t.TempDir()
	s := NewSiteIconService(dir)
	for i, k := range []string{"old", "new"} {
		path := s.diskPath(k)
		if e := os.WriteFile(path, nil, 0600); e != nil {
			t.Fatal(e)
		}
		if e := os.Truncate(path, 64<<20); e != nil {
			t.Fatal(e)
		}
		at := time.Now().Add(time.Duration(i-3) * time.Hour)
		if e := os.Chtimes(path, at, at); e != nil {
			t.Fatal(e)
		}
	}
	s = NewSiteIconService(dir)
	if n, b := s.Stats(); n != 2 || b != diskLimit {
		t.Fatal(n, b)
	}
	img := &IconImage{ContentType: "image/png", Bytes: []byte("png")}
	s.writeDisk("small", img)
	n, b := s.Stats()
	if n != 2 || b > 96<<20 || b <= 64<<20 {
		t.Fatal(n, b)
	}
	if _, e := os.Stat(s.diskPath("old")); !os.IsNotExist(e) {
		t.Fatal("old entry")
	}
	s.writeDisk("small", img)
	if n, b := s.Stats(); n != 2 || b > 65<<20 {
		t.Fatal("overwrite")
	}
}
