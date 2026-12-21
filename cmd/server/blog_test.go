package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/cache"
	"quickwasters-cms/config"
	"quickwasters-cms/repository"
	"quickwasters-cms/repository/fake"
	"quickwasters-cms/web"
)

var ldJSON = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

// graph reads a page's structured data: one JSON-LD block, its nodes by type.
func graph(t *testing.T, body string) map[string]map[string]any {
	t.Helper()
	blocks := ldJSON.FindAllStringSubmatch(body, -1)
	if len(blocks) != 1 {
		t.Fatalf("%d JSON-LD blocks, want 1", len(blocks))
	}
	var doc struct {
		Context string           `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(blocks[0][1]), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Context != "https://schema.org" {
		t.Errorf("@context %q", doc.Context)
	}
	nodes := map[string]map[string]any{}
	ids := map[string]bool{web.OrganizationID: true, web.WebSiteID: true} // in the website's schema part
	for _, n := range doc.Graph {
		nodes[fmt.Sprint(n["@type"])] = n
		ids[fmt.Sprint(n["@id"])] = true
	}
	// Every reference points to a node on the page or in the schema part.
	for _, n := range doc.Graph {
		for k, v := range n {
			if m, ok := v.(map[string]any); ok && len(m) == 1 && !ids[fmt.Sprint(m["@id"])] {
				t.Errorf("%s.%s points to %v, which isn't on the page", n["@type"], k, m["@id"])
			}
		}
	}
	return nodes
}

// crumbs lists a BreadcrumbList's names and addresses.
func crumbs(n map[string]any) string {
	var out []string
	items, _ := n["itemListElement"].([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v", m["name"], m["item"]))
	}
	return strings.Join(out, " | ")
}

func TestBlogStructuredData(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	const site = "https://www.example.test"

	post := get(e.h, "/sofa-disposal-tips/").Body.String()
	nodes := graph(t, post)
	p := nodes["BlogPosting"]
	for k, want := range map[string]any{
		"@id": site + "/sofa-disposal-tips/#article", "headline": "Sofa <disposal> tips", "description": "How to get rid of a sofa.",
		"datePublished": "2026-05-06T14:03:42Z", "dateModified": "2026-05-06T14:03:42Z", "mainEntityOfPage": site + "/sofa-disposal-tips/",
		"inLanguage": "en-GB", "articleSection": "Furniture",
		"author": map[string]any{"@id": web.OrganizationID}, "publisher": map[string]any{"@id": web.OrganizationID},
	} {
		if got := p[k]; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("BlogPosting %s = %v, want %v", k, got, want)
		}
	}
	if _, ok := p["image"]; ok {
		t.Error("an image on a post without a cover")
	}
	b := nodes["BreadcrumbList"]
	if b["@id"] != site+"/sofa-disposal-tips/#breadcrumb" ||
		crumbs(b) != "Home https://www.example.test/ | Blog https://www.example.test/blog/ | Sofa <disposal> tips https://www.example.test/sofa-disposal-tips/" {
		t.Errorf("BreadcrumbList %v: %s", b["@id"], crumbs(b))
	}
	// Schema pasted into a post isn't printed.
	if strings.Contains(post, `<b>x`) || len(nodes) != 2 {
		t.Errorf("the post's pasted schema is on the page: %v", nodes)
	}

	if img := graph(t, get(e.h, "/no-seo/").Body.String())["BlogPosting"]["image"]; fmt.Sprint(img) != "["+site+"/wp-content/uploads/2016/09/a.jpg]" {
		t.Errorf("cover image %v", img)
	}

	list := graph(t, get(e.h, "/blog/").Body.String())
	c := list["CollectionPage"]
	for k, want := range map[string]any{
		"@id": site + "/blog/#collectionpage", "url": site + "/blog/", "name": "Blog", "inLanguage": "en-GB",
		"isPartOf": map[string]any{"@id": web.WebSiteID}, "breadcrumb": map[string]any{"@id": site + "/blog/#breadcrumb"},
	} {
		if got := c[k]; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("CollectionPage %s = %v, want %v", k, got, want)
		}
	}
	if got := crumbs(list["BreadcrumbList"]); got != "Home https://www.example.test/ | Blog https://www.example.test/blog/" {
		t.Errorf("/blog/ crumbs: %s", got)
	}
}

// Later list pages: their own title, canonical address and breadcrumb, and a
// category's own SEO title.
func TestBlogListPages(t *testing.T) {
	data := &fake.Content{BlogCats: []repository.BlogCategory{{ID: "bc1", Name: "Furniture", Slug: "furniture", SEOTitle: "Furniture tips - Quickwasters"}}}
	for i := range 13 {
		slug := fmt.Sprintf("post-%02d", i)
		data.Blogs = append(data.Blogs, repository.Blog{
			BlogCard:   repository.BlogCard{ID: slug, Slug: slug, Title: "Post " + slug, CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day.Add(-time.Duration(i) * time.Hour)},
			CategoryID: "bc1", ModifiedAt: day,
		})
	}
	e := newEnv(t, nil, nil, data)
	for path, want := range map[string][]string{
		"/blog/": {"<title>Blog - Quick Wasters</title>", `href="/post-11/"`, `<a class="qw-blog-page" href="/blog/page/2/" rel="next"`},
		"/blog/page/2/": {"<title>Blog - Page 2 - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/blog/page/2/">`,
			`href="/post-12/"`, `<a class="qw-blog-page" href="/blog/" rel="prev"`, `<span aria-current="page">Page 2</span>`},
		"/category/furniture/":        {"<title>Furniture tips - Quick Wasters</title>", `id="qw-blog-title">Furniture</h1>`},
		"/category/furniture/page/2/": {"<title>Furniture tips - Page 2 - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/category/furniture/page/2/">`},
	} {
		body := get(e.h, path).Body.String()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("GET %s: body lacks %q", path, w)
			}
		}
	}
	// /blog/ shows 12 posts a page, as the old one did; a category 10, as the
	// old category pages did, so their page addresses keep their posts.
	for path, want := range map[string]int{"/blog/": 12, "/blog/page/2/": 1, "/category/furniture/": 10, "/category/furniture/page/2/": 3} {
		if got := strings.Count(get(e.h, path).Body.String(), `<h2 class="qw-blog-card-title">`); got != want {
			t.Errorf("GET %s: %d posts, want %d", path, got, want)
		}
	}
	nodes := graph(t, get(e.h, "/blog/page/2/").Body.String())
	if got := nodes["CollectionPage"]["name"]; got != "Blog - Page 2" {
		t.Errorf("page 2 name %v", got)
	}
	if got := crumbs(nodes["BreadcrumbList"]); got != "Home https://www.example.test/ | Blog https://www.example.test/blog/ | Page 2 https://www.example.test/blog/page/2/" {
		t.Errorf("page 2 crumbs: %s", got)
	}
}

// The new design's blog: the buttons above the cards (the four categories with
// most posts), the sidebar's categories with their counts and its newest posts,
// the search (kept out of search engines and the page cache, its page numbers
// keeping the search), and a post's share links.
func TestBlogLook(t *testing.T) {
	data := &fake.Content{}
	for i, n := range []int{9, 7, 5, 4, 3, 2} { // the first four are buttons
		data.BlogCats = append(data.BlogCats, repository.BlogCategory{ID: fmt.Sprintf("c%d", i), Name: fmt.Sprintf("Cat %d", i), Slug: fmt.Sprintf("cat-%d", i), PostCount: n})
	}
	for i := range 13 {
		slug := fmt.Sprintf("post-%02d", i)
		title := "Post " + slug
		if i == 3 {
			title = "How to recycle a sofa"
		}
		data.Blogs = append(data.Blogs, repository.Blog{
			BlogCard:   repository.BlogCard{ID: slug, Slug: slug, Title: title, Summary: "About " + slug, CategoryName: "Cat 0", CategorySlug: "cat-0", PublishedAt: day.Add(-time.Duration(i) * time.Hour)},
			CategoryID: "c0", ModifiedAt: day, Content: "<p>Text</p>",
		})
	}
	data.Blogs[5].CategoryID = "c2" // listed under Cat 2, its own category still Cat 0
	e := newEnv(t, nil, cache.New(100, 1<<20), data)
	has := func(path, body string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("GET %s: body lacks %q", path, w)
			}
		}
	}

	list := get(e.h, "/blog/").Body.String()
	has("/blog/", list, `<a href="/blog/" aria-current="page">All Articles</a>`, "Blog Categories", "<span class=\"qw-blog-category-count\">(9)</span>",
		"Recent Posts", `<form class="qw-blog-search" action="/blog/" method="get" role="search">`, `<span class="qw-blog-card-badge">Cat 0</span>`, ">About post-00</p>")
	if n := strings.Count(list, `href="/category/cat-3/"`); n != 2 {
		t.Errorf("/blog/: the fourth category is linked %d times, want 2 (its button and the sidebar)", n)
	}
	if n := strings.Count(list, `href="/category/cat-4/"`); n != 1 {
		t.Errorf("/blog/: the fifth category is linked %d times, want 1 (the sidebar only)", n)
	}
	cat := get(e.h, "/category/cat-2/").Body.String()
	has("/category/cat-2/", cat, `<a href="/category/cat-2/" aria-current="page">`, `<span class="qw-blog-card-badge">Cat 2</span>`)

	for range 2 {
		rec := get(e.h, "/blog/?s=sofa")
		body := rec.Body.String()
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Cache") == "HIT" {
			t.Fatalf("search: %d, Cache-Control %q, X-Cache %q", rec.Code, rec.Header().Get("Cache-Control"), rec.Header().Get("X-Cache"))
		}
		has("/blog/?s=sofa", body, "<title>Search results for “sofa” - Quick Wasters</title>", `<meta name="robots" content="noindex, follow">`,
			`"@type":"SearchResultsPage"`, "1 article found for “sofa”", `value="sofa"`, `<span aria-current="page">Search</span>`, `href="/post-03/"`)
		if n := strings.Count(body, `<h2 class="qw-blog-card-title">`); n != 1 {
			t.Errorf("search: %d cards, want 1", n)
		}
	}
	has("/blog/?s=post", get(e.h, "/blog/?s=post").Body.String(), "13 articles found", `href="/blog/page/2/?s=post" rel="next"`)
	has("/blog/page/2/?s=post", get(e.h, "/blog/page/2/?s=post").Body.String(), `href="/blog/?s=post" rel="prev"`, `<span aria-current="page">Page 2</span>`)
	has("/blog/?s=nothing", get(e.h, "/blog/?s=nothing").Body.String(), "0 articles found", "No articles found.")
	if body := get(e.h, "/blog/?s=+").Body.String(); strings.Contains(body, "noindex") || !strings.Contains(body, ">Our Blog</h1>") {
		t.Error("an empty search isn't the blog")
	}

	post := get(e.h, "/post-01/").Body.String()
	has("/post-01/", post, `href="https://www.facebook.com/sharer/sharer.php?u=https%3A%2F%2Fwww.example.test%2Fpost-01%2F"`,
		`href="https://wa.me/?text=Post%20post-01%20https%3A%2F%2Fwww.example.test%2Fpost-01%2F"`, `data-qw-copy="https://www.example.test/post-01/"`,
		"Related Articles", "Recent Posts", `<a href="/category/cat-0/">Cat 0</a>`, "1 min read", `<time datetime="2026-05-06">06 May 2026</time>`)
	if strings.Contains(post, `href="/post-01/"`) {
		t.Error("a post links to itself (its recent posts or related articles)")
	}
}

// The admin's preview is the post's own page, with the note at the top, kept
// from search engines and from every cache.
func TestBlogPreview(t *testing.T) {
	cfg := &config.Config{Env: "prod", SiteURL: "https://www.example.test", Timezone: time.UTC}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	views, err := Templates(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	data := content()
	h := &web.Handlers{Config: cfg, Views: views, Content: data, Log: logger}
	blog, err := data.BlogBySlug(context.Background(), "sofa-disposal-tips")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.BlogPreview(w, httptest.NewRequest("GET", "/admin/blogs/b1/preview", nil), blog, "Preview of a draft: visitors can't see this post until it's published.")
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatalf("%d, %v", w.Code, w.Header())
	}
	for _, want := range []string{
		`<p class="qw-preview-note" role="status"`, "Preview of a draft: visitors can&#39;t see this post until it&#39;s published.",
		`<meta name="robots" content="noindex, nofollow">`, `id="qw-post-title">Sofa &lt;disposal&gt; tips</h1>`,
		`<!--# include virtual="/parts/`, // the site's header and footer, which nginx puts in
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	// The post's own page has no note.
	if page := get(newEnv(t, nil, nil, content()).h, "/sofa-disposal-tips/").Body.String(); strings.Contains(page, "qw-preview-note") {
		t.Error("the post's page shows the preview's note")
	}
}
