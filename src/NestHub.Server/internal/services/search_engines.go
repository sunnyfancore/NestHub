package services

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"nesthub/internal/models"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type CustomSearchEngineDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URLTemplate string `json:"urlTemplate"`
	Icon        string `json:"icon,omitempty"`
}

var engineID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,20}$")

var builtInEngineIDs = map[string]bool{
	"google": true, "baidu": true, "bing": true, "toutiao": true,
	"sogou": true, "so360": true, "zhihu": true, "github": true,
}

func readEngines(st *models.SiteSetting) []CustomSearchEngineDTO {
	var list []CustomSearchEngineDTO
	if st != nil && st.CustomSearchEngines != nil && json.Unmarshal([]byte(*st.CustomSearchEngines), &list) == nil && list != nil {
		return list
	}
	return []CustomSearchEngineDTO{}
}

// Nil means leave the column unchanged, while [] explicitly clears it.
func encodeEngines(list []CustomSearchEngineDTO) (*string, error) {
	if list == nil {
		return nil, nil
	}
	if len(list) > 20 {
		return nil, BadRequest("最多允许 20 个搜索引擎。")
	}
	seen := map[string]bool{}
	for _, e := range list {
		u, err := url.Parse(e.URLTemplate)
		if !engineID.MatchString(e.ID) || builtInEngineIDs[strings.ToLower(e.ID)] || seen[e.ID] || strings.TrimSpace(e.Name) == "" || RuneLen(e.Name) > 32 || RuneLen(e.URLTemplate) > 512 || !strings.Contains(e.URLTemplate, "{q}") || err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, BadRequest("搜索引擎标识、名称或网址模板无效。")
		}
		seen[e.ID] = true
	}
	b, err := json.Marshal(list)
	if len(b) > 65535 {
		return nil, BadRequest("搜索引擎配置过大。")
	}
	v := string(b)
	return &v, err
}

// SaveEngines changes only the custom list, including on an unconfigured site.
func (s *SiteSettingService) SaveEngines(ctx context.Context, id string, list []CustomSearchEngineDTO) error {
	if list == nil {
		return BadRequest("请提供搜索引擎列表。")
	}
	raw, err := encodeEngines(list)
	if err != nil {
		return err
	}
	st, err := loadLatestSiteSetting(ctx, s.store, id)
	if err != nil {
		return err
	}
	now := s.store.TimeArg(time.Now())
	if st == nil {
		var name string
		if err = s.store.DB.QueryRowContext(ctx, "SELECT name FROM tenants WHERE id=?", id).Scan(&name); err != nil {
			return NotFound("租户不存在。")
		}
		_, err = s.store.DB.ExecContext(ctx, "INSERT INTO site_settings(id,tenant_id,title,custom_search_engines,created_at,updated_at) VALUES(?,?,?,?,?,?)", uuid.NewString(), id, name, raw, now, now)
	} else {
		_, err = s.store.DB.ExecContext(ctx, "UPDATE site_settings SET custom_search_engines=?,updated_at=? WHERE id=?", raw, now, st.ID)
	}
	if err == nil {
		s.cache.InvalidateTenant(id)
	}
	return err
}
