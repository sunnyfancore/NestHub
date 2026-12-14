package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nesthub/internal/cache"
	"nesthub/internal/config"
	"nesthub/internal/db"
	"nesthub/internal/httpapi"
)

func main() {
	cfg := config.Load()

	// CLI mode: --migrate-mysql-to-sqlite
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(arg, "--migrate-mysql-to-sqlite") {
			mysqlConn := cfg.Migration.MySqlConnectionString
			if strings.TrimSpace(mysqlConn) == "" {
				mysqlConn = cfg.Database.ConnectionString
			}
			sqlitePath := cfg.Migration.SqlitePath
			if strings.TrimSpace(sqlitePath) == "" {
				sqlitePath = filepath.Join("AppData", "nesthub.db")
			}
			log.Printf("Starting MySQL -> SQLite migration into %s ...", sqlitePath)
			counts, err := db.MigrateMySQLToSQLite(context.Background(), mysqlConn, sqlitePath)
			if err != nil {
				log.Fatalf("Migration failed: %v", err)
			}
			for table, count := range counts {
				log.Printf("  %s: %d rows", table, count)
			}
			log.Printf("Migration completed successfully.")
			return
		}
	}

	store, err := db.Open(cfg.Database)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer store.Close()

	initCtx, initCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if cfg.Database.AutoSyncStructure {
		if err := store.AutoSync(initCtx); err != nil {
			initCancel()
			log.Fatalf("Failed to sync database schema: %v", err)
		}
	}
	if err := store.Seed(initCtx, cfg.SuperAdmin); err != nil {
		initCancel()
		log.Fatalf("Failed to seed database: %v", err)
	}

	portalCache := cache.NewPortalCache()
	sessionCache := cache.NewSessionCache(store)
	uploadDir := filepath.Join(cfg.Updates.DataPath, "uploads")
	_ = os.MkdirAll(uploadDir, 0o755)

	stopCh := make(chan struct{}, 1)
	triggerShutdown := func() {
		select {
		case stopCh <- struct{}{}:
		default:
		}
	}

	apiServer := httpapi.NewServer(cfg, store, portalCache, sessionCache, uploadDir, triggerShutdown)
	if err := apiServer.ShareService().UpgradeLegacy(initCtx); err != nil {
		log.Printf("Warning: legacy share migration error: %v", err)
	}
	initCancel()

	backupCtx, stopBackup := context.WithCancel(context.Background())
	backupDone := make(chan struct{})
	go func() {
		defer close(backupDone)
		healthDone := make(chan struct{})
		go func() { defer close(healthDone); apiServer.ScheduleHealth(backupCtx) }()
		apiServer.ScheduleBackups(backupCtx)
		<-healthDone
	}()
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiServer.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("NestHub Go server listening on %s (db=%s, env=%s, webroot=%s)",
			cfg.ListenAddr, cfg.Database.Provider, cfg.Environment, cfg.WebRoot)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	select {
	case sig := <-sigCh:
		log.Printf("Received signal %v, shutting down...", sig)
	case <-stopCh:
		log.Printf("Shutdown requested for application update...")
	}

	stopBackup()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	select {
	case <-backupDone:
	case <-shutdownCtx.Done():
	}
}
