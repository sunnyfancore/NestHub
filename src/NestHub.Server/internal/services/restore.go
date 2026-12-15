package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"github.com/google/uuid"
	"nesthub/internal/models"
	"strings"
	"time"
)

type RestoreRequest struct {
	RestoreWidgets bool   `json:"restoreWidgets"`
	ShareStrategy  string `json:"shareStrategy"`
	importShare    bool
	targetCategory string
	SourceTenantID string `json:"sourceTenantId"`
	available      []map[string]any
	Mode           string          `json:"mode"`
	RestoreSite    bool            `json:"restoreSite"`
	Backup         BackupExportDTO `json:"backup"`
}

const unfiled = "00000000-0000-0000-0000-000000000000"

func validAsset(v *string) bool {
	return v == nil || *v == "" || IsSafeShareURL(*v) || strings.HasPrefix(*v, "/uploads/") || strings.HasPrefix(*v, "/api/")
}

// Traverse from roots to reject cycles and missing parents before any deletion.
func orderedCategories(b BackupExportDTO) ([]AdminCategoryItemDTO, error) {
	invalid := BadRequest("备份结构、分类引用或网址无效。")
	if b.Categories == nil || b.Links == nil || b.Site != nil && !validAsset(b.Site.LogoUrl) {
		return nil, invalid
	}
	ids := map[string]bool{}
	children := map[string][]AdminCategoryItemDTO{}
	for _, c := range b.Categories {
		if strings.TrimSpace(c.ID) == "" || c.ID == unfiled || ids[c.ID] || strings.TrimSpace(c.Name) == "" || RuneLen(c.Name) > 80 {
			return nil, invalid
		}
		ids[c.ID] = true
		parent := ""
		if c.ParentID != nil {
			parent = *c.ParentID
		}
		children[parent] = append(children[parent], c)
	}
	ordered := children[""]
	for i := 0; i < len(ordered); i++ {
		ordered = append(ordered, children[ordered[i].ID]...)
	}
	if len(ordered) != len(b.Categories) {
		return nil, invalid
	}
	for _, l := range b.Links {
		if (l.CategoryID != "" && l.CategoryID != unfiled && !ids[l.CategoryID]) || strings.TrimSpace(l.Title) == "" || RuneLen(l.Title) > 120 || RuneLen(l.Url) > 1024 || !IsSafeShareURL(l.Url) || !validAsset(l.IconUrl) || (l.StandbyUrl != nil && *l.StandbyUrl != "" && !IsSafeShareURL(*l.StandbyUrl)) {
			return nil, invalid
		}
	}
	return ordered, nil
}

type folderKey struct{ parent, name string }
type inventory struct {
	folders           map[folderKey]string
	urls              map[string]bool
	categories, links int
}

// Drain each cursor before executing another statement on the transaction.
func (i *inventory) load(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,COALESCE(parent_id,''),name FROM folders WHERE deleted_at IS NULL AND tenant_id=?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k folderKey
		var fid string
		if err = rows.Scan(&fid, &k.parent, &k.name); err != nil {
			rows.Close()
			return err
		}
		i.folders[k] = fid
		i.categories++
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT url FROM bookmarks WHERE deleted_at IS NULL AND tenant_id=?`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return err
		}
		i.urls[normalizedURL(raw)] = true
		i.links++
	}
	return rows.Err()
}

// Restore previews or restores a single tenant using one consistent inventory.
func (s *AdminService) Restore(ctx context.Context, tc *models.TenantContext, req RestoreRequest, preview bool) (any, error) {
	b := req.Backup
	if b.Site != nil {
		if e := validateOptions(&b.Site.SiteOptions); e != nil {
			return nil, e
		}
	}
	cats, err := orderedCategories(b)
	if err != nil {
		return nil, err
	}
	if !preview && req.Mode != "merge" && req.Mode != "replace" {
		return nil, BadRequest("恢复模式无效。")
	}
	pool := s.store.DB
	if preview {
		pool = s.store.Read()
	}
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id := tc.TenantID
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM tenants WHERE id=?", id).Scan(&exists); err == sql.ErrNoRows {
		return nil, NotFound("租户不存在。")
	} else if err != nil {
		return nil, err
	}
	var old map[string]folderKey
	revoked, rebound := 0, 0
	inv := inventory{folders: map[folderKey]string{}, urls: map[string]bool{}}
	if preview || req.Mode == "merge" {
		if err = inv.load(ctx, tx, id); err != nil {
			return nil, err
		}
	} else {
		switch req.ShareStrategy {
		case "", "revoke":
			res, e := tx.ExecContext(ctx, "DELETE FROM share_links WHERE tenant_id=?", id)
			if e != nil {
				return nil, e
			}
			n, e := res.RowsAffected()
			if e != nil {
				return nil, e
			}
			revoked = int(n)
		case "rebind":
			// Never rebind existing tenant shares to categories imported from another tenant's backup.
			if req.SourceTenantID != "" && req.SourceTenantID != id {
				res, e := tx.ExecContext(ctx, "DELETE FROM share_links WHERE tenant_id=?", id)
				if e != nil {
					return nil, e
				}
				n, e := res.RowsAffected()
				if e != nil {
					return nil, e
				}
				revoked = int(n)
			} else {
				old, err = sharePaths(ctx, tx, id)
				if err != nil {
					return nil, err
				}
			}
		default:
			return nil, BadRequest("分享策略无效。")
		}
		for _, query := range []string{"DELETE FROM bookmarks WHERE deleted_at IS NULL AND tenant_id=?", "DELETE FROM folders WHERE deleted_at IS NULL AND tenant_id=?"} {
			if _, err = tx.ExecContext(ctx, query, id); err != nil {
				return nil, err
			}
		}
	}
	if preview {
		duplicates := 0
		for _, l := range b.Links {
			k := normalizedURL(l.Url)
			if inv.urls[k] {
				duplicates++
			}
			inv.urls[k] = true
		}
		warnings := []string{}
		if duplicates > 0 {
			warnings = append(warnings, "合并时将跳过重复链接。")
		}
		var active, todos int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM share_links WHERE tenant_id=? AND (expire_at IS NULL OR expire_at>?) AND (max_views IS NULL OR view_count<max_views)", id, s.store.TimeArg(time.Now())).Scan(&active); err != nil {
			return nil, err
		}
		if b.Widgets != nil {
			todos = len(b.Widgets.Todos)
		}
		result := map[string]any{"hasWidgets": b.Widgets != nil, "widgetsTodoCount": todos, "affectedSharesCount": active, "excludedNotes": []string{"API 密钥、通行密钥和两步验证不随备份迁移，跨账号恢复需重新配置。"}, "categoriesCount": len(cats), "linksCount": len(b.Links), "hasSite": b.Site != nil, "existingCategories": inv.categories, "existingLinks": inv.links, "duplicateLinks": duplicates, "warnings": warnings}
		if req.available != nil {
			result["isMultiTenant"] = true
			result["selectedTenantId"] = req.SourceTenantID
			result["availableTenants"] = req.available
		}
		return result, nil
	}
	now := s.store.TimeArg(time.Now().UTC())
	ids := map[string]string{}
	paths := map[folderKey]string{}
	names := map[string]string{}
	created, skipped := 0, 0
	if req.targetCategory != "" {
		var found int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM folders WHERE deleted_at IS NULL AND tenant_id=? AND id=?", id, req.targetCategory).Scan(&found)
		if err == sql.ErrNoRows {
			return nil, BadRequest("目标分类无效。")
		}
		if err != nil {
			return nil, err
		}
	}
	for _, c := range cats {
		if req.targetCategory != "" {
			ids[c.ID] = req.targetCategory
			continue
		}
		parent := ""
		if c.ParentID != nil {
			parent = ids[*c.ParentID]
		}
		key := folderKey{parent, c.Name}
		if fid := inv.folders[key]; fid != "" && req.Mode == "merge" {
			if c.IsPrivate {
				if _, err = tx.ExecContext(ctx, "UPDATE folders SET is_private=1 WHERE tenant_id=? AND id=? AND deleted_at IS NULL", id, fid); err != nil {
					return nil, err
				}
			}
			ids[c.ID] = fid
			continue
		}
		fid := uuid.NewString()
		_, err = tx.ExecContext(ctx, `INSERT INTO folders(id,tenant_id,parent_id,name,description,icon,is_private,sort_order,created_at,updated_at)
 VALUES(?,?,NULLIF(?,''),?,?,?,?,?,?,?)`, fid, id, parent, c.Name, c.Description, c.Icon, c.IsPrivate, c.SortOrder, now, now)
		if err != nil {
			return nil, err
		}
		ids[c.ID] = fid
		inv.folders[key] = fid
		names[fid] = c.Name
		path := folderKey{names[parent], c.Name}
		if _, exists := paths[path]; exists {
			paths[path] = ""
		} else {
			paths[path] = fid
		}
		created++
	}
	for share, path := range old {
		if fid := paths[path]; fid != "" {
			_, err = tx.ExecContext(ctx, "UPDATE share_links SET category_id=?,updated_at=? WHERE tenant_id=? AND id=?", fid, now, id, share)
			rebound++
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM share_links WHERE tenant_id=? AND id=?", id, share)
			revoked++
		}
		if err != nil {
			return nil, err
		}
	}
	widgets := req.Mode == "replace" && req.RestoreWidgets && b.Widgets != nil
	if widgets {
		err = (&PortalService{store: s.store}).writeWidgets(ctx, tx, id, &Widgets{NoteContent: b.Widgets.NoteContent, Todos: b.Widgets.Todos})
		if err != nil {
			return nil, err
		}
	}
	for _, l := range b.Links {
		k := normalizedURL(l.Url)
		if req.Mode == "merge" && inv.urls[k] {
			skipped++
			continue
		}
		inv.urls[k] = true
		_, err = tx.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,standby_url,description,tags,icon_url,font_icon,monitor_enabled,last_latency_ms,is_pinned,sort_order,click_count,check_status,last_checked_at,last_visited_at,created_at,updated_at)
 VALUES(?,?,NULLIF(?,''),?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), id, ids[l.CategoryID], l.Title, strings.TrimSpace(l.Url), l.StandbyUrl, l.Description, l.Tags, l.IconUrl, l.FontIcon, l.MonitorEnabled, l.LastLatencyMs, l.IsPinned, l.SortOrder, l.ClickCount, l.CheckStatus, s.store.NullableTimeArg(l.LastCheckedAt), s.store.NullableTimeArg(l.LastVisitedAt), now, now)
		if err != nil {
			return nil, err
		}
	}
	updated := req.RestoreSite && b.Site != nil
	if updated {
		if err = restoreSite(ctx, tx, id, b.Site, now); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(id)
	if req.importShare {
		RecordAudit(ctx, s.store, id, tc.Email, "share_import", "")
		return map[string]int{"categoriesCreated": created, "linksCreated": len(b.Links) - skipped, "linksSkipped": skipped}, nil
	}
	RecordAudit(ctx, s.store, id, tc.Email, "json_restore", req.Mode)
	return map[string]any{"categoriesCreated": created, "linksCreated": len(b.Links) - skipped, "linksSkipped": skipped, "siteUpdated": updated, "widgetsRestored": widgets, "sharesRevoked": revoked, "sharesRebound": rebound}, nil
}

func restoreSite(ctx context.Context, tx *sql.Tx, id string, v *BackupSiteDTO, now any) error {
	var sid string
	err := tx.QueryRowContext(ctx, `SELECT id FROM site_settings WHERE tenant_id=? ORDER BY updated_at DESC,created_at DESC LIMIT 1`, id).Scan(&sid)
	if err == sql.ErrNoRows {
		sid = uuid.NewString()
		_, err = tx.ExecContext(ctx, `INSERT INTO site_settings(id,tenant_id,title,created_at,updated_at) VALUES(?,?,'NestHub',?,?)`, sid, id, now, now)
	}
	if err != nil {
		return err
	}
	engines, err := encodeEngines(v.CustomSearchEngines)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE site_settings SET wallpaper_mode=?,wallpaper_url=?,wallpaper_blur=?,wallpaper_overlay=?,intranet_probe_url=?,intranet_auto_switch=?,allow_submissions=?,custom_search_engines=COALESCE(?,custom_search_engines),title=COALESCE(?,title),subtitle=?,description=?,logo_text=?,logo_url=?,search_placeholder=?,footer_text=?,theme_name=?,mobile_theme_name=?,default_search_engine=?,logo_mode=?,show_bottom_dock=?,updated_at=? WHERE id=? AND tenant_id=?`, v.WallpaperMode, v.WallpaperURL, v.WallpaperBlur, v.WallpaperOverlay, v.IntranetProbeURL, v.IntranetAutoSwitch, v.AllowSubmissions, engines, v.Title, v.Subtitle, v.Description, v.LogoText, v.LogoUrl, v.SearchPlaceholder, v.FooterText, v.ThemeName, v.MobileThemeName, v.DefaultSearchEngine, v.LogoMode, v.ShowBottomDock, now, sid, id)
	return err
}

// DecodeRestore accepts direct preview data or a request envelope. Stream object
// keys in export order so a fallback selection matches the first entry.
func DecodeRestore(raw json.RawMessage, current, source string, preview bool) (RestoreRequest, error) {
	var req RestoreRequest
	bad := BadRequest("备份或来源租户无效。")
	var envelope struct {
		Mode, SourceTenantID string
		RestoreWidgets       bool
		ShareStrategy        string
		RestoreSite          bool
		Backup               json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return req, bad
	}
	if envelope.Backup != nil {
		raw = envelope.Backup
	} else if !preview {
		return req, bad
	}
	req.RestoreWidgets = envelope.RestoreWidgets
	req.ShareStrategy = envelope.ShareStrategy
	req.Mode = envelope.Mode
	req.RestoreSite = envelope.RestoreSite
	if source == "" {
		source = envelope.SourceTenantID
	}
	var pack struct{ Tenants json.RawMessage }
	if json.Unmarshal(raw, &pack) != nil {
		return req, bad
	}
	if pack.Tenants == nil {
		if json.Unmarshal(raw, &req.Backup) != nil {
			return req, bad
		}
		if req.Backup.TenantID != "" {
			if source != "" && source != req.Backup.TenantID {
				return req, BadRequest("备份来源租户与请求参数不一致。")
			}
			req.SourceTenantID = req.Backup.TenantID
		} else {
			req.SourceTenantID = source
		}
		return req, nil
	}
	dec := json.NewDecoder(bytes.NewReader(pack.Tenants))
	start, err := dec.Token()
	if err != nil || (start != json.Delim('{') && start != json.Delim('[')) {
		return req, bad
	}
	seen := map[string]bool{}
	for dec.More() {
		var item struct {
			TenantName string
			Backup     *BackupExportDTO
			BackupExportDTO
		}
		var key string
		if start == json.Delim('{') {
			k, e := dec.Token()
			if e != nil {
				return req, bad
			}
			key, _ = k.(string)
		}
		if dec.Decode(&item) != nil {
			return req, bad
		}
		id := item.TenantID
		if start == json.Delim('{') {
			id = key
		}
		if id == "" || seen[id] {
			return req, bad
		}
		seen[id] = true
		b := item.BackupExportDTO
		if item.Backup != nil {
			b = *item.Backup
		}
		name := item.TenantName
		if name == "" && b.Site != nil && b.Site.Title != nil {
			name = *b.Site.Title
		}
		if name == "" {
			name = id
		}
		req.available = append(req.available, map[string]any{"tenantId": id, "tenantName": name, "categoriesCount": len(b.Categories), "linksCount": len(b.Links)})
		if id == source || source == "" && (req.SourceTenantID == "" || id == current) {
			req.SourceTenantID = id
			req.Backup = b
		}
	}
	if req.SourceTenantID == "" {
		return req, bad
	}
	return req, nil
}

// Snapshot actual names before deleting folders. Orphan shares cannot match.
func sharePaths(ctx context.Context, tx *sql.Tx, id string) (map[string]folderKey, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.id,COALESCE(p.name,''),COALESCE(f.name,'') FROM share_links s
 LEFT JOIN folders f ON f.deleted_at IS NULL AND f.id=s.category_id AND f.tenant_id=s.tenant_id
 LEFT JOIN folders p ON p.deleted_at IS NULL AND p.id=f.parent_id AND p.tenant_id=s.tenant_id WHERE s.tenant_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]folderKey{}
	for rows.Next() {
		var key folderKey
		var sid string
		if err = rows.Scan(&sid, &key.parent, &key.name); err != nil {
			return nil, err
		}
		out[sid] = key
	}
	return out, rows.Err()
}
