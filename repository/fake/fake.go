// Package fake is an in-memory repository.Content for handler tests.
package fake

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"quickwasters-cms/repository"
)

// Content holds the rows a test needs. Err, when set, is returned by every method.
type Content struct {
	Blogs     []repository.Blog
	BlogCats  []repository.BlogCategory
	Redirects map[string]repository.Redirect // by old address
	Hits      map[string]int                 // counted by Redirect, by old address
	Bar       repository.Availability        // the availability bar
	Gallery   []repository.GalleryItem       // the gallery page's jobs, newest first
	GalleryAt time.Time                      // when the latest of them changed
	Err       error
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

// SearchBlogs keeps the posts whose title or summary holds every word.
func (f *Content) SearchBlogs(_ context.Context, query string, limit, offset int) ([]repository.BlogCard, int, error) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, 0, f.Err
	}
	var all []repository.BlogCard
	for _, b := range f.Blogs {
		text := strings.ToLower(b.Title + " " + b.Summary)
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(text, w)
		}
		if ok {
			all = append(all, b.BlogCard)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].PublishedAt.After(all[j].PublishedAt) })
	total := len(all)
	all = all[min(offset, len(all)):]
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

// Redirect matches an old address as written, then without regard to case
// (the first such rule by address).
func (f *Content) Redirect(_ context.Context, from string) (*repository.Redirect, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	key, ok := from, false
	if _, ok = f.Redirects[from]; !ok {
		for _, k := range slices.Sorted(maps.Keys(f.Redirects)) {
			if strings.EqualFold(k, from) {
				key, ok = k, true
				break
			}
		}
	}
	if !ok {
		return nil, repository.ErrNotFound
	}
	if f.Hits == nil {
		f.Hits = map[string]int{}
	}
	f.Hits[key]++
	rd := f.Redirects[key]
	return &rd, nil
}

func (f *Content) Sitemap(context.Context) (*repository.SitemapSources, error) {
	s := &repository.SitemapSources{}
	for _, b := range f.Blogs {
		if !b.Noindex {
			s.Blogs = append(s.Blogs, repository.SitemapEntry{URL: b.Slug, LastMod: b.ModifiedAt})
		}
	}
	for _, c := range f.BlogCats {
		e := repository.SitemapEntry{URL: c.Slug}
		for _, b := range f.Blogs {
			if b.CategoryID == c.ID && b.ModifiedAt.After(e.LastMod) {
				e.LastMod = b.ModifiedAt
			}
		}
		if !e.LastMod.IsZero() { // a category with posts
			s.BlogCategories = append(s.BlogCategories, e)
		}
	}
	return s, f.Err
}

// Availability is the availability bar the test set.
func (f *Content) Availability(context.Context) (repository.Availability, error) { return f.Bar, f.Err }

// GalleryJobs is one page of the gallery's jobs, how many there are, and when the latest changed.
func (f *Content) GalleryJobs(_ context.Context, limit, offset int) ([]repository.GalleryItem, int, time.Time, error) {
	if f.Err != nil {
		return nil, 0, time.Time{}, f.Err
	}
	start, end := min(max(offset, 0), len(f.Gallery)), min(max(offset, 0)+max(limit, 0), len(f.Gallery))
	return f.Gallery[start:end], len(f.Gallery), f.GalleryAt, nil
}
