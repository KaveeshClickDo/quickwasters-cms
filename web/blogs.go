package web

import (
	"cmp"
	"html/template"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/richtext"
)

// The blog keeps the current site's addresses: /blog/ and /blog/page/2/ for
// the list, /category/name/ (and /category/name/page/2/) for a category, and
// /post-name/ for a post (served through Fallback). Its pages use the theme's
// markup and the website's shared parts, so they look like the rest of the
// site.

// Posts a page. The old /blog/ showed 12 before its "Load More" button, and the
// old category pages 10 a page, so each of their page addresses (/category/
// recycling/page/3/) keeps its place.
const (
	blogsPerPage    = 12
	categoryPerPage = 10
)

// perPage is how many posts a page of the list shows: /blog/ (catID is nil)
// or a category.
func perPage(catID *string) int {
	if catID == nil {
		return blogsPerPage
	}
	return categoryPerPage
}

// blogDescription is the description of /blog/ (the old one was the page's
// text run together).
const blogDescription = "Tips and guides on rubbish removal, recycling and clearing homes and businesses in London, from Quick Wasters."

// BlogsPage is the view model of pages/blog-list.html (the list and category pages).
type BlogsPage struct {
	Heading    string // the H1: "Blog", or the category's name
	Intro      string // the category's description
	Blogs      []repository.BlogCard
	Categories []repository.BlogCategory // those with posts, for the links under the list
	Category   *repository.BlogCategory  // nil on /blog/
	Pager      Pager
}

// Pager is the numbered pagination.
type Pager struct {
	Current, Total int
	PrevURL        string
	NextURL        string
	Links          []PageLink
}

// PageLink is one entry: a page number, or an ellipsis when Gap is set.
type PageLink struct {
	Number int
	URL    string
	Gap    bool
}

// pageURL is the address of page n of a list whose first page is base ("/blog/").
func pageURL(base string, n int) string {
	if n <= 1 {
		return base
	}
	return base + "page/" + strconv.Itoa(n) + "/"
}

// NewPager builds the pagination: up to five numbers around the current page,
// plus the first and last with ellipses. base is the list's first page.
func NewPager(current, total int, base string) Pager {
	p := Pager{Current: current, Total: total}
	if total <= 1 {
		return p
	}
	start := max(1, current-2)
	end := min(total, start+4)
	if end-start+1 < 5 {
		start = max(1, end-4)
	}
	if start > 1 {
		p.Links = append(p.Links, PageLink{Number: 1, URL: pageURL(base, 1)})
		if start > 2 {
			p.Links = append(p.Links, PageLink{Gap: true})
		}
	}
	for i := start; i <= end; i++ {
		p.Links = append(p.Links, PageLink{Number: i, URL: pageURL(base, i)})
	}
	if end < total {
		if end < total-1 {
			p.Links = append(p.Links, PageLink{Gap: true})
		}
		p.Links = append(p.Links, PageLink{Number: total, URL: pageURL(base, total)})
	}
	if current > 1 {
		p.PrevURL = pageURL(base, current-1)
	}
	if current < total {
		p.NextURL = pageURL(base, current+1)
	}
	return p
}

// listPage reads {n} from ".../page/{n}/". It answers false after sending a
// redirect (page 1 lives at the list's own address) or a 404.
func (h *Handlers) listPage(w http.ResponseWriter, r *http.Request, base string) (int, bool) {
	raw := r.PathValue("n")
	if raw == "" {
		return 1, true
	}
	n, err := strconv.Atoi(raw)
	switch {
	case err != nil || n < 1 || strconv.Itoa(n) != raw:
		h.NotFound(w, r)
		return 0, false
	case n == 1:
		http.Redirect(w, r, base, http.StatusMovedPermanently)
		return 0, false
	}
	return n, true
}

// Blogs serves GET /blog/ and /blog/page/{n}/. The posts' first addresses
// were /blog/?p=N: those go to the post, by the redirects table.
func (h *Handlers) Blogs(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("n") == "" && r.URL.Query().Get("p") != "" && h.redirectRule(w, r, ruleAddress(r.URL)) {
		return
	}
	h.blogList(w, r, nil)
}

// BlogCategory serves GET /category/{slug}/ and /category/{slug}/page/{n}/.
func (h *Handlers) BlogCategory(w http.ResponseWriter, r *http.Request) {
	cat, err := h.Content.BlogCategoryBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.blogList(w, r, cat)
}

// blogList draws a page of /blog/ (cat is nil) or of a category. A category
// without its own SEO title or description uses its name, and its description
// or a sentence made from its name. A category with no posts is kept out of
// search.
func (h *Handlers) blogList(w http.ResponseWriter, r *http.Request, cat *repository.BlogCategory) {
	base, title, desc := "/blog/", "Blog", blogDescription
	view := BlogsPage{Heading: "Blog", Category: cat}
	crumbs := []Crumb{{Name: "Blog", Href: base}}
	bodyClass := "archive blog"
	var catID *string
	if cat != nil {
		base, title = "/category/"+cat.Slug+"/", cmp.Or(cat.SEOTitle, cat.Name)
		desc = cmp.Or(cat.MetaDescription, cat.Description, cat.Name+": articles and tips from the Quick Wasters blog.")
		view.Heading, view.Intro = cat.Name, cat.Description
		crumbs = append(crumbs, Crumb{Name: cat.Name, Href: base})
		bodyClass = "archive category"
		catID = &cat.ID
	}
	page, ok := h.listPage(w, r, base)
	if !ok {
		return
	}
	ctx := r.Context()
	n := perPage(catID)
	blogs, total, err := h.Content.ListBlogs(ctx, catID, n, (page-1)*n)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	pages := (total + n - 1) / n
	if page > max(pages, 1) {
		h.NotFound(w, r)
		return
	}
	view.Blogs, view.Pager = blogs, NewPager(page, pages, base)
	if view.Categories, err = h.Content.BlogCategories(ctx); err != nil {
		h.fail(w, r, err)
		return
	}

	site := h.Config.SiteURL
	path := pageURL(base, page)
	own := site + path
	if page > 1 {
		crumbs = append(crumbs, Crumb{Name: "Page " + strconv.Itoa(page), Href: path})
	}
	m := DefaultMeta(own)
	m.Simple(listTitle(title, page), desc, own)
	if total == 0 {
		m.Robots = "noindex"
	}
	m.JSONLD = []any{Graph(
		map[string]any{
			"@type": "CollectionPage", "@id": own + "#collectionpage", "url": own, "name": strings.TrimSuffix(m.Title, " - "+SiteName),
			"description": desc, "isPartOf": ref(WebSiteID), "breadcrumb": ref(own + "#breadcrumb"), "inLanguage": Lang,
		},
		BreadcrumbJSONLD(site, own, crumbs),
	)}
	h.render(w, r, http.StatusOK, "blog-list.html", PageData{Meta: m, Crumbs: crumbs, BodyClass: bodyClass, Page: view})
}

// listTitle is the title of page n of a list: "Blog - Quickwasters", then
// "Blog - Page 2 - Quickwasters".
func listTitle(title string, n int) string {
	if n > 1 {
		title = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(title), "- "+SiteName))
		title += " - Page " + strconv.Itoa(n)
	}
	return PageTitle(title)
}

// BlogPostPage is the view model of pages/blog-post.html.
type BlogPostPage struct {
	*repository.Blog
	ContentHTML template.HTML
	ReadingTime int // minutes, 220 words a minute
	URL         string
	Related     []repository.BlogCard
	Recent      []repository.BlogCard // the newest posts, in the sidebar
}

// coverSizes is how wide a post's cover is drawn: the page's main column
// (blog-post.html gives the same sizes).
const coverSizes = "(max-width: 991px) 100vw, 750px"

var tagRE = regexp.MustCompile(`<[^>]*>`)

// readingTime counts words: tags and &nbsp; become spaces.
func readingTime(html string) int {
	text := strings.ReplaceAll(tagRE.ReplaceAllString(html, " "), "&nbsp;", " ")
	return max(1, int(math.Ceil(float64(len(strings.Fields(text)))/220)))
}

// BlogPost serves a post at /{slug}/. A post without its own SEO title or
// description uses its title and summary. Its structured data is written from
// its fields: schema pasted into a post isn't printed.
func (h *Handlers) BlogPost(w http.ResponseWriter, r *http.Request, blog *repository.Blog) {
	related, err := h.relatedBlogs(r, blog)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	recent, err := h.Content.LatestBlogs(r.Context(), 5)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	site := h.Config.SiteURL
	path := "/" + blog.Slug + "/"
	own := site + path
	view := BlogPostPage{Blog: blog, ContentHTML: richtext.Sanitize(blog.Content), ReadingTime: readingTime(blog.Content), URL: own, Related: related, Recent: recent}

	m := DefaultMeta(own)
	title, desc := blog.SEOTitle, blog.MetaDescription
	if title == "" {
		title = PageTitle(blog.Title)
	}
	if desc == "" {
		desc = blog.Summary
	}
	m.Simple(title, desc, own)
	if blog.CanonicalURL != "" {
		m.Canonical = blog.CanonicalURL
	}
	if blog.Noindex {
		m.Robots = "noindex"
	}
	m.OG.Type = "article"
	published, modified := h.isoTime(blog.PublishedAt), h.isoTime(blog.UpdatedAt)
	post := map[string]any{
		"@type": "BlogPosting", "@id": own + "#article", "headline": blog.Title, "description": desc,
		"datePublished": published, "dateModified": modified,
		"author": ref(OrganizationID), "publisher": ref(OrganizationID),
		"mainEntityOfPage": own, "inLanguage": Lang,
	}
	if blog.CategoryName != "" {
		post["articleSection"] = blog.CategoryName
	}
	if blog.ImageURL != "" {
		// Covers moved from WordPress are files on the site, stored as paths;
		// share images need the whole address.
		img := blog.ImageURL
		if strings.HasPrefix(img, "/") && !strings.HasPrefix(img, "//") {
			img = site + img
		}
		m.OG.Images = []OGImage{{URL: img}}
		m.Twitter.Card, m.Twitter.Image = "summary_large_image", img
		m.Preloads = []Preload{h.imagePreload(blog.ImageURL, coverSizes)}
		post["image"] = []string{img}
	}
	m.Article = &Article{PublishedTime: published, ModifiedTime: modified, Section: blog.CategoryName}
	crumbs := []Crumb{{Name: "Blog", Href: "/blog/"}, {Name: blog.Title, Href: path}}
	m.JSONLD = []any{Graph(post, BreadcrumbJSONLD(site, own, crumbs))}
	h.render(w, r, http.StatusOK, "blog-post.html", PageData{Meta: m, Crumbs: crumbs, BodyClass: "single single-post", Page: view})
}

// imagePreload is the preload hint for a page's largest image.
func (h *Handlers) imagePreload(url, sizes string) Preload {
	p := Preload{Href: url}
	if set := h.Images.Srcset(url); set != "" {
		p.ImageSrcset, p.ImageSizes = set, sizes
	}
	return p
}

// relatedBlogs: up to three posts from the same category (newest of the
// category's six newest), topped up with the newest posts overall.
func (h *Handlers) relatedBlogs(r *http.Request, blog *repository.Blog) ([]repository.BlogCard, error) {
	same, _, err := h.Content.ListBlogs(r.Context(), &blog.CategoryID, 6, 0)
	if err != nil {
		return nil, err
	}
	out := make([]repository.BlogCard, 0, 3)
	seen := map[string]bool{blog.ID: true}
	for _, b := range same {
		if !seen[b.ID] {
			seen[b.ID] = true
			out = append(out, b)
		}
	}
	if len(out) >= 3 {
		return out[:3], nil
	}
	recent, _, err := h.Content.ListBlogs(r.Context(), nil, 6, 0)
	if err != nil {
		return nil, err
	}
	for _, b := range recent {
		if !seen[b.ID] && len(out) < 3 {
			seen[b.ID] = true
			out = append(out, b)
		}
	}
	return out, nil
}

// isoTime formats a time for the article:* tags and the structured data: in
// the site's time zone, with its offset.
func (h *Handlers) isoTime(t time.Time) string {
	if tz := h.Config.Timezone; tz != nil {
		t = t.In(tz)
	}
	return t.Format(time.RFC3339)
}
