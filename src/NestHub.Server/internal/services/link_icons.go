package services

import (
	"context"
	"nesthub/internal/models"
	"strings"
	"sync"
	"time"
)

type iconSource interface {
	Discover(context.Context, string) []string
	LoadImage(context.Context, string) *IconImage
}

func iconReason(ctx context.Context, svc iconSource, b AdminLinkItemDTO) string {
	if b.IconUrl == nil || strings.TrimSpace(*b.IconUrl) == "" {
		if b.FontIcon == nil || strings.TrimSpace(*b.FontIcon) == "" {
			return "missing"
		}
		return ""
	}
	u := *b.IconUrl
	if strings.HasPrefix(u, "/uploads/") || strings.HasPrefix(u, "/api/") {
		return ""
	}
	if _, ok := IsWebIconURL(u); !ok {
		return "invalid"
	}
	if svc.LoadImage(ctx, u) == nil {
		return "unreachable"
	}
	return ""
}
func iconWorkers(n int, fn func(int)) {
	var wg sync.WaitGroup
	for k := range min(n, 6) {
		wg.Go(func() {
			for i := k; i < n; i += 6 {
				fn(i)
			}
		})
	}
	wg.Wait()
}

// LinkIcons checks remote images through the guarded cache and conditionally
// writes successful discoveries only if the original bookmark still matches.
func (s *AdminService) LinkIcons(ctx context.Context, tc *models.TenantContext, svc iconSource, ids []string, refresh bool) (any, error) {
	all, err := s.GetLinks(ctx, tc, "", nil)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	items := []AdminLinkItemDTO{}
	out := []map[string]any{}
	for len(all) > 0 {
		n := len(all)
		if refresh {
			n = min(n, 60-len(items))
		}
		batch := all[:n]
		all = all[n:]
		reasons := make([]string, n)
		iconWorkers(n, func(i int) {
			if len(ids) == 0 || wanted[batch[i].ID] {
				reasons[i] = iconReason(ctx, svc, batch[i])
			}
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for i, b := range batch {
			if reasons[i] == "" {
				continue
			}
			items = append(items, b)
			if !refresh {
				out = append(out, map[string]any{"id": b.ID, "categoryId": b.CategoryID, "categoryName": b.CategoryName, "title": b.Title, "url": b.Url, "iconUrl": b.IconUrl, "fontIcon": b.FontIcon, "reason": reasons[i]})
			}
		}
		if refresh && len(items) == 60 {
			break
		}
	}
	if !refresh {
		return out, nil
	}
	urls := make([]string, len(items))
	iconWorkers(len(items), func(i int) {
		for _, u := range svc.Discover(ctx, items[i].Url) {
			if RuneLen(u) <= 1024 && svc.LoadImage(ctx, u) != nil {
				urls[i] = u
				break
			}
		}
	})
	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	updated := 0
	for i, u := range urls {
		if u == "" {
			continue
		}
		b := items[i]
		res, err := tx.ExecContext(ctx, "UPDATE bookmarks SET icon_url=?,updated_at=? WHERE deleted_at IS NULL AND tenant_id=? AND id=? AND url=? AND COALESCE(icon_url,'')=COALESCE(?,'')", u, s.store.TimeArg(time.Now()), tc.TenantID, b.ID, b.Url, b.IconUrl)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		updated += int(n)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(tc.TenantID)
	return map[string]int{"checked": len(items), "updated": updated, "failed": len(items) - updated}, nil
}
