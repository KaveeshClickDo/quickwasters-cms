package db

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"quickwasters-cms/internal/querylist"
)

func TestQueryListIsCurrent(t *testing.T) {
	want, err := querylist.Generate("sqlc")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("sqlc", querylist.File))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("db/sqlc/queries_gen.go is stale: run go generate ./db/...")
	}
}

var migrationName = regexp.MustCompile(`^(\d{5})_[a-z0-9_]+\.sql$`)

// The embedded migrations are numbered 00001, 00002… with no gaps, and each
// has an Up and a Down part.
func TestMigrationFiles(t *testing.T) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no migrations")
	}
	for i, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			t.Errorf("%s: name should look like 00001_users.sql", e.Name())
			continue
		}
		if want := fmt.Sprintf("%05d", i+1); m[1] != want {
			t.Errorf("%s: expected number %s", e.Name(), want)
		}
		src, err := fs.ReadFile(migrationFiles, "migrations/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		up := strings.Index(string(src), "-- +goose Up")
		down := strings.Index(string(src), "-- +goose Down")
		if up < 0 || down < up {
			t.Errorf("%s: needs a -- +goose Up part followed by a -- +goose Down part", e.Name())
		}
	}
}

var (
	createTable  = regexp.MustCompile(`(?s)create table ([a-z_]+) \((.*?)\n\);`)
	hasUpdatedAt = regexp.MustCompile(`(?m)^\s+updated_at\s`)
	setsUpdated  = regexp.MustCompile(`\bupdated_at\s*=`)
	updateStmt   = regexp.MustCompile(`(?i)^\s*update\s+([a-z_]+)`)
	upsertStmt   = regexp.MustCompile(`(?is)^\s*insert\s+into\s+([a-z_]+)\b.*\bon\s+conflict\b.*\bdo\s+update\b`)
)

// updated_at defaults to now() for new rows but has no trigger, so every query
// that changes an existing row of a table with updated_at must set it. Queries
// that only count leave it alone, since it says when the row was last edited.
func TestUpdatesSetUpdatedAt(t *testing.T) {
	// A redirect's hits and last hit; an account's wrong passwords in a row and the lock they bring; the time step of
	// its last two-step code.
	counters := map[string]bool{"HitRedirect": true, "RecordFailedLogin": true, "UseTOTPStep": true}
	files, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatal("no migrations", err)
	}
	tables := map[string]bool{} // table -> has updated_at
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(src), "-- +goose Down")
		for _, m := range createTable.FindAllStringSubmatch(up, -1) {
			tables[m[1]] = hasUpdatedAt.MatchString(m[2])
		}
	}
	if !tables["blog_posts"] || !tables["users"] || tables["blog_post_categories"] {
		t.Fatalf("migration parse looks wrong: %v", tables)
	}
	queries, _ := filepath.Glob(filepath.Join("queries", "*.sql"))
	for _, file := range queries {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(src), "-- name: ")[1:] {
			name := strings.Fields(q)[0]
			if counters[name] {
				continue
			}
			body := stripComments(q)
			m := updateStmt.FindStringSubmatch(body)
			if m == nil {
				m = upsertStmt.FindStringSubmatch(body)
			}
			if m == nil {
				continue
			}
			if _, known := tables[m[1]]; !known {
				t.Errorf("%s (%s) writes to %s, which no migration creates", name, filepath.Base(file), m[1])
			} else if tables[m[1]] && !setsUpdated.MatchString(body) {
				t.Errorf("%s (%s) changes %s without setting updated_at", name, filepath.Base(file), m[1])
			}
		}
	}
}

func stripComments(q string) string {
	var out []string
	for _, line := range strings.Split(q, "\n")[1:] {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
