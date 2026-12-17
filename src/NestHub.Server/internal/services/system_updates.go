package services

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/config"
)

const (
	updateRepository   = "https://github.com/sunnyfancore/NestHub"
	expectedRuntimeTag = "go"
	maxPackageBytes    = 500 * 1024 * 1024
	maxExtractedBytes  = 1024 * 1024 * 1024
	maxArchiveEntries  = 20000
)

type UpdateNetworkSettings struct {
	ProxyUrl  string `json:"proxyUrl"`
	MirrorUrl string `json:"mirrorUrl"`
}

type UpdateMirrorPreset struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type MirrorProbeRequest struct {
	ProxyUrl   string               `json:"proxyUrl"`
	MirrorUrl  string               `json:"mirrorUrl"`
	Candidates []UpdateMirrorPreset `json:"candidates,omitempty"`
}

type MirrorProbeItem struct {
	Label     string `json:"label"`
	URL       string `json:"url"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}

type MirrorProbeResult struct {
	TargetPackageURL string            `json:"targetPackageUrl,omitempty"`
	RecommendedURL   *string           `json:"recommendedUrl"`
	RecommendedLabel string            `json:"recommendedLabel,omitempty"`
	FastestMs        int64             `json:"fastestMs,omitempty"`
	Results          []MirrorProbeItem `json:"results"`
}

var DefaultUpdateMirrors = []UpdateMirrorPreset{
	{Label: "GitHub 直连", URL: ""},
	{Label: "Akams CDN", URL: "https://github.akams.cn"},
	{Label: "HomeBoyc", URL: "https://ghproxy.homeboyc.cn"},
	{Label: "HK GH-Proxy", URL: "https://hk.gh-proxy.org"},
	{Label: "CDN GH-Proxy", URL: "https://cdn.gh-proxy.org"},
	{Label: "GHFast", URL: "https://ghfast.top"},
	{Label: "GH-Proxy", URL: "https://gh-proxy.com"},
	{Label: "GHProxy.net", URL: "https://ghproxy.net"},
	{Label: "GH-Proxy.org", URL: "https://gh-proxy.org"},
	{Label: "GHProxy.vip", URL: "https://ghproxy.vip"},
}

type SystemUpdateStatus struct {
	CurrentRevision   string  `json:"currentRevision"`
	LatestRevision    string  `json:"latestRevision"`
	PublishedAt       *string `json:"publishedAt"`
	HasUpdate         bool    `json:"hasUpdate"`
	UpdateEnabled     bool    `json:"updateEnabled"`
	WorkflowUrl       string  `json:"workflowUrl"`
	DisabledReason    *string `json:"disabledReason"`
	UpdateState       *string `json:"updateState"`
	UpdateMessage     *string `json:"updateMessage"`
	UpdateTaskUpdated *string `json:"updateTaskUpdatedAt"`
	UpdateStartedAt   *string `json:"updateStartedAt"`
	DownloadedBytes   *int64  `json:"downloadedBytes"`
	TotalBytes        *int64  `json:"totalBytes"`
	UpdateStage       *string `json:"updateStage"`
	ServerTime        *string `json:"serverTime"`
}

type ReleasePackage struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type ReleaseManifest struct {
	Signature   string                    `json:"signature,omitempty"`
	Revision    string                    `json:"revision"`
	Runtime     string                    `json:"runtime"`
	PublishedAt *string                   `json:"publishedAt"`
	Packages    map[string]ReleasePackage `json:"packages"`
}

type githubRelease struct {
	Draft       bool   `json:"draft"`
	TagName     string `json:"tag_name"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type githubAtomFeed struct {
	Entries []struct {
		ID      string `xml:"id"`
		Updated string `xml:"updated"`
		Links   []struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

type SystemUpdateService struct {
	cfg             *config.Config
	customClient    *http.Client
	shutdownFn      func()
	mu              sync.Mutex
	installing      bool
	cached          *SystemUpdateStatus
	checkedAt       time.Time
	manifest        *ReleaseManifest
	networkGen      atomic.Int64
	overrideLinux   bool     // used in tests if needed
	fallbackMirrors []string // nil => DefaultUpdateMirrors; overrideable in tests
}

func NewSystemUpdateService(cfg *config.Config, shutdownFn func(), customClient *http.Client) *SystemUpdateService {
	return &SystemUpdateService{
		cfg:          cfg,
		customClient: customClient,
		shutdownFn:   shutdownFn,
	}
}

func (s *SystemUpdateService) Root() string {
	dataPath := s.cfg.Updates.DataPath
	if strings.TrimSpace(dataPath) == "" {
		dataPath = "AppData"
	}
	abs, err := filepath.Abs(dataPath)
	if err != nil {
		abs = dataPath
	}
	return filepath.Join(abs, "updates")
}

func (s *SystemUpdateService) statusPath() string {
	return filepath.Join(s.Root(), "status.json")
}

func (s *SystemUpdateService) currentRevision() string {
	if s.cfg.BuildRevision != "" {
		return s.cfg.BuildRevision
	}
	return "local"
}

func (s *SystemUpdateService) rid() string {
	if runtime.GOARCH == "arm64" {
		return "linux-arm64"
	}
	return "linux-x64"
}

func (s *SystemUpdateService) DisabledReason() *string {
	if !s.cfg.Updates.Enabled {
		r := "请设置 Updates__Enabled=true 启用应用包更新。"
		return &r
	}
	if !s.cfg.AppLauncher {
		r := "当前运行环境尚未安装应用更新启动器，请先更新一次基础镜像。"
		return &r
	}
	if runtime.GOOS != "linux" && !s.overrideLinux {
		r := "应用包更新目前支持 Linux x64 和 ARM64。"
		return &r
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		r := "应用包更新目前支持 Linux x64 和 ARM64。"
		return &r
	}
	return nil
}

func (s *SystemUpdateService) Enabled() bool {
	return s.DisabledReason() == nil
}

func NormalizeUpdateNetworkSettings(in UpdateNetworkSettings) (UpdateNetworkSettings, error) {
	validate := func(raw string, mirror bool) (string, error) {
		val := strings.TrimSpace(raw)
		if val == "" {
			return "", nil
		}
		u, err := url.Parse(val)
		if err != nil || !u.IsAbs() || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			if mirror {
				return "", BadRequest("加速地址必须是无账号、参数的 HTTPS 地址。")
			}
			return "", BadRequest("代理地址支持 HTTP、HTTPS 或 SOCKS5，不能包含账号或路径。")
		}
		scheme := strings.ToLower(u.Scheme)
		if mirror {
			if scheme != "https" {
				return "", BadRequest("加速地址必须是无账号、参数的 HTTPS 地址。")
			}
			return strings.TrimRight(val, "/"), nil
		}
		if scheme != "http" && scheme != "https" && scheme != "socks5" {
			return "", BadRequest("代理地址支持 HTTP、HTTPS 或 SOCKS5，不能包含账号或路径。")
		}
		if u.Path != "" && u.Path != "/" {
			return "", BadRequest("代理地址支持 HTTP、HTTPS 或 SOCKS5，不能包含账号或路径。")
		}
		return val, nil
	}

	proxy, err := validate(in.ProxyUrl, false)
	if err != nil {
		return UpdateNetworkSettings{}, err
	}
	mirror, err := validate(in.MirrorUrl, true)
	if err != nil {
		return UpdateNetworkSettings{}, err
	}
	return UpdateNetworkSettings{ProxyUrl: proxy, MirrorUrl: mirror}, nil
}

func (s *SystemUpdateService) GetNetworkSettings() (UpdateNetworkSettings, error) {
	netPath := filepath.Join(s.Root(), "network.json")
	if data, err := os.ReadFile(netPath); err == nil {
		var settings UpdateNetworkSettings
		if jErr := json.Unmarshal(data, &settings); jErr != nil {
			return UpdateNetworkSettings{}, BadRequest("下载网络设置无效。")
		}
		return NormalizeUpdateNetworkSettings(settings)
	}
	return NormalizeUpdateNetworkSettings(UpdateNetworkSettings{
		ProxyUrl:  s.cfg.Updates.ProxyUrl,
		MirrorUrl: s.cfg.Updates.MirrorUrl,
	})
}

func (s *SystemUpdateService) SaveNetworkSettings(settings UpdateNetworkSettings) error {
	normalized, err := NormalizeUpdateNetworkSettings(settings)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.installing || fileExists(filepath.Join(s.Root(), "pending.json")) {
		return BadRequest("更新进行中，完成后可修改下载网络。")
	}
	if err := os.MkdirAll(s.Root(), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	if err := atomicWriteFile(filepath.Join(s.Root(), "network.json"), raw); err != nil {
		return err
	}
	s.networkGen.Add(1)
	s.cached = nil
	s.manifest = nil
	return nil
}

func (s *SystemUpdateService) createClient(settings UpdateNetworkSettings, timeout time.Duration) (*http.Client, error) {
	if s.customClient != nil {
		return s.customClient, nil
	}
	tr := &http.Transport{
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	if settings.ProxyUrl != "" {
		pu, err := url.Parse(settings.ProxyUrl)
		if err != nil {
			return nil, BadRequest("代理地址无效。")
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

func ValidateUpdateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || strings.ToLower(u.Scheme) != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
		return BadGateway("更新地址不属于 NestHub 官方发布仓库。")
	}
	if !strings.HasPrefix(strings.ToLower(u.Path), "/sunnyfancore/nesthub/releases/download/") {
		return BadGateway("更新地址不属于 NestHub 官方发布仓库。")
	}
	return nil
}

func ValidateManifest(m *ReleaseManifest, rid string) error {
	if m == nil {
		return BadGateway("更新清单为空。")
	}
	if !isHexLen(m.Revision, 40) || m.Runtime != expectedRuntimeTag {
		return BadGateway("更新包版本或运行环境不兼容，请更新基础镜像。")
	}
	if m.Packages == nil {
		return BadGateway("没有适合当前架构的应用包。")
	}
	pkg, ok := m.Packages[rid]
	if !ok {
		return BadGateway("没有适合当前架构的应用包。")
	}
	if err := ValidateUpdateURL(pkg.URL); err != nil {
		return err
	}
	if !isHexLen(pkg.SHA256, 64) || pkg.Size <= 0 || pkg.Size > maxPackageBytes {
		return BadGateway("更新包校验信息无效。")
	}
	return nil
}

func downloadURL(original string, settings UpdateNetworkSettings) (string, error) {
	if err := ValidateUpdateURL(original); err != nil {
		return "", err
	}
	if settings.MirrorUrl == "" {
		return original, nil
	}
	return settings.MirrorUrl + "/" + original, nil
}

func (s *SystemUpdateService) candidateMirrors(primary string, allowFallback bool) []string {
	primary = strings.TrimRight(strings.TrimSpace(primary), "/")
	out := []string{primary}
	if !allowFallback {
		return out
	}
	seen := map[string]bool{primary: true}
	var pool []string
	if s.fallbackMirrors != nil {
		pool = s.fallbackMirrors
	} else {
		for _, preset := range DefaultUpdateMirrors {
			if preset.URL != "" {
				pool = append(pool, preset.URL)
			}
		}
		pool = append(pool, "")
	}
	for _, raw := range pool {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func mirrorLabel(mirrorURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(mirrorURL), "/")
	if trimmed == "" {
		return "GitHub 直连"
	}
	for _, preset := range DefaultUpdateMirrors {
		if strings.EqualFold(preset.URL, trimmed) {
			return preset.Label
		}
	}
	if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
		return u.Host
	}
	return trimmed
}

func attemptContext(parent context.Context, capDur time.Duration, hasMore bool) (context.Context, context.CancelFunc) {
	if !hasMore || capDur <= 0 {
		return context.WithCancel(parent)
	}
	if deadline, ok := parent.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= capDur {
			return context.WithCancel(parent)
		}
	}
	return context.WithTimeout(parent, capDur)
}

func (s *SystemUpdateService) fetchGitHubAPI(ctx context.Context, client *http.Client, apiURL string, settings UpdateNetworkSettings, allowFallback bool, decodeCheck func([]byte) error) ([]byte, error) {
	// Order:
	// 1. If user configured a MirrorUrl (e.g. self-hosted Cloudflare Worker or API-capable mirror),
	//    try it FIRST so evening direct-API timeouts never stall version checks.
	// 2. Direct api.github.com.
	// 3. Remaining fallback mirrors (when allowFallback is true).
	var urls []string
	seen := map[string]bool{}
	addURL := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	primary := strings.TrimRight(strings.TrimSpace(settings.MirrorUrl), "/")
	if primary != "" {
		addURL(primary + "/" + apiURL)
	}
	addURL(apiURL)
	if allowFallback {
		for _, m := range s.candidateMirrors(primary, true) {
			if m == "" || m == primary {
				continue
			}
			addURL(m + "/" + apiURL)
		}
	}

	var lastErr error
	var rateLimited bool
	for idx, target := range urls {
		if ctx.Err() != nil {
			break
		}
		attemptCtx, cancel := attemptContext(ctx, 8*time.Second, idx < len(urls)-1)
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, target, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "NestHub-Updates/2.0")
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := client.Do(req)
		if err != nil {
			timedOut := errors.Is(attemptCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
			cancel()
			if timedOut {
				lastErr = ServiceUnavailable("连接 GitHub 版本服务超时。")
			} else {
				lastErr = ServiceUnavailable("无法连接到 GitHub 版本服务。")
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			lastErr = ServiceUnavailable("读取 GitHub 版本响应失败。")
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
				if resp.Header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(strings.ToLower(string(body)), "rate limit") || resp.StatusCode == http.StatusTooManyRequests {
					rateLimited = true
					lastErr = ServiceUnavailable(fmt.Sprintf("GitHub API 触发访问限流（HTTP %d）。", resp.StatusCode))
					continue
				}
			}
			lastErr = ServiceUnavailable(fmt.Sprintf("查询 GitHub 版本失败（HTTP %d）。", resp.StatusCode))
			continue
		}
		if decodeCheck != nil {
			if err := decodeCheck(body); err != nil {
				lastErr = BadGateway("发布列表无效。")
				continue
			}
		}
		return body, nil
	}
	if rateLimited {
		return nil, ServiceUnavailable("GitHub API 触发访问限流（HTTP 403），请稍后重试或配置加速节点/代理。")
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ServiceUnavailable("无法连接到 GitHub 版本服务。")
}

func isSafeReleaseTag(tag string) bool {
	if !strings.HasPrefix(tag, "app-") || len(tag) <= len("app-") || len(tag) > 128 {
		return false
	}
	for i := 0; i < len(tag); i++ {
		c := tag[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return !strings.Contains(tag, "..")
}

func parseReleasesAtom(body []byte) ([]githubRelease, error) {
	var feed githubAtomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	var out []githubRelease
	seen := map[string]bool{}
	for _, entry := range feed.Entries {
		var tag string
		for _, link := range entry.Links {
			if idx := strings.Index(link.Href, "/releases/tag/"); idx >= 0 {
				cand := strings.TrimSpace(link.Href[idx+len("/releases/tag/"):])
				if q := strings.IndexAny(cand, "?#/"); q >= 0 {
					cand = cand[:q]
				}
				if isSafeReleaseTag(cand) {
					tag = cand
					break
				}
			}
		}
		if tag == "" {
			if slash := strings.LastIndex(entry.ID, "/"); slash >= 0 {
				cand := strings.TrimSpace(entry.ID[slash+1:])
				if isSafeReleaseTag(cand) {
					tag = cand
				}
			}
		}
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		rel := githubRelease{
			Draft:       false,
			TagName:     tag,
			PublishedAt: strings.TrimSpace(entry.Updated),
		}
		rel.Assets = []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{
			{
				Name:               "manifest.json",
				BrowserDownloadURL: updateRepository + "/releases/download/" + tag + "/manifest.json",
			},
		}
		out = append(out, rel)
	}
	return out, nil
}

func (s *SystemUpdateService) loadReleasesFromAtom(ctx context.Context, client *http.Client, settings UpdateNetworkSettings, allowFallback bool) ([]githubRelease, error) {
	atomURL := updateRepository + "/releases.atom"
	mirrors := s.candidateMirrors(settings.MirrorUrl, allowFallback)
	var lastErr error
	for idx, mirror := range mirrors {
		if ctx.Err() != nil {
			break
		}
		target := atomURL
		if mirror != "" {
			target = mirror + "/" + atomURL
		}
		attemptCtx, cancel := attemptContext(ctx, 8*time.Second, idx < len(mirrors)-1)
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, target, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "NestHub-Updates/2.0")
		req.Header.Set("Accept", "application/atom+xml, application/xml, text/xml")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = ServiceUnavailable("连接 GitHub Releases 订阅源失败。")
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = ServiceUnavailable(fmt.Sprintf("获取 GitHub Releases 订阅源失败（HTTP %d）。", resp.StatusCode))
			continue
		}
		releases, parseErr := parseReleasesAtom(body)
		if parseErr != nil {
			lastErr = BadGateway("GitHub Releases 订阅源格式无效。")
			continue
		}
		return releases, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ServiceUnavailable("无法获取 GitHub Releases 订阅源。")
}

func (s *SystemUpdateService) loadManifest(ctx context.Context, client *http.Client, settings UpdateNetworkSettings, limit int, allowFallback bool) (*ReleaseManifest, error) {
	var releases []githubRelease
	apiURL := "https://api.github.com/repos/sunnyfancore/NestHub/releases?per_page=" + itoa(limit)
	_, err := s.fetchGitHubAPI(ctx, client, apiURL, settings, allowFallback, func(body []byte) error {
		var parsed []githubRelease
		if err := json.Unmarshal(body, &parsed); err != nil {
			return err
		}
		releases = parsed
		return nil
	})
	if err != nil {
		// Fallback to https://github.com/sunnyfancore/NestHub/releases.atom (exempt from api.github.com 60/hr IP rate limits
		// and natively supported by all github.com download mirrors & self-hosted Workers).
		atomReleases, atomErr := s.loadReleasesFromAtom(ctx, client, settings, allowFallback)
		if atomErr != nil {
			if se, ok := AsStatusError(err); ok && strings.Contains(se.Message, "限流") {
				return nil, ServiceUnavailable("GitHub API 触发访问限流（HTTP 403），且 Atom 备用源不可达，请稍后重试或切换加速节点/代理。")
			}
			return nil, err
		}
		releases = atomReleases
	}

	var filtered []githubRelease
	for _, r := range releases {
		if !r.Draft && strings.HasPrefix(r.TagName, "app-") {
			filtered = append(filtered, r)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, filtered[i].PublishedAt)
		tj, _ := time.Parse(time.RFC3339, filtered[j].PublishedAt)
		return ti.After(tj)
	})

	mirrors := s.candidateMirrors(settings.MirrorUrl, allowFallback)
	for _, r := range filtered {
		var manifestURL string
		for _, a := range r.Assets {
			if a.Name == "manifest.json" {
				manifestURL = a.BrowserDownloadURL
				break
			}
		}
		if manifestURL == "" {
			continue
		}
		if err := ValidateUpdateURL(manifestURL); err != nil {
			return nil, err
		}

		var lastErr error
		for idx, mirror := range mirrors {
			if ctx.Err() != nil {
				break
			}
			dlURL, err := downloadURL(manifestURL, UpdateNetworkSettings{MirrorUrl: mirror})
			if err != nil {
				lastErr = err
				continue
			}
			attemptCtx, cancel := attemptContext(ctx, 10*time.Second, idx < len(mirrors)-1)
			mReq, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, dlURL, nil)
			if err != nil {
				cancel()
				lastErr = err
				continue
			}
			mReq.Header.Set("User-Agent", "NestHub-Updates/2.0")
			mResp, err := client.Do(mReq)
			if err != nil {
				cancel()
				lastErr = ServiceUnavailable("下载更新清单失败。")
				continue
			}
			mBody, mErr := io.ReadAll(io.LimitReader(mResp.Body, 1024*1024))
			mResp.Body.Close()
			cancel()
			if mErr != nil || mResp.StatusCode < 200 || mResp.StatusCode >= 300 {
				lastErr = ServiceUnavailable("下载更新清单失败。")
				continue
			}
			var manifest ReleaseManifest
			if err := json.Unmarshal(mBody, &manifest); err != nil {
				lastErr = BadGateway("更新清单无效。")
				continue
			}
			if err := ValidateManifest(&manifest, s.rid()); err != nil {
				lastErr = err
				continue
			}
			if err := verifyManifest(s.cfg.Updates.ManifestPublicKey, manifest, r.TagName, s.rid()); err != nil {
				lastErr = err
				continue
			}
			return &manifest, nil
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, ServiceUnavailable("下载更新清单失败。")
	}
	return nil, nil
}

func (s *SystemUpdateService) probeSingleMirror(ctx context.Context, client *http.Client, pkgURL string, preset UpdateMirrorPreset) MirrorProbeItem {
	item := MirrorProbeItem{
		Label: preset.Label,
		URL:   preset.URL,
	}
	dlURL, err := downloadURL(pkgURL, UpdateNetworkSettings{MirrorUrl: preset.URL})
	if err != nil {
		item.Error = err.Error()
		return item
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	start := time.Now()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, dlURL, nil)
	if err != nil {
		item.Error = "请求构造失败"
		return item
	}
	req.Header.Set("User-Agent", "NestHub-Updates/2.0")
	req.Header.Set("Range", "bytes=0-63")
	resp, err := client.Do(req)
	if err != nil {
		item.LatencyMs = time.Since(start).Milliseconds()
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			item.Error = "连接超时"
		} else {
			item.Error = "连接失败"
		}
		return item
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		item.LatencyMs = time.Since(start).Milliseconds()
		item.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return item
	}
	prefix := make([]byte, 4)
	if _, err := io.ReadFull(resp.Body, prefix); err != nil || prefix[0] != 'P' || prefix[1] != 'K' {
		item.LatencyMs = time.Since(start).Milliseconds()
		item.Error = "非有效 ZIP 响应"
		return item
	}
	item.LatencyMs = time.Since(start).Milliseconds()
	if item.LatencyMs < 1 {
		item.LatencyMs = 1
	}
	item.OK = true
	return item
}

func (s *SystemUpdateService) ProbeMirrors(ctx context.Context, req MirrorProbeRequest) (*MirrorProbeResult, error) {
	normalized, err := NormalizeUpdateNetworkSettings(UpdateNetworkSettings{
		ProxyUrl:  req.ProxyUrl,
		MirrorUrl: req.MirrorUrl,
	})
	if err != nil {
		return nil, err
	}

	rawCandidates := req.Candidates
	if len(rawCandidates) == 0 {
		rawCandidates = DefaultUpdateMirrors
	}
	if len(rawCandidates) > 20 {
		rawCandidates = rawCandidates[:20]
	}

	var candidates []UpdateMirrorPreset
	seen := make(map[string]bool)
	addCandidate := func(label, rawURL string) error {
		norm, nErr := NormalizeUpdateNetworkSettings(UpdateNetworkSettings{MirrorUrl: rawURL})
		if nErr != nil {
			return nErr
		}
		if seen[norm.MirrorUrl] {
			return nil
		}
		seen[norm.MirrorUrl] = true
		lbl := strings.TrimSpace(label)
		if lbl == "" {
			lbl = mirrorLabel(norm.MirrorUrl)
		}
		candidates = append(candidates, UpdateMirrorPreset{Label: lbl, URL: norm.MirrorUrl})
		return nil
	}

	for _, c := range rawCandidates {
		if err := addCandidate(c.Label, c.URL); err != nil {
			return nil, err
		}
	}
	if normalized.MirrorUrl != "" {
		if err := addCandidate(mirrorLabel(normalized.MirrorUrl), normalized.MirrorUrl); err != nil {
			return nil, err
		}
	}
	if len(candidates) == 0 {
		candidates = append(candidates, DefaultUpdateMirrors...)
	}

	metaCtx, metaCancel := context.WithTimeout(ctx, 18*time.Second)
	defer metaCancel()
	metaClient, err := s.createClient(normalized, 18*time.Second)
	if err != nil {
		return nil, err
	}

	var pkgURL string
	manifest, err := s.loadManifest(metaCtx, metaClient, normalized, 10, true)
	if err == nil && manifest != nil {
		if pkg, ok := manifest.Packages[s.rid()]; ok {
			pkgURL = pkg.URL
		}
	}
	if pkgURL == "" {
		s.mu.Lock()
		if s.manifest != nil {
			if pkg, ok := s.manifest.Packages[s.rid()]; ok {
				pkgURL = pkg.URL
			}
		}
		s.mu.Unlock()
	}
	if pkgURL == "" {
		if err != nil {
			return nil, err
		}
		return nil, BadRequest("暂未找到可测速的应用包。")
	}

	probeClient := s.customClient
	if probeClient == nil {
		tr := &http.Transport{
			TLSHandshakeTimeout:   6 * time.Second,
			ResponseHeaderTimeout: 7 * time.Second,
			DisableKeepAlives:     true,
		}
		if normalized.ProxyUrl != "" {
			pu, pErr := url.Parse(normalized.ProxyUrl)
			if pErr != nil {
				return nil, BadRequest("代理地址无效。")
			}
			tr.Proxy = http.ProxyURL(pu)
		}
		defer tr.CloseIdleConnections()
		probeClient = &http.Client{Transport: tr, Timeout: 8 * time.Second}
	}

	results := make([]MirrorProbeItem, len(candidates))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i, cand := range candidates {
		wg.Add(1)
		go func(idx int, preset UpdateMirrorPreset) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = s.probeSingleMirror(ctx, probeClient, pkgURL, preset)
		}(i, cand)
	}
	wg.Wait()

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].OK != results[j].OK {
			return results[i].OK
		}
		if results[i].OK {
			return results[i].LatencyMs < results[j].LatencyMs
		}
		return false
	})

	out := &MirrorProbeResult{
		TargetPackageURL: pkgURL,
		Results:          results,
	}
	for _, r := range results {
		if r.OK {
			u := r.URL
			out.RecommendedURL = &u
			out.RecommendedLabel = r.Label
			out.FastestMs = r.LatencyMs
			break
		}
	}
	return out, nil
}

func (s *SystemUpdateService) TestNetwork(ctx context.Context, settings UpdateNetworkSettings) error {
	normalized, err := NormalizeUpdateNetworkSettings(settings)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	client, err := s.createClient(normalized, 25*time.Second)
	if err != nil {
		return err
	}
	manifest, err := s.loadManifest(reqCtx, client, normalized, 10, true)
	if err != nil {
		return err
	}
	if manifest == nil {
		return BadRequest("暂未找到可测试的应用包。")
	}
	pkg := manifest.Packages[s.rid()]
	dlURL, err := downloadURL(pkg.URL, normalized)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "NestHub-Updates/2.0")
	req.Header.Set("Range", "bytes=0-63")
	resp, err := client.Do(req)
	if err != nil {
		return BadRequest("连接应用包下载服务失败：" + err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return BadRequest("应用包下载服务返回异常状态码。")
	}
	prefix := make([]byte, 4)
	if _, err := io.ReadFull(resp.Body, prefix); err != nil || prefix[0] != 'P' || prefix[1] != 'K' {
		return BadRequest("加速服务未返回应用 ZIP 文件。")
	}
	return nil
}

func (s *SystemUpdateService) Check(ctx context.Context, force bool) (*SystemUpdateStatus, error) {
	s.mu.Lock()
	if !force && s.cached != nil && time.Since(s.checkedAt) < 30*time.Second {
		cp := *s.cached
		s.mu.Unlock()
		return s.withPersistedStatus(cp), nil
	}
	s.mu.Unlock()

	gen := s.networkGen.Load()
	netSettings, err := s.GetNetworkSettings()
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client, err := s.createClient(netSettings, 30*time.Second)
	if err != nil {
		return nil, err
	}

	manifest, err := s.loadManifest(reqCtx, client, netSettings, 30, true)
	if err != nil {
		return nil, err
	}

	current := s.currentRevision()
	latest := ""
	var pubAt *string
	if manifest != nil {
		latest = manifest.Revision
		pubAt = manifest.PublishedAt
	}
	hasUpdate := len(latest) == 40 && latest != current

	if hasUpdate && isHexLen(current, 40) {
		var cmp struct {
			Status string `json:"status"`
		}
		cmpURL := "https://api.github.com/repos/sunnyfancore/NestHub/compare/" + current + "..." + latest
		_, cErr := s.fetchGitHubAPI(reqCtx, client, cmpURL, netSettings, true, func(body []byte) error {
			var parsed struct {
				Status string `json:"status"`
			}
			if err := json.Unmarshal(body, &parsed); err != nil {
				return err
			}
			if parsed.Status == "" {
				return errors.New("empty compare status")
			}
			cmp = parsed
			return nil
		})
		if cErr == nil && cmp.Status != "" {
			hasUpdate = cmp.Status == "ahead"
		}
	}

	if gen != s.networkGen.Load() {
		return nil, BadRequest("下载网络已变更，请重新检查更新。")
	}

	st := SystemUpdateStatus{
		CurrentRevision: current,
		LatestRevision:  latest,
		PublishedAt:     pubAt,
		HasUpdate:       hasUpdate,
		UpdateEnabled:   s.Enabled(),
		WorkflowUrl:     updateRepository + "/releases",
		DisabledReason:  s.DisabledReason(),
	}

	s.mu.Lock()
	s.manifest = manifest
	s.cached = &st
	s.checkedAt = time.Now()
	s.mu.Unlock()

	return s.withPersistedStatus(st), nil
}

func (s *SystemUpdateService) Apply(ctx context.Context) error {
	if reason := s.DisabledReason(); reason != nil {
		return BadRequest(*reason)
	}

	s.mu.Lock()
	if s.installing || fileExists(filepath.Join(s.Root(), "pending.json")) {
		s.mu.Unlock()
		return BadRequest("已有更新任务正在执行。")
	}
	var cached *SystemUpdateStatus
	var manifest *ReleaseManifest
	if s.cached != nil && s.manifest != nil && time.Since(s.checkedAt) < 10*time.Minute {
		cp := *s.cached
		mCp := *s.manifest
		cached = &cp
		manifest = &mCp
	}
	s.mu.Unlock()

	if cached == nil || manifest == nil {
		var err error
		cached, err = s.Check(ctx, false)
		if err != nil {
			return err
		}
		s.mu.Lock()
		if s.manifest != nil {
			mCp := *s.manifest
			manifest = &mCp
		}
		s.mu.Unlock()
	}

	if !cached.HasUpdate || manifest == nil {
		return BadRequest("没有可用的新应用包。")
	}

	s.mu.Lock()
	if s.installing || fileExists(filepath.Join(s.Root(), "pending.json")) {
		s.mu.Unlock()
		return BadRequest("已有更新任务正在执行。")
	}
	if err := os.MkdirAll(s.Root(), 0o755); err != nil {
		s.mu.Unlock()
		return err
	}
	probe := filepath.Join(s.Root(), ".write-test")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		s.mu.Unlock()
		return err
	}
	_ = os.Remove(probe)

	s.installing = true
	s.mu.Unlock()

	started := time.Now().UTC().Format(time.RFC3339Nano)
	s.report("pulling", "正在下载应用包，网站仍可正常使用。", started, nil, nil)
	go s.install(manifest, started)
	return nil
}

func (s *SystemUpdateService) install(manifest *ReleaseManifest, started string) {
	defer func() {
		s.mu.Lock()
		s.installing = false
		s.mu.Unlock()
	}()

	staging := filepath.Join(s.Root(), "staging-"+strings.ReplaceAll(uuid.NewString(), "-", ""))
	archive := staging + ".zip"
	defer func() {
		_ = os.Remove(archive)
		_ = os.RemoveAll(staging)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	netSettings, err := s.GetNetworkSettings()
	if err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}
	client, err := s.createClient(netSettings, 10*time.Minute)
	if err != nil {
		s.report("failed", "下载失败或超时，请检查网络与下载代理后重试。", started, nil, nil)
		return
	}

	pkg := manifest.Packages[s.rid()]
	if err := ValidateUpdateURL(pkg.URL); err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	candidates := s.candidateMirrors(netSettings.MirrorUrl, true)
	expectedSize := pkg.Size
	downloadedOK := false
	allChecksumOrSizeFailed := true
	anyNetworkFailed := false

	for idx, mirror := range candidates {
		if ctx.Err() != nil {
			anyNetworkFailed = true
			break
		}
		dlURL, err := downloadURL(pkg.URL, UpdateNetworkSettings{MirrorUrl: mirror})
		if err != nil {
			continue
		}
		label := mirrorLabel(mirror)
		if idx > 0 {
			s.report("pulling", fmt.Sprintf("当前通道异常，正在切换 %s 重试下载…", label), started, nil, nil)
		}

		attemptCtx, attemptCancel := attemptContext(ctx, 4*time.Minute, idx < len(candidates)-1)
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, dlURL, nil)
		if err != nil {
			attemptCancel()
			anyNetworkFailed = true
			continue
		}
		req.Header.Set("User-Agent", "NestHub-Updates/2.0")
		resp, err := client.Do(req)
		if err != nil {
			attemptCancel()
			anyNetworkFailed = true
			allChecksumOrSizeFailed = false
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			attemptCancel()
			anyNetworkFailed = true
			allChecksumOrSizeFailed = false
			continue
		}

		outFile, err := os.Create(archive)
		if err != nil {
			resp.Body.Close()
			attemptCancel()
			s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
			return
		}

		hasher := sha256.New()
		buf := make([]byte, 81920)
		var downloaded int64
		var headerBytes [2]byte
		var headerLen int
		lastReport := time.Time{}
		readFailed := false
		invalidPayload := false

		for {
			n, rErr := resp.Body.Read(buf)
			if n > 0 {
				if headerLen < 2 {
					for i := 0; i < n && headerLen < 2; i++ {
						headerBytes[headerLen] = buf[i]
						headerLen++
					}
					if headerLen == 2 && (headerBytes[0] != 'P' || headerBytes[1] != 'K') {
						invalidPayload = true
						break
					}
				}
				downloaded += int64(n)
				if downloaded > expectedSize {
					invalidPayload = true
					break
				}
				if _, wErr := outFile.Write(buf[:n]); wErr != nil {
					outFile.Close()
					resp.Body.Close()
					attemptCancel()
					s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
					return
				}
				_, _ = hasher.Write(buf[:n])
				if time.Since(lastReport) > time.Second {
					dlCopy := downloaded
					totCopy := expectedSize
					s.report("pulling", fmt.Sprintf("正在通过 %s 下载应用包。", label), started, &dlCopy, &totCopy)
					lastReport = time.Now()
				}
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				readFailed = true
				break
			}
		}
		outFile.Close()
		resp.Body.Close()
		attemptCancel()

		if readFailed {
			_ = os.Remove(archive)
			anyNetworkFailed = true
			allChecksumOrSizeFailed = false
			continue
		}
		if invalidPayload || downloaded != expectedSize {
			_ = os.Remove(archive)
			continue
		}

		s.report("replacing", "正在校验应用包。", started, nil, nil)
		actualHash := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actualHash, pkg.SHA256) {
			_ = os.Remove(archive)
			continue
		}
		downloadedOK = true
		break
	}

	if !downloadedOK {
		if allChecksumOrSizeFailed && !anyNetworkFailed {
			s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		} else {
			s.report("failed", "所有下载通道均失败或超时，请运行节点测速或检查网络代理后重试。", started, nil, nil)
		}
		return
	}

	if err := ExtractUpdatePackage(archive, staging); err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	revision := manifest.Revision
	dest := filepath.Join(s.Root(), "releases", revision)
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	_ = os.RemoveAll(dest)
	if err := os.Rename(staging, dest); err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	// Link persistent AppData into release directory
	_ = os.Symlink(filepath.Dir(s.Root()), filepath.Join(dest, "AppData"))
	_ = atomicWriteFile(filepath.Join(dest, "revision"), []byte(revision))

	pendingPayload, _ := json.Marshal(map[string]string{
		"revision":  revision,
		"startedAt": started,
	})
	if err := atomicWriteFile(filepath.Join(s.Root(), "pending.json"), pendingPayload); err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	s.report("checking", "应用包已就绪，正在重启并检查健康状态。", started, nil, nil)
	time.Sleep(1500 * time.Millisecond)
	if s.shutdownFn != nil {
		s.shutdownFn()
	}
}

func ExtractUpdatePackage(archivePath, destination string) error {
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return err
	}
	absDest, err := filepath.Abs(destination)
	if err != nil {
		return err
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return BadGateway("无法打开应用包。")
	}
	defer zr.Close()

	if len(zr.File) > maxArchiveEntries {
		return BadGateway("应用包解压大小超限。")
	}

	var total uint64
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || strings.Contains(name, ":") || (f.Mode()&os.ModeSymlink != 0) {
			return BadGateway("应用包包含不安全的路径。")
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." || part == "AppData" {
				return BadGateway("应用包包含不安全的路径。")
			}
		}
		total += f.UncompressedSize64
		if total > maxExtractedBytes {
			return BadGateway("应用包解压大小超限。")
		}

		targetPath := filepath.Join(absDest, filepath.FromSlash(name))
		cleanTarget, err := filepath.Abs(targetPath)
		if err != nil || (!strings.HasPrefix(cleanTarget, absDest+string(os.PathSeparator)) && cleanTarget != absDest) {
			return BadGateway("应用包路径越界。")
		}

		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if filepath.Base(cleanTarget) == "nesthub-server" {
			mode = 0o755
		}
		out, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		_, cpErr := io.Copy(out, io.LimitReader(rc, maxExtractedBytes))
		rc.Close()
		out.Close()
		if cpErr != nil {
			return cpErr
		}
	}

	for _, req := range []string{"nesthub-server", "wwwroot/index.html"} {
		if !fileExists(filepath.Join(absDest, filepath.FromSlash(req))) {
			return BadGateway("应用包缺少必要文件。")
		}
	}
	return nil
}

func (s *SystemUpdateService) Progress() *SystemUpdateStatus {
	st := SystemUpdateStatus{
		CurrentRevision: s.currentRevision(),
		LatestRevision:  "",
		PublishedAt:     nil,
		HasUpdate:       false,
		UpdateEnabled:   s.Enabled(),
		WorkflowUrl:     updateRepository + "/releases",
		DisabledReason:  s.DisabledReason(),
	}
	return s.withPersistedStatus(st)
}

func (s *SystemUpdateService) report(state, msg, started string, downloaded, total *int64) {
	_ = os.MkdirAll(s.Root(), 0o755)
	payload := map[string]any{
		"state":           state,
		"stage":           state,
		"message":         msg,
		"startedAt":       started,
		"updatedAt":       time.Now().UTC().Format(time.RFC3339Nano),
		"downloadedBytes": downloaded,
		"totalBytes":      total,
	}
	raw, _ := json.Marshal(payload)
	_ = atomicWriteFile(s.statusPath(), raw)
}

func (s *SystemUpdateService) withPersistedStatus(st SystemUpdateStatus) *SystemUpdateStatus {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	st.ServerTime = &now
	raw, err := os.ReadFile(s.statusPath())
	if err != nil {
		return &st
	}
	var persisted struct {
		State           *string `json:"state"`
		Stage           *string `json:"stage"`
		Message         *string `json:"message"`
		StartedAt       *string `json:"startedAt"`
		UpdatedAt       *string `json:"updatedAt"`
		DownloadedBytes *int64  `json:"downloadedBytes"`
		TotalBytes      *int64  `json:"totalBytes"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		return &st
	}
	st.UpdateState = persisted.State
	st.UpdateStage = persisted.Stage
	st.UpdateMessage = persisted.Message
	st.UpdateStartedAt = persisted.StartedAt
	st.UpdateTaskUpdated = persisted.UpdatedAt
	st.DownloadedBytes = persisted.DownloadedBytes
	st.TotalBytes = persisted.TotalBytes
	return &st
}

func atomicWriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isHexLen(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

var _ = errors.New

// The v1 payload uses UTF-8, LF separators and no trailing LF. Version is
// revision, tagName is the release tag, assetName is the decoded URL basename.
// Sign the selected package's original URL (before mirroring), literal SHA256
// and decimal size. No JSON reserialization or case normalization is involved.
func verifyManifest(key string, m ReleaseManifest, tag, rid string) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	bad := BadGateway("更新清单签名验证失败。")
	pub, e := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if e != nil || len(pub) != ed25519.PublicKeySize {
		return bad
	}
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	if e != nil {
		return bad
	}
	p, ok := m.Packages[rid]
	if !ok {
		return bad
	}
	u, e := url.Parse(p.URL)
	if e != nil || strings.ContainsAny(tag+u.Path+p.URL+m.Revision+p.SHA256, "\r\n") {
		return bad
	}
	payload := fmt.Sprintf("nesthub-manifest-v1\n%s\n%s\n%s\n%s\n%s\n%d", m.Revision, tag, path.Base(u.Path), p.URL, p.SHA256, p.Size)
	if !ed25519.Verify(pub, []byte(payload), sig) {
		return bad
	}
	return nil
}
