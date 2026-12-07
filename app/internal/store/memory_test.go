package store

import (
	"errors"
	"sync"
	"testing"
	"time"
)

var testTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestMemoryCreateAndGet(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	want := Link{Code: "abc1234", URL: "https://example.com", CreatedAt: testTime}

	if err := m.Create(ctx, want); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	got, err := m.Get(ctx, "abc1234")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got != want {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}
}

func TestMemoryCreateConflict(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	link := Link{Code: "dup", URL: "https://example.com", CreatedAt: testTime}

	if err := m.Create(ctx, link); err != nil {
		t.Fatalf("first Create() error = %v", err)
	}
	if err := m.Create(ctx, link); !errors.Is(err, ErrConflict) {
		t.Fatalf("second Create() error = %v, want ErrConflict", err)
	}
}

func TestMemoryNotFound(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()

	if _, err := m.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() error = %v, want ErrNotFound", err)
	}
	if err := m.IncrementClicks(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("IncrementClicks() error = %v, want ErrNotFound", err)
	}
}

func TestMemoryPing(t *testing.T) {
	if err := NewMemory().Ping(t.Context()); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
}

func TestMemoryIncrementClicksConcurrent(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	if err := m.Create(ctx, Link{Code: "hot", URL: "https://example.com", CreatedAt: testTime}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	const workers = 50
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = m.IncrementClicks(ctx, "hot")
		}()
	}
	wg.Wait()

	got, err := m.Get(ctx, "hot")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Clicks != workers {
		t.Errorf("Clicks = %d, want %d", got.Clicks, workers)
	}
}

func TestMemoryResolve(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	if err := m.Create(ctx, Link{Code: "res1", URL: "https://example.com/r", CreatedAt: testTime}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := m.Resolve(ctx, "res1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got != "https://example.com/r" {
		t.Errorf("Resolve() = %q, want the stored url", got)
	}
	if _, err := m.Resolve(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(missing) error = %v, want ErrNotFound", err)
	}
}
