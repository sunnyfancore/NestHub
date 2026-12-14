package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"
	"nesthub/internal/config"
)

type Dialect string

const (
	DialectSQLite Dialect = "sqlite"
	DialectMySQL  Dialect = "mysql"
)

type Store struct {
	DB      *sql.DB
	ReadDB  *sql.DB
	Dialect Dialect
}

// Open opens either SQLite (modernc.org/sqlite) or MySQL (go-sql-driver/mysql)
// from .NET-compatible configuration strings.
func Open(cfg config.DatabaseConfig) (*Store, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" || provider == "sqlite" || provider == "sqlite3" {
		return OpenSQLite(cfg.ConnectionString)
	}
	if provider == "mysql" || provider == "mariadb" {
		return OpenMySQL(cfg.ConnectionString)
	}
	return nil, fmt.Errorf("unsupported database provider: %s", cfg.Provider)
}

func OpenSQLite(connStr string) (*Store, error) {
	path := ExtractSQLitePath(connStr)
	if path == "" {
		path = "AppData/nesthub.db"
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create sqlite directory %q: %w", dir, err)
			}
		}
	}

	dsn := path
	if path != ":memory:" {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn = dsn + sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(OFF)"
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles concurrent writers most reliably through a single pooled connection in Go.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	store := &Store{DB: sqlDB, ReadDB: sqlDB, Dialect: DialectSQLite}
	base, query, _ := strings.Cut(path, "?")
	params, _ := url.ParseQuery(query)
	if base == ":memory:" || base == "file::memory:" || params.Get("mode") == "memory" {
		return store, nil
	}
	reader, err := sql.Open("sqlite", dsn+"&_pragma=query_only(true)")
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("open sqlite reader: %w", err)
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)
	store.ReadDB = reader
	if err := reader.Ping(); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("ping sqlite reader: %w", err)
	}
	return store, nil
}

func OpenMySQL(connStr string) (*Store, error) {
	dsn, err := BuildMySQLDSN(connStr)
	if err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping mysql: %w", err)
	}

	return &Store{DB: sqlDB, ReadDB: sqlDB, Dialect: DialectMySQL}, nil
}

// Read returns the query pool, falling back to the primary for single-pool stores.
func (s *Store) Read() *sql.DB {
	if s.ReadDB != nil {
		return s.ReadDB
	}
	return s.DB
}

// Close releases both pools exactly once.
func (s *Store) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	if s.Read() != s.DB {
		return errors.Join(s.ReadDB.Close(), s.DB.Close())
	}
	return s.DB.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	return s.DB.PingContext(ctx)
}

// TimeArg formats a UTC time value for parameter binding in the active dialect.
func (s *Store) TimeArg(t time.Time) any {
	utc := t.UTC()
	if s.Dialect == DialectSQLite {
		return utc.Format("2006-01-02 15:04:05.0000000")
	}
	return utc
}

// NullableTimeArg formats a nullable UTC time value for parameter binding.
func (s *Store) NullableTimeArg(t *time.Time) any {
	if t == nil {
		return nil
	}
	return s.TimeArg(*t)
}

// ExtractSQLitePath parses ADO.NET SQLite connection strings like "Data Source=/app/AppData/nesthub.db;Pooling=false".
func ExtractSQLitePath(connStr string) string {
	trimmed := strings.TrimSpace(connStr)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "=") {
		return trimmed
	}
	for _, part := range strings.Split(trimmed, ";") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		v = strings.Trim(v, `"'`)
		if k == "data source" || k == "datasource" || k == "filename" {
			return v
		}
	}
	return trimmed
}

// BuildMySQLDSN converts an ADO.NET MySQL connection string into a go-sql-driver/mysql DSN,
// or passes through an existing Go DSN if it already contains "@tcp(".
func BuildMySQLDSN(connStr string) (string, error) {
	trimmed := strings.TrimSpace(connStr)
	if trimmed == "" {
		return "", fmt.Errorf("empty mysql connection string")
	}
	if strings.Contains(trimmed, "@tcp(") || strings.Contains(trimmed, "@unix(") {
		return trimmed, nil
	}

	host := "localhost"
	port := "3306"
	database := ""
	user := ""
	password := ""
	charset := "utf8mb4"
	sslMode := ""

	for _, part := range strings.Split(trimmed, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		switch k {
		case "server", "host", "data source", "datasource", "addr", "address":
			host = v
		case "port":
			port = v
		case "database", "initial catalog":
			database = v
		case "user id", "uid", "user", "username":
			user = v
		case "password", "pwd":
			password = v
		case "charset", "character set":
			if v != "" {
				charset = v
			}
		case "sslmode", "ssl mode":
			sslMode = strings.ToLower(v)
		}
	}

	mc := mysql.NewConfig()
	mc.User = user
	mc.Passwd = password
	mc.Net = "tcp"
	mc.Addr = host + ":" + port
	mc.DBName = database
	mc.ParseTime = true
	mc.Loc = time.UTC
	mc.AllowNativePasswords = true
	mc.Params = map[string]string{
		"charset": charset,
	}
	switch sslMode {
	case "none", "disabled", "false":
		mc.TLSConfig = "false"
	case "preferred":
		mc.TLSConfig = "preferred"
	case "required", "verifyca", "verifyfull", "true":
		mc.TLSConfig = "true"
	case "skip-verify":
		mc.TLSConfig = "skip-verify"
	}

	return mc.FormatDSN(), nil
}

// ParseTime converts a SQLite string/[]byte/int64 or MySQL time.Time column into a UTC time.Time.
func ParseTime(raw any) (time.Time, bool) {
	if raw == nil {
		return time.Time{}, false
	}
	switch v := raw.(type) {
	case time.Time:
		if v.IsZero() {
			return time.Time{}, false
		}
		return v.UTC(), true
	case []byte:
		return parseTimeString(string(v))
	case string:
		return parseTimeString(v)
	case int64:
		if v == 0 {
			return time.Time{}, false
		}
		return time.Unix(v, 0).UTC(), true
	default:
		return parseTimeString(fmt.Sprint(v))
	}
}

func parseTimeString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ScanBool handles SQLite integer/bool/string and MySQL tinyint/[]byte representations.
func ScanBool(raw any) bool {
	if raw == nil {
		return false
	}
	switch v := raw.(type) {
	case bool:
		return v
	case int64:
		return v != 0
	case int:
		return v != 0
	case uint64:
		return v != 0
	case []byte:
		if len(v) == 1 && (v[0] == 0 || v[0] == 1) {
			return v[0] == 1
		}
		b, err := strconv.ParseBool(strings.TrimSpace(string(v)))
		return err == nil && b
	case string:
		s := strings.TrimSpace(strings.ToLower(v))
		return s == "1" || s == "true" || s == "yes"
	default:
		return false
	}
}

// ScanNullableBool handles nullable boolean columns.
func ScanNullableBool(raw any) *bool {
	if raw == nil {
		return nil
	}
	b := ScanBool(raw)
	return &b
}

// NullStringPtr converts sql.NullString to *string.
func NullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

// NullTimePtr converts an arbitrary scanned value to *time.Time (UTC).
func NullTimePtr(raw any) *time.Time {
	t, ok := ParseTime(raw)
	if !ok {
		return nil
	}
	return &t
}
