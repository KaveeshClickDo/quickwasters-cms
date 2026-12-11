// Package blogimport moves the WordPress blog into the CMS. It reads the
// export made from the live site's public data (its posts, their categories
// and the SEO fields the pages show), changes each post's text for the new
// site, and writes the posts and categories to the database.
//
// The export and the address map are files made outside this repository: the
// import takes their paths when it runs.
package blogimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// Export is the blog export file.
type Export struct {
	Source     string     `json:"source"`
	FetchedAt  time.Time  `json:"fetched_at"`
	Categories []Category `json:"categories"`
	Posts      []Post     `json:"posts"`
}

// Category is one blog category.
type Category struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SEO         SEO    `json:"seo"`
}

// SEO is the head a post or category page shows on the live site.
type SEO struct {
	Title        string `json:"title"`
	Description  string `json:"description"`
	CanonicalURL string `json:"canonical_url"`
	Noindex      bool   `json:"noindex"`
	OGImage      string `json:"og_image"`
}

// Post is one blog post. Import is false for the posts a page answers for
// on the live site: they stay in the export only for their text.
type Post struct {
	WordPressID  int       `json:"wp_id"`
	Slug         string    `json:"slug"`
	URL          string    `json:"url"`
	Import       bool      `json:"import"`
	Title        string    `json:"title"`
	PublishedAt  time.Time `json:"published_at"`
	UpdatedAt    time.Time `json:"content_updated_at"` // WordPress's modified date
	MainCategory string    `json:"main_category"`
	Categories   []string  `json:"categories"`
	CoverImage   *Image    `json:"cover_image"`
	SEO          SEO       `json:"seo"`
	ContentHTML  string    `json:"content_html"`
}

// Image is a post's cover image.
type Image struct {
	URL string `json:"url"`
	Alt string `json:"alt"`
}

// ReadExport reads and checks an export: every post to import needs an
// address, a title, a date and a main category that is one of its
// categories, and the export has to name every category a post uses.
func ReadExport(r io.Reader) (*Export, error) {
	var e Export
	if err := json.NewDecoder(r).Decode(&e); err != nil {
		return nil, fmt.Errorf("the export: %w", err)
	}
	cats := map[string]bool{}
	for _, c := range e.Categories {
		if c.Slug == "" || c.Name == "" {
			return nil, errors.New("the export: a category without an address or a name")
		}
		if cats[c.Slug] {
			return nil, fmt.Errorf("the export: category %s twice", c.Slug)
		}
		cats[c.Slug] = true
	}
	slugs := map[string]bool{}
	for _, p := range e.Posts {
		if p.Slug == "" || slugs[p.Slug] {
			return nil, fmt.Errorf("the export: post %d has no address, or one another post has", p.WordPressID)
		}
		slugs[p.Slug] = true
		if !p.Import {
			continue
		}
		if p.Title == "" || p.PublishedAt.IsZero() {
			return nil, fmt.Errorf("the export: post %s has no title or no date", p.Slug)
		}
		main := false
		for _, c := range p.Categories {
			if !cats[c] {
				return nil, fmt.Errorf("the export: post %s is in category %s, which the export doesn't list", p.Slug, c)
			}
			main = main || c == p.MainCategory
		}
		if !main {
			return nil, fmt.Errorf("the export: post %s's main category %q isn't one of its categories", p.Slug, p.MainCategory)
		}
	}
	if len(slugs) == 0 {
		return nil, errors.New("the export has no posts")
	}
	return &e, nil
}
