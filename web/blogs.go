package web

import (
	"cmp"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/richtext"
)

// The blog keeps the current site's addresses: /blog/ and /blog/page/2/ for
// the list, /category/name/ (and /category/name/page/2/) for a category,
// /blog/?s=words for a search (WordPress's own), and /post-name/ for a post
// (served through Fallback). Its pages are the new design's (its blog pages),
// drawn here from the database, with the website's shared parts: the header
// and footer, the banner's photo, the quote box and the sidebar's quote card.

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
// text run together); blogHeading and blogIntro are the design's banner text.
const (
	blogDescription = "Tips and guides on rubbish removal, recycling and clearing homes and businesses in London, from Quick Wasters."
	blogHeading     = "Our Blog"
	blogIntro       = "Helpful tips, waste clearance guides, recycling advice and the latest news from Quick Wasters."
)

// blogPills is how many categories the buttons above the cards offer: those
// with most posts. The design has five, with short names of its own; four of
// the site's longer ones fill its one row. The sidebar lists them all.
const blogPills = 4

// blogRecent is how many of the newest posts the sidebar shows.
const blogRecent = 5

// BlogsPage is the view model of pages/blog-list.html (the list and category pages).
type BlogsPage struct {
	Heading    string // the H1: "Our Blog", the category's name, or "Search results"
	Intro      string // the line under it: the design's, or the category's description
	Blogs      []repository.BlogCard
	Categories []repository.BlogCategory // those with posts, most posts first: the sidebar
	Pills      []repository.BlogCategory // the first blogPills of them: the buttons above the cards
	Category   *repository.BlogCategory  // nil on /blog/ and the search
	Search     string                    // the words searched for, on /blog/?s=
	Total      int                       // the posts the list or the search holds
	Recent     []repository.BlogCard     // the newest posts, in the sidebar
	Pager      Pager
}

// withQuery adds a search to every address of a pager.
func (p Pager) withQuery(q string) Pager {
	if q == "" {
		return p
	}
	add := func(u string) string {
		if u == "" {
			return ""
		}
		return u + "?s=" + url.QueryEscape(q)
	}
	p.PrevURL, p.NextURL = add(p.PrevURL), add(p.NextURL)
	links := make([]PageLink, len(p.Links))
	for i, l := range p.Links {
		l.URL = add(l.URL)
		links[i] = l
	}
	p.Links = links
	return p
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

// Blogs serves GET /blog/ and /blog/page/{n}/, and the search, /blog/?s=. The
// posts' first addresses were /blog/?p=N: those go to the post, by the
// redirects table.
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

// blogList draws a page of /blog/ (cat is nil), of a category, or of a search
// (/blog/?s=). A category without its own SEO title or description uses its
// name, and its description or a sentence made from its name. A category with
// no posts, and every search, is kept out of search engines; a search is kept
// out of the page cache too, as each would be an entry.
func (h *Handlers) blogList(w http.ResponseWriter, r *http.Request, cat *repository.BlogCategory) {
	base, title, desc := "/blog/", "Blog", blogDescription
	view := BlogsPage{Heading: blogHeading, Intro: blogIntro, Category: cat}
	crumbs := []Crumb{{Name: "Blog", Href: base}}
	var catID *string
	if cat != nil {
		base, title = "/category/"+cat.Slug+"/", cmp.Or(cat.SEOTitle, cat.Name)
		desc = cmp.Or(cat.MetaDescription, cat.Description, cat.Name+": articles and tips from the Quick Wasters blog.")
		view.Heading, view.Intro = cat.Name, cat.Description
		crumbs = append(crumbs, Crumb{Name: cat.Name, Href: base})
		catID = &cat.ID
	} else if q := strings.TrimSpace(r.URL.Query().Get("s")); q != "" {
		if rs := []rune(q); len(rs) > repository.SearchQueryMax {
			q = strings.TrimSpace(string(rs[:repository.SearchQueryMax]))
		}
		view.Search, view.Heading, view.Intro = q, "Search results", ""
		title = "Search results for “" + q + "”"
		crumbs = append(crumbs, Crumb{Name: "Search", Href: base + "?s=" + url.QueryEscape(q)})
	}
	page, ok := h.listPage(w, r, base)
	if !ok {
		return
	}
	ctx := r.Context()
	n := perPage(catID)
	var blogs []repository.BlogCard
	var total int
	var err error
	if view.Search != "" {
		blogs, total, err = h.Content.SearchBlogs(ctx, view.Search, n, (page-1)*n)
	} else {
		blogs, total, err = h.Content.ListBlogs(ctx, catID, n, (page-1)*n)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	pages := (total + n - 1) / n
	if page > max(pages, 1) {
		h.NotFound(w, r)
		return
	}
	view.Blogs, view.Total, view.Pager = blogs, total, NewPager(page, pages, base).withQuery(view.Search)
	if view.Categories, err = h.Content.BlogCategories(ctx); err != nil {
		h.fail(w, r, err)
		return
	}
	view.Pills = view.Categories[:min(blogPills, len(view.Categories))]
	if view.Recent, err = h.Content.LatestBlogs(ctx, blogRecent); err != nil {
		h.fail(w, r, err)
		return
	}

	site := h.Config.SiteURL
	path := pageURL(base, page)
	query := ""
	if view.Search != "" {
		query = "?s=" + url.QueryEscape(view.Search)
	}
	own := site + path + query
	if page > 1 {
		crumbs = append(crumbs, Crumb{Name: "Page " + strconv.Itoa(page), Href: path + query})
	}
	m := DefaultMeta(own)
	m.Simple(listTitle(title, page), desc, own)
	pageType := "CollectionPage"
	switch {
	case view.Search != "":
		m.Robots, pageType = "noindex, follow", "SearchResultsPage"
		w.Header().Set("Cache-Control", "no-store")
	case total == 0:
		m.Robots = "noindex"
	}
	m.JSONLD = []any{Graph(
		map[string]any{
			"@type": pageType, "@id": own + "#collectionpage", "url": own, "name": strings.TrimSuffix(m.Title, " - "+SiteName),
			"description": desc, "isPartOf": ref(WebSiteID), "breadcrumb": ref(own + "#breadcrumb"), "inLanguage": Lang,
		},
		BreadcrumbJSONLD(site, own, crumbs),
	)}
	h.render(w, r, http.StatusOK, "blog-list.html", PageData{Meta: m, Crumbs: crumbs, BodyClass: "qw-blog", Page: view})
}

// listTitle is the title of page n of a list: "Blog - Quick Wasters", then
// "Blog - Page 2 - Quick Wasters".
func listTitle(title string, n int) string {
	if n > 1 {
		title, _ = withoutSiteName(strings.TrimSpace(title))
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
	Recent      []repository.BlogCard     // the newest posts but this one, in the sidebar
	Categories  []repository.BlogCategory // those with posts, most posts first, in the sidebar
	Share       []ShareLink               // links that share the post
	Preview     string                    // the admin's preview: the note at the top; "" on the site
}

// postRecent is how many of the newest posts a post's sidebar shows.
const postRecent = 4

// ShareLink is a link to a network's own share page: no outside script runs on
// the page, and nothing is sent until the reader chooses to share.
type ShareLink struct{ Name, Icon, URL string }

// shareLinks are the design's share buttons as links, for a page and its title.
func shareLinks(page, title string) []ShareLink {
	q := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	return []ShareLink{
		{"Facebook", "facebook", "https://www.facebook.com/sharer/sharer.php?u=" + q(page)},
		{"X", "x", "https://twitter.com/intent/tweet?url=" + q(page) + "&text=" + q(title)},
		{"WhatsApp", "whatsapp", "https://wa.me/?text=" + q(title+" "+page)},
		{"LinkedIn", "linkedin", "https://www.linkedin.com/sharing/share-offsite/?url=" + q(page)},
	}
}

// categoryIcon is the design's icon for a category, by the words in its name.
func categoryIcon(name string) template.HTML {
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("recycl", "upcycl"):
		return blogIcons["recycling"]
	case has("garden"):
		return blogIcons["leaf"]
	case has("commercial", "office", "business"):
		return blogIcons["building"]
	case has("house", "home", "residential"):
		return blogIcons["home"]
	case has("management"):
		return blogIcons["list"]
	case has("tips", "facts", "special", "uncategorized"):
		return blogIcons["guide"]
	}
	return blogIcons["waste"]
}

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
	h.blogPost(w, r, blog, "")
}

// BlogPreview draws a post as its page will look, whatever its status, for
// the admin's preview: with a note at the top, kept out of search engines and
// out of every cache.
func (h *Handlers) BlogPreview(w http.ResponseWriter, r *http.Request, blog *repository.Blog, note string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	h.blogPost(w, r, blog, note)
}

func (h *Handlers) blogPost(w http.ResponseWriter, r *http.Request, blog *repository.Blog, preview string) {
	related, err := h.relatedBlogs(r, blog)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	latest, err := h.Content.LatestBlogs(r.Context(), postRecent+1)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	recent := make([]repository.BlogCard, 0, postRecent)
	for _, b := range latest {
		if b.ID != blog.ID && len(recent) < postRecent {
			recent = append(recent, b)
		}
	}
	cats, err := h.Content.BlogCategories(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	site := h.Config.SiteURL
	path := "/" + blog.Slug + "/"
	own := site + path
	view := BlogPostPage{Blog: blog, ContentHTML: h.Images.PostPictures(richtext.Sanitize(blog.Content), blog.ImageURL != ""), ReadingTime: readingTime(blog.Content), URL: own,
		Related: related, Recent: recent, Categories: cats, Share: shareLinks(own, blog.Title), Preview: preview}

	m := DefaultMeta(own)
	title, desc := OwnTitle(blog.SEOTitle), blog.MetaDescription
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
	if preview != "" {
		m.Robots = "noindex, nofollow"
	}
	m.OG.Type = "article"
	published, modified := h.isoTime(blog.PublishedAt), h.isoTime(blog.ModifiedAt)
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
		m.OG.Images = []OGImage{{URL: img, Alt: blog.ImageAlt}}
		m.Twitter.Card, m.Twitter.Image = "summary_large_image", img
		post["image"] = []string{img}
	}
	m.Article = &Article{PublishedTime: published, ModifiedTime: modified, Section: blog.CategoryName}
	crumbs := []Crumb{{Name: "Blog", Href: "/blog/"}, {Name: blog.Title, Href: path}}
	m.JSONLD = []any{Graph(post, BreadcrumbJSONLD(site, own, crumbs))}
	h.render(w, r, http.StatusOK, "blog-post.html", PageData{Meta: m, Crumbs: crumbs, BodyClass: "qw-blog qw-blog-post", Page: view})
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
