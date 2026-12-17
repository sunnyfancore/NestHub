package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"nesthub/internal/db"
	"nesthub/internal/models"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type BackupConfig struct {
	Enabled     bool       `json:"enabled"`
	Interval    int        `json:"intervalHours"`
	Keep        int        `json:"keepLocalCount"`
	URL         string     `json:"webdavUrl"`
	Username    string     `json:"webdavUsername"`
	HasPassword bool       `json:"hasWebdavPassword"`
	Path        string     `json:"webdavPath"`
	LastRun     *time.Time `json:"lastRunAt"`
	Status      string     `json:"lastStatus"`
	Error       string     `json:"lastError"`
	password    string
}

type BackupInput struct {
	BackupConfig
	Password string `json:"webdavPassword"`
}

// BackupConfig reads the singleton settings without exposing credentials in JSON.
func (s *AdminService) BackupConfig(ctx context.Context) (BackupConfig, error) {
	var c BackupConfig
	var at any
	err := s.store.Read().QueryRowContext(ctx, `SELECT enabled,interval_hours,keep_local_count,COALESCE(webdav_url,''),COALESCE(webdav_username,''),COALESCE(webdav_password,''),COALESCE(webdav_path,''),last_run_at,COALESCE(last_status,''),COALESCE(last_error,'') FROM backup_settings WHERE id='global'`).Scan(&c.Enabled, &c.Interval, &c.Keep, &c.URL, &c.Username, &c.password, &c.Path, &at, &c.Status, &c.Error)
	if err == sql.ErrNoRows {
		return BackupConfig{Interval: 24, Keep: 7}, nil
	}
	c.HasPassword = c.password != ""
	c.LastRun = db.NullTimePtr(at)
	return c, err
}

// ConfigureBackup either tests the endpoint without persisting or saves settings.
func (s *AdminService) ConfigureBackup(ctx context.Context, in BackupInput, test bool) (any, error) {
	c := in.BackupConfig
	c.URL = strings.TrimSpace(c.URL)
	c.Path = strings.Trim(strings.TrimSpace(c.Path), "/")
	u, err := url.Parse(c.URL)
	if err != nil || ((test || c.URL != "") && (!IsSafeShareURL(c.URL) || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "")) || RuneLen(c.URL) > 500 || RuneLen(c.Path) > 255 || RuneLen(c.Username) > 255 || RuneLen(in.Password) > 512 {
		return nil, BadRequest("WebDAV 配置无效，请使用不含账号密码的 HTTP 或 HTTPS 地址。")
	}
	for _, segment := range strings.Split(c.Path, "/") {
		if segment == ".." || segment == "." {
			return nil, BadRequest("WebDAV 路径无效。")
		}
	}
	if !test && (c.Interval < 1 || c.Interval > 720 || c.Keep < 1 || c.Keep > 90) {
		return nil, BadRequest("备份间隔或保留数量超出范围。")
	}
	old, err := s.BackupConfig(ctx)
	if err != nil {
		return nil, err
	}
	c.password = in.Password
	if c.password == "" {
		if old.HasPassword && c.URL != "" {
			prev, _ := url.Parse(old.URL)
			if prev == nil || prev.Scheme != u.Scheme || !strings.EqualFold(prev.Host, u.Host) {
				return nil, BadRequest("更换 WebDAV 服务器时请重新输入密码。")
			}
		}
		c.password = old.password
	}
	if test {
		if err = c.request(ctx, "OPTIONS", c.URL, nil); err != nil {
			return nil, err
		}
		return map[string]string{"message": "WebDAV 连接正常。"}, nil
	}
	if err = s.ensureConfig(ctx); err != nil {
		return nil, err
	}
	_, err = s.store.DB.ExecContext(ctx, `UPDATE backup_settings SET enabled=?,interval_hours=?,keep_local_count=?,webdav_url=?,webdav_username=?,webdav_password=?,webdav_path=?,updated_at=? WHERE id='global'`, c.Enabled, c.Interval, c.Keep, c.URL, c.Username, c.password, c.Path, s.store.TimeArg(time.Now().UTC()))
	return map[string]string{"message": "备份配置已保存。"}, err
}

func (s *AdminService) ensureConfig(ctx context.Context) error {
	query := "INSERT OR IGNORE INTO backup_settings(id) VALUES('global')"
	if s.store.Dialect == db.DialectMySQL {
		query = "INSERT IGNORE INTO backup_settings(id) VALUES('global')"
	}
	_, err := s.store.DB.ExecContext(ctx, query)
	return err
}

func (c BackupConfig) request(ctx context.Context, method, address string, data []byte) error {
	fail := BadRequest("WebDAV 请求失败，请检查地址、权限及网络。")
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return fail
	}
	if c.Username != "" || c.password != "" {
		req.SetBasicAuth(c.Username, c.password)
	}
	if method == "PUT" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return fail
	}
	defer resp.Body.Close()
	if method == "MKCOL" && resp.StatusCode == 405 {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fail
	}
	return nil
}

func (c BackupConfig) upload(ctx context.Context, name string, data []byte) error {
	base := strings.TrimRight(c.URL, "/")
	for _, part := range strings.Split(c.Path, "/") {
		if part == "" {
			continue
		}
		base += "/" + url.PathEscape(part)
		if err := c.request(ctx, "MKCOL", base, nil); err != nil {
			return err
		}
	}
	return c.request(ctx, "PUT", base+"/"+name, data)
}

// Collect IDs first to release the read cursor before exporting each tenant.
func (s *AdminService) archive(ctx context.Context) ([]byte, error) {
	rows, err := s.store.Read().QueryContext(ctx, "SELECT id FROM tenants")
	if err != nil {
		return nil, err
	}
	tenants := map[string]*BackupExportDTO{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		tenants[id] = nil
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for id := range tenants {
		tenants[id], err = s.ExportJSON(ctx, &models.TenantContext{TenantID: id})
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(map[string]any{"schemaVersion": 2, "tenants": tenants})
}

const backupPattern = "nesthub-backup-20060102-150405.json"

// Publish a completed file before pruning only filenames produced by this job.
func saveArchive(dir, name string, data []byte, keep int) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err = errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	count := 1
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Name() == name || !e.Type().IsRegular() {
			continue
		}
		if _, err = time.Parse(backupPattern, e.Name()); err != nil {
			continue
		}
		count++
		if count > keep {
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// RunBackup serializes scheduled and manual runs and records failures without raw errors.
func (s *AdminService) RunBackup(ctx context.Context, root string, scheduled bool) (any, error) {
	if !s.backupMu.TryLock() {
		return nil, BadRequest("已有备份任务正在运行。")
	}
	defer s.backupMu.Unlock()
	c, err := s.BackupConfig(ctx)
	if err != nil {
		return nil, err
	}
	if scheduled && (!c.Enabled || c.LastRun != nil && time.Since(*c.LastRun) < time.Duration(c.Interval)*time.Hour) {
		return nil, nil
	}
	if err = s.ensureConfig(ctx); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	name := now.Format(backupPattern)
	data, err := s.archive(ctx)
	if err == nil {
		err = saveArchive(filepath.Join(root, "backups", "auto"), name, data, c.Keep)
	}
	status, msg := "success", ""
	if err != nil {
		status, msg = "failed", "本地备份失败。"
	} else if c.URL != "" {
		if err = c.upload(ctx, name, data); err != nil {
			status, msg = "failed", "本地备份已保存，WebDAV 上传失败。"
		}
	}
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, e := s.store.DB.ExecContext(record, `UPDATE backup_settings SET last_run_at=?,last_status=?,last_error=?,updated_at=? WHERE id='global'`, s.store.TimeArg(now), status, msg, s.store.TimeArg(time.Now().UTC())); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, BadRequest(msg)
	}
	return map[string]any{"fileName": name, "uploadedToWebdav": c.URL != "", "message": "备份完成。"}, nil
}

// SavePreAISnapshot writes a standard server-local JSON snapshot before AI reorganizations
// so users can 1-click rollback from the Backup page if desired.
func (s *AdminService) SavePreAISnapshot(ctx context.Context, root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", nil
	}
	if !s.backupMu.TryLock() {
		return "", nil
	}
	defer s.backupMu.Unlock()
	c, err := s.BackupConfig(ctx)
	if err != nil {
		return "", err
	}
	keep := c.Keep
	if keep < 10 {
		keep = 10
	}
	name := time.Now().UTC().Format(backupPattern)
	data, err := s.archive(ctx)
	if err != nil {
		return "", err
	}
	if err = saveArchive(filepath.Join(root, "backups", "auto"), name, data, keep); err != nil {
		return "", err
	}
	return name, nil
}

// ScheduleBackups checks on startup and every fifteen minutes until shutdown.
func (s *AdminService) ScheduleBackups(ctx context.Context, root string) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if _, err := s.RunBackup(ctx, root, true); err != nil && ctx.Err() == nil {
			notifyAsync(s.store, "backup")
			slog.Warn("自动备份检查或执行失败")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
