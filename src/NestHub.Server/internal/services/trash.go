package services

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	"nesthub/internal/cache"
	"nesthub/internal/db"
	"strings"
	"time"
)

const retention = 30 * 24 * time.Hour

type TrashSelection struct {
	CategoryIDs, LinkIDs []string
	PurgeAll             bool
	TargetCategoryID     string
}
type trashNode struct {
	parent  string
	deleted *time.Time
}

// folderGraph 在事务内读取租户的完整父子关系，保证父链恢复和子树删除使用同一快照。
func folderGraph(ctx context.Context, tx *sql.Tx, tenant string) (map[string]trashNode, string, error) {
	rows, e := tx.QueryContext(ctx, "SELECT id,COALESCE(parent_id,''),deleted_at FROM folders WHERE tenant_id=? ORDER BY sort_order DESC,name,id", tenant)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	nodes := map[string]trashNode{}
	first := ""
	for rows.Next() {
		var id, parent string
		var raw any
		if e = rows.Scan(&id, &parent, &raw); e != nil {
			return nil, "", e
		}
		nodes[id] = trashNode{parent, db.NullTimePtr(raw)}
		if first == "" && raw == nil {
			first = id
		}
	}
	return nodes, first, rows.Err()
}

// subtree 迭代遍历并去重，兼容旧数据中存在的多级目录或环。
func subtree(nodes map[string]trashNode, roots []string) map[string]bool {
	children := map[string][]string{}
	for id, n := range nodes {
		children[n.parent] = append(children[n.parent], id)
	}
	out := map[string]bool{}
	q := append([]string{}, roots...)
	for len(q) > 0 {
		id := q[0]
		q = q[1:]
		if _, ok := nodes[id]; !ok || out[id] {
			continue
		}
		out[id] = true
		q = append(q, children[id]...)
	}
	return out
}

// trashFolder 同步撤销分享，保留此前单独删除的书签时间。
func trashFolder(ctx context.Context, store *db.Store, c *cache.PortalCache, tenant, id string) error {
	tx, e := store.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	nodes, _, e := folderGraph(ctx, tx, tenant)
	if e != nil {
		return e
	}
	if n, ok := nodes[id]; !ok || n.deleted != nil {
		return NotFound("分类不存在。")
	}
	now := store.TimeArg(time.Now().UTC())
	for fid := range subtree(nodes, []string{id}) {
		for _, q := range []string{"UPDATE folders SET deleted_at=? WHERE deleted_at IS NULL AND tenant_id=? AND id=?", "UPDATE bookmarks SET deleted_at=? WHERE deleted_at IS NULL AND tenant_id=? AND folder_id=?"} {
			if _, e = tx.ExecContext(ctx, q, now, tenant, fid); e != nil {
				return e
			}
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM share_links WHERE tenant_id=? AND category_id=?", tenant, fid); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e == nil {
		c.InvalidateTenant(tenant)
	}
	return e
}

// Trash 列出回收站内容和每项到期时间。
func (s *AdminService) Trash(ctx context.Context, tenant string) (any, error) {
	cats, links := []any{}, []any{}
	rows, e := s.store.Read().QueryContext(ctx, `SELECT f.id,f.name,f.parent_id,f.icon,f.deleted_at,(SELECT COUNT(*) FROM bookmarks b WHERE b.tenant_id=f.tenant_id AND b.folder_id=f.id AND b.deleted_at IS NOT NULL) FROM folders f WHERE f.tenant_id=? AND f.deleted_at IS NOT NULL ORDER BY f.deleted_at DESC`, tenant)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var parent, icon *string
		var raw any
		var n int
		if e = rows.Scan(&id, &name, &parent, &icon, &raw, &n); e != nil {
			return nil, e
		}
		d, _ := db.ParseTime(raw)
		cats = append(cats, map[string]any{"id": id, "name": name, "parentId": parent, "icon": icon, "deletedAt": d, "expiresAt": d.Add(retention), "linkCount": n})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows, e = s.store.Read().QueryContext(ctx, `SELECT b.id,b.folder_id,COALESCE(f.name,''),b.title,b.url,b.icon_url,b.deleted_at FROM bookmarks b LEFT JOIN folders f ON f.tenant_id=b.tenant_id AND f.id=b.folder_id WHERE b.tenant_id=? AND b.deleted_at IS NOT NULL ORDER BY b.deleted_at DESC`, tenant)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, title, url string
		var folder, icon *string
		var raw any
		if e = rows.Scan(&id, &folder, &name, &title, &url, &icon, &raw); e != nil {
			return nil, e
		}
		d, _ := db.ParseTime(raw)
		links = append(links, map[string]any{"id": id, "categoryId": folder, "categoryName": name, "title": title, "url": url, "iconUrl": icon, "deletedAt": d, "expiresAt": d.Add(retention)})
	}
	return map[string]any{"retentionDays": 30, "categories": cats, "links": links}, rows.Err()
}

// ChangeTrash 恢复选中目录树或链接所需的祖先。永久清理仅处理已删除行。
func (s *AdminService) ChangeTrash(ctx context.Context, tenant string, in TrashSelection, purge bool) (any, error) {
	tx, e := s.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	nodes, first, e := folderGraph(ctx, tx, tenant)
	if e != nil {
		return nil, e
	}
	roots := []string{}
	for _, id := range in.CategoryIDs {
		if nodes[id].deleted != nil {
			roots = append(roots, id)
		}
	}
	cats := subtree(nodes, roots)
	if purge && in.PurgeAll {
		for id, n := range nodes {
			if n.deleted != nil {
				cats[id] = true
			}
		}
	}
	selected := map[string]bool{}
	for _, id := range in.LinkIDs {
		selected[id] = true
	}
	rows, e := tx.QueryContext(ctx, "SELECT id,COALESCE(folder_id,''),deleted_at FROM bookmarks WHERE tenant_id=? AND deleted_at IS NOT NULL", tenant)
	if e != nil {
		return nil, e
	}
	links := map[string]string{}
	for rows.Next() {
		var id, f string
		var rawDeleted any
		if e = rows.Scan(&id, &f, &rawDeleted); e != nil {
			rows.Close()
			return nil, e
		}
		if purge {
			if selected[id] || cats[f] || in.PurgeAll {
				links[id] = f
			}
			continue
		}
		if selected[id] {
			links[id] = f
			continue
		}
		if cats[f] {
			linkDeleted := db.NullTimePtr(rawDeleted)
			folderDeleted := nodes[f].deleted
			if linkDeleted != nil && folderDeleted != nil && linkDeleted.UTC().Equal(folderDeleted.UTC()) {
				links[id] = f
			}
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if !purge {
		ancestors := func(id string) {
			for nodes[id].deleted != nil && !cats[id] {
				cats[id] = true
				id = nodes[id].parent
			}
		}
		for id := range cats {
			ancestors(nodes[id].parent)
		}
		for _, f := range links {
			ancestors(f)
		}
	}
	counts := map[string]int64{}
	suffix := "Restored"
	if purge {
		suffix = "Purged"
	}
	var nc, nl int64
	for id := range cats {
		q := "DELETE FROM folders WHERE tenant_id=? AND id=? AND deleted_at IS NOT NULL"
		if !purge {
			q = "UPDATE folders SET deleted_at=NULL WHERE tenant_id=? AND id=? AND deleted_at IS NOT NULL"
			if p := nodes[id].parent; p != "" {
				if _, ok := nodes[p]; !ok {
					q = "UPDATE folders SET deleted_at=NULL,parent_id=NULL,is_private=1 WHERE tenant_id=? AND id=? AND deleted_at IS NOT NULL"
				}
			}
		}
		res, err := tx.ExecContext(ctx, q, tenant, id)
		if err != nil {
			return nil, err
		}
		n, _ := res.RowsAffected()
		nc += n
	}
	_ = first
	orphanFallback := ""
	resolveOrphanFolder := func() (string, error) {
		if orphanFallback != "" {
			return orphanFallback, nil
		}
		if target := strings.TrimSpace(in.TargetCategoryID); target != "" {
			if n, ok := nodes[target]; ok && n.deleted == nil {
				orphanFallback = target
				return orphanFallback, nil
			}
			return "", BadRequest("指定的恢复目标分类不存在。")
		}
		const privateRecoveryName = "回收站恢复（私密）"
		var existingID string
		err := tx.QueryRowContext(ctx, "SELECT id FROM folders WHERE tenant_id=? AND parent_id IS NULL AND name=? AND is_private=1 AND deleted_at IS NULL LIMIT 1", tenant, privateRecoveryName).Scan(&existingID)
		if err == nil && existingID != "" {
			orphanFallback = existingID
			return orphanFallback, nil
		}
		if err != nil && err != sql.ErrNoRows {
			return "", err
		}
		nowArg := s.store.TimeArg(time.Now().UTC())
		newID := uuid.NewString()
		if _, err = tx.ExecContext(ctx, "INSERT INTO folders(id,tenant_id,parent_id,name,is_private,sort_order,created_at,updated_at) VALUES(?,?,NULL,?,1,0,?,?)", newID, tenant, privateRecoveryName, nowArg, nowArg); err != nil {
			return "", err
		}
		orphanFallback = newID
		return orphanFallback, nil
	}
	for id, f := range links {
		var res sql.Result
		if purge {
			res, e = tx.ExecContext(ctx, "DELETE FROM bookmarks WHERE tenant_id=? AND id=? AND deleted_at IS NOT NULL", tenant, id)
		} else {
			if _, ok := nodes[f]; !ok || f == "" {
				f, e = resolveOrphanFolder()
				if e != nil {
					return nil, e
				}
			}
			res, e = tx.ExecContext(ctx, "UPDATE bookmarks SET deleted_at=NULL,folder_id=NULLIF(?,'') WHERE tenant_id=? AND id=? AND deleted_at IS NOT NULL", f, tenant, id)
		}
		if e != nil {
			return nil, e
		}
		n, _ := res.RowsAffected()
		nl += n
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	s.cache.InvalidateTenant(tenant)
	counts["categories"+suffix] = nc
	counts["links"+suffix] = nl
	return counts, nil
}

// ExpireTrash 按租户分批清理到期数据，不在启动瞬间运行。
func (s *AdminService) ExpireTrash(ctx context.Context) error {
	rows, e := s.store.Read().QueryContext(ctx, "SELECT id FROM tenants")
	if e != nil {
		return e
	}
	var tenants []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		tenants = append(tenants, id)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	before := s.store.TimeArg(time.Now().UTC().Add(-retention))
	for _, id := range tenants {
		for _, table := range []string{"bookmarks", "folders"} {
			if _, e = s.store.DB.ExecContext(ctx, "DELETE FROM "+table+" WHERE tenant_id=? AND deleted_at IS NOT NULL AND deleted_at<?", id, before); e != nil {
				return e
			}
		}
	}
	return nil
}
