package repository

import (
	"context"
	"time"
)

// SitemapEntry is one <url> in a sitemap: a slug, and when its content last
// changed.
type SitemapEntry struct {
	URL     string
	LastMod time.Time
}

// SitemapSources are the rows the blog's sitemap is built from: the posts
// that may be indexed, and the categories with a published post, each with
// the newest change among its posts.
type SitemapSources struct {
	Blogs          []SitemapEntry
	BlogCategories []SitemapEntry
}

// Sitemap loads the posts and categories the sitemap lists.
func (p *Postgres) Sitemap(ctx context.Context) (*SitemapSources, error) {
	var s SitemapSources
	blogs, err := p.q.ListBlogSitemapEntries(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range blogs {
		s.Blogs = append(s.Blogs, SitemapEntry{URL: b.Slug, LastMod: b.UpdatedAt})
	}
	cats, err := p.q.ListBlogCategorySitemapEntries(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cats {
		s.BlogCategories = append(s.BlogCategories, SitemapEntry{URL: c.Slug, LastMod: c.LastMod})
	}
	return &s, nil
}
