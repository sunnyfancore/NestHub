package services

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
	"io"
	"nesthub/internal/models"
	"nesthub/internal/security"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func validWebURL(raw string, limit int) bool {
	u, e := url.Parse(raw)
	return e == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && RuneLen(raw) <= limit && !strings.ContainsAny(raw, " \t\r\n\\")
}

// validateOptions 同时校验站点编辑和备份恢复，允许仅由浏览器访问的内网地址。
func validateOptions(o *models.SiteOptions) error {
	switch o.WallpaperMode {
	case "":
		o.WallpaperMode = "none"
	case "none", "custom", "bing":
	default:
		return BadRequest("壁纸模式无效。")
	}
	if o.WallpaperOverlay == nil {
		v := 30
		o.WallpaperOverlay = &v
	}
	if o.WallpaperBlur < 0 || o.WallpaperBlur > 30 || *o.WallpaperOverlay < 0 || *o.WallpaperOverlay > 85 {
		return BadRequest("壁纸参数超出范围。")
	}
	if raw := o.WallpaperURL; raw != "" && !validWebURL(raw, 500) {
		if !strings.HasPrefix(raw, "/uploads/") || path.Clean(raw) != raw || strings.ContainsAny(raw, "%\\?#\r\n") || RuneLen(raw) > 500 {
			return BadRequest("壁纸地址无效。")
		}
	}
	if o.IntranetProbeURL != "" && !validWebURL(o.IntranetProbeURL, 500) {
		return BadRequest("探测地址无效。")
	}
	return nil
}

// UploadWallpaper 根据内容决定文件扩展名，忽略客户端文件名。
func (s *SiteSettingService) UploadWallpaper(r io.Reader) (any, error) {
	b, e := io.ReadAll(io.LimitReader(r, 5<<20+1))
	if e != nil || len(b) > 5<<20 {
		return nil, BadRequest("壁纸不能超过 5 MiB。")
	}
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/gif": "gif"}[http.DetectContentType(b)]
	if ext == "" {
		return nil, BadRequest("壁纸格式无效。")
	}
	if e = os.MkdirAll(s.uploadDir, 0755); e != nil {
		return nil, e
	}
	name := "wallpaper-" + uuid.NewString() + "." + ext
	if e = os.WriteFile(filepath.Join(s.uploadDir, name), b, 0644); e != nil {
		return nil, e
	}
	return map[string]string{"url": "/uploads/" + name}, nil
}

type bingImage struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Copyright string `json:"copyright"`
}
type bingCache struct {
	group   singleflight.Group
	expires time.Time
	image   bingImage
}

var bingClient = security.SafeHTTPClient(10 * time.Second)

// BingWallpaper 在同一个 singleflight 临界区读写缓存，失败不缓存。
func (s *SiteSettingService) BingWallpaper(ctx context.Context) (any, error) {
	returnValue, err, _ := s.bing.group.Do("bing", func() (any, error) {
		if time.Now().Before(s.bing.expires) {
			return s.bing.image, nil
		}
		failure := ServiceUnavailable("必应壁纸暂不可用。")
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://www.bing.com/HPImageArchive.aspx?format=js&idx=0&n=1&mkt=zh-CN", nil)
		resp, e := bingClient.Do(req)
		if e != nil {
			return nil, failure
		}
		defer resp.Body.Close()
		var data struct{ Images []bingImage }
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data) != nil || len(data.Images) == 0 {
			return nil, failure
		}
		img := data.Images[0]
		if !strings.HasPrefix(img.URL, "/") || strings.HasPrefix(img.URL, "//") || !validWebURL("https://www.bing.com"+img.URL, 2048) {
			return nil, failure
		}
		img.URL = "https://www.bing.com" + img.URL
		s.bing.image = img
		s.bing.expires = time.Now().Add(6 * time.Hour)
		return img, nil
	})
	return returnValue, err
}
