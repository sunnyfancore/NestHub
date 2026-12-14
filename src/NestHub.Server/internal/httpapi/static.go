package httpapi

import (
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json; charset=utf-8")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".webp", "image/webp")
	_ = mime.AddExtensionType(".ico", "image/x-icon")
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".js", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".mjs", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")
}

// ServeUploads serves user-uploaded files from AppData/uploads with strict nosniff + SVG sandbox headers.
func ServeUploads(uploadDir string) http.Handler {
	absRoot, _ := filepath.Abs(uploadDir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/uploads/")
		cleanRel := path.Clean("/" + rel)
		fullPath := filepath.Join(absRoot, filepath.FromSlash(cleanRel))
		absPath, err := filepath.Abs(fullPath)
		if err != nil || (!strings.HasPrefix(absPath, absRoot+string(os.PathSeparator)) && absPath != absRoot) {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(absPath)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		if strings.EqualFold(filepath.Ext(absPath), ".svg") {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		}
		http.ServeFile(w, r, absPath)
	})
}

// ServeSPA serves static files from webRoot (with immutable cache for /assets/* and no-cache for index.html)
// and falls back to index.html for client-side Vue Router routes.
func ServeSPA(webRoot string) http.Handler {
	absRoot, _ := filepath.Abs(webRoot)
	indexPath := filepath.Join(absRoot, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		reqPath := r.URL.Path
		if strings.HasPrefix(reqPath, "/api/") || reqPath == "/api" {
			http.NotFound(w, r)
			return
		}

		cleanPath := path.Clean("/" + reqPath)
		if cleanPath != "/" {
			candidate := filepath.Join(absRoot, filepath.FromSlash(cleanPath))
			absCand, err := filepath.Abs(candidate)
			if err == nil && strings.HasPrefix(absCand, absRoot+string(os.PathSeparator)) {
				if info, statErr := os.Stat(absCand); statErr == nil && !info.IsDir() {
					if strings.HasPrefix(cleanPath, "/assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					} else if strings.HasPrefix(cleanPath, "/downloads/") {
						w.Header().Set("Cache-Control", "no-cache")
						w.Header().Set("X-Content-Type-Options", "nosniff")
					} else if cleanPath == "/index.html" || cleanPath == "/sw.js" || cleanPath == "/manifest.webmanifest" {
						w.Header().Set("Cache-Control", "no-cache")
					} else {
						w.Header().Set("Cache-Control", "public, max-age=3600")
					}
					serveStatic(w, r, absCand)
					return
				}
			}
		}

		// Do not SPA-fallback missing downloads or static asset files with extensions
		if strings.HasPrefix(reqPath, "/downloads/") || strings.HasPrefix(reqPath, "/assets/") {
			http.NotFound(w, r)
			return
		}

		if _, err := os.Stat(indexPath); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		serveStatic(w, r, indexPath)
	})
}

// serveStatic negotiates a prebuilt representation before dynamic compression.
func serveStatic(w http.ResponseWriter, r *http.Request, name string) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html", ".js", ".css", ".svg", ".json", ".webmanifest":
	default:
		http.ServeFile(w, r, name)
		return
	}
	appendVary(w.Header(), "Accept-Encoding")
	accepted := map[string]bool{}
	for _, item := range strings.Split(strings.ToLower(strings.Join(r.Header.Values("Accept-Encoding"), ",")), ",") {
		token, param, _ := strings.Cut(item, ";")
		allowed := true
		if key, value, ok := strings.Cut(param, "="); ok && strings.TrimSpace(key) == "q" {
			q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			allowed = err == nil && q > 0 && q <= 1
		}
		accepted[strings.TrimSpace(token)] = allowed
	}
	preferred := ""
	for _, v := range []struct{ coding, suffix string }{{"br", ".br"}, {"gzip", ".gz"}} {
		allowed, explicit := accepted[v.coding]
		if !allowed && (explicit || !accepted["*"]) {
			continue
		}
		if preferred == "" {
			preferred = v.coding
		}
		f, err := os.Open(name + v.suffix)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			f.Close()
			continue
		}
		defer f.Close()
		w.Header().Set("Content-Type", mime.TypeByExtension(ext))
		w.Header().Set("Content-Encoding", v.coding)
		http.ServeContent(w, r, name, info.ModTime(), f)
		return
	}
	// The middleware matches substrings, so enforce explicit q=0 exclusions on fallback.
	if cw, ok := w.(*compressResponseWriter); ok {
		if preferred == "" {
			w = cw.ResponseWriter
		} else {
			cw.encoding = preferred
		}
	}
	http.ServeFile(w, r, name)
}
