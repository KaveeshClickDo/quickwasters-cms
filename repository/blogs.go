package repository

import (
	"context"
	"encoding/json"
	"strings"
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
	PostCount       int // published posts in it, on the blog's list of categories
}

// Blog is a full blog post.
type Blog struct {
	BlogCard
	ImageAlt        string // the cover's alt text: on the post's page, not on its cards
	Content         string // Quill HTML, unsanitised
	SEOTitle        string
	MetaDescription string
	CanonicalURL    string
	Noindex         bool // "hide from Google": a noindex tag, and out of the sitemap
	StructuredData  json.RawMessage
	CategoryID      string
	ModifiedAt      time.Time // when its content last changed, or when it went out if that's later: its dateModified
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

// BlogCategories lists the categories with a published post, with how many,
// most posts first.
func (p *Postgres) BlogCategories(ctx context.Context) ([]BlogCategory, error) {
	rows, err := p.q.ListBlogCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BlogCategory, 0, len(rows))
	for _, r := range rows {
		out = append(out, BlogCategory{ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description, PostCount: int(r.PostCount)})
	}
	return out, nil
}

// SearchQueryMax is the longest search the blog takes, in characters; and
// searchWordsMax the most words it looks for.
const (
	SearchQueryMax = 100
	searchWordsMax = 8
)

// SearchPatterns turns a search into the LIKE patterns SearchBlogs matches:
// each different word, lower-case, as "%word%" with its own %, _ and \ escaped.
// It returns nil when there is nothing to look for.
func SearchPatterns(query string) []string {
	query = strings.ToLower(query)
	if r := []rune(query); len(r) > SearchQueryMax {
		query = string(r[:SearchQueryMax])
	}
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(query) {
		if seen[w] || len(out) == searchWordsMax {
			continue
		}
		seen[w] = true
		w = strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(w)
		out = append(out, "%"+w+"%")
	}
	return out
}

// SearchBlogs finds published posts whose title, summary or text holds every
// word of query, newest first, and how many there are in all.
func (p *Postgres) SearchBlogs(ctx context.Context, query string, limit, offset int) ([]BlogCard, int, error) {
	patterns := SearchPatterns(query)
	if patterns == nil {
		return nil, 0, nil
	}
	rows, err := p.q.SearchBlogs(ctx, sqlc.SearchBlogsParams{Patterns: patterns, Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, 0, err
	}
	total, err := p.q.CountSearchBlogs(ctx, patterns)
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
		ImageAlt: r.CoverImageAlt, Content: r.Content, SEOTitle: r.SeoTitle, MetaDescription: r.MetaDescription,
		CanonicalURL: r.CanonicalUrl, Noindex: r.Noindex, StructuredData: r.StructuredData, CategoryID: r.CategoryID, ModifiedAt: r.ModifiedAt,
	}, nil
}

// PostPages are the pages a post is on: its own, and its categories', which
// list it.
type PostPages struct {
	Slug       string
	Categories []string // its categories' slugs
}

// Paths are the addresses of the pages that change with a post: its own, the
// blog's list and its categories'.
func (p PostPages) Paths() []string {
	out := []string{"/" + p.Slug + "/", "/blog/"}
	for _, c := range p.Categories {
		out = append(out, "/category/"+c+"/")
	}
	return out
}

// BlogsGoneOut are the scheduled posts whose time came after one moment, up
// to and including another, oldest first.
func (p *Postgres) BlogsGoneOut(ctx context.Context, after, upTo time.Time) ([]PostPages, error) {
	rs, err := p.q.ListBlogsGoneOut(ctx, sqlc.ListBlogsGoneOutParams{After: &after, UpTo: &upTo})
	out := make([]PostPages, 0, len(rs))
	for _, r := range rs {
		out = append(out, PostPages{Slug: r.Slug, Categories: r.CategorySlugs})
	}
	return out, err
}
