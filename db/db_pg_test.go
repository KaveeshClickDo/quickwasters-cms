//go:build pg

// Tests against a real PostgreSQL, which they first bring up to date with the
// migrations; repository/postgres_pg_test.go runs the queries on rows of its
// own. Run with:
//
//	TEST_DATABASE_URL=postgres://USER:PASSWORD@127.0.0.1:5432/DBNAME?sslmode=disable go test -tags=pg ./...
package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"quickwasters-cms/db/sqlc"
)

func connect(t *testing.T, rawURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := Connect(context.Background(), rawURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	u := os.Getenv("TEST_DATABASE_URL")
	if u == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool := connect(t, u)
	if _, err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestEveryQueryPreparesOnTheMigratedSchema(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if n, err := Pending(ctx, pool); err != nil || n != 0 {
		t.Fatalf("pending after Migrate: %d (%v)", n, err)
	}
	if err := CheckQueries(ctx, pool, sqlc.AllQueries); err != nil {
		t.Fatal(err)
	}
}

// Every Down part undoes its Up part. In a database of its own: all the way
// up, all the way down (no tables left), and up again.
func TestMigrationsGoDownAndUpAgain(t *testing.T) {
	main := testPool(t)
	ctx := context.Background()
	name := fmt.Sprintf("qw_migrations_test_%d", time.Now().UnixNano())
	if _, err := main.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create a scratch database (the test user needs CREATEDB): %v", err)
	}
	t.Cleanup(func() { _, _ = main.Exec(context.Background(), "drop database if exists "+name+" with (force)") })
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool := connect(t, u.String())

	all, err := Migrations(ctx, pool)
	if err != nil || len(all) == 0 {
		t.Fatalf("migrations: %v (%v)", all, err)
	}
	if applied, err := Migrate(ctx, pool); err != nil || len(applied) != len(all) {
		t.Fatalf("up: applied %v of %d (%v)", applied, len(all), err)
	}
	p, err := migrator(pool)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.DownTo(ctx, 0)
	_ = p.Close()
	if err != nil {
		t.Fatal("down:", err)
	}
	rows, _ := pool.Query(ctx, `select tablename from pg_tables
	                             where schemaname = 'public' and tablename <> 'goose_db_version' order by 1`)
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(left) > 0 {
		t.Fatalf("tables left after going down: %v (%v)", left, err)
	}
	if n, err := Pending(ctx, pool); err != nil || n != len(all) {
		t.Fatalf("pending after going down: %d of %d (%v)", n, len(all), err)
	}
	if applied, err := Migrate(ctx, pool); err != nil || len(applied) != len(all) {
		t.Fatalf("up again: applied %v of %d (%v)", applied, len(all), err)
	}
}
