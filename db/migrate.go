package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// migrationFiles are the goose migrations, built into the program. They are
// the schema: sqlc reads the same files.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrator opens goose on the embedded migrations. Its session lock makes runs
// that overlap (two deploys, test packages in parallel) take turns.
func migrator(pool *pgxpool.Pool) (*goose.Provider, error) {
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, err
	}
	sqlDB := stdlib.OpenDBFromPool(pool) // closing it leaves the pool open
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files, goose.WithSessionLocker(locker))
	if err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return p, nil
}

// Migrate applies the migrations the database doesn't have yet and returns
// the versions it applied, in order.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]int64, error) {
	p, err := migrator(pool)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	results, err := p.Up(ctx)
	applied := make([]int64, 0, len(results))
	for _, r := range results {
		if r.Error == nil {
			applied = append(applied, r.Source.Version)
		}
	}
	if err != nil {
		return applied, fmt.Errorf("migrate: %w", err)
	}
	return applied, nil
}

// Migration is one migration file and whether the database has it.
type Migration struct {
	Version   int64
	Name      string    // file name
	AppliedAt time.Time // zero while pending
}

// Applied reports whether the database has the migration.
func (m Migration) Applied() bool { return !m.AppliedAt.IsZero() }

// Migrations lists every migration in order, with when it was applied.
func Migrations(ctx context.Context, pool *pgxpool.Pool) ([]Migration, error) {
	p, err := migrator(pool)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	status, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Migration, 0, len(status))
	for _, s := range status {
		m := Migration{Version: s.Source.Version, Name: path.Base(s.Source.Path)}
		if s.State == goose.StateApplied {
			m.AppliedAt = s.AppliedAt
		}
		out = append(out, m)
	}
	return out, nil
}

// Pending counts the migrations the database doesn't have yet. The server
// refuses to start while there are any.
func Pending(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	all, err := Migrations(ctx, pool)
	n := 0
	for _, m := range all {
		if !m.Applied() {
			n++
		}
	}
	return n, err
}
