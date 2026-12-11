package repository

import (
	"context"
	"encoding/json"
	"time"

	"quickwasters-cms/db/sqlc"
)

// BlogCategory is a blog category. SEOTitle and MetaDescription are filled
// only by BlogCategoryBySlug, for the category's own page.
type BlogCategory struct {
	ID              string
	Name            string
	Slug            string
	Description     string
	SEOTitle        string
	MetaDescription string
}

// Blog is a full blog post.
type Blog struct {
	BlogCard
	Content         string // Quill HTML, unsanitised
	SEOTitle        string
	MetaDescription string
	CanonicalURL    string
	Noindex         bool // "hide from Google": a noindex tag, and out of the sitemap
	StructuredData  json.RawMessage
	CategoryID      string
	UpdatedAt       time.Time
}

// ListBlogs returns one page of published posts, newest first, optionally of
// one category, and the number of posts that match.
func (p *Postgres) ListBlogs(ctx context.Context, categoryID *string, limit, offset int) ([]BlogCard, int, error) {
	rows, err := p.q.ListBlogs(ctx, sqlc.ListBlogsParams{CategoryID: categoryID, Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, 0, err
	}
	total, err := p.q.CountBlogs(ctx, categoryID)
	if err != nil {
		return nil, 0, err
	}
	out := make([]BlogCard, 0, len(rows))
	for _, r := range rows {
		out = append(out, BlogCard{
			ID: r.ID, Slug: r.Slug, Title: r.Title, Summary: r.Summary, ImageURL: r.CoverImageUrl,
			CategoryName: r.CategoryName, CategorySlug: r.CategorySlug, PublishedAt: r.PublishedAt,
		})
	}
	return out, int(total), nil
}

// BlogCategories lists the categories with a published post, by name.
func (p *Postgres) BlogCategories(ctx context.Context) ([]BlogCategory, error) {
	rows, err := p.q.ListBlogCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BlogCategory, 0, len(rows))
	for _, r := range rows {
		out = append(out, BlogCategory{ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description})
	}
	return out, nil
}

// BlogCategoryBySlug finds a blog category, or ErrNotFound.
func (p *Postgres) BlogCategoryBySlug(ctx context.Context, slug string) (*BlogCategory, error) {
	r, err := p.q.GetBlogCategoryBySlug(ctx, slug)
	if err != nil {
		return nil, notFound(err)
	}
	return &BlogCategory{ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description, SEOTitle: r.SeoTitle, MetaDescription: r.MetaDescription}, nil
}

// BlogBySlug loads a published post, or ErrNotFound (drafts too).
func (p *Postgres) BlogBySlug(ctx context.Context, slug string) (*Blog, error) {
	r, err := p.q.GetBlogBySlug(ctx, slug)
	if err != nil {
		return nil, notFound(err)
	}
	return &Blog{
		BlogCard: BlogCard{
			ID: r.ID, Slug: r.Slug, Title: r.Title, Summary: r.Summary, ImageURL: r.CoverImageUrl,
			CategoryName: r.CategoryName, CategorySlug: r.CategorySlug, PublishedAt: r.PublishedAt,
		},
		Content: r.Content, SEOTitle: r.SeoTitle, MetaDescription: r.MetaDescription,
		CanonicalURL: r.CanonicalUrl, Noindex: r.Noindex, StructuredData: r.StructuredData, CategoryID: r.CategoryID, UpdatedAt: r.UpdatedAt,
	}, nil
}
