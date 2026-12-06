// Package store defines the persistence contract of the Shortly API and an
// in-memory implementation of it.
package store

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNotFound is returned when a short code does not exist.
	ErrNotFound = errors.New("link not found")
	// ErrConflict is returned when a short code is already taken.
	ErrConflict = errors.New("short code already exists")
)

// Link is a shortened URL together with its click counter.
type Link struct {
	Code      string    `json:"code"`
	URL       string    `json:"url"`
	Clicks    int64     `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

// Store persists links. Implementations must be safe for concurrent use.
type Store interface {
	// Create saves a new link. It returns ErrConflict if the code exists.
	Create(ctx context.Context, link Link) error
	// Get returns the link for a code, or ErrNotFound.
	Get(ctx context.Context, code string) (Link, error)
	// IncrementClicks adds one click to a link, or returns ErrNotFound.
	IncrementClicks(ctx context.Context, code string) error
	// Ping reports whether the backing storage is reachable.
	Ping(ctx context.Context) error
}
