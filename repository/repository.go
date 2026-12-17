// Package repository wraps the generated sqlc queries and maps their rows to
// the domain types the rest of the application uses. Nothing outside this
// package (and db/) touches SQL or pgx.
package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"quickwasters-cms/db/sqlc"
)

// ErrNotFound is returned when a slug or ID matches nothing.
var ErrNotFound = errors.New("not found")

// BlogCard is a blog post as listed on the blog pages.
type BlogCard struct {
	ID           string
	Slug         string
	Title        string
	Summary      string
	ImageURL     string
	CategoryName string
	CategorySlug string
	PublishedAt  time.Time // the post's date
}

// Content is what the public pages need: the blog, and the rules for old
// addresses.
type Content interface {
	LatestBlogs(ctx context.Context, limit int) ([]BlogCard, error)
	ListBlogs(ctx context.Context, categoryID *string, limit, offset int) ([]BlogCard, int, error)
	SearchBlogs(ctx context.Context, query string, limit, offset int) ([]BlogCard, int, error)
	BlogCategories(ctx context.Context) ([]BlogCategory, error)
	BlogCategoryBySlug(ctx context.Context, slug string) (*BlogCategory, error)
	BlogBySlug(ctx context.Context, slug string) (*Blog, error)
	Sitemap(ctx context.Context) (*SitemapSources, error)
	Redirect(ctx context.Context, from string) (*Redirect, error)
}

// Postgres implements Content (and Accounts) on the generated queries.
type Postgres struct {
	db sqlc.DBTX
	q  *sqlc.Queries
}

// NewPostgres wraps a database handle (a pgxpool.Pool or a transaction).
func NewPostgres(db sqlc.DBTX) *Postgres { return &Postgres{db: db, q: sqlc.New(db)} }

type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// inTx runs fn in a transaction (a savepoint when p already wraps one).
func (p *Postgres) inTx(ctx context.Context, fn func(q *sqlc.Queries) error) error {
	b, ok := p.db.(beginner)
	if !ok {
		return errors.New("repository: database handle cannot begin a transaction")
	}
	tx, err := b.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(sqlc.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// validID reports whether s is a UUID as the database writes them. IDs come
// from addresses and forms, so anything else simply matches no row; checking
// first keeps a mistyped address from failing the query (and any transaction
// around it).
func validID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// optionalID is nil for an empty ID (a new record).
func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// LatestBlogs lists the newest blog posts.
func (p *Postgres) LatestBlogs(ctx context.Context, limit int) ([]BlogCard, error) {
	rows, err := p.q.ListBlogs(ctx, sqlc.ListBlogsParams{Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]BlogCard, 0, len(rows))
	for _, r := range rows {
		out = append(out, BlogCard{
			ID: r.ID, Slug: r.Slug, Title: r.Title, Summary: r.Summary, ImageURL: r.CoverImageUrl,
			CategoryName: r.CategoryName, CategorySlug: r.CategorySlug, PublishedAt: r.PublishedAt,
		})
	}
	return out, nil
}
