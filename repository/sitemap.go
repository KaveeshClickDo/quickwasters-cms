package repository

import (
	"context"
	"time"
)

// SitemapEntry is one <url> in a sitemap; URL is the slug for generated entries.
type SitemapEntry struct {
	URL        string
	LastMod    time.Time
	ChangeFreq string
	Priority   float64
}

// SitemapSources are the rows the sitemap is built from.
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
		s.BlogCategories = append(s.BlogCategories, SitemapEntry{URL: c.Slug, LastMod: c.UpdatedAt})
	}
	return &s, nil
}
