package config

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type DatabaseConfig struct {
	Provider          string `json:"Provider"`
	ConnectionString  string `json:"ConnectionString"`
	AutoSyncStructure bool   `json:"AutoSyncStructure"`
}

type SuperAdminConfig struct {
	Email       string `json:"Email"`
	Password    string `json:"Password"`
	DisplayName string `json:"DisplayName"`
}

type JwtConfig struct {
	Issuer      string `json:"Issuer"`
	Audience    string `json:"Audience"`
	SecretKey   string `json:"SecretKey"`
	ExpireHours int    `json:"ExpireHours"`
}

type AppConfig struct {
	HealthCheckIntervalHours int      `json:"HealthCheckIntervalHours"`
	TrustedProxies           []string `json:"TrustedProxies"`
	PublicBaseUrl            string   `json:"PublicBaseUrl"`
}

type CorsConfig struct {
	AllowedOrigins []string `json:"AllowedOrigins"`
}

type UpdatesConfig struct {
	ManifestPublicKey string `json:"ManifestPublicKey"`
	Enabled           bool   `json:"Enabled"`
	DataPath          string `json:"DataPath"`
	ProxyUrl          string `json:"ProxyUrl"`
	MirrorUrl         string `json:"MirrorUrl"`
}

type MigrationConfig struct {
	MySqlConnectionString string `json:"MySqlConnectionString"`
	SqlitePath            string `json:"SqlitePath"`
}

type Config struct {
	ListenAddr    string
	Environment   string
	BuildRevision string
	AppLauncher   bool
	WebRoot       string
	Database      DatabaseConfig   `json:"Database"`
	SuperAdmin    SuperAdminConfig `json:"SuperAdmin"`
	Jwt           JwtConfig        `json:"Jwt"`
	App           AppConfig        `json:"App"`
	Cors          CorsConfig       `json:"Cors"`
	Updates       UpdatesConfig    `json:"Updates"`
	Migration     MigrationConfig  `json:"Migration"`
}

func Default() *Config {
	return &Config{
		ListenAddr:  ":5186",
		Environment: "Production",
		WebRoot:     "wwwroot",
		Database: DatabaseConfig{
			Provider:          "Sqlite",
			ConnectionString:  "Data Source=AppData/nesthub.db",
			AutoSyncStructure: true,
		},
		SuperAdmin: SuperAdminConfig{
			Email:       "admin@example.com",
			Password:    "your_password",
			DisplayName: "超级管理员",
		},
		Jwt: JwtConfig{
			Issuer:      "NestHub.Api",
			Audience:    "NestHub.Web",
			SecretKey:   "ReplaceThisWithYourOwnSecretKeyAtLeast32Chars!!",
			ExpireHours: 720,
		},
		App: AppConfig{HealthCheckIntervalHours: 24},
		Cors: CorsConfig{
			AllowedOrigins: []string{"http://localhost:5173"},
		},
		Updates: UpdatesConfig{
			Enabled:  false,
			DataPath: "AppData",
		},
	}
}

func Load() *Config {
	cfg := Default()

	env := firstNonEmpty(
		os.Getenv("ASPNETCORE_ENVIRONMENT"),
		os.Getenv("DOTNET_ENVIRONMENT"),
		os.Getenv("NESTHUB_ENV"),
		"Production",
	)
	cfg.Environment = env

	// Load appsettings.json and appsettings.{Env}.json if present in CWD or executable dir.
	for _, baseDir := range candidateDirs() {
		loadJSONFile(filepath.Join(baseDir, "appsettings.json"), cfg)
		loadJSONFile(filepath.Join(baseDir, "appsettings."+env+".json"), cfg)
	}

	// Environment variable overrides (.NET double-underscore convention + standard vars)
	if v := strings.TrimSpace(os.Getenv("ASPNETCORE_URLS")); v != "" {
		cfg.ListenAddr = parseListenAddr(v)
	} else if v := strings.TrimSpace(os.Getenv("NESTHUB_LISTEN_ADDR")); v != "" {
		cfg.ListenAddr = v
	} else if v := strings.TrimSpace(os.Getenv("PORT")); v != "" {
		if strings.HasPrefix(v, ":") {
			cfg.ListenAddr = v
		} else {
			cfg.ListenAddr = ":" + v
		}
	}

	if v := strings.TrimSpace(os.Getenv("NESTHUB_WEBROOT")); v != "" {
		cfg.WebRoot = v
	} else if _, err := os.Stat("wwwroot"); err != nil {
		if exe, exeErr := os.Executable(); exeErr == nil {
			cand := filepath.Join(filepath.Dir(exe), "wwwroot")
			if _, statErr := os.Stat(cand); statErr == nil {
				cfg.WebRoot = cand
			}
		}
	}

	applyEnvString("Database__Provider", &cfg.Database.Provider)
	applyEnvString("Database__ConnectionString", &cfg.Database.ConnectionString)
	applyEnvBool("Database__AutoSyncStructure", &cfg.Database.AutoSyncStructure)

	applyEnvString("SuperAdmin__Email", &cfg.SuperAdmin.Email)
	applyEnvString("SuperAdmin__Password", &cfg.SuperAdmin.Password)
	applyEnvString("SuperAdmin__DisplayName", &cfg.SuperAdmin.DisplayName)

	applyEnvString("Jwt__Issuer", &cfg.Jwt.Issuer)
	applyEnvString("Jwt__Audience", &cfg.Jwt.Audience)
	applyEnvString("Jwt__SecretKey", &cfg.Jwt.SecretKey)
	applyEnvInt("Jwt__ExpireHours", &cfg.Jwt.ExpireHours)

	applyEnvInt("App__HealthCheckIntervalHours", &cfg.App.HealthCheckIntervalHours)
	applyEnvString("App__PublicBaseUrl", &cfg.App.PublicBaseUrl)

	applyEnvBool("Updates__Enabled", &cfg.Updates.Enabled)
	applyEnvString("Updates__ManifestPublicKey", &cfg.Updates.ManifestPublicKey)
	applyEnvString("Updates__DataPath", &cfg.Updates.DataPath)
	applyEnvString("Updates__ProxyUrl", &cfg.Updates.ProxyUrl)
	applyEnvString("Updates__MirrorUrl", &cfg.Updates.MirrorUrl)

	applyEnvString("Migration__MySqlConnectionString", &cfg.Migration.MySqlConnectionString)
	applyEnvString("Migration__SqlitePath", &cfg.Migration.SqlitePath)

	cfg.BuildRevision = strings.TrimSpace(os.Getenv("NESTHUB_BUILD_REVISION"))
	cfg.AppLauncher = parseBool(os.Getenv("NESTHUB_APP_LAUNCHER"))

	if proxies := loadListEnv("App__TrustedProxies"); len(proxies) > 0 {
		cfg.App.TrustedProxies = proxies
	}
	// CORS origins from Cors__AllowedOrigins__0, __1... or comma-separated Cors__AllowedOrigins
	if origins := loadListEnv("Cors__AllowedOrigins"); len(origins) > 0 {
		cfg.Cors.AllowedOrigins = origins
	}

	if cfg.Jwt.ExpireHours <= 0 {
		cfg.Jwt.ExpireHours = 720
	}
	if strings.TrimSpace(cfg.SuperAdmin.DisplayName) == "" {
		cfg.SuperAdmin.DisplayName = "超级管理员"
	}
	if strings.TrimSpace(cfg.Updates.DataPath) == "" {
		cfg.Updates.DataPath = "AppData"
	}

	return cfg
}

func candidateDirs() []string {
	dirs := []string{}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if len(dirs) == 0 || !strings.EqualFold(dirs[0], exeDir) {
			dirs = append(dirs, exeDir)
		}
	}
	return dirs
}

func loadJSONFile(path string, target *Config) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, target)
}

func applyEnvString(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

func applyEnvBool(key string, dst *bool) {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		*dst = parseBool(v)
	}
}

func applyEnvInt(key string, dst *int) {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			*dst = n
		}
	}
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func loadListEnv(key string) []string {
	type indexed struct {
		idx int
		val string
	}
	var items []indexed
	prefix := key + "__"
	for _, kv := range os.Environ() {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k, v := parts[0], strings.TrimSpace(parts[1])
		if v == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(k), strings.ToLower(prefix)) {
			suffix := k[len(prefix):]
			if idx, err := strconv.Atoi(suffix); err == nil {
				items = append(items, indexed{idx: idx, val: v})
			}
		}
	}
	if len(items) > 0 {
		sort.Slice(items, func(i, j int) bool { return items[i].idx < items[j].idx })
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.val)
		}
		return out
	}
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// parseListenAddr converts ASPNETCORE_URLS such as "http://+:8080;http://localhost:5186" into ":8080".
func parseListenAddr(raw string) string {
	first := strings.TrimSpace(strings.Split(raw, ";")[0])
	if first == "" {
		return ":5186"
	}
	if !strings.Contains(first, "://") {
		return first
	}
	normalized := strings.ReplaceAll(first, "://+:", "://0.0.0.0:")
	normalized = strings.ReplaceAll(normalized, "://*:", "://0.0.0.0:")
	u, err := url.Parse(normalized)
	if err != nil {
		return ":8080"
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	if host == "" || host == "0.0.0.0" || host == "+" || host == "*" {
		return ":" + port
	}
	return host + ":" + port
}
