// Command shortly runs the Shortly URL shortener API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"

	"github.com/sonujha78/kubeship/app/internal/config"
	"github.com/sonujha78/kubeship/app/internal/server"
	"github.com/sonujha78/kubeship/app/internal/store"
)

// databaseWait is how long startup waits for PostgreSQL to become reachable.
const databaseWait = 60 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	registry := prometheus.NewRegistry()
	st, closeStore, err := buildStore(ctx, cfg, logger, registry)
	if err != nil {
		return err
	}
	defer closeStore()

	api := server.New(server.Options{
		Store:    st,
		BaseURL:  cfg.BaseURL,
		Logger:   logger,
		Registry: registry,
	})

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server starting", "addr", httpServer.Addr, "base_url", cfg.BaseURL)
		if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutdown signal received", "timeout", cfg.ShutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("server stopped")
	return nil
}

// buildStore picks the storage backend from the configuration and returns it
// together with a function that releases its connections.
func buildStore(ctx context.Context, cfg config.Config, logger *slog.Logger, reg *prometheus.Registry) (store.Store, func(), error) {
	if cfg.DatabaseURL == "" {
		logger.Warn("DATABASE_URL is not set, using the in-memory store: links are lost on restart")
		return store.NewMemory(), func() {}, nil
	}

	connectCtx, cancel := context.WithTimeout(ctx, databaseWait)
	defer cancel()
	pg, err := store.NewPostgres(connectCtx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	logger.Info("connected to postgres")

	if cfg.RedisAddr == "" {
		logger.Info("REDIS_ADDR is not set, redirect cache is disabled")
		return pg, pg.Close, nil
	}

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, MaxRetries: -1})
	logger.Info("redirect cache enabled", "addr", cfg.RedisAddr, "ttl", cfg.CacheTTL.String())

	closeAll := func() {
		_ = rdb.Close()
		pg.Close()
	}
	return store.NewCached(pg, rdb, cfg.CacheTTL, reg), closeAll, nil
}
