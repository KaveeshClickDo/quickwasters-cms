//go:build pg

package devdata

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"quickwasters-cms/db"
	"quickwasters-cms/repository"
)

// scratch is a new, migrated database, dropped when the test ends: Seed
// commits, and the other database tests expect no rows of anyone else's.
func scratch(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	main, err := db.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(main.Close)
	name := fmt.Sprintf("qw_devdata_test_%d", time.Now().UnixNano())
	if _, err := main.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create a scratch database (the test user needs CREATEDB): %v", err)
	}
	t.Cleanup(func() { _, _ = main.Exec(context.Background(), "drop database if exists "+name+" with (force)") })
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestSeed(t *testing.T) {
	pool := scratch(t)
	ctx := context.Background()
	if added, err := Seed(ctx, pool, time.Now()); err != nil || !added {
		t.Fatalf("first run: added %v (%v)", added, err)
	}
	if added, err := Seed(ctx, pool, time.Now()); err != nil || added {
		t.Fatalf("second run: added %v (%v), want nothing added", added, err)
	}
	var categories, posts, extra int
	if err := pool.QueryRow(ctx, `select (select count(*) from blog_categories), (select count(*) from blog_posts),
		(select count(*) from blog_post_categories)`).Scan(&categories, &posts, &extra); err != nil {
		t.Fatal(err)
	}
	if categories != len(Categories) || posts != len(Posts) || extra == 0 {
		t.Fatalf("rows: %d categories, %d posts, %d second categories", categories, posts, extra)
	}

	// The site shows the posts dated by now, newest first; the draft and the
	// post dated next week only by slug in the admin.
	repo := repository.NewPostgres(pool)
	cards, total, err := repo.ListBlogs(ctx, nil, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, p := range Posts {
		if !p.Draft && p.DaysAgo > 0 {
			want++
		}
	}
	if total != want || len(cards) != want {
		t.Fatalf("listed %d of %d, want %d", len(cards), total, want)
	}
	if cards[0].Slug != Posts[0].Slug {
		t.Errorf("newest is %s, want %s", cards[0].Slug, Posts[0].Slug)
	}
	for _, slug := range []string{"sample-draft", "sample-next-week"} {
		if _, err := repo.BlogBySlug(ctx, slug); !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("%s is on the site: %v", slug, err)
		}
	}
	post, err := repo.BlogBySlug(ctx, "sample-office-move")
	if err != nil || len(post.StructuredData) == 0 {
		t.Errorf("JSON-LD not stored: %v", err)
	}
}

// Only the database from compose.yaml passes the check, so a test database
// (which hasn't its name) is refused.
func TestCheckDatabase(t *testing.T) {
	pool := scratch(t)
	var name string
	if err := pool.QueryRow(context.Background(), "show cluster_name").Scan(&name); err != nil {
		t.Fatal(err)
	}
	err := CheckDatabase(context.Background(), pool)
	if (name == ClusterName) != (err == nil) {
		t.Fatalf("cluster_name %q: CheckDatabase said %v", name, err)
	}
}
