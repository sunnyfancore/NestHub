package services

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"nesthub/internal/models"
	"nesthub/internal/security"
)

var healthClient = security.SafeHTTPClient(6 * time.Second)
var workers = make(chan struct{}, 8)
var hostMu sync.Mutex
var hosts = map[string]chan struct{}{}

// Only active workers own slots. Delete idle host entries under the same lock.
func probe(ctx context.Context, raw string) int {
	u, err := security.ValidatePublicHTTPURL(raw)
	if err != nil {
		return 4
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	hostMu.Lock()
	slot := hosts[host]
	if slot == nil {
		slot = make(chan struct{}, 2)
		hosts[host] = slot
	}
	// A reference keeps the channel alive while waiting.
	refs[host]++
	hostMu.Unlock()
	defer func() {
		hostMu.Lock()
		refs[host]--
		if refs[host] == 0 {
			delete(hosts, host)
			delete(refs, host)
		}
		hostMu.Unlock()
	}()
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		return 4
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	attempts := []struct {
		method   string
		useRange bool
	}{
		{http.MethodHead, false},
		{http.MethodGet, true},
		{http.MethodGet, false},
	}
	for i, att := range attempts {
		req, err := http.NewRequestWithContext(ctx, att.method, u.String(), nil)
		if err != nil {
			return 3
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
		if att.useRange {
			req.Header.Set("Range", "bytes=0-0")
		}
		resp, err := healthClient.Do(req)
		if err != nil {
			var ne net.Error
			if ctx.Err() != nil || errors.As(err, &ne) && ne.Timeout() || errors.Is(err, security.ErrNonPublic) {
				return 4
			}
			return 3
		}
		// Avoid downloading large response bodies; close immediately after status inspection.
		resp.Body.Close()
		code := resp.StatusCode
		if i == 0 && (code == 400 || code == 403 || code == 405 || code == 406 || code == 418 || code == 501) {
			continue
		}
		if i == 1 && (code == 400 || code == 416) {
			continue
		}
		if code == 401 || code == 403 || code == 418 || code == 429 {
			// Login-gated apps, WAF/Cloudflare challenges, or anti-bot responses confirm the service is reachable.
			return 1
		}
		switch code / 100 {
		case 2:
			return 1
		case 3:
			return 2
		default:
			return 3
		}
	}
	return 3
}

var refs = map[string]int{}

// A reachable standby suggests that the primary needs a private network.
func checkBookmark(ctx context.Context, b *models.Bookmark) int {
	status := probe(ctx, b.Url)
	if status == 3 && b.StandbyUrl != nil {
		if alt := probe(ctx, *b.StandbyUrl); alt == 1 || alt == 2 {
			return 4
		}
	}
	return status
}

// HealthCheck releases read cursors before probing and writes results in one short transaction.
func (s *AdminService) HealthCheck(ctx context.Context, tenant string, ids []string) (map[string]int, error) {
	all, err := loadTenantBookmarks(ctx, s.store, tenant)
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	var jobs []models.Bookmark
	for _, b := range all {
		if len(ids) == 0 || selected[b.ID] {
			jobs = append(jobs, b)
			delete(selected, b.ID)
		}
	}
	if len(selected) > 0 {
		return nil, BadRequest("链接不存在。")
	}
	return s.checkJobs(ctx, jobs)
}

// checkJobs probes outside the transaction and ignores concurrently edited URLs.
func (s *AdminService) checkJobs(ctx context.Context, jobs []models.Bookmark) (map[string]int, error) {
	var wg sync.WaitGroup
	queue := make(chan int, len(jobs))
	for i := range jobs {
		queue <- i
	}
	close(queue)
	for range min(8, len(jobs)) {
		wg.Go(func() {
			for i := range queue {
				select {
				case workers <- struct{}{}:
				case <-ctx.Done():
					return
				}
				b := &jobs[i]
				start := time.Now()
				b.CheckStatus = checkBookmark(ctx, b)
				latency := int(time.Since(start).Milliseconds())
				b.LastLatencyMs = &latency
				<-workers
			}
		})
	}
	wg.Wait()
	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := map[string]int{"checked": 0, "ok": 0, "redirect": 0, "broken": 0, "intranet": 0}
	checked := time.Now().UTC()
	now := s.store.TimeArg(checked)
	for i, b := range jobs {
		res, err := tx.ExecContext(ctx, "UPDATE bookmarks SET check_status=?,last_latency_ms=?,last_checked_at=? WHERE (?=0 OR monitor_enabled=1) AND deleted_at IS NULL AND tenant_id=? AND id=? AND url=? AND COALESCE(standby_url,'')=COALESCE(?,'')", b.CheckStatus, b.LastLatencyMs, now, b.MonitorEnabled, b.TenantID, b.ID, b.Url, b.StandbyUrl)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			jobs[i].LastCheckedAt = &checked
			out["checked"]++
			out[[]string{"", "ok", "redirect", "broken", "intranet"}[b.CheckStatus]]++
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, b := range jobs {
		if seen[b.TenantID] {
			continue
		}
		seen[b.TenantID] = true
		s.cache.InvalidateTenant(b.TenantID)
	}
	return out, nil
}

// CheckDue processes a single global batch, oldest first.
func (s *AdminService) CheckDue(ctx context.Context, hours int) error {
	if hours <= 0 {
		return nil
	}
	rows, err := s.store.Read().QueryContext(ctx, `SELECT b.id,b.tenant_id,b.url,b.standby_url FROM bookmarks b JOIN tenants t ON b.tenant_id=t.id
WHERE b.deleted_at IS NULL AND t.is_active=1 AND (b.last_checked_at IS NULL OR b.last_checked_at<?) ORDER BY b.last_checked_at,b.id LIMIT 50`, s.store.TimeArg(time.Now().Add(-time.Duration(hours)*time.Hour)))
	if err != nil {
		return err
	}
	var jobs []models.Bookmark
	for rows.Next() {
		var b models.Bookmark
		if err = rows.Scan(&b.ID, &b.TenantID, &b.Url, &b.StandbyUrl); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, b)
	}
	rows.Close()
	if err = rows.Err(); err != nil || len(jobs) == 0 {
		return err
	}
	out, err := s.checkJobs(ctx, jobs)
	if err == nil && out["broken"] > 0 {
		notifyAsync(s.store, "dead")
	}
	return err
}

// Probe 只探测租户启用监控的书签，忽略无权访问和并发修改的记录。
func (s *AdminService) Probe(ctx context.Context, tenant string, ids []string) (any, error) {
	if len(ids) == 0 || len(ids) > 20 {
		return nil, BadRequest("每次可探测 1 到 20 条链接。")
	}
	args := []any{tenant}
	for _, id := range ids {
		args = append(args, id)
	}
	jobs, e := queryBookmarks(ctx, s.store, "WHERE tenant_id=? AND monitor_enabled=1 AND id IN (?"+strings.Repeat(",?", len(ids)-1)+")", args...)
	if e != nil {
		return nil, e
	}
	for i := range jobs {
		jobs[i].LastCheckedAt = nil
	}
	if _, e = s.checkJobs(ctx, jobs); e != nil {
		return nil, e
	}
	out := []any{}
	for _, b := range jobs {
		if b.LastCheckedAt != nil {
			out = append(out, map[string]any{"id": b.ID, "checkStatus": b.CheckStatus, "latencyMs": b.LastLatencyMs, "checkedAt": b.LastCheckedAt})
		}
	}
	return map[string]any{"results": out}, nil
}
