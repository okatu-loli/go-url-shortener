// Package repository contains the Postgres and Redis adapters.
package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service"
)

//go:embed schema.sql
var schemaSQL string

// PostgresRepo implements service.LinkRepository using a pgx pool.
type PostgresRepo struct {
	pool *pgxpool.Pool
}

// NewPostgresRepo connects to Postgres, verifies connectivity, and applies schema.
func NewPostgresRepo(ctx context.Context, dsn string) (*PostgresRepo, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &PostgresRepo{pool: pool}, nil
}

// Pool exposes the underlying pool (for health checks and shutdown).
func (r *PostgresRepo) Pool() *pgxpool.Pool { return r.pool }

// Close releases the connection pool.
func (r *PostgresRepo) Close() { r.pool.Close() }

func (r *PostgresRepo) Create(ctx context.Context, code, longURL string) (*domain.Link, error) {
	const q = `INSERT INTO links (code, long_url) VALUES ($1, $2)
	           RETURNING id, code, long_url, clicks, created_at`
	link := &domain.Link{}
	err := r.pool.QueryRow(ctx, q, code, longURL).
		Scan(&link.ID, &link.Code, &link.LongURL, &link.Clicks, &link.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
			return nil, service.ErrAliasAlreadyExists
		}
		return nil, fmt.Errorf("insert link: %w", err)
	}
	return link, nil
}

func (r *PostgresRepo) GetByCode(ctx context.Context, code string) (*domain.Link, error) {
	const q = `SELECT id, code, long_url, clicks, created_at FROM links WHERE code = $1`
	link := &domain.Link{}
	err := r.pool.QueryRow(ctx, q, code).
		Scan(&link.ID, &link.Code, &link.LongURL, &link.Clicks, &link.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get link: %w", err)
	}
	return link, nil
}

func (r *PostgresRepo) Delete(ctx context.Context, code string) error {
	const q = `DELETE FROM links WHERE code = $1`
	tag, err := r.pool.Exec(ctx, q, code)
	if err != nil {
		return fmt.Errorf("delete link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PostgresRepo) IncrementClicks(ctx context.Context, code string, delta int64) error {
	const q = `UPDATE links SET clicks = clicks + $1 WHERE code = $2`
	if _, err := r.pool.Exec(ctx, q, delta, code); err != nil {
		return fmt.Errorf("increment clicks: %w", err)
	}
	return nil
}
