package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/config"
	"quickwasters-cms/repository"
	"quickwasters-cms/repository/fake"
)

// Old addresses reach their page in one hop; the rest answer 410 or 404.
func TestOldAddresses(t *testing.T) {
	data := &fake.Content{
		BlogCats: []repository.BlogCategory{{ID: "bc1", Name: "Furniture", Slug: "furniture"}},
		Redirects: map[string]repository.Redirect{
			"/?p=12":                {To: "/old-sofas/", Status: 301},
			"/blog/?p=12":           {To: "/old-sofas/", Status: 301},
			"/?page_id=155":         {To: "/", Status: 301},
			"/home/":                {To: "/", Status: 301},
			"/Commercial_Waste.php": {To: "/commercial-waste-collection/", Status: 301},
			"/sitemap_index.xml":    {To: "/sitemap.xml", Status: 301},
			"/elsewhere/":           {To: "https://example.org/x/", Status: 302},
			"/removed-post/":        {Status: 410},
		},
	}
	for i := range 13 { // two pages of posts in Furniture
		slug := fmt.Sprintf("post-%02d", i)
		if i == 0 {
			slug = "old-sofas"
		}
		data.Blogs = append(data.Blogs, repository.Blog{
			BlogCard:   repository.BlogCard{ID: slug, Slug: slug, Title: slug, CategorySlug: "furniture", PublishedAt: day.Add(-time.Duration(i) * time.Hour)},
			CategoryID: "bc1", ModifiedAt: day,
		})
	}
	site := t.TempDir() // the website's site/ folder, with one page
	if err := os.MkdirAll(filepath.Join(site, "house-clearance"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "house-clearance", "index.html"), []byte("<p>page</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, nil, nil, data, func(c *config.Config) { c.SiteDir = site })

	for path, want := range map[string]string{
		// Rules from the redirects table.
		"/?p=12":                       "/old-sofas/",
		"/?p=12&utm_source=newsletter": "/old-sofas/", // the ID is enough
		"/blog/?p=12":                  "/old-sofas/", // the posts' first addresses
		"/?page_id=155":                "/",
		"/home/":                       "/",
		"/home":                        "/", // the rule's address without its final slash
		"/HOME/":                       "/",
		"/Commercial_Waste.php":        "/commercial-waste-collection/",
		"/commercial_waste.php":        "/commercial-waste-collection/", // any case
		"/sitemap_index.xml":           "/sitemap.xml",
		// A page written another way.
		"/old-sofas":                 "/old-sofas/",
		"/old-sofas?x=1":             "/old-sofas/?x=1",
		"/Old-Sofas/":                "/old-sofas/",
		"/blog/old-sofas/":           "/old-sofas/", // WordPress found posts there
		"/blog":                      "/blog/",
		"/BLOG/":                     "/blog/",
		"/blog/page/2":               "/blog/page/2/",
		"/category/furniture":        "/category/furniture/",
		"/Category/Furniture/":       "/category/furniture/",
		"/category/furniture/page/2": "/category/furniture/page/2/",
		"/House-Clearance/":          "/house-clearance/", // a page of the website
		"/HOUSE-CLEARANCE":           "/house-clearance/",
	} {
		r := get(e.h, path)
		if got := r.Header().Get("Location"); r.Code != http.StatusMovedPermanently || got != want {
			t.Errorf("GET %s = %d → %q, want 301 → %q", path, r.Code, got, want)
		}
	}
	if r := get(e.h, "/elsewhere/"); r.Code != http.StatusFound || r.Header().Get("Location") != "https://example.org/x/" {
		t.Errorf("GET /elsewhere/ = %d → %q, want the rule's 302", r.Code, r.Header().Get("Location"))
	}

	for path, want := range map[string]int{
		"/removed-post/":             http.StatusGone, // a rule
		"/tag/sofas/":                http.StatusGone,
		"/author/sam/":               http.StatusGone,
		"/feed/":                     http.StatusGone,
		"/comments/feed/":            http.StatusGone,
		"/old-sofas/feed/":           http.StatusGone,
		"/category/furniture/feed/":  http.StatusGone,
		"/no-such-page/":             http.StatusNotFound,
		"/no-such-page":              http.StatusNotFound, // no slash added when there is no page
		"/llms-full.txt":             http.StatusNotFound,
		"/page/2/":                   http.StatusNotFound,
		"/blog/page/3":               http.StatusNotFound, // past the last page
		"/category/furniture/page/3": http.StatusNotFound,
		"/category/none":             http.StatusNotFound,
		"/?p=99":                     http.StatusNotFound,
		"/?attachment_id=5":          http.StatusNotFound,
		"/2025/05/":                  http.StatusNotFound,
		"/blog/?p=99":                http.StatusOK, // no rule: the blog list
		"/old-sofas/":                http.StatusOK,
	} {
		r := get(e.h, path)
		if r.Code != want {
			t.Errorf("GET %s = %d → %q, want %d", path, r.Code, r.Header().Get("Location"), want)
		}
		if want == http.StatusGone && !strings.Contains(r.Body.String(), "Page removed") {
			t.Errorf("GET %s: not the page for a removed address", path)
		}
	}

	// Every answer from a rule counts as a hit; rules written in another case
	// are counted as themselves.
	if data.Hits["/?p=12"] != 2 || data.Hits["/home/"] != 3 || data.Hits["/Commercial_Waste.php"] != 2 {
		t.Errorf("hits %v", data.Hits)
	}
}

// Without the website's folder, a page of the website written another way
// is a 404: the CMS can't tell it is a page.
func TestOldAddressesWithoutTheWebsite(t *testing.T) {
	e := newEnv(t, nil, nil, &fake.Content{})
	if r := get(e.h, "/House-Clearance/"); r.Code != http.StatusNotFound {
		t.Errorf("= %d, want 404", r.Code)
	}
}
