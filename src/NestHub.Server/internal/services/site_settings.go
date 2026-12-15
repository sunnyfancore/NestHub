package services

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

var ValidThemes = map[string]struct{}{
	"default2":  {},
	"ocean":     {},
	"neon":      {},
	"paper":     {},
	"lime":      {},
	"blackgold": {},
	"liquid":    {},
	"directory": {},
	"workspace": {},
	"launchpad": {},
	"sakura":    {},
	"sunset":    {},
}

var allowedLogoContentTypes = map[string]struct{}{
	"image/png":                {},
	"image/jpeg":               {},
	"image/gif":                {},
	"image/svg+xml":            {},
	"image/webp":               {},
	"image/x-icon":             {},
	"image/vnd.microsoft.icon": {},
}

var allowedLogoExts = map[string]string{
	".png":  "png",
	".jpg":  "jpeg",
	".jpeg": "jpeg",
	".gif":  "gif",
	".webp": "webp",
	".ico":  "ico",
	".svg":  "svg",
}

var unsafeSvgPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)<\s*script`),
	regexp.MustCompile(`(?i)\bon\w+\s*=`),
	regexp.MustCompile(`(?i)javascript\s*:`),
	regexp.MustCompile(`(?i)<\s*foreignObject`),
	regexp.MustCompile(`(?i)<\s*iframe`),
	regexp.MustCompile(`(?i)<\s*object`),
	regexp.MustCompile(`(?i)<\s*embed`),
	regexp.MustCompile(`(?i)xlink:href\s*=\s*["']\s*javascript:`),
	regexp.MustCompile(`(?i)<!\s*ENTITY`),
}

type SaveSiteSettingsRequest struct {
	models.SiteOptions
	CustomSearchEngines []CustomSearchEngineDTO `json:"customSearchEngines"`
	Title               string                  `json:"title"`
	Subtitle            *string                 `json:"subtitle"`
	Description         *string                 `json:"description"`
	LogoText            *string                 `json:"logoText"`
	LogoUrl             *string                 `json:"logoUrl"`
	SearchPlaceholder   *string                 `json:"searchPlaceholder"`
	FooterText          *string                 `json:"footerText"`
	ThemeName           *string                 `json:"themeName"`
	MobileThemeName     *string                 `json:"mobileThemeName"`
	LogoMode            *string                 `json:"logoMode"`
	ShowBottomDock      *bool                   `json:"showBottomDock"`
}

type SiteSettingService struct {
	bing      bingCache
	store     *db.Store
	cache     *cache.PortalCache
	uploadDir string
}

func NewSiteSettingService(store *db.Store, portalCache *cache.PortalCache, uploadDir string) *SiteSettingService {
	if strings.TrimSpace(uploadDir) == "" {
		uploadDir = filepath.Join("AppData", "uploads")
	}
	return &SiteSettingService{store: store, cache: portalCache, uploadDir: uploadDir}
}

func (s *SiteSettingService) Get(ctx context.Context, tc *models.TenantContext) (*PortalSiteDTO, error) {
	var tenantName string
	err := s.store.DB.QueryRowContext(ctx, `SELECT name FROM tenants WHERE id = ? LIMIT 1`, tc.TenantID).Scan(&tenantName)
	if err == sql.ErrNoRows {
		return nil, NotFound("租户不存在。")
	}
	if err != nil {
		return nil, err
	}
	setting, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	dto := mapSiteSetting(setting, tenantName)
	return &dto, nil
}

func (s *SiteSettingService) Update(ctx context.Context, req SaveSiteSettingsRequest, tc *models.TenantContext) (*PortalSiteDTO, error) {
	if err := validateOptions(&req.SiteOptions); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || RuneLen(title) > 120 {
		return nil, BadRequest("站点标题长度需为 1 到 120 个字符。")
	}
	if req.Subtitle != nil && RuneLen(*req.Subtitle) > 255 {
		return nil, BadRequest("副标题不能超过 255 个字符。")
	}
	if req.Description != nil && RuneLen(*req.Description) > 500 {
		return nil, BadRequest("站点简介不能超过 500 个字符。")
	}
	if req.LogoText != nil && RuneLen(*req.LogoText) > 32 {
		return nil, BadRequest("Logo 文字不能超过 32 个字符。")
	}
	if req.LogoUrl != nil && RuneLen(*req.LogoUrl) > 500 {
		return nil, BadRequest("Logo 地址不能超过 500 个字符。")
	}
	if req.SearchPlaceholder != nil && RuneLen(*req.SearchPlaceholder) > 120 {
		return nil, BadRequest("搜索框提示语不能超过 120 个字符。")
	}
	if req.FooterText != nil && RuneLen(*req.FooterText) > 255 {
		return nil, BadRequest("页脚文字不能超过 255 个字符。")
	}
	if req.ThemeName != nil && RuneLen(*req.ThemeName) > 40 {
		return nil, BadRequest("主题名称不能超过 40 个字符。")
	}
	if req.MobileThemeName != nil && RuneLen(*req.MobileThemeName) > 40 {
		return nil, BadRequest("移动端主题名称不能超过 40 个字符。")
	}
	if req.LogoMode != nil && RuneLen(*req.LogoMode) > 20 {
		return nil, BadRequest("Logo 模式不能超过 20 个字符。")
	}

	var tenantName string
	err := s.store.DB.QueryRowContext(ctx, `SELECT name FROM tenants WHERE id = ? LIMIT 1`, tc.TenantID).Scan(&tenantName)
	if err == sql.ErrNoRows {
		return nil, NotFound("租户不存在。")
	}
	if err != nil {
		return nil, err
	}

	existing, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	showDock := true
	if req.ShowBottomDock != nil {
		showDock = *req.ShowBottomDock
	}

	engines, err := encodeEngines(req.CustomSearchEngines)
	if err != nil {
		return nil, err
	}
	subtitle := trimOpt(req.Subtitle)
	desc := trimOpt(req.Description)
	logoText := trimOpt(req.LogoText)
	logoURL := TrimToNil(req.LogoUrl)
	searchPh := trimOpt(req.SearchPlaceholder)
	footer := trimOpt(req.FooterText)
	theme := TrimToNil(req.ThemeName)
	mobTheme := TrimToNil(req.MobileThemeName)
	logoMode := TrimToNil(req.LogoMode)

	if existing == nil {
		id := uuid.NewString()
		if _, err := s.store.DB.ExecContext(ctx,
			`INSERT INTO site_settings (wallpaper_mode,wallpaper_url,wallpaper_blur,wallpaper_overlay,intranet_probe_url,intranet_auto_switch,allow_submissions,id, tenant_id, custom_search_engines, title, subtitle, description, logo_text, logo_url, search_placeholder, footer_text, theme_name, mobile_theme_name, logo_mode, show_bottom_dock, created_at, updated_at)
			 VALUES (?,?,?,?,?,?,?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.WallpaperMode, req.WallpaperURL, req.WallpaperBlur, req.WallpaperOverlay, req.IntranetProbeURL, req.IntranetAutoSwitch, req.AllowSubmissions, id, tc.TenantID, engines, title, subtitle, desc, logoText, logoURL, searchPh, footer, theme, mobTheme, logoMode, boolToInt(showDock), s.store.TimeArg(now), s.store.TimeArg(now),
		); err != nil {
			return nil, err
		}
	} else {
		if _, err := s.store.DB.ExecContext(ctx,
			`UPDATE site_settings
			 SET wallpaper_mode=?,wallpaper_url=?,wallpaper_blur=?,wallpaper_overlay=?,intranet_probe_url=?,intranet_auto_switch=?,allow_submissions=?,custom_search_engines=COALESCE(?,custom_search_engines), title = ?, subtitle = ?, description = ?, logo_text = ?, logo_url = ?, search_placeholder = ?, footer_text = ?, theme_name = ?, mobile_theme_name = ?, logo_mode = ?, show_bottom_dock = ?, updated_at = ?
			 WHERE id = ? AND tenant_id=?`,
			req.WallpaperMode, req.WallpaperURL, req.WallpaperBlur, req.WallpaperOverlay, req.IntranetProbeURL, req.IntranetAutoSwitch, req.AllowSubmissions, engines, title, subtitle, desc, logoText, logoURL, searchPh, footer, theme, mobTheme, logoMode, boolToInt(showDock), s.store.TimeArg(now), existing.ID, tc.TenantID,
		); err != nil {
			return nil, err
		}
	}

	s.cache.InvalidateTenant(tc.TenantID)
	updated, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	dto := mapSiteSetting(updated, tenantName)
	return &dto, nil
}

func (s *SiteSettingService) UpdateSearchEngine(ctx context.Context, searchEngine string, tc *models.TenantContext) (string, error) {
	trimmed := strings.TrimSpace(searchEngine)
	if trimmed == "" || RuneLen(trimmed) > 20 {
		return "", BadRequest("搜索引擎标识长度需为 1 到 20 个字符。")
	}

	var tenantName string
	err := s.store.DB.QueryRowContext(ctx, `SELECT name FROM tenants WHERE id = ? LIMIT 1`, tc.TenantID).Scan(&tenantName)
	if err == sql.ErrNoRows {
		return "", NotFound("租户不存在。")
	}
	if err != nil {
		return "", err
	}

	existing, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()

	if existing == nil {
		_, err = s.store.DB.ExecContext(ctx,
			`INSERT INTO site_settings (id, tenant_id, title, default_search_engine, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), tc.TenantID, tenantName, trimmed, s.store.TimeArg(now), s.store.TimeArg(now),
		)
	} else {
		_, err = s.store.DB.ExecContext(ctx,
			`UPDATE site_settings SET default_search_engine = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
			trimmed, s.store.TimeArg(now), existing.ID, tc.TenantID,
		)
	}
	if err != nil {
		return "", err
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return trimmed, nil
}

func (s *SiteSettingService) UpdateTheme(ctx context.Context, themeName string, tc *models.TenantContext) error {
	trimmed := strings.TrimSpace(themeName)
	if _, ok := ValidThemes[trimmed]; !ok {
		return BadRequest("请选择有效的主题。")
	}

	existing, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()

	if existing == nil {
		title := tc.TenantName
		if title == "" {
			title = "NestHub"
		}
		_, err = s.store.DB.ExecContext(ctx,
			`INSERT INTO site_settings (id, tenant_id, title, theme_name, mobile_theme_name, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), tc.TenantID, title, trimmed, trimmed, s.store.TimeArg(now), s.store.TimeArg(now),
		)
	} else {
		_, err = s.store.DB.ExecContext(ctx,
			`UPDATE site_settings SET theme_name = ?, mobile_theme_name = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
			trimmed, trimmed, s.store.TimeArg(now), existing.ID, tc.TenantID,
		)
	}
	if err != nil {
		return err
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *SiteSettingService) UpdateLogoURL(ctx context.Context, logoURL string, tc *models.TenantContext) error {
	existing, err := loadLatestSiteSetting(ctx, s.store, tc.TenantID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()

	if existing == nil {
		title := tc.TenantName
		if title == "" {
			title = "NestHub"
		}
		_, err = s.store.DB.ExecContext(ctx,
			`INSERT INTO site_settings (id, tenant_id, title, logo_url, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), tc.TenantID, title, logoURL, s.store.TimeArg(now), s.store.TimeArg(now),
		)
	} else {
		_, err = s.store.DB.ExecContext(ctx,
			`UPDATE site_settings SET logo_url = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
			logoURL, s.store.TimeArg(now), existing.ID, tc.TenantID,
		)
	}
	if err != nil {
		return err
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return nil
}

func (s *SiteSettingService) UploadLogo(ctx context.Context, fileName, contentType string, data []byte, tc *models.TenantContext) (string, error) {
	if len(data) == 0 {
		return "", BadRequest("请选择图片文件。")
	}
	if len(data) > 5_000_000 {
		return "", BadRequest("图片大小不能超过 5 MB。")
	}

	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if _, ok := allowedLogoContentTypes[ct]; !ok {
		return "", BadRequest("仅支持 PNG、JPG、GIF、SVG、WebP、ICO 格式。")
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	expectedFmt, ok := allowedLogoExts[ext]
	if !ok {
		return "", BadRequest("仅支持 PNG、JPG、GIF、SVG、WebP、ICO 格式。")
	}

	detected := DetectImageFormat(data)
	if detected == "" && expectedFmt == "svg" {
		detected = "svg"
	}
	if detected == "" || detected != expectedFmt {
		return "", BadRequest("文件内容与图片格式不符。")
	}
	if detected == "svg" && !IsSafeSVG(data) {
		return "", BadRequest("SVG 文件包含脚本或不安全内容。")
	}

	logosDir := filepath.Join(s.uploadDir, "logos")
	if err := os.MkdirAll(logosDir, 0o755); err != nil {
		return "", err
	}

	uidHex := strings.ReplaceAll(uuid.NewString(), "-", "")
	outName := tc.TenantID + "." + uidHex + ext
	outPath := filepath.Join(logosDir, outName)
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}

	logoURL := "/uploads/logos/" + outName
	if err := s.UpdateLogoURL(ctx, logoURL, tc); err != nil {
		_ = os.Remove(outPath)
		return "", err
	}

	// Clean up older logos for this tenant
	prefix := tc.TenantID + "."
	if entries, err := os.ReadDir(logosDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasPrefix(ent.Name(), prefix) && ent.Name() != outName {
				_ = os.Remove(filepath.Join(logosDir, ent.Name()))
			}
		}
	}

	return logoURL, nil
}

func DetectImageFormat(data []byte) string {
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "png"
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "jpeg"
	}
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return "gif"
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "webp"
	}
	if len(data) >= 4 && data[0] == 0x00 && data[1] == 0x00 && data[2] == 0x01 && data[3] == 0x00 {
		return "ico"
	}
	return ""
}

func IsSafeSVG(data []byte) bool {
	// Strip UTF-8 BOM if present
	clean := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(clean) {
		return false
	}
	text := string(clean)
	if strings.ContainsRune(text, '\x00') {
		return false
	}
	if !strings.Contains(strings.ToLower(text), "<svg") {
		return false
	}
	for _, re := range unsafeSvgPatterns {
		if re.MatchString(text) {
			return false
		}
	}
	return true
}

func trimOpt(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}
