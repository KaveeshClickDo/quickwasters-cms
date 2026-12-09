// Package db opens the PostgreSQL pool, applies the goose migrations in
// db/migrations (which make the tables), and checks that every generated query
// still matches the database. Queries live in db/queries/*.sql and are
// compiled by sqlc into package db/sqlc.
package db

//go:generate go tool sqlc generate -f ../sqlc.yaml
//go:generate go run ../tools/querylist -dir sqlc

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect opens a connection pool and pings it.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.RuntimeParams["application_name"] = "quickwasters-cms"
	// Times are stored as timestamp without time zone in UTC; make the
	// session agree so now() and comparisons use UTC too.
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database unreachable: %w", err)
	}
	return pool, nil
}

// CheckQueries prepares every query on one connection (nothing is executed)
// and reports all that fail, so a database that drifted from the migrations
// stops the app at startup instead of at request time.
func CheckQueries(ctx context.Context, pool *pgxpool.Pool, queries map[string]string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	names := make([]string, 0, len(queries))
	for name := range queries {
		names = append(names, name)
	}
	sort.Strings(names)
	var failed []string
	for _, name := range names {
		stmt := "check_" + strings.ToLower(name)
		if _, err := conn.Conn().Prepare(ctx, stmt, queries[name]); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		_ = conn.Conn().Deallocate(ctx, stmt)
	}
	if len(failed) > 0 {
		return errors.New("queries do not match the database schema:\n  " + strings.Join(failed, "\n  "))
	}
	return nil
}
