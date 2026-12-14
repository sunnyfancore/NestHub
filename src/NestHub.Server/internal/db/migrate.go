package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type tableCopySpec struct {
	name    string
	columns []string
}

var allTables = []tableCopySpec{
	{
		name:    "tenants",
		columns: []string{"id", "name", "email", "display_name", "password_hash", "token_version", "last_login_at", "is_active", "is_super_admin", "created_at", "updated_at"},
	},
	{
		name:    "folders",
		columns: []string{"id", "tenant_id", "parent_id", "name", "description", "icon", "sort_order", "created_at", "updated_at"},
	},
	{
		name:    "bookmarks",
		columns: []string{"id", "tenant_id", "folder_id", "title", "url", "standby_url", "description", "tags", "icon_url", "font_icon", "is_pinned", "sort_order", "click_count", "last_visited_at", "check_status", "last_checked_at", "created_at", "updated_at"},
	},
	{
		name:    "site_settings",
		columns: []string{"id", "tenant_id", "title", "subtitle", "description", "logo_text", "logo_url", "search_placeholder", "footer_text", "theme_name", "mobile_theme_name", "default_search_engine", "logo_mode", "show_bottom_dock", "created_at", "updated_at"},
	},
	{
		name:    "share_links",
		columns: []string{"id", "tenant_id", "category_id", "share_code", "access_token", "password_hash", "password", "note", "expire_at", "created_at", "updated_at"},
	},
	{
		name:    "smtp_settings",
		columns: []string{"id", "host", "port", "use_ssl", "username", "password", "from_email", "from_name", "created_at", "updated_at"},
	},
	{
		name:    "transition_settings",
		columns: []string{"id", "tenant_id", "is_enabled", "visitor_stay_seconds", "admin_stay_seconds", "ad_script_1", "ad_script_2", "created_at", "updated_at"},
	},
	{
		name:    "password_reset_tokens",
		columns: []string{"id", "user_id", "token", "expires_at", "is_used", "created_at"},
	},
}

// CopyAll copies all 8 NestHub tables from src to dst inside transactions, preserving every column verbatim.
func CopyAll(ctx context.Context, src, dst *Store) (map[string]int, error) {
	if err := dst.AutoSync(ctx); err != nil {
		return nil, err
	}

	readTx, err := src.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		// Some drivers ignore ReadOnly; fallback to standard BeginTx.
		readTx, err = src.DB.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("begin source tx: %w", err)
		}
	}
	defer readTx.Rollback()

	writeTx, err := dst.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin target tx: %w", err)
	}
	defer writeTx.Rollback()

	counts := make(map[string]int, len(allTables))
	for _, spec := range allTables {
		n, err := copyTable(ctx, readTx, writeTx, dst, spec)
		if err != nil {
			return nil, fmt.Errorf("copy table %s: %w", spec.name, err)
		}
		counts[spec.name] = n
	}

	if err := writeTx.Commit(); err != nil {
		return nil, fmt.Errorf("commit target tx: %w", err)
	}
	_ = readTx.Commit()
	return counts, nil
}

func copyTable(ctx context.Context, readTx, writeTx *sql.Tx, dst *Store, spec tableCopySpec) (int, error) {
	colList := strings.Join(spec.columns, ", ")
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(spec.columns)), ", ")

	rows, err := readTx.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s", colList, spec.name))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	insertSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", spec.name, colList, placeholders)
	stmt, err := writeTx.PrepareContext(ctx, insertSQL)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	count := 0
	vals := make([]any, len(spec.columns))
	ptrs := make([]any, len(spec.columns))
	for i := range vals {
		ptrs[i] = &vals[i]
	}

	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return count, err
		}
		args := make([]any, len(spec.columns))
		for i, col := range spec.columns {
			v := vals[i]
			if v == nil {
				args[i] = nil
				continue
			}
			if isTimeColumn(col) {
				if t, ok := ParseTime(v); ok {
					args[i] = dst.TimeArg(t)
				} else {
					args[i] = nil
				}
				continue
			}
			if isBoolColumn(col) {
				if ScanBool(v) {
					args[i] = 1
				} else {
					args[i] = 0
				}
				continue
			}
			if b, ok := v.([]byte); ok {
				args[i] = string(b)
			} else {
				args[i] = v
			}
		}
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

func isTimeColumn(name string) bool {
	return strings.HasSuffix(name, "_at")
}

func isBoolColumn(name string) bool {
	switch name {
	case "is_active", "is_super_admin", "is_pinned", "use_ssl", "is_enabled", "is_used", "show_bottom_dock":
		return true
	default:
		return false
	}
}

// MigrateMySQLToSQLite runs the CLI migration from MySQL into a brand-new SQLite database file
// using an atomic temp-file swap.
func MigrateMySQLToSQLite(ctx context.Context, mysqlConnStr, sqlitePath string) (map[string]int, error) {
	if strings.TrimSpace(mysqlConnStr) == "" {
		return nil, fmt.Errorf("missing MySQL connection string (Migration__MySqlConnectionString)")
	}
	if strings.TrimSpace(sqlitePath) == "" {
		sqlitePath = "AppData/nesthub.db"
	}
	if _, err := os.Stat(sqlitePath); err == nil {
		return nil, fmt.Errorf("target SQLite file %q already exists; move or remove it first", sqlitePath)
	}
	if err := os.MkdirAll(filepath.Dir(sqlitePath), 0o755); err != nil {
		return nil, err
	}

	src, err := OpenMySQL(mysqlConnStr)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	tempPath := sqlitePath + ".migrating"
	_ = os.Remove(tempPath)

	dst, err := OpenSQLite(tempPath)
	if err != nil {
		return nil, err
	}

	counts, err := CopyAll(ctx, src, dst)
	closeErr := dst.Close()
	if err != nil {
		_ = os.Remove(tempPath)
		return nil, err
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return nil, closeErr
	}

	// Clean up WAL sidecars if any before renaming
	_ = os.Remove(tempPath + "-wal")
	_ = os.Remove(tempPath + "-shm")

	if err := os.Rename(tempPath, sqlitePath); err != nil {
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("finalize sqlite file: %w", err)
	}
	return counts, nil
}
