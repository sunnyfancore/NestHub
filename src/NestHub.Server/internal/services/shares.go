package services

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

type ShareLinkItemDTO struct {
	ViewCount    int        `json:"viewCount"`
	MaxViews     *int       `json:"maxViews"`
	LastViewedAt *time.Time `json:"lastViewedAt"`
	ID           string     `json:"id"`
	ShareCode    string     `json:"shareCode"`
	CategoryID   string     `json:"categoryId"`
	CategoryName string     `json:"categoryName"`
	HasPassword  bool       `json:"hasPassword"`
	Note         *string    `json:"note"`
	ExpireAt     *time.Time `json:"expireAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type SaveShareLinkRequest struct {
	MaxViews     *int       `json:"maxViews"`
	CategoryID   string     `json:"categoryId"`
	Password     *string    `json:"password"`
	Note         *string    `json:"note"`
	ExpireAt     *time.Time `json:"expireAt"`
	NeverExpires bool       `json:"neverExpires"`
}

type ReadShareRequest struct {
	Password *string `json:"password"`
}

type PublicShareInfoDTO struct {
	CategoryName     string     `json:"categoryName"`
	RequiresPassword bool       `json:"requiresPassword"`
	ExpireAt         *time.Time `json:"expireAt"`
}

type SharedBookmarkDTO struct {
	IconUrl     *string `json:"iconUrl"`
	FontIcon    *string `json:"fontIcon"`
	Title       string  `json:"title"`
	Url         string  `json:"url"`
	Description *string `json:"description"`
}

type SharedCategoryDTO struct {
	Name  string              `json:"name"`
	Links []SharedBookmarkDTO `json:"links"`
}

type PublicShareContentDTO struct {
	CategoryName string              `json:"categoryName"`
	ExpireAt     *time.Time          `json:"expireAt"`
	Categories   []SharedCategoryDTO `json:"categories"`
	ImportToken  string              `json:"importToken,omitempty"`
}

type ShareService struct {
	store   *db.Store
	signKey []byte
}

func NewShareService(store *db.Store) *ShareService {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return &ShareService{store: store, signKey: key}
}

func (s *ShareService) SetSigningKey(secret string) {
	if strings.TrimSpace(secret) == "" {
		return
	}
	sum := sha256.Sum256([]byte("nesthub-share-import:" + secret))
	s.signKey = sum[:]
}

func (s *ShareService) signImportToken(code, shareID string) string {
	exp := time.Now().UTC().Add(15 * time.Minute).Unix()
	payload := fmt.Sprintf("%s.%d", shareID, exp)
	mac := hmac.New(sha256.New, s.signKey)
	mac.Write([]byte("share-import:" + code + ":" + payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *ShareService) verifyImportToken(code, token string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[0] == "" {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || exp <= time.Now().UTC().Unix() {
		return "", false
	}
	got, err := hex.DecodeString(parts[2])
	if err != nil {
		return "", false
	}
	payload := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.signKey)
	mac.Write([]byte("share-import:" + code + ":" + payload))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return "", false
	}
	return parts[0], true
}

func newShareToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func isValidShareToken(code string) bool {
	if len(code) != 64 {
		return false
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (s *ShareService) UpgradeLegacy(ctx context.Context) error {
	rows, err := s.store.Read().QueryContext(ctx,
		`SELECT id, access_token, password_hash, password FROM share_links WHERE access_token IS NULL OR password IS NOT NULL`,
	)
	if err != nil {
		return err
	}
	type legacyRow struct {
		id           string
		accessToken  sql.NullString
		passwordHash sql.NullString
		password     sql.NullString
	}
	var items []legacyRow
	for rows.Next() {
		var r legacyRow
		if err := rows.Scan(&r.id, &r.accessToken, &r.passwordHash, &r.password); err != nil {
			rows.Close()
			return err
		}
		items = append(items, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	nowArg := s.store.TimeArg(time.Now().UTC())
	for _, r := range items {
		token := r.accessToken.String
		if !r.accessToken.Valid || strings.TrimSpace(token) == "" {
			var err error
			token, err = newShareToken()
			if err != nil {
				return err
			}
		}
		pwdHash := db.NullStringPtr(r.passwordHash)
		if r.password.Valid && r.password.String != "" && (pwdHash == nil || *pwdHash == "") {
			h, err := security.HashPassword(r.password.String)
			if err != nil {
				return err
			}
			pwdHash = &h
		}
		if _, err := s.store.DB.ExecContext(ctx,
			`UPDATE share_links SET access_token = ?, password_hash = ?, password = NULL, updated_at = ? WHERE id = ?`,
			token, pwdHash, nowArg, r.id,
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *ShareService) GetList(ctx context.Context, tc *models.TenantContext) ([]ShareLinkItemDTO, error) {
	folders, err := loadTenantFolders(ctx, s.store, tc.TenantID)
	if err != nil {
		return nil, err
	}
	catNames := make(map[string]string, len(folders))
	for _, f := range folders {
		catNames[f.ID] = f.Name
	}

	rows, err := s.store.Read().QueryContext(ctx,
		`SELECT id, category_id, access_token, password_hash, note, expire_at, created_at, view_count, max_views, last_viewed_at
		 FROM share_links WHERE tenant_id = ? ORDER BY created_at DESC`,
		tc.TenantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ShareLinkItemDTO, 0)
	for rows.Next() {
		var dto ShareLinkItemDTO
		var token, pwdHash, note sql.NullString
		var expireRaw, createdRaw, viewed any
		if err := rows.Scan(&dto.ID, &dto.CategoryID, &token, &pwdHash, &note, &expireRaw, &createdRaw, &dto.ViewCount, &dto.MaxViews, &viewed); err != nil {
			return nil, err
		}
		dto.LastViewedAt = db.NullTimePtr(viewed)
		dto.ShareCode = token.String
		dto.CategoryName = catNames[dto.CategoryID]
		dto.HasPassword = pwdHash.Valid && pwdHash.String != ""
		dto.Note = db.NullStringPtr(note)
		dto.ExpireAt = db.NullTimePtr(expireRaw)
		if c, ok := db.ParseTime(createdRaw); ok {
			dto.CreatedAt = c
		}
		out = append(out, dto)
	}
	return out, rows.Err()
}

func (s *ShareService) Create(ctx context.Context, req SaveShareLinkRequest, tc *models.TenantContext) (*ShareLinkItemDTO, error) {
	if req.MaxViews != nil && (*req.MaxViews < 1 || *req.MaxViews > 100000) {
		return nil, BadRequest("访问次数上限须为 1 到 100000。")
	}
	catID, ok := NormalizeUUID(req.CategoryID)
	if !ok {
		return nil, BadRequest("分享分类不存在。")
	}
	if req.Password != nil && RuneLen(*req.Password) > 32 {
		return nil, BadRequest("访问密码不能超过 32 位。")
	}
	if req.Note != nil && RuneLen(*req.Note) > 255 {
		return nil, BadRequest("备注不能超过 255 个字符。")
	}

	var catName string
	err := s.store.Read().QueryRowContext(ctx,
		`SELECT name FROM folders WHERE deleted_at IS NULL AND id = ? AND tenant_id = ? LIMIT 1`,
		catID, tc.TenantID,
	).Scan(&catName)
	if err == sql.ErrNoRows {
		return nil, BadRequest("分享分类不存在。")
	}
	if err != nil {
		return nil, err
	}

	var pwdHash *string
	if req.Password != nil && *req.Password != "" {
		if strings.TrimSpace(*req.Password) == "" {
			return nil, BadRequest("访问密码不能只包含空格。")
		}
		trimmedPwd := strings.TrimSpace(*req.Password)
		if RuneLen(trimmedPwd) < 6 {
			return nil, BadRequest("访问密码至少 6 位。")
		}
		h, err := security.HashPassword(trimmedPwd)
		if err != nil {
			return nil, err
		}
		pwdHash = &h
	}

	now := time.Now().UTC()
	var expireAt *time.Time
	if !req.NeverExpires {
		if req.ExpireAt != nil {
			t := req.ExpireAt.UTC()
			if !t.After(now) {
				return nil, BadRequest("过期时间必须晚于当前时间。")
			}
			expireAt = &t
		} else {
			t := now.Add(7 * 24 * time.Hour)
			expireAt = &t
		}
	}

	accessToken, err := newShareToken()
	if err != nil {
		return nil, err
	}
	shortCode := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	id := uuid.NewString()
	note := TrimToNil(req.Note)

	if _, err := s.store.DB.ExecContext(ctx,
		`INSERT INTO share_links (max_views,id, tenant_id, category_id, share_code, access_token, password_hash, password, note, expire_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?)`,
		req.MaxViews, id, tc.TenantID, catID, shortCode, accessToken, pwdHash, note, s.store.NullableTimeArg(expireAt), s.store.TimeArg(now), s.store.TimeArg(now),
	); err != nil {
		return nil, err
	}

	return &ShareLinkItemDTO{
		ID:       id,
		MaxViews: req.MaxViews, ShareCode: accessToken,
		CategoryID:   catID,
		CategoryName: catName,
		HasPassword:  pwdHash != nil,
		Note:         note,
		ExpireAt:     expireAt,
		CreatedAt:    now,
	}, nil
}

func (s *ShareService) Delete(ctx context.Context, id string, tc *models.TenantContext) error {
	res, err := s.store.DB.ExecContext(ctx, `DELETE FROM share_links WHERE id = ? AND tenant_id = ?`, id, tc.TenantID)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return NotFound("分享记录不存在。")
	}
	return nil
}

type resolvedShare struct {
	share        models.ShareLink
	categoryName string
}

func (s *ShareService) resolve(ctx context.Context, code string) (*resolvedShare, error) {
	return s.resolveWithQuota(ctx, code, true)
}

func (s *ShareService) resolveWithQuota(ctx context.Context, code string, enforceQuota bool) (*resolvedShare, error) {
	code = strings.TrimSpace(code)
	notFoundErr := NotFound("分享不存在、已过期或已撤销。")
	if !isValidShareToken(code) {
		return nil, notFoundErr
	}

	var sl models.ShareLink
	var accessToken, pwdHash, note sql.NullString
	var expireRaw, createdRaw, updatedRaw any
	query := `SELECT id, tenant_id, category_id, share_code, access_token, password_hash, note, expire_at, created_at, updated_at
		 FROM share_links WHERE access_token = ?`
	if enforceQuota {
		query += ` AND (max_views IS NULL OR view_count < max_views)`
	}
	query += ` LIMIT 1`
	err := s.store.Read().QueryRowContext(ctx, query, code).Scan(&sl.ID, &sl.TenantID, &sl.CategoryID, &sl.ShareCode, &accessToken, &pwdHash, &note, &expireRaw, &createdRaw, &updatedRaw)
	if err == sql.ErrNoRows {
		return nil, notFoundErr
	}
	if err != nil {
		return nil, err
	}
	sl.AccessToken = db.NullStringPtr(accessToken)
	sl.PasswordHash = db.NullStringPtr(pwdHash)
	sl.Note = db.NullStringPtr(note)
	sl.ExpireAt = db.NullTimePtr(expireRaw)

	if sl.ExpireAt != nil && !sl.ExpireAt.After(time.Now().UTC()) {
		return nil, notFoundErr
	}

	var isActiveRaw any
	err = s.store.Read().QueryRowContext(ctx, `SELECT is_active FROM tenants WHERE id = ? LIMIT 1`, sl.TenantID).Scan(&isActiveRaw)
	if err == sql.ErrNoRows || !db.ScanBool(isActiveRaw) {
		return nil, notFoundErr
	}
	if err != nil {
		return nil, err
	}

	folders, err := loadTenantFolders(ctx, s.store, sl.TenantID)
	if err != nil {
		return nil, err
	}
	catName := ""
	for _, f := range visibleFolders(folders) {
		if f.ID == sl.CategoryID {
			catName = f.Name
			break
		}
	}
	if catName == "" {
		return nil, notFoundErr
	}
	return &resolvedShare{share: sl, categoryName: catName}, nil
}

func (s *ShareService) GetPublicInfo(ctx context.Context, code string) (*PublicShareInfoDTO, error) {
	res, err := s.resolve(ctx, code)
	if err != nil {
		return nil, err
	}
	return &PublicShareInfoDTO{
		CategoryName:     res.categoryName,
		RequiresPassword: res.share.PasswordHash != nil && *res.share.PasswordHash != "",
		ExpireAt:         res.share.ExpireAt,
	}, nil
}

func (s *ShareService) Read(ctx context.Context, code string, password *string) (*PublicShareContentDTO, error) {
	return s.read(ctx, code, password, true, "")
}

// ReadForImport verifies share access for one-click import. When a valid short-lived
// importToken issued by Read() is presented, the import reuses that already-consumed view
// (so max_views=1 shares can be viewed and imported without double-counting). Direct API
// imports without a valid importToken still enforce and consume one view quota.
func (s *ShareService) ReadForImport(ctx context.Context, code string, password *string, importToken string) (*PublicShareContentDTO, error) {
	if shareID, ok := s.verifyImportToken(strings.TrimSpace(code), importToken); ok {
		return s.read(ctx, code, password, false, shareID)
	}
	return s.read(ctx, code, password, true, "")
}

func (s *ShareService) read(ctx context.Context, code string, password *string, consumeView bool, expectedShareID string) (*PublicShareContentDTO, error) {
	if password != nil && RuneLen(*password) > 32 {
		return nil, BadRequest("访问密码不能超过 32 位。")
	}

	res, err := s.resolveWithQuota(ctx, code, consumeView)
	if err != nil {
		return nil, err
	}
	if expectedShareID != "" && res.share.ID != expectedShareID {
		return nil, NotFound("分享不存在、已过期或已撤销。")
	}

	if res.share.PasswordHash != nil && *res.share.PasswordHash != "" {
		provided := ""
		if password != nil {
			provided = strings.TrimSpace(*password)
		}
		ok, _ := security.VerifyPassword(*res.share.PasswordHash, provided)
		if !ok {
			security.Audit(ctx, "share_password_failed", slog.String("share_id", res.share.ID))
			return nil, Forbidden("访问密码不正确。")
		}
	}

	folders, err := loadTenantFolders(ctx, s.store, res.share.TenantID)
	if err != nil {
		return nil, err
	}

	folders = visibleFolders(folders)
	found := false
	for _, f := range folders {
		if f.ID == res.share.CategoryID {
			found = true
			break
		}
	}
	if !found {
		return nil, NotFound("分享不可用。")
	}
	// BFS to collect root category and all descendants strictly within this tenant
	childrenByParent := make(map[string][]string)
	for _, f := range folders {
		if f.ParentID != nil && *f.ParentID != "" {
			childrenByParent[*f.ParentID] = append(childrenByParent[*f.ParentID], f.ID)
		}
	}

	selected := map[string]struct{}{res.share.CategoryID: {}}
	queue := []string{res.share.CategoryID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range childrenByParent[cur] {
			if _, seen := selected[ch]; !seen {
				selected[ch] = struct{}{}
				queue = append(queue, ch)
			}
		}
	}

	bookmarks, err := loadTenantBookmarks(ctx, s.store, res.share.TenantID)
	if err != nil {
		return nil, err
	}
	// Bookmarks ordered IsPinned DESC, SortOrder DESC
	sort.SliceStable(bookmarks, func(i, j int) bool {
		if bookmarks[i].IsPinned != bookmarks[j].IsPinned {
			return bookmarks[i].IsPinned
		}
		return bookmarks[i].SortOrder > bookmarks[j].SortOrder
	})

	linksByFolder := make(map[string][]SharedBookmarkDTO)
	for _, b := range bookmarks {
		if b.FolderID == nil {
			continue
		}
		if _, ok := selected[*b.FolderID]; !ok {
			continue
		}
		if !IsSafeShareURL(b.Url) {
			continue
		}
		linksByFolder[*b.FolderID] = append(linksByFolder[*b.FolderID], SharedBookmarkDTO{IconUrl: b.IconUrl, FontIcon: b.FontIcon,
			Title:       b.Title,
			Url:         b.Url,
			Description: b.Description,
		})
	}

	// Folders already ordered SortOrder DESC
	categories := make([]SharedCategoryDTO, 0, len(selected))
	for _, f := range folders {
		if _, ok := selected[f.ID]; !ok {
			continue
		}
		links := linksByFolder[f.ID]
		if links == nil {
			links = []SharedBookmarkDTO{}
		}
		categories = append(categories, SharedCategoryDTO{
			Name:  f.Name,
			Links: links,
		})
	}

	// Re-verify share is still active/unexpired/unrevoked after loading
	if _, err := s.resolveWithQuota(ctx, code, consumeView); err != nil {
		return nil, err
	}

	if consumeView {
		// 在最后一次权限检查后原子占用名额，避免并发超限。
		result, err := s.store.DB.ExecContext(ctx, `UPDATE share_links SET view_count=view_count+1,last_viewed_at=? WHERE id=? AND tenant_id=? AND (max_views IS NULL OR view_count<max_views)`, s.store.TimeArg(time.Now().UTC()), res.share.ID, res.share.TenantID)
		if err != nil {
			return nil, err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return nil, NotFound("分享不存在、已过期或已撤销。")
		}
	}
	dto := &PublicShareContentDTO{
		CategoryName: res.categoryName,
		ExpireAt:     res.share.ExpireAt,
		Categories:   categories,
	}
	if consumeView {
		dto.ImportToken = s.signImportToken(strings.TrimSpace(code), res.share.ID)
	}
	return dto, nil
}

// ImportShare uses the same transactional URL deduplication as merge restore.
func (s *AdminService) ImportShare(ctx context.Context, tc *models.TenantContext, share *PublicShareContentDTO, target string) (any, error) {
	b := BackupExportDTO{Categories: []AdminCategoryItemDTO{}, Links: []AdminLinkItemDTO{}}
	for _, cat := range share.Categories {
		id := uuid.NewString()
		b.Categories = append(b.Categories, AdminCategoryItemDTO{ID: id, Name: cat.Name})
		for _, l := range cat.Links {
			if !validAsset(l.IconUrl) {
				l.IconUrl = nil
			}
			b.Links = append(b.Links, AdminLinkItemDTO{CategoryID: id, Title: l.Title, Url: l.Url, Description: l.Description, IconUrl: l.IconUrl, FontIcon: l.FontIcon})
		}
	}
	return s.Restore(ctx, tc, RestoreRequest{Backup: b, Mode: "merge", importShare: true, targetCategory: target}, false)
}
