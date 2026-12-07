package config

import (
	"log/slog"
	"testing"
	"time"
)

func fakeEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(fakeEnv(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.BaseURL != "http://localhost:8080" {
		t.Errorf("BaseURL = %q, want http://localhost:8080", cfg.BaseURL)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want info", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 10s", cfg.ShutdownTimeout)
	}
	if cfg.DatabaseURL != "" {
		t.Errorf("DatabaseURL = %q, want empty", cfg.DatabaseURL)
	}
	if cfg.RedisAddr != "" {
		t.Errorf("RedisAddr = %q, want empty", cfg.RedisAddr)
	}
	if cfg.CacheTTL != 10*time.Minute {
		t.Errorf("CacheTTL = %v, want 10m", cfg.CacheTTL)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{
		"PORT":             "9090",
		"BASE_URL":         "https://short.example.com/",
		"LOG_LEVEL":        "DEBUG",
		"SHUTDOWN_TIMEOUT": "30s",
		"DATABASE_URL":     "postgres://db:5432/shortly",
		"REDIS_ADDR":       "redis:6379",
		"CACHE_TTL":        "90s",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != "9090" {
		t.Errorf("Port = %q, want 9090", cfg.Port)
	}
	if cfg.BaseURL != "https://short.example.com" {
		t.Errorf("BaseURL = %q, want trailing slash trimmed", cfg.BaseURL)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 30s", cfg.ShutdownTimeout)
	}
	if cfg.DatabaseURL != "postgres://db:5432/shortly" {
		t.Errorf("DatabaseURL = %q, want the given value", cfg.DatabaseURL)
	}
	if cfg.RedisAddr != "redis:6379" {
		t.Errorf("RedisAddr = %q, want redis:6379", cfg.RedisAddr)
	}
	if cfg.CacheTTL != 90*time.Second {
		t.Errorf("CacheTTL = %v, want 90s", cfg.CacheTTL)
	}
}

func TestLoadDefaultBaseURLFollowsPort(t *testing.T) {
	cfg, err := Load(fakeEnv(map[string]string{"PORT": "3000"}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.BaseURL != "http://localhost:3000" {
		t.Errorf("BaseURL = %q, want http://localhost:3000", cfg.BaseURL)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := map[string]map[string]string{
		"port not a number":    {"PORT": "abc"},
		"port zero":            {"PORT": "0"},
		"port too large":       {"PORT": "70000"},
		"unknown log level":    {"LOG_LEVEL": "loud"},
		"timeout not duration": {"SHUTDOWN_TIMEOUT": "soon"},
		"timeout not positive": {"SHUTDOWN_TIMEOUT": "0s"},
		"cache ttl not valid":  {"CACHE_TTL": "forever"},
		"cache ttl negative":   {"CACHE_TTL": "-5m"},
	}
	for name, env := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(fakeEnv(env)); err == nil {
				t.Fatalf("Load(%v) error = nil, want an error", env)
			}
		})
	}
}
