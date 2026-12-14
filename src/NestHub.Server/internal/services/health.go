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

var healthClient = &http.Client{
	Transport:     &http.Transport{DialContext: security.SafeDialContext(nil), DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}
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
	for _, method := range []string{"HEAD", "GET"} {
		req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
		if err != nil {
			return 3
		}
		if method == "GET" {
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
		resp.Body.Close()
		code := resp.StatusCode
		if method == "HEAD" && (code == 405 || code == 403 || code == 501) {
			continue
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
				b.CheckStatus = checkBookmark(ctx, b)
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
	now := s.store.TimeArg(time.Now().UTC())
	for _, b := range jobs {
		res, err := tx.ExecContext(ctx, "UPDATE bookmarks SET check_status=?,last_checked_at=? WHERE tenant_id=? AND id=? AND url=? AND COALESCE(standby_url,'')=COALESCE(?,'')", b.CheckStatus, now, tenant, b.ID, b.Url, b.StandbyUrl)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			out["checked"]++
			out[[]string{"", "ok", "redirect", "broken", "intranet"}[b.CheckStatus]]++
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.InvalidateTenant(tenant)
	return out, nil
}
