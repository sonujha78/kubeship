// Package config loads the runtime configuration of the Shortly API from
// environment variables.
package config

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Config holds the settings of the API process.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port string
	// BaseURL is the public URL used to build short links.
	BaseURL string
	// LogLevel is the minimum level written by the structured logger.
	LogLevel slog.Level
	// ShutdownTimeout is how long in-flight requests may take to finish
	// after a termination signal.
	ShutdownTimeout time.Duration
	// DatabaseURL is the PostgreSQL connection string. When empty the API
	// falls back to an in-memory store.
	DatabaseURL string
	// RedisAddr is the host:port of the Redis cache. When empty the cache
	// is disabled.
	RedisAddr string
	// CacheTTL is how long a redirect target stays in the cache.
	CacheTTL time.Duration
}

// Load reads the configuration using the given lookup function
// (os.Getenv in production, a fake in tests).
//
// Supported variables: PORT, BASE_URL, LOG_LEVEL, SHUTDOWN_TIMEOUT,
// DATABASE_URL, REDIS_ADDR, CACHE_TTL.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:            "8080",
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 10 * time.Second,
		CacheTTL:        10 * time.Minute,
		DatabaseURL:     getenv("DATABASE_URL"),
		RedisAddr:       getenv("REDIS_ADDR"),
	}

	if v := getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			return Config{}, fmt.Errorf("invalid PORT %q: must be a number between 1 and 65535", v)
		}
		cfg.Port = strconv.Itoa(p)
	}

	cfg.BaseURL = "http://localhost:" + cfg.Port
	if v := getenv("BASE_URL"); v != "" {
		cfg.BaseURL = strings.TrimRight(v, "/")
	}

	if v := getenv("LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("invalid LOG_LEVEL %q: use debug, info, warn or error", v)
		}
	}

	if v := getenv("SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("invalid SHUTDOWN_TIMEOUT %q: use a positive duration such as 15s", v)
		}
		cfg.ShutdownTimeout = d
	}

	if v := getenv("CACHE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("invalid CACHE_TTL %q: use a positive duration such as 10m", v)
		}
		cfg.CacheTTL = d
	}

	return cfg, nil
}
