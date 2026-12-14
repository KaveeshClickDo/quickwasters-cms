package server

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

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
			CategoryID: "bc1", UpdatedAt: day,
		})
	}
	e := newEnv(t, nil, nil, data)
	for path, want := range map[string][]string{
		"/blog/": {"<title>Blog - Quick Wasters</title>", `href="/post-11/"`, `<a href="/blog/page/2/" rel="next">`},
		"/blog/page/2/": {"<title>Blog - Page 2 - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/blog/page/2/">`,
			`href="/post-12/"`, `<a href="/blog/" rel="prev">`, `<span aria-current="page">Page 2</span>`},
		"/category/furniture/":        {"<title>Furniture tips - Quick Wasters</title>", "<h1>Furniture</h1>"},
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
		if got := strings.Count(get(e.h, path).Body.String(), `<h2 class="blog-card-title">`); got != want {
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
