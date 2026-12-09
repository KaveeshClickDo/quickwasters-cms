// Package fake is an in-memory repository.Content for handler tests.
package fake

import (
	"context"
	"sort"

	"quickwasters-cms/repository"
)

// Content holds the rows a test needs. Err, when set, is returned by every method.
type Content struct {
	Blogs    []repository.Blog
	BlogCats []repository.BlogCategory
	Err      error
}

var _ repository.Content = (*Content)(nil)

func (f *Content) LatestBlogs(ctx context.Context, limit int) ([]repository.BlogCard, error) {
	b, _, err := f.ListBlogs(ctx, nil, limit, 0)
	return b, err
}

func (f *Content) ListBlogs(_ context.Context, categoryID *string, limit, offset int) ([]repository.BlogCard, int, error) {
	var all []repository.BlogCard
	for _, b := range f.Blogs {
		if categoryID == nil || b.CategoryID == *categoryID {
			all = append(all, b.BlogCard)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].PublishedAt.After(all[j].PublishedAt) })
	total := len(all)
	if offset > len(all) {
		offset = len(all)
	}
	all = all[offset:]
	if len(all) > limit {
		all = all[:limit]
	}
	return all, total, f.Err
}

func (f *Content) BlogCategories(context.Context) ([]repository.BlogCategory, error) {
	return f.BlogCats, f.Err
}

func (f *Content) BlogCategoryBySlug(_ context.Context, slug string) (*repository.BlogCategory, error) {
	for _, c := range f.BlogCats {
		if c.Slug == slug {
			return &c, f.Err
		}
	}
	return nil, repository.ErrNotFound
}

func (f *Content) BlogBySlug(_ context.Context, slug string) (*repository.Blog, error) {
	for _, b := range f.Blogs {
		if b.Slug == slug {
			return &b, f.Err
		}
	}
	return nil, repository.ErrNotFound
}

func (f *Content) Sitemap(context.Context) (*repository.SitemapSources, error) {
	s := &repository.SitemapSources{}
	for _, b := range f.Blogs {
		if !b.Noindex {
			s.Blogs = append(s.Blogs, repository.SitemapEntry{URL: b.Slug, LastMod: b.UpdatedAt})
		}
	}
	for _, c := range f.BlogCats {
		s.BlogCategories = append(s.BlogCategories, repository.SitemapEntry{URL: c.Slug})
	}
	return s, f.Err
}
