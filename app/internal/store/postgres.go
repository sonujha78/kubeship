package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// connectAttempts and connectInterval let the API wait for a database
	// that is still starting (docker compose, Kubernetes) instead of
	// crashing immediately. 60 attempts one second apart match the 60s
	// databaseWait in main.
	connectAttempts = 60
	connectInterval = time.Second

	// migrationLockID is an arbitrary key for the advisory lock that
	// serialises schema creation when several replicas start together.
	migrationLockID int64 = 7272731

	// uniqueViolation is the PostgreSQL error code for a duplicate key.
	uniqueViolation = "23505"

	schema = `CREATE TABLE IF NOT EXISTS links (
	code       TEXT        PRIMARY KEY,
	url        TEXT        NOT NULL,
	clicks     BIGINT      NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL
)`
)

// Postgres is a Store backed by PostgreSQL.
type Postgres struct {
	pool *pgxpool.Pool
}

// NewPostgres connects to the database, waits until it answers and creates
// the schema if it does not exist yet.
func NewPostgres(ctx context.Context, dsn string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres config: %w", err)
	}
	p := &Postgres{pool: pool}

	var pingErr error
	for range connectAttempts {
		if pingErr = pool.Ping(ctx); pingErr == nil {
			break
		}
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, fmt.Errorf("wait for postgres: %w", errors.Join(ctx.Err(), pingErr))
		case <-time.After(connectInterval):
		}
	}
	if pingErr != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to postgres: %w", pingErr)
	}

	if err := p.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return p, nil
}

func (p *Postgres) migrate(ctx context.Context) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	if _, err := tx.Exec(ctx, schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}
	return nil
}

// Close releases all database connections.
func (p *Postgres) Close() {
	p.pool.Close()
}

// Create implements Store.
func (p *Postgres) Create(ctx context.Context, link Link) error {
	_, err := p.pool.Exec(ctx,
		"INSERT INTO links (code, url, clicks, created_at) VALUES ($1, $2, $3, $4)",
		link.Code, link.URL, link.Clicks, link.CreatedAt)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("insert link: %w", err)
	}
	return nil
}

// Get implements Store.
func (p *Postgres) Get(ctx context.Context, code string) (Link, error) {
	var link Link
	err := p.pool.QueryRow(ctx,
		"SELECT code, url, clicks, created_at FROM links WHERE code = $1", code).
		Scan(&link.Code, &link.URL, &link.Clicks, &link.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, fmt.Errorf("select link: %w", err)
	}
	return link, nil
}

// Resolve implements Store.
func (p *Postgres) Resolve(ctx context.Context, code string) (string, error) {
	var target string
	err := p.pool.QueryRow(ctx, "SELECT url FROM links WHERE code = $1", code).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select url: %w", err)
	}
	return target, nil
}

// IncrementClicks implements Store. The update is atomic in the database,
// so concurrent redirects never lose a click.
func (p *Postgres) IncrementClicks(ctx context.Context, code string) error {
	tag, err := p.pool.Exec(ctx, "UPDATE links SET clicks = clicks + 1 WHERE code = $1", code)
	if err != nil {
		return fmt.Errorf("update clicks: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Ping implements Store.
func (p *Postgres) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}
