package db

import (
	"context"
	"fmt"
	"strings"
)

const ai_settingsTable = `CREATE TABLE IF NOT EXISTS ai_settings (
 tenant_id CHAR(36) PRIMARY KEY,
 enabled INT NOT NULL DEFAULT 0,
 base_url VARCHAR(500) NULL,
 api_key VARCHAR(512) NULL,
 model VARCHAR(120) NULL,
 custom_prompt VARCHAR(1000) NULL,
 updated_at DATETIME NOT NULL)`

const notification_settingsTable = `CREATE TABLE IF NOT EXISTS notification_settings (
 id CHAR(36) PRIMARY KEY,
 enabled INT NOT NULL DEFAULT 0,
 webhook_type VARCHAR(24) NOT NULL DEFAULT 'generic',
 webhook_url VARCHAR(500) NULL,
 telegram_chat_id VARCHAR(120) NULL,
 notify_email VARCHAR(255) NULL,
 on_dead_link INT NOT NULL DEFAULT 1,
 on_backup_fail INT NOT NULL DEFAULT 1,
 on_new_login INT NOT NULL DEFAULT 0,
 updated_at DATETIME NOT NULL)`

const link_submissionsTable = `CREATE TABLE IF NOT EXISTS link_submissions (
 id CHAR(36) PRIMARY KEY,
 tenant_id CHAR(36) NOT NULL,
 title VARCHAR(120) NOT NULL,
 url VARCHAR(1024) NOT NULL,
 description VARCHAR(500) NULL,
 suggested_category VARCHAR(80) NULL,
 submitter_name VARCHAR(80) NULL,
 submitter_ip VARCHAR(64) NULL,
 status VARCHAR(20) NOT NULL DEFAULT 'pending',
 reviewed_at DATETIME NULL,
 created_at DATETIME NOT NULL)`

const backupTable = `CREATE TABLE IF NOT EXISTS backup_settings (
 id CHAR(36) PRIMARY KEY, enabled INT NOT NULL DEFAULT 0, interval_hours INT NOT NULL DEFAULT 24,
 keep_local_count INT NOT NULL DEFAULT 7, webdav_url VARCHAR(500), webdav_username VARCHAR(255),
 webdav_password VARCHAR(512), webdav_path VARCHAR(255), last_run_at DATETIME NULL,
 last_status VARCHAR(32), last_error VARCHAR(500), updated_at DATETIME
)`
const auditTable = `CREATE TABLE IF NOT EXISTS audit_logs (
 id CHAR(36) PRIMARY KEY, tenant_id CHAR(36) NULL, actor_email VARCHAR(180) NULL,
 action VARCHAR(64) NOT NULL, detail VARCHAR(255) NULL, ip VARCHAR(64) NULL, created_at DATETIME NOT NULL)`

const widgetsTable = `CREATE TABLE IF NOT EXISTS tenant_widgets (
tenant_id CHAR(36) NOT NULL PRIMARY KEY, note_content TEXT NULL, todos_json TEXT NULL, updated_at DATETIME NOT NULL)`
const passkeysTable = `CREATE TABLE IF NOT EXISTS passkeys (
id CHAR(36) PRIMARY KEY, tenant_id CHAR(36) NOT NULL, name VARCHAR(80) NOT NULL,
credential_id VARCHAR(512) NOT NULL UNIQUE, public_key_cbor TEXT NOT NULL,
sign_count INTEGER NOT NULL DEFAULT 0, created_at DATETIME NOT NULL, last_used_at DATETIME NULL)`

const apiKeysTable = `CREATE TABLE IF NOT EXISTS api_keys (
 id CHAR(36) PRIMARY KEY, tenant_id CHAR(36) NOT NULL, name VARCHAR(80) NOT NULL,
 key_prefix VARCHAR(16) NOT NULL, key_hash CHAR(64) NOT NULL UNIQUE, scopes VARCHAR(64) NOT NULL,
 expires_at DATETIME NULL, last_used_at DATETIME NULL, revoked_at DATETIME NULL, created_at DATETIME NOT NULL
)`

// AutoSync creates all NestHub tables if missing, adds any newer columns onto legacy
// databases first, and then ensures all indexes exist without altering existing data.
func (s *Store) AutoSync(ctx context.Context) error {
	if s.Dialect == DialectSQLite {
		return s.autoSyncSQLite(ctx)
	}
	if err := s.autoSyncMySQL(ctx); err != nil {
		return err
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='audit_logs' AND index_name='idx_audit_created'`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		_, err := s.DB.ExecContext(ctx, `CREATE INDEX idx_audit_created ON audit_logs(created_at)`)
		return err
	}
	return nil
}

func (s *Store) autoSyncSQLite(ctx context.Context) error {
	tableStmts := []string{
		ai_settingsTable,
		notification_settingsTable,
		link_submissionsTable,
		apiKeysTable,
		widgetsTable,
		`CREATE TABLE IF NOT EXISTS user_sessions (
 id CHAR(36) PRIMARY KEY, tenant_id CHAR(36) NOT NULL,
 user_agent VARCHAR(255) NOT NULL, ip VARCHAR(64) NOT NULL,
 created_at DATETIME NOT NULL,last_seen_at DATETIME NOT NULL,
 expires_at DATETIME NOT NULL,revoked_at DATETIME NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_user_sessions_tenant ON user_sessions(tenant_id)`,
		passkeysTable,
		`CREATE INDEX IF NOT EXISTS idx_passkeys_tenant ON passkeys(tenant_id)`,
		backupTable,
		auditTable,
		`CREATE TABLE IF NOT EXISTS tenants (
			privacy_pin_hash VARCHAR(256) NULL,
			id CHAR(36) NOT NULL PRIMARY KEY,
			name VARCHAR(100) NOT NULL,
			email VARCHAR(180) NULL,
			display_name VARCHAR(80) NULL,
			password_hash VARCHAR(512) NULL,
			token_version INTEGER NOT NULL DEFAULT 0,
			last_login_at DATETIME NULL,
			is_active INTEGER NOT NULL DEFAULT 1,
			is_super_admin INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS folders (
			deleted_at DATETIME NULL,
			is_private TINYINT(1) NOT NULL DEFAULT 0,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			parent_id CHAR(36) NULL,
			name VARCHAR(80) NOT NULL,
			description VARCHAR(255) NULL,
			icon VARCHAR(64) NULL,
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bookmarks (
			deleted_at DATETIME NULL,
			monitor_enabled TINYINT(1) NOT NULL DEFAULT 0,
			last_latency_ms INT NULL,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			folder_id CHAR(36) NULL,
			title VARCHAR(120) NOT NULL,
			url VARCHAR(1024) NOT NULL,
			standby_url VARCHAR(1024) NULL,
			description VARCHAR(500) NULL,
			tags VARCHAR(255) NULL,
			icon_url VARCHAR(1024) NULL,
			font_icon VARCHAR(64) NULL,
			is_pinned INTEGER NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0,
			click_count INTEGER NOT NULL DEFAULT 0,
			last_visited_at DATETIME NULL,
			check_status INTEGER NOT NULL DEFAULT 0,
			last_checked_at DATETIME NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS site_settings (
			wallpaper_mode VARCHAR(20) NULL DEFAULT 'none',
			wallpaper_url VARCHAR(500) NULL,
			wallpaper_blur INT NOT NULL DEFAULT 0,
			wallpaper_overlay INT NOT NULL DEFAULT 30,
			intranet_probe_url VARCHAR(500) NULL,
			intranet_auto_switch TINYINT(1) NOT NULL DEFAULT 0,
			allow_submissions TINYINT(1) NOT NULL DEFAULT 0,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			title VARCHAR(120) NOT NULL,
			subtitle VARCHAR(255) NULL,
			description VARCHAR(500) NULL,
			logo_text VARCHAR(32) NULL,
			logo_url VARCHAR(500) NULL,
			search_placeholder VARCHAR(120) NULL,
			footer_text VARCHAR(255) NULL,
			theme_name VARCHAR(40) NULL,
			mobile_theme_name VARCHAR(40) NULL,
			custom_search_engines TEXT NULL,
			default_search_engine VARCHAR(20) NULL,
			logo_mode VARCHAR(20) NULL,
			show_bottom_dock INTEGER NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS share_links (
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			category_id CHAR(36) NOT NULL,
			share_code VARCHAR(16) NOT NULL,
			access_token VARCHAR(64) NULL,
			password_hash VARCHAR(256) NULL,
			password VARCHAR(32) NULL,
			note VARCHAR(255) NULL,
			expire_at DATETIME NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS smtp_settings (
			id CHAR(36) NOT NULL PRIMARY KEY,
			host VARCHAR(255) NOT NULL DEFAULT '',
			port INTEGER NOT NULL DEFAULT 465,
			use_ssl INTEGER NOT NULL DEFAULT 1,
			username VARCHAR(255) NOT NULL DEFAULT '',
			password VARCHAR(512) NULL,
			from_email VARCHAR(255) NULL,
			from_name VARCHAR(100) NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS transition_settings (
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			is_enabled INTEGER NOT NULL DEFAULT 0,
			visitor_stay_seconds INTEGER NOT NULL DEFAULT 5,
			admin_stay_seconds INTEGER NOT NULL DEFAULT 1,
			ad_script_1 VARCHAR(2000) NULL,
			ad_script_2 VARCHAR(2000) NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS password_reset_tokens (
			id CHAR(36) NOT NULL PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			token VARCHAR(128) NOT NULL,
			expires_at DATETIME NOT NULL,
			is_used INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL
		)`,
	}

	for _, stmt := range tableStmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("sqlite create table failed: %w", err)
		}
	}

	// Ensure newer columns exist on upgraded SQLite DBs BEFORE creating indexes
	sqliteCols := []struct {
		table, col, def string
	}{
		{"tenants", "token_version", "INTEGER NOT NULL DEFAULT 0"},
		{"bookmarks", "standby_url", "VARCHAR(1024) NULL"},
		{"bookmarks", "font_icon", "VARCHAR(64) NULL"},
		{"bookmarks", "check_status", "INTEGER NOT NULL DEFAULT 0"},
		{"bookmarks", "last_checked_at", "DATETIME NULL"},
		{"tenants", "privacy_pin_hash", "VARCHAR(256) NULL"},
		{"folders", "deleted_at", "DATETIME NULL"},
		{"folders", "is_private", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"bookmarks", "deleted_at", "DATETIME NULL"},
		{"bookmarks", "monitor_enabled", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"bookmarks", "last_latency_ms", "INT NULL"},
		{"site_settings", "wallpaper_mode", "VARCHAR(20) NULL DEFAULT 'none'"},
		{"site_settings", "wallpaper_url", "VARCHAR(500) NULL"},
		{"site_settings", "wallpaper_blur", "INT NOT NULL DEFAULT 0"},
		{"site_settings", "wallpaper_overlay", "INT NOT NULL DEFAULT 30"},
		{"site_settings", "intranet_probe_url", "VARCHAR(500) NULL"},
		{"site_settings", "intranet_auto_switch", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"site_settings", "allow_submissions", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"site_settings", "custom_search_engines", "TEXT NULL"},
		{"site_settings", "mobile_theme_name", "VARCHAR(40) NULL"},
		{"site_settings", "default_search_engine", "VARCHAR(20) NULL"},
		{"site_settings", "logo_mode", "VARCHAR(20) NULL"},
		{"site_settings", "show_bottom_dock", "INTEGER NULL"},
		{"tenants", "totp_secret", "VARCHAR(128) NULL"},
		{"tenants", "totp_enabled", "INT NOT NULL DEFAULT 0"},
		{"tenants", "totp_recovery_hashes", "TEXT NULL"},
		{"ai_settings", "custom_prompt", "VARCHAR(1000) NULL"},
		{"share_links", "view_count", "INT NOT NULL DEFAULT 0"},
		{"share_links", "max_views", "INT NULL"},
		{"share_links", "last_viewed_at", "DATETIME NULL"},
		{"share_links", "access_token", "VARCHAR(64) NULL"},
		{"share_links", "password_hash", "VARCHAR(256) NULL"},
	}
	for _, c := range sqliteCols {
		exists, err := s.sqliteColumnExists(ctx, c.table, c.col)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := s.DB.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", c.table, c.col, c.def)); err != nil {
				return fmt.Errorf("sqlite add column %s.%s: %w", c.table, c.col, err)
			}
		}
	}

	indexStmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_folder_tenant_scope ON folders (tenant_id, parent_id)`,
		`CREATE INDEX IF NOT EXISTS idx_bookmark_tenant_scope ON bookmarks (tenant_id, folder_id)`,
		`CREATE INDEX IF NOT EXISTS idx_site_setting_tenant ON site_settings (tenant_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_share_access_token ON share_links (access_token)`,
		`CREATE INDEX IF NOT EXISTS idx_share_tenant_created ON share_links (tenant_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_transition_setting_tenant ON transition_settings (tenant_id)`,
		`CREATE INDEX IF NOT EXISTS idx_reset_user_used ON password_reset_tokens (user_id, is_used)`,
		`CREATE INDEX IF NOT EXISTS idx_reset_token ON password_reset_tokens (token)`,
	}
	for _, stmt := range indexStmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("sqlite create index failed: %w", err)
		}
	}

	return nil
}

func (s *Store) sqliteColumnExists(ctx context.Context, table, column string) (bool, error) {
	rows, err := s.DB.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) autoSyncMySQL(ctx context.Context) error {
	stmts := []string{
		ai_settingsTable,
		notification_settingsTable,
		link_submissionsTable,
		apiKeysTable,
		`CREATE TABLE IF NOT EXISTS tenant_widgets (
			tenant_id CHAR(36) NOT NULL PRIMARY KEY,
			note_content MEDIUMTEXT NULL,
			todos_json MEDIUMTEXT NULL,
			updated_at DATETIME NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS user_sessions (
 id CHAR(36) PRIMARY KEY, tenant_id CHAR(36) NOT NULL,
 user_agent VARCHAR(255) NOT NULL, ip VARCHAR(64) NOT NULL,
 created_at DATETIME NOT NULL,last_seen_at DATETIME NOT NULL,
 expires_at DATETIME NOT NULL,revoked_at DATETIME NULL, INDEX idx_user_sessions_tenant (tenant_id))`,
		`CREATE TABLE IF NOT EXISTS passkeys (
			id CHAR(36) NOT NULL PRIMARY KEY, tenant_id CHAR(36) NOT NULL,
			name VARCHAR(80) NOT NULL,
			credential_id VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
			public_key_cbor TEXT NOT NULL, sign_count INTEGER UNSIGNED NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL, last_used_at DATETIME NULL,
			INDEX idx_passkeys_tenant (tenant_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		backupTable,
		auditTable,
		`CREATE TABLE IF NOT EXISTS tenants (
			privacy_pin_hash VARCHAR(256) NULL,
			id CHAR(36) NOT NULL PRIMARY KEY,
			name VARCHAR(100) NOT NULL,
			email VARCHAR(180) NULL,
			display_name VARCHAR(80) NULL,
			password_hash VARCHAR(512) NULL,
			token_version INT NOT NULL DEFAULT 0,
			last_login_at DATETIME(6) NULL,
			is_active TINYINT(1) NOT NULL DEFAULT 1,
			is_super_admin TINYINT(1) NOT NULL DEFAULT 0,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS folders (
			deleted_at DATETIME NULL,
			is_private TINYINT(1) NOT NULL DEFAULT 0,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			parent_id CHAR(36) NULL,
			name VARCHAR(80) NOT NULL,
			description VARCHAR(255) NULL,
			icon VARCHAR(64) NULL,
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			INDEX idx_folder_tenant_scope (tenant_id, parent_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS bookmarks (
			deleted_at DATETIME NULL,
			monitor_enabled TINYINT(1) NOT NULL DEFAULT 0,
			last_latency_ms INT NULL,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			folder_id CHAR(36) NULL,
			title VARCHAR(120) NOT NULL,
			url VARCHAR(1024) NOT NULL,
			standby_url VARCHAR(1024) NULL,
			description VARCHAR(500) NULL,
			tags VARCHAR(255) NULL,
			icon_url VARCHAR(1024) NULL,
			font_icon VARCHAR(64) NULL,
			is_pinned TINYINT(1) NOT NULL DEFAULT 0,
			sort_order INT NOT NULL DEFAULT 0,
			click_count INT NOT NULL DEFAULT 0,
			last_visited_at DATETIME(6) NULL,
			check_status INT NOT NULL DEFAULT 0,
			last_checked_at DATETIME(6) NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			INDEX idx_bookmark_tenant_scope (tenant_id, folder_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS site_settings (
			wallpaper_mode VARCHAR(20) NULL DEFAULT 'none',
			wallpaper_url VARCHAR(500) NULL,
			wallpaper_blur INT NOT NULL DEFAULT 0,
			wallpaper_overlay INT NOT NULL DEFAULT 30,
			intranet_probe_url VARCHAR(500) NULL,
			intranet_auto_switch TINYINT(1) NOT NULL DEFAULT 0,
			allow_submissions TINYINT(1) NOT NULL DEFAULT 0,
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			title VARCHAR(120) NOT NULL,
			subtitle VARCHAR(255) NULL,
			description VARCHAR(500) NULL,
			logo_text VARCHAR(32) NULL,
			logo_url VARCHAR(500) NULL,
			search_placeholder VARCHAR(120) NULL,
			footer_text VARCHAR(255) NULL,
			theme_name VARCHAR(40) NULL,
			mobile_theme_name VARCHAR(40) NULL,
			custom_search_engines TEXT NULL,
			default_search_engine VARCHAR(20) NULL,
			logo_mode VARCHAR(20) NULL,
			show_bottom_dock TINYINT(1) NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			INDEX idx_site_setting_tenant (tenant_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS share_links (
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			category_id CHAR(36) NOT NULL,
			share_code VARCHAR(16) NOT NULL,
			access_token VARCHAR(64) NULL,
			password_hash VARCHAR(256) NULL,
			password VARCHAR(32) NULL,
			note VARCHAR(255) NULL,
			expire_at DATETIME(6) NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			UNIQUE INDEX idx_share_access_token (access_token),
			INDEX idx_share_tenant_created (tenant_id, created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS smtp_settings (
			id CHAR(36) NOT NULL PRIMARY KEY,
			host VARCHAR(255) NOT NULL DEFAULT '',
			port INT NOT NULL DEFAULT 465,
			use_ssl TINYINT(1) NOT NULL DEFAULT 1,
			username VARCHAR(255) NOT NULL DEFAULT '',
			password VARCHAR(512) NULL,
			from_email VARCHAR(255) NULL,
			from_name VARCHAR(100) NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS transition_settings (
			id CHAR(36) NOT NULL PRIMARY KEY,
			tenant_id CHAR(36) NOT NULL,
			is_enabled TINYINT(1) NOT NULL DEFAULT 0,
			visitor_stay_seconds INT NOT NULL DEFAULT 5,
			admin_stay_seconds INT NOT NULL DEFAULT 1,
			ad_script_1 VARCHAR(2000) NULL,
			ad_script_2 VARCHAR(2000) NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			INDEX idx_transition_setting_tenant (tenant_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS password_reset_tokens (
			id CHAR(36) NOT NULL PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			token VARCHAR(128) NOT NULL,
			expires_at DATETIME(6) NOT NULL,
			is_used TINYINT(1) NOT NULL DEFAULT 0,
			created_at DATETIME(6) NOT NULL,
			INDEX idx_reset_user_used (user_id, is_used),
			INDEX idx_reset_token (token)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	}

	for _, stmt := range stmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("mysql ddl failed: %w", err)
		}
	}

	mysqlCols := []struct {
		table, col, def string
	}{
		{"tenants", "token_version", "INT NOT NULL DEFAULT 0"},
		{"bookmarks", "standby_url", "VARCHAR(1024) NULL"},
		{"bookmarks", "font_icon", "VARCHAR(64) NULL"},
		{"bookmarks", "check_status", "INT NOT NULL DEFAULT 0"},
		{"bookmarks", "last_checked_at", "DATETIME(6) NULL"},
		{"tenants", "privacy_pin_hash", "VARCHAR(256) NULL"},
		{"folders", "deleted_at", "DATETIME NULL"},
		{"folders", "is_private", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"bookmarks", "deleted_at", "DATETIME NULL"},
		{"bookmarks", "monitor_enabled", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"bookmarks", "last_latency_ms", "INT NULL"},
		{"site_settings", "wallpaper_mode", "VARCHAR(20) NULL DEFAULT 'none'"},
		{"site_settings", "wallpaper_url", "VARCHAR(500) NULL"},
		{"site_settings", "wallpaper_blur", "INT NOT NULL DEFAULT 0"},
		{"site_settings", "wallpaper_overlay", "INT NOT NULL DEFAULT 30"},
		{"site_settings", "intranet_probe_url", "VARCHAR(500) NULL"},
		{"site_settings", "intranet_auto_switch", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"site_settings", "allow_submissions", "TINYINT(1) NOT NULL DEFAULT 0"},
		{"site_settings", "custom_search_engines", "TEXT NULL"},
		{"site_settings", "mobile_theme_name", "VARCHAR(40) NULL"},
		{"site_settings", "default_search_engine", "VARCHAR(20) NULL"},
		{"site_settings", "logo_mode", "VARCHAR(20) NULL"},
		{"site_settings", "show_bottom_dock", "TINYINT(1) NULL"},
		{"tenants", "totp_secret", "VARCHAR(128) NULL"},
		{"tenants", "totp_enabled", "INT NOT NULL DEFAULT 0"},
		{"tenants", "totp_recovery_hashes", "TEXT NULL"},
		{"ai_settings", "custom_prompt", "VARCHAR(1000) NULL"},
		{"share_links", "view_count", "INT NOT NULL DEFAULT 0"},
		{"share_links", "max_views", "INT NULL"},
		{"share_links", "last_viewed_at", "DATETIME NULL"},
		{"share_links", "access_token", "VARCHAR(64) NULL"},
		{"share_links", "password_hash", "VARCHAR(256) NULL"},
	}
	for _, c := range mysqlCols {
		var count int
		err := s.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
			c.table, c.col,
		).Scan(&count)
		if err != nil {
			return err
		}
		if count == 0 {
			if _, err := s.DB.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", c.table, c.col, c.def)); err != nil {
				return fmt.Errorf("mysql add column %s.%s: %w", c.table, c.col, err)
			}
		}
	}

	// Ensure idx_share_access_token exists on upgraded MySQL tables
	var idxCount int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'share_links' AND index_name = 'idx_share_access_token'`,
	).Scan(&idxCount); err == nil && idxCount == 0 {
		_, _ = s.DB.ExecContext(ctx, `CREATE UNIQUE INDEX idx_share_access_token ON share_links (access_token)`)
	}

	return nil
}
