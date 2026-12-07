package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/redis/go-redis/v9"
)

// countingStore counts the Resolve calls that reach the wrapped store.
type countingStore struct {
	Store
	resolves int
}

func (c *countingStore) Resolve(ctx context.Context, code string) (string, error) {
	c.resolves++
	return c.Store.Resolve(ctx, code)
}

func newTestCached(t *testing.T) (*Cached, *countingStore, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	inner := &countingStore{Store: NewMemory()}
	if err := inner.Create(t.Context(), Link{Code: "abc", URL: "https://example.com/a", CreatedAt: testTime}); err != nil {
		t.Fatalf("seed Create() error = %v", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })

	return NewCached(inner, rdb, time.Minute, prometheus.NewRegistry()), inner, mr
}

func count(c *Cached, result string) float64 {
	return testutil.ToFloat64(c.requests.WithLabelValues(result))
}

func TestCachedResolveMissThenHit(t *testing.T) {
	c, inner, mr := newTestCached(t)
	ctx := t.Context()

	for i := range 2 {
		got, err := c.Resolve(ctx, "abc")
		if err != nil {
			t.Fatalf("Resolve() #%d error = %v", i+1, err)
		}
		if got != "https://example.com/a" {
			t.Fatalf("Resolve() #%d = %q, want the stored url", i+1, got)
		}
	}

	if inner.resolves != 1 {
		t.Errorf("wrapped store resolves = %d, want 1 (second call must be a cache hit)", inner.resolves)
	}
	if count(c, "miss") != 1 || count(c, "hit") != 1 || count(c, "error") != 0 {
		t.Errorf("miss/hit/error = %v/%v/%v, want 1/1/0", count(c, "miss"), count(c, "hit"), count(c, "error"))
	}
	if ttl := mr.TTL(cacheKeyPrefix + "abc"); ttl <= 0 {
		t.Errorf("cache TTL = %v, want a positive expiry", ttl)
	}
}

func TestCachedResolveNotFoundIsNotCached(t *testing.T) {
	c, _, mr := newTestCached(t)

	if _, err := c.Resolve(t.Context(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve() error = %v, want ErrNotFound", err)
	}
	if mr.Exists(cacheKeyPrefix + "nope") {
		t.Error("unknown code was written to the cache")
	}
}

func TestCachedResolveFallsBackWhenRedisIsDown(t *testing.T) {
	c, inner, mr := newTestCached(t)
	mr.Close()

	got, err := c.Resolve(t.Context(), "abc")
	if err != nil {
		t.Fatalf("Resolve() error = %v, want a fallback to the wrapped store", err)
	}
	if got != "https://example.com/a" {
		t.Errorf("Resolve() = %q, want the stored url", got)
	}
	if inner.resolves != 1 {
		t.Errorf("wrapped store resolves = %d, want 1", inner.resolves)
	}
	if count(c, "error") != 1 {
		t.Errorf("error count = %v, want 1", count(c, "error"))
	}
}

func TestCachedPassesOtherCallsThrough(t *testing.T) {
	c, _, _ := newTestCached(t)
	ctx := t.Context()

	if err := c.Ping(ctx); err != nil {
		t.Errorf("Ping() error = %v", err)
	}
	if err := c.IncrementClicks(ctx, "abc"); err != nil {
		t.Errorf("IncrementClicks() error = %v", err)
	}
	link, err := c.Get(ctx, "abc")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if link.Clicks != 1 {
		t.Errorf("Clicks = %d, want 1 (clicks must never come from the cache)", link.Clicks)
	}
}
