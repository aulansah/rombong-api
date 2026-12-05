// Command api starts the Rombong e-commerce REST API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/aulansah/rombong-api/internal/app"
	"github.com/aulansah/rombong-api/internal/cache"
	"github.com/aulansah/rombong-api/internal/config"
	"github.com/aulansah/rombong-api/internal/database"
	"github.com/aulansah/rombong-api/internal/search"
	"github.com/aulansah/rombong-api/pkg/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

// run holds the real startup logic so that deferred cleanups execute before
// the process exits (os.Exit in main would skip them).
func run() error {
	// Every time the API handles is UTC. The SQL Server columns are DATETIME2
	// (no time zone), so a time created in the laptop's local zone would be
	// stored seven hours off. Converting to the store's zone happens only
	// where a calendar day matters (the admin dashboard).
	time.Local = time.UTC

	migrateOnly := flag.Bool("migrate-only", false, "apply database migrations and exit")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	log, err := logger.New(cfg.App.LogLevel, cfg.App.Env)
	if err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	defer func() { _ = log.Sync() }()

	if cfg.App.AutoMigrate || *migrateOnly {
		if cfg.DB.CreateIfMissing {
			if err := database.EnsureDatabase(cfg.DB); err != nil {
				return err
			}
		}
		if err := database.Migrate(cfg.DB.DSN()); err != nil {
			return err
		}
		log.Info("database migrations applied")
		if *migrateOnly {
			return nil
		}
	}

	db, err := database.Connect(cfg.DB, log)
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	// Redis is optional at startup: the API runs without it, just slower.
	redisCache, err := cache.NewRedis(cfg.Redis)
	if err != nil {
		return err
	}
	defer redisCache.Close()
	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := redisCache.Ping(pingCtx); err != nil {
		log.Warn("redis unavailable, continuing without cache", zap.Error(err))
	} else {
		log.Info("redis connected")
	}
	cancel()

	// The search engine is optional too: without it, searches use SQL.
	var engine search.Engine = search.Noop{}
	if cfg.Search.Enabled() {
		engine, err = search.NewElastic(search.Options{
			URL:      cfg.Search.URL,
			Username: cfg.Search.Username,
			Password: cfg.Search.Password,
			Index:    cfg.Search.Index,
			Timeout:  cfg.Search.Timeout,
		})
		if err != nil {
			return err
		}
	}

	application := app.New(app.Deps{Config: cfg, DB: db, Cache: redisCache, Search: engine, Log: log})

	if cfg.Search.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		application.Products.PrepareSearch(ctx)
		cancel()
		log.Info("search engine configured", zap.String("index", cfg.Search.Index))
	}

	if cfg.Admin.Email != "" && cfg.Admin.Password != "" {
		if err := application.Auth.EnsureAdmin(context.Background(), cfg.Admin.Name, cfg.Admin.Email, cfg.Admin.Password); err != nil {
			return fmt.Errorf("seed admin: %w", err)
		}
	}

	srv := &http.Server{
		Addr:              ":" + cfg.App.Port,
		Handler:           application.Router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// Graceful shutdown: stop accepting connections on SIGINT/SIGTERM and
	// let in-flight requests finish, so a deploy does not cut off a checkout.
	serverErr := make(chan error, 1)
	go func() {
		log.Info("server started", zap.String("port", cfg.App.Port), zap.String("env", cfg.App.Env))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return fmt.Errorf("server stopped: %w", err)
	case sig := <-quit:
		log.Info("shutting down", zap.String("signal", sig.String()))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	log.Info("server stopped")
	return nil
}
