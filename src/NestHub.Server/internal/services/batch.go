package services

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"time"

	"nesthub/internal/db"
	"nesthub/internal/models"
)

// Preserve path case and functional query parameters when removing trackers.
func normalizedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	u.Host = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	path := strings.TrimRight(u.EscapedPath(), "/")
	u.Path, _ = url.PathUnescape(path)
	u.RawPath = path
	if q, err := url.ParseQuery(u.RawQuery); err == nil {
		for k := range q {
			lower := strings.ToLower(k)
			if strings.HasPrefix(lower, "utm_") || lower == "fbclid" || lower == "gclid" {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
		u.ForceQuery = false
	}
	return u.String()
}

type DuplicateGroup struct {
	NormalizedURL string             `json:"normalizedUrl"`
	Links         []AdminLinkItemDTO `json:"links"`
}

// Duplicates retains the admin list's ordering within each group.
func (s *AdminService) Duplicates(ctx context.Context, tc *models.TenantContext) ([]DuplicateGroup, error) {
	links, err := s.GetLinks(ctx, tc, "", nil)
	if err != nil {
		return nil, err
	}
	groups := map[string][]AdminLinkItemDTO{}
	var keys []string
	for _, l := range links {
		k := normalizedURL(l.Url)
		if len(groups[k]) == 0 {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], l)
	}
	out := []DuplicateGroup{}
	for _, k := range keys {
		if len(groups[k]) > 1 {
			out = append(out, DuplicateGroup{k, groups[k]})
		}
	}
	return out, nil
}

type BatchRequest struct {
	IDs                     []string
	Action, CategoryID, Tag string
}
type MergeRequest struct {
	KeepID    string
	RemoveIDs []string
}

// changeTags keeps the first spelling and handles Chinese comma separators.
func changeTags(existing, add, remove string) (*string, error) {
	seen := map[string]bool{}
	var tags []string
	for _, tag := range strings.FieldsFunc(existing+","+add, func(r rune) bool { return r == ',' || r == '，' }) {
		tag = strings.TrimSpace(tag)
		key := strings.ToLower(tag)
		if tag != "" && !seen[key] && !strings.EqualFold(tag, remove) {
			seen[key] = true
			tags = append(tags, tag)
		}
	}
	value := strings.Join(tags, ",")
	if RuneLen(value) > 255 {
		return nil, BadRequest("合并后标签不能超过 255 个字符。")
	}
	return TrimToNil(&value), nil
}

// Batch applies one operation atomically. A merge locks the retained row first.
func (s *AdminService) Batch(ctx context.Context, tenant string, r BatchRequest, merge *MergeRequest) (int, error) {
	ids := r.IDs
	if merge != nil {
		ids = append([]string{merge.KeepID}, merge.RemoveIDs...)
		r.Action = "delete"
		if len(ids) < 2 {
			return 0, BadRequest("请选择重复链接。")
		}
	}
	if len(ids) == 0 {
		return 0, BadRequest("请选择链接。")
	}
	r.Tag = strings.TrimSpace(r.Tag)
	if (r.Action == "addTag" || r.Action == "removeTag") && (r.Tag == "" || strings.ContainsAny(r.Tag, ",，")) {
		return 0, BadRequest("请输入单个标签。")
	}
	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	lock := ""
	if s.store.Dialect == db.DialectMySQL {
		lock = " FOR UPDATE"
	}
	if r.Action == "move" {
		var folder string
		err = tx.QueryRowContext(ctx, "SELECT id FROM folders WHERE deleted_at IS NULL AND id=? AND tenant_id=?"+lock, r.CategoryID, tenant).Scan(&folder)
		if err == sql.ErrNoRows {
			return 0, BadRequest("分类不存在。")
		}
		if err != nil {
			return 0, err
		}
		r.CategoryID = folder
	}
	seen := map[string]bool{}
	var keep, key string
	var combined *string
	var clicks int64
	now := s.store.TimeArg(time.Now().UTC())
	for i, raw := range ids {
		id, valid := NormalizeUUID(raw)
		if !valid || seen[id] {
			return 0, BadRequest("链接 ID 无效或重复。")
		}
		seen[id] = true
		var tags sql.NullString
		var count int64
		var address string
		err = tx.QueryRowContext(ctx, "SELECT url,tags,click_count FROM bookmarks WHERE deleted_at IS NULL AND id=? AND tenant_id=?"+lock, id, tenant).Scan(&address, &tags, &count)
		if err == sql.ErrNoRows {
			return 0, BadRequest("链接不存在。")
		}
		if err != nil {
			return 0, err
		}
		if merge != nil {
			prev := ""
			if combined != nil {
				prev = *combined
			}
			combined, err = changeTags(prev, tags.String, "")
			if err != nil {
				return 0, err
			}
			if i == 0 {
				keep = id
				key = normalizedURL(address)
				continue
			}
			if normalizedURL(address) != key {
				return 0, BadRequest("只能合并相同网址。")
			}
			clicks += count
		}
		var column string
		var value any
		switch r.Action {
		case "delete":
			_, err = tx.ExecContext(ctx, "UPDATE bookmarks SET deleted_at=? WHERE deleted_at IS NULL AND tenant_id=? AND id=?", now, tenant, id)
		case "move":
			column = "folder_id"
			value = r.CategoryID
		case "pin", "unpin":
			column = "is_pinned"
			value = r.Action == "pin"
		case "addTag", "removeTag":
			column = "tags"
			add, remove := r.Tag, ""
			if r.Action == "removeTag" {
				add, remove = "", r.Tag
			}
			value, err = changeTags(tags.String, add, remove)
		default:
			return 0, BadRequest("批量操作无效。")
		}
		if err != nil {
			return 0, err
		}
		if column != "" {
			_, err = tx.ExecContext(ctx, "UPDATE bookmarks SET "+column+"=?,updated_at=? WHERE deleted_at IS NULL AND tenant_id=? AND id=?", value, now, tenant, id)
			if err != nil {
				return 0, err
			}
		}
	}
	if merge != nil {
		_, err = tx.ExecContext(ctx, "UPDATE bookmarks SET tags=?,click_count=click_count+?,updated_at=? WHERE deleted_at IS NULL AND id=? AND tenant_id=?", combined, clicks, now, keep, tenant)
		if err != nil {
			return 0, err
		}
		ids = ids[1:]
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	s.cache.InvalidateTenant(tenant)
	return len(ids), nil
}
