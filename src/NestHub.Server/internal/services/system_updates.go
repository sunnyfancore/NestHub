package services

import (
	"archive/zip"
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

type SystemUpdateService struct {
	cfg           *config.Config
	customClient  *http.Client
	shutdownFn    func()
	mu            sync.Mutex
	installing    bool
	cached        *SystemUpdateStatus
	checkedAt     time.Time
	manifest      *ReleaseManifest
	networkGen    atomic.Int64
	overrideLinux bool // used in tests if needed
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

func (s *SystemUpdateService) loadManifest(ctx context.Context, client *http.Client, limit int) (*ReleaseManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/sunnyfancore/NestHub/releases?per_page="+itoa(limit), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NestHub-Updates/2.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, ServiceUnavailable("无法连接到 GitHub 版本服务。")
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	resp.Body.Close()
	if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ServiceUnavailable("查询 GitHub 版本失败。")
	}

	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, BadGateway("发布列表无效。")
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
		mReq, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
		if err != nil {
			return nil, err
		}
		mReq.Header.Set("User-Agent", "NestHub-Updates/2.0")
		mResp, err := client.Do(mReq)
		if err != nil {
			return nil, ServiceUnavailable("下载更新清单失败。")
		}
		mBody, mErr := io.ReadAll(io.LimitReader(mResp.Body, 1024*1024))
		mResp.Body.Close()
		if mErr != nil || mResp.StatusCode < 200 || mResp.StatusCode >= 300 {
			return nil, ServiceUnavailable("下载更新清单失败。")
		}
		var manifest ReleaseManifest
		if err := json.Unmarshal(mBody, &manifest); err != nil {
			return nil, BadGateway("更新清单无效。")
		}
		if err := ValidateManifest(&manifest, s.rid()); err != nil {
			return nil, err
		}
		if err := verifyManifest(s.cfg.Updates.ManifestPublicKey, manifest, r.TagName, s.rid()); err != nil {
			return nil, err
		}
		return &manifest, nil
	}
	return nil, nil
}

func (s *SystemUpdateService) TestNetwork(ctx context.Context, settings UpdateNetworkSettings) error {
	normalized, err := NormalizeUpdateNetworkSettings(settings)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	client, err := s.createClient(normalized, 20*time.Second)
	if err != nil {
		return err
	}
	manifest, err := s.loadManifest(reqCtx, client, 10)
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

	manifest, err := s.loadManifest(reqCtx, client, 30)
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
		cmpReq, _ := http.NewRequestWithContext(reqCtx, http.MethodGet,
			"https://api.github.com/repos/sunnyfancore/NestHub/compare/"+current+"..."+latest, nil)
		cmpReq.Header.Set("User-Agent", "NestHub-Updates/2.0")
		if cmpResp, cErr := client.Do(cmpReq); cErr == nil {
			var cmp struct {
				Status string `json:"status"`
			}
			_ = json.NewDecoder(cmpResp.Body).Decode(&cmp)
			cmpResp.Body.Close()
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
	dlURL, err := downloadURL(pkg.URL, netSettings)
	if err != nil {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	req.Header.Set("User-Agent", "NestHub-Updates/2.0")
	resp, err := client.Do(req)
	if err != nil {
		s.report("failed", "下载失败或超时，请检查网络与下载代理后重试。", started, nil, nil)
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		s.report("failed", "下载失败或超时，请检查网络与下载代理后重试。", started, nil, nil)
		return
	}

	outFile, err := os.Create(archive)
	if err != nil {
		resp.Body.Close()
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	hasher := sha256.New()
	buf := make([]byte, 81920)
	var downloaded int64
	lastReport := time.Time{}
	expectedSize := pkg.Size

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > expectedSize {
				outFile.Close()
				resp.Body.Close()
				s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
				return
			}
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				outFile.Close()
				resp.Body.Close()
				s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
				return
			}
			_, _ = hasher.Write(buf[:n])
			if time.Since(lastReport) > time.Second {
				dlCopy := downloaded
				totCopy := expectedSize
				s.report("pulling", "正在下载应用包。", started, &dlCopy, &totCopy)
				lastReport = time.Now()
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			outFile.Close()
			resp.Body.Close()
			s.report("failed", "下载失败或超时，请检查网络与下载代理后重试。", started, nil, nil)
			return
		}
	}
	outFile.Close()
	resp.Body.Close()

	if downloaded != expectedSize {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
		return
	}

	s.report("replacing", "正在校验应用包。", started, nil, nil)
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualHash, pkg.SHA256) {
		s.report("failed", "应用包校验或安装失败，请检查发布包和数据目录权限。", started, nil, nil)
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
