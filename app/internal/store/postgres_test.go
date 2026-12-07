package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// These tests need a real PostgreSQL. They are skipped unless
// TEST_DATABASE_URL is set (see "make test-integration").

func newTestPostgres(t *testing.T) *Postgres {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set, skipping PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	p, err := NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("NewPostgres() error = %v", err)
	}
	t.Cleanup(p.Close)
	return p
}

// seedLink creates a link with a unique code and removes it after the test.
func seedLink(t *testing.T, p *Postgres, url string) Link {
	t.Helper()
	link := Link{
		Code:      fmt.Sprintf("it%d", time.Now().UnixNano()),
		URL:       url,
		CreatedAt: testTime,
	}
	t.Cleanup(func() {
		_, _ = p.pool.Exec(context.Background(), "DELETE FROM links WHERE code = $1", link.Code)
	})
	if err := p.Create(t.Context(), link); err != nil {
		t.Fatalf("seed Create() error = %v", err)
	}
	return link
}

func TestPostgresCreateAndGet(t *testing.T) {
	p := newTestPostgres(t)
	want := seedLink(t, p, "https://example.com/pg")

	got, err := p.Get(t.Context(), want.Code)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Code != want.Code || got.URL != want.URL || got.Clicks != 0 {
		t.Errorf("Get() = %+v, want code/url of %+v and 0 clicks", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
}

func TestPostgresCreateConflict(t *testing.T) {
	p := newTestPostgres(t)
	link := seedLink(t, p, "https://example.com/dup")

	if err := p.Create(t.Context(), link); !errors.Is(err, ErrConflict) {
		t.Fatalf("second Create() error = %v, want ErrConflict", err)
	}
}

func TestPostgresNotFound(t *testing.T) {
	p := newTestPostgres(t)
	ctx := t.Context()

	if _, err := p.Get(ctx, "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() error = %v, want ErrNotFound", err)
	}
	if _, err := p.Resolve(ctx, "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve() error = %v, want ErrNotFound", err)
	}
	if err := p.IncrementClicks(ctx, "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Errorf("IncrementClicks() error = %v, want ErrNotFound", err)
	}
}

func TestPostgresResolve(t *testing.T) {
	p := newTestPostgres(t)
	link := seedLink(t, p, "https://example.com/resolve")

	got, err := p.Resolve(t.Context(), link.Code)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got != link.URL {
		t.Errorf("Resolve() = %q, want %q", got, link.URL)
	}
}

func TestPostgresIncrementClicksConcurrent(t *testing.T) {
	p := newTestPostgres(t)
	link := seedLink(t, p, "https://example.com/hot")

	const workers = 20
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = p.IncrementClicks(t.Context(), link.Code)
		}()
	}
	wg.Wait()

	got, err := p.Get(t.Context(), link.Code)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Clicks != workers {
		t.Errorf("Clicks = %d, want %d", got.Clicks, workers)
	}
}

func TestPostgresPing(t *testing.T) {
	p := newTestPostgres(t)
	if err := p.Ping(t.Context()); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
}
