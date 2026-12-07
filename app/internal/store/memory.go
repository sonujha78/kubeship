package store

import (
	"context"
	"sync"
)

// Memory is a Store that keeps links in process memory. It is used by the
// unit tests and as the default backend until a database is configured.
type Memory struct {
	mu    sync.RWMutex
	links map[string]Link
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{links: make(map[string]Link)}
}

// Create implements Store.
func (m *Memory) Create(_ context.Context, link Link) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.links[link.Code]; exists {
		return ErrConflict
	}
	m.links[link.Code] = link
	return nil
}

// Get implements Store.
func (m *Memory) Get(_ context.Context, code string) (Link, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	link, ok := m.links[code]
	if !ok {
		return Link{}, ErrNotFound
	}
	return link, nil
}

// IncrementClicks implements Store.
func (m *Memory) IncrementClicks(_ context.Context, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	link, ok := m.links[code]
	if !ok {
		return ErrNotFound
	}
	link.Clicks++
	m.links[code] = link
	return nil
}

// Ping implements Store. Memory is always available.
func (m *Memory) Ping(_ context.Context) error {
	return nil
}

// Resolve implements Store.
func (m *Memory) Resolve(ctx context.Context, code string) (string, error) {
	link, err := m.Get(ctx, code)
	if err != nil {
		return "", err
	}
	return link.URL, nil
}
