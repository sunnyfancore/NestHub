package services

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/security"
	"strings"
	"time"
)

type LinkInput struct {
	Title, URL, Description, Tags, IconURL string
	CategoryID, LinkID                     string
}
type BatchCreateInput struct {
	CategoryID, NewCategoryName string
	Links                       []LinkInput
}
type SubmissionInput struct {
	LinkInput
	SuggestedCategory, SubmitterName, TenantID string
}
type ApprovalInput struct {
	CategoryID                    string
	Title, URL, Description, Tags *string
}
type LinkSubmissionDTO struct {
	ID                string     `json:"id"`
	Title             string     `json:"title"`
	URL               string     `json:"url"`
	Description       string     `json:"description"`
	SuggestedCategory string     `json:"suggestedCategory"`
	SubmitterName     string     `json:"submitterName"`
	Status            string     `json:"status"`
	ReviewedAt        *time.Time `json:"reviewedAt"`
	CreatedAt         time.Time  `json:"createdAt"`
}

func (l *LinkInput) validate() error {
	l.Title = strings.TrimSpace(l.Title)
	l.URL = strings.TrimSpace(l.URL)
	if l.Title == "" || RuneLen(l.Title) > 120 || !validWebURL(l.URL, 1024) || RuneLen(l.Description) > 500 || RuneLen(l.Tags) > 255 || RuneLen(l.IconURL) > 1024 {
		return BadRequest("链接标题、网址或字段长度无效。")
	}
	return nil
}

// tenantWrite 锁定租户后再检查配额、重复项和审核状态。
func (s *AdminService) tenantWrite(ctx context.Context, tenant string) (*sql.Tx, error) {
	tx, e := s.store.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	q := "SELECT id FROM tenants WHERE id=? AND is_active=1"
	if s.store.Dialect == db.DialectMySQL {
		q += " FOR UPDATE"
	}
	var id string
	if e = tx.QueryRowContext(ctx, q, tenant).Scan(&id); e != nil {
		tx.Rollback()
		if e == sql.ErrNoRows {
			return nil, NotFound("站点不可用。")
		}
		return nil, e
	}
	return tx, nil
}
func insertLink(ctx context.Context, tx *sql.Tx, tenant, category string, l LinkInput, now any) (string, error) {
	id := uuid.NewString()
	_, e := tx.ExecContext(ctx, `INSERT INTO bookmarks(id,tenant_id,folder_id,title,url,description,tags,icon_url,is_pinned,sort_order,click_count,check_status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,NULLIF(?,''),0,0,0,0,?,?)`, id, tenant, category, l.Title, l.URL, l.Description, l.Tags, l.IconURL, now, now)
	return id, e
}

// BatchCreate 复用根分类，并在同一事务中去除已有和批内重复网址。
func (s *AdminService) BatchCreate(ctx context.Context, tenant string, in BatchCreateInput) (any, error) {
	if len(in.Links) == 0 || len(in.Links) > 100 {
		return nil, BadRequest("每次可创建 1 到 100 条链接。")
	}
	tx, e := s.tenantWrite(ctx, tenant)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	inv := inventory{folders: map[folderKey]string{}, urls: map[string]bool{}}
	if e = inv.load(ctx, tx, tenant); e != nil {
		return nil, e
	}
	now := s.store.TimeArg(time.Now())
	id, name := in.CategoryID, strings.TrimSpace(in.NewCategoryName)
	if id != "" {
		if e = tx.QueryRowContext(ctx, "SELECT name FROM folders WHERE tenant_id=? AND id=? AND deleted_at IS NULL", tenant, id).Scan(&name); e != nil {
			return nil, BadRequest("分类不存在。")
		}
	} else {
		if name == "" || RuneLen(name) > 80 {
			return nil, BadRequest("请指定分类。")
		}
		id = inv.folders[folderKey{"", name}]
		if id == "" {
			id = uuid.NewString()
			if _, e = tx.ExecContext(ctx, "INSERT INTO folders(id,tenant_id,name,sort_order,created_at,updated_at) VALUES(?,?,?,0,?,?)", id, tenant, name, now, now); e != nil {
				return nil, e
			}
		}
	}
	created := 0
	for _, l := range in.Links {
		if e = l.validate(); e != nil {
			return nil, e
		}
		key := normalizedURL(l.URL)
		if inv.urls[key] {
			continue
		}
		if _, e = insertLink(ctx, tx, tenant, id, l, now); e != nil {
			return nil, e
		}
		created++
		inv.urls[key] = true
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	s.cache.InvalidateTenant(tenant)
	return map[string]any{"categoryId": id, "categoryName": name, "created": created, "skipped": len(in.Links) - created}, nil
}

// Submit 仅在站点允许投稿且仍有待审名额时入库。
func (s *AdminService) Submit(ctx context.Context, tenant string, in SubmissionInput) (any, error) {
	if e := in.validate(); e != nil {
		return nil, e
	}
	if RuneLen(in.SuggestedCategory) > 80 || RuneLen(in.SubmitterName) > 80 {
		return nil, BadRequest("投稿信息过长。")
	}
	tx, e := s.tenantWrite(ctx, tenant)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var enabled bool
	var count int
	e = tx.QueryRowContext(ctx, "SELECT allow_submissions FROM site_settings WHERE tenant_id=? ORDER BY updated_at DESC,created_at DESC LIMIT 1", tenant).Scan(&enabled)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	if !enabled {
		return nil, Forbidden("站点未开放投稿。")
	}
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM link_submissions WHERE tenant_id=? AND status='pending'", tenant).Scan(&count); e != nil {
		return nil, e
	}
	if count >= 200 {
		return nil, Conflict("待审核投稿已满。")
	}
	id := uuid.NewString()
	_, e = tx.ExecContext(ctx, `INSERT INTO link_submissions(id,tenant_id,title,url,description,suggested_category,submitter_name,submitter_ip,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, tenant, in.Title, in.URL, in.Description, in.SuggestedCategory, in.SubmitterName, security.ClientIP(ctx), s.store.TimeArg(time.Now()))
	if e != nil {
		return nil, e
	}
	return map[string]string{"id": id, "message": "提交成功，等待站长审核。"}, tx.Commit()
}

// Submissions 返回指定审核状态的租户投稿。
func (s *AdminService) Submissions(ctx context.Context, tenant, status string) (any, error) {
	if status == "" {
		status = "pending"
	}
	switch status {
	case "all", "pending", "approved", "rejected":
	default:
		return nil, BadRequest("审核状态无效。")
	}
	rows, e := s.store.Read().QueryContext(ctx, `SELECT id,title,url,COALESCE(description,''),COALESCE(suggested_category,''),COALESCE(submitter_name,''),status,reviewed_at,created_at FROM link_submissions WHERE tenant_id=? AND (?='all' OR status=?) ORDER BY created_at DESC`, tenant, status, status)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []LinkSubmissionDTO{}
	for rows.Next() {
		var l LinkSubmissionDTO
		var reviewed, created any
		if e = rows.Scan(&l.ID, &l.Title, &l.URL, &l.Description, &l.SuggestedCategory, &l.SubmitterName, &l.Status, &reviewed, &created); e != nil {
			return nil, e
		}
		l.CreatedAt, _ = db.ParseTime(created)
		l.ReviewedAt = db.NullTimePtr(reviewed)
		out = append(out, l)
	}
	return out, rows.Err()
}

// ReviewSubmission 审核与创建书签原子提交，避免重复审批。
func (s *AdminService) ReviewSubmission(ctx context.Context, tenant, id, action string, in ApprovalInput) (any, error) {
	tx, e := s.tenantWrite(ctx, tenant)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	now := s.store.TimeArg(time.Now())
	var res sql.Result
	if action == "delete" {
		res, e = tx.ExecContext(ctx, "DELETE FROM link_submissions WHERE tenant_id=? AND id=?", tenant, id)
	} else {
		res, e = tx.ExecContext(ctx, "UPDATE link_submissions SET status=?,reviewed_at=? WHERE tenant_id=? AND id=? AND status='pending'", action, now, tenant, id)
	}
	if e != nil {
		return nil, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, NotFound("投稿不存在或已处理。")
	}
	out := map[string]any{"id": id, "status": action}
	if action == "approved" {
		var l LinkInput
		e = tx.QueryRowContext(ctx, `SELECT COALESCE(?,s.title),COALESCE(?,s.url),COALESCE(?,s.description,''),COALESCE(?,'') FROM link_submissions s JOIN folders f ON f.tenant_id=s.tenant_id AND f.id=? AND f.deleted_at IS NULL WHERE s.tenant_id=? AND s.id=?`, in.Title, in.URL, in.Description, in.Tags, in.CategoryID, tenant, id).Scan(&l.Title, &l.URL, &l.Description, &l.Tags)
		if e == sql.ErrNoRows {
			return nil, BadRequest("分类不存在。")
		}
		if e != nil {
			return nil, e
		}
		if e = l.validate(); e != nil {
			return nil, e
		}
		out["linkId"], e = insertLink(ctx, tx, tenant, in.CategoryID, l, now)
		if e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	if action == "approved" {
		s.cache.InvalidateTenant(tenant)
	}
	return out, nil
}
