package services

import (
	"context"
	"errors"
	"golang.org/x/sync/singleflight"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"nesthub/internal/security"
)

const (
	maxIconURLLen      = 2048
	maxIconHTMLBytes   = 256 * 1024
	maxIconImageBytes  = 512 * 1024
	maxIconImageCache  = 16 * 1024 * 1024
	maxIconURLCache    = 1024
	maxDeniedOrigins   = 256
	iconPositiveTTL    = 12 * time.Hour
	iconNegativeTTL    = 10 * time.Minute
	iconRequestTimeout = 5 * time.Second
)

var allowedIconImageTypes = map[string]struct{}{
	"image/png":                {},
	"image/jpeg":               {},
	"image/gif":                {},
	"image/webp":               {},
	"image/svg+xml":            {},
	"image/x-icon":             {},
	"image/vnd.microsoft.icon": {},
	"image/avif":               {},
}

type IconImage struct {
	Bytes       []byte
	ContentType string
}

type iconURLEntry struct {
	urls      []string
	expiresAt time.Time
}

type iconImageEntry struct {
	img       *IconImage
	size      int64
	expiresAt time.Time
}

type SiteIconService struct {
	diskDir       string
	diskMu        sync.Mutex
	diskFiles     map[string]diskEntry
	totalBytes    int64
	flights       singleflight.Group
	client        *http.Client
	discoverSlots chan struct{}
	imageSlots    chan struct{}

	mu            sync.RWMutex
	urlCache      map[string]iconURLEntry
	imageCache    map[string]iconImageEntry
	imageCacheSz  int64
	deniedOrigins map[string]time.Time
}

// NewSiteIconService enables persistent caching when a directory is supplied.
func NewSiteIconService(dirs ...string) *SiteIconService {
	var dir string
	if len(dirs) > 0 {
		dir = dirs[0]
	}
	transport := &http.Transport{
		DialContext:           security.SafeDialContext(&net.Dialer{Timeout: iconRequestTimeout}),
		Proxy:                 nil, // Never use proxy for icon proxy (SSRF safety)
		TLSHandshakeTimeout:   iconRequestTimeout,
		ResponseHeaderTimeout: iconRequestTimeout,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   iconRequestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	s := &SiteIconService{diskDir: dir,
		client:        client,
		discoverSlots: make(chan struct{}, 6),
		imageSlots:    make(chan struct{}, 16),
		urlCache:      make(map[string]iconURLEntry),
		imageCache:    make(map[string]iconImageEntry),
		deniedOrigins: make(map[string]time.Time),
	}
	s.scanDisk()
	return s
}

func IsWebIconURL(raw string) (*url.URL, bool) {
	if len(raw) == 0 || len(raw) > maxIconURLLen {
		return nil, false
	}
	u, err := security.ValidatePublicHTTPURL(raw)
	if err != nil {
		return nil, false
	}
	return u, true
}

func (s *SiteIconService) Discover(ctx context.Context, rawURL string) []string {
	u, ok := IsWebIconURL(rawURL)
	if !ok {
		return []string{}
	}
	cleaned := *u
	cleaned.RawQuery = ""
	cleaned.Fragment = ""
	cacheKey := cleaned.String()

	if cached, found := s.getCachedURLs(cacheKey); found {
		return cached
	}

	// Non-blocking concurrency slot (6 slots)
	select {
	case s.discoverSlots <- struct{}{}:
		defer func() { <-s.discoverSlots }()
	default:
		return []string{}
	}

	if cached, found := s.getCachedURLs(cacheKey); found {
		return cached
	}

	reqCtx, cancel := context.WithTimeout(ctx, iconRequestTimeout)
	defer cancel()

	icons := s.fetchAndParseIcons(reqCtx, &cleaned, nil)
	ttl := iconNegativeTTL
	if len(icons) > 0 {
		ttl = iconPositiveTTL
	}
	s.putCachedURLs(cacheKey, icons, ttl)
	return icons
}

func (s *SiteIconService) fetchAndParseIcons(ctx context.Context, startURL *url.URL, meta *Metadata) []string {
	cur := startURL
	for redirect := 0; redirect <= 3; redirect++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur.String(), nil)
		if err != nil {
			return []string{}
		}
		req.Header.Set("User-Agent", "NestHub/1.0 (+https://github.com/sunnyfancore/NestHub)")
		req.Header.Set("Accept", "text/html,application/xhtml+xml")

		resp, err := s.client.Do(req)
		if err != nil {
			if meta != nil && errors.Is(err, security.ErrNonPublic) {
				meta.blocked = true
			}
			return []string{}
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			if loc == "" || redirect == 3 {
				return []string{}
			}
			next, err := cur.Parse(loc)
			if err != nil {
				return []string{}
			}
			validated, ok := IsWebIconURL(next.String())
			if !ok {
				if meta != nil {
					meta.blocked = true
				}
				return []string{}
			}
			cur = validated
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxIconHTMLBytes))
		ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		status := resp.StatusCode
		resp.Body.Close()
		if readErr != nil || status < 200 || status >= 300 {
			return []string{}
		}
		if ct != "text/html" && ct != "application/xhtml+xml" {
			return []string{}
		}
		if meta != nil {
			meta.parse(string(body))
		}
		return ParseIcons(string(body), cur)
	}
	return []string{}
}

func (s *SiteIconService) LoadImage(ctx context.Context, rawURL string) *IconImage {
	u, ok := IsWebIconURL(rawURL)
	if !ok {
		return nil
	}
	cacheKey := u.String()
	if img, found := s.getCachedImage(cacheKey); found {
		return img
	}
	stale, ttl := s.readDisk(cacheKey)
	if stale != nil && ttl > 0 {
		s.putCachedImage(cacheKey, stale, ttl)
		return stale
	}
	result := s.flights.DoChan(cacheKey, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), iconRequestTimeout)
		defer cancel()
		img := s.loadRemote(ctx, u, cacheKey, stale)
		return img, nil
	})
	if stale != nil {
		return stale
	}
	select {
	case <-ctx.Done():
		return nil
	case res := <-result:
		return res.Val.(*IconImage)
	}
}

func (s *SiteIconService) loadRemote(ctx context.Context, u *url.URL, cacheKey string, stale *IconImage) *IconImage {
	origin := u.Scheme + "://" + u.Host

	if img, found := s.getCachedImage(cacheKey); found {
		return img
	}
	if s.isOriginDenied(origin) {
		return nil
	}

	// Blocking concurrency slot (16 slots)
	select {
	case s.imageSlots <- struct{}{}:
		defer func() { <-s.imageSlots }()
	case <-ctx.Done():
		return nil
	}

	if img, found := s.getCachedImage(cacheKey); found {
		return img
	}
	if s.isOriginDenied(origin) {
		return nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, iconRequestTimeout)
	defer cancel()

	img := s.fetchImage(reqCtx, u)
	ttl := iconNegativeTTL
	if img != nil {
		ttl = iconPositiveTTL
		s.writeDisk(cacheKey, img)
	} else if stale != nil {
		img = stale
	}
	s.putCachedImage(cacheKey, img, ttl)
	return img
}

func (s *SiteIconService) fetchImage(ctx context.Context, startURL *url.URL) *IconImage {
	cur := startURL
	for redirect := 0; redirect <= 3; redirect++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur.String(), nil)
		if err != nil {
			return nil
		}
		req.Header.Set("User-Agent", "NestHub/1.0 (+https://github.com/sunnyfancore/NestHub)")
		req.Header.Set("Accept", "image/*")

		resp, err := s.client.Do(req)
		if err != nil {
			return nil
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			resp.Body.Close()
			s.denyOrigin(cur.Scheme + "://" + cur.Host)
			return nil
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			if loc == "" || redirect == 3 {
				return nil
			}
			next, err := cur.Parse(loc)
			if err != nil {
				return nil
			}
			validated, ok := IsWebIconURL(next.String())
			if !ok {
				return nil
			}
			cur = validated
			continue
		}

		ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return nil
		}
		if _, allowed := allowedIconImageTypes[ct]; !allowed {
			resp.Body.Close()
			return nil
		}
		if resp.ContentLength > maxIconImageBytes {
			resp.Body.Close()
			return nil
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxIconImageBytes+1))
		resp.Body.Close()
		if readErr != nil || len(data) == 0 || len(data) > maxIconImageBytes {
			return nil
		}
		return &IconImage{Bytes: data, ContentType: ct}
	}
	return nil
}

var (
	reTagLinkOrBase = regexp.MustCompile(`(?i)<(link|base)\b[^>]*>`)
	reTagAttr       = regexp.MustCompile(`(?i)([\w-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// ParseIcons parses <base> and <link rel="icon|apple-touch-icon"> tags from HTML,
// matching the exact priority and filtering rules of SiteIconService.ParseIcons.
func ParseIcons(rawHTML string, pageURL *url.URL) []string {
	baseURL := pageURL
	baseUpdated := false

	type candidate struct {
		priority int
		order    int
		url      string
	}
	var cands []candidate
	order := 0

	matches := reTagLinkOrBase.FindAllStringSubmatch(rawHTML, -1)
	for _, m := range matches {
		tagName := strings.ToLower(m[1])
		attrs := make(map[string]string)
		for _, am := range reTagAttr.FindAllStringSubmatch(m[0], -1) {
			k := strings.ToLower(am[1])
			v := am[2]
			if v == "" && am[3] != "" {
				v = am[3]
			} else if v == "" && am[4] != "" {
				v = am[4]
			}
			attrs[k] = html.UnescapeString(strings.TrimSpace(v))
		}

		href := attrs["href"]
		if href == "" {
			continue
		}

		if tagName == "base" {
			if !baseUpdated {
				if resolved, err := pageURL.Parse(href); err == nil {
					if validated, ok := IsWebIconURL(resolved.String()); ok {
						baseURL = validated
						baseUpdated = true
					}
				}
			}
			continue
		}

		rel := attrs["rel"]
		if rel == "" {
			continue
		}
		priority := -1
		for _, token := range strings.Fields(strings.ToLower(rel)) {
			if token == "icon" {
				priority = 0
				break
			}
			if token == "apple-touch-icon" && priority == -1 {
				priority = 1
			}
		}
		if priority == -1 {
			continue
		}

		resolved, err := baseURL.Parse(href)
		if err != nil {
			continue
		}
		validated, ok := IsWebIconURL(resolved.String())
		if !ok {
			continue
		}
		order++
		cands = append(cands, candidate{priority: priority, order: order, url: validated.String()})
	}

	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].priority != cands[j].priority {
			return cands[i].priority < cands[j].priority
		}
		return cands[i].order < cands[j].order
	})

	seen := make(map[string]struct{}, len(cands))
	out := make([]string, 0, 8)
	for _, c := range cands {
		if _, dup := seen[c.url]; dup {
			continue
		}
		seen[c.url] = struct{}{}
		out = append(out, c.url)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func (s *SiteIconService) getCachedURLs(key string) ([]string, bool) {
	now := time.Now()
	s.mu.RLock()
	ent, ok := s.urlCache[key]
	s.mu.RUnlock()
	if !ok || now.After(ent.expiresAt) {
		return nil, false
	}
	return ent.urls, true
}

func (s *SiteIconService) putCachedURLs(key string, urls []string, ttl time.Duration) {
	s.mu.Lock()
	if len(s.urlCache) >= maxIconURLCache {
		now := time.Now()
		for k, v := range s.urlCache {
			if now.After(v.expiresAt) {
				delete(s.urlCache, k)
			}
		}
		if len(s.urlCache) >= maxIconURLCache {
			s.urlCache = make(map[string]iconURLEntry)
		}
	}
	s.urlCache[key] = iconURLEntry{urls: urls, expiresAt: time.Now().Add(ttl)}
	s.mu.Unlock()
}

func (s *SiteIconService) getCachedImage(key string) (*IconImage, bool) {
	now := time.Now()
	s.mu.RLock()
	ent, ok := s.imageCache[key]
	s.mu.RUnlock()
	if !ok || now.After(ent.expiresAt) {
		return nil, false
	}
	return ent.img, true
}

func (s *SiteIconService) putCachedImage(key string, img *IconImage, ttl time.Duration) {
	size := int64(1)
	if img != nil {
		size = int64(len(img.Bytes))
	}
	s.mu.Lock()
	if prev, ok := s.imageCache[key]; ok {
		s.imageCacheSz -= prev.size
		delete(s.imageCache, key)
	}
	if s.imageCacheSz+size > maxIconImageCache {
		now := time.Now()
		for k, v := range s.imageCache {
			if now.After(v.expiresAt) {
				s.imageCacheSz -= v.size
				delete(s.imageCache, k)
			}
		}
		if s.imageCacheSz+size > maxIconImageCache {
			s.imageCache = make(map[string]iconImageEntry)
			s.imageCacheSz = 0
		}
	}
	s.imageCache[key] = iconImageEntry{img: img, size: size, expiresAt: time.Now().Add(ttl)}
	s.imageCacheSz += size
	s.mu.Unlock()
}

func (s *SiteIconService) isOriginDenied(origin string) bool {
	now := time.Now()
	s.mu.RLock()
	exp, ok := s.deniedOrigins[origin]
	s.mu.RUnlock()
	return ok && now.Before(exp)
}

func (s *SiteIconService) denyOrigin(origin string) {
	s.mu.Lock()
	if len(s.deniedOrigins) >= maxDeniedOrigins {
		s.deniedOrigins = make(map[string]time.Time)
	}
	s.deniedOrigins[origin] = time.Now().Add(iconNegativeTTL)
	s.mu.Unlock()
}
