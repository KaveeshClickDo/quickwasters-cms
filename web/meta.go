package web

import "strings"

// Meta is everything the SEO head (layout/seo-head.html) prints. Handlers
// start from DefaultMeta and override per page.
type Meta struct {
	Title       string // the full <title>, suffix included
	Description string
	Robots      string // DefaultRobots unless a page says otherwise
	Canonical   string // absolute URL

	OG      OpenGraph
	Twitter Twitter
	Article *Article // og:type article pages (blog posts)

	// JSONLD blocks printed in the head, in order. Each is a value that
	// marshals to JSON: a page prints one, its Graph.
	JSONLD []any

	// Preloads are the page's largest image(s), for <link rel="preload" as="image">.
	Preloads []Preload
}

// OpenGraph holds the og:* tags; empty fields are not printed.
type OpenGraph struct {
	Title       string
	Description string
	URL         string
	SiteName    string
	Locale      string
	Type        string
	Images      []OGImage
}

// OGImage is one og:image with its optional size and alt text.
type OGImage struct {
	URL    string
	Width  int
	Height int
	Alt    string
}

// Twitter holds the twitter:* tags; empty fields are not printed.
type Twitter struct {
	Card        string
	Title       string
	Description string
	Image       string
}

// Article holds article:* tags for blog posts.
type Article struct {
	PublishedTime string
	ModifiedTime  string
	Section       string
}

// Preload describes the page's largest image so the browser fetches it first.
type Preload struct {
	Href        string
	ImageSrcset string
	ImageSizes  string
	Media       string
}

// SiteName is the business's name as its titles end ("Blog - Quick Wasters"),
// spelled as the website's pages spell it.
const SiteName = "Quick Wasters"

// oldSiteName is how the WordPress site spelled the name in its titles. A
// title typed before the spelling was settled may still end with it.
const oldSiteName = "Quickwasters"

// withoutSiteName returns a title without its "- Quick Wasters" ending, in
// either spelling, and whether it had one.
func withoutSiteName(t string) (string, bool) {
	for _, name := range []string{SiteName, oldSiteName} {
		if s, ok := strings.CutSuffix(t, "- "+name); ok {
			return strings.TrimSpace(s), true
		}
	}
	return t, false
}

// OwnTitle is a title typed in full (a post's SEO title): kept as it is, but
// an ending in the old spelling ("- Quickwasters") is spelled the site's way.
func OwnTitle(t string) string {
	if s, ok := strings.CutSuffix(strings.TrimSpace(t), "- "+oldSiteName); ok {
		return s + "- " + SiteName
	}
	return t
}

// PageTitle applies the site's title pattern ("%s - Quick Wasters"). A title
// that ends with the name already keeps it, spelled the site's way.
func PageTitle(t string) string {
	t, _ = withoutSiteName(strings.TrimSpace(t))
	if t == "" {
		return SiteName
	}
	return t + " - " + SiteName
}

// DefaultRobots is the robots tag of a page search engines may show, as on
// the website's pages: large image previews allowed.
const DefaultRobots = "max-image-preview:large"

// DefaultMeta is the metadata a page gets when it sets nothing itself.
// canonical is the page's own absolute URL.
func DefaultMeta(canonical string) Meta {
	return Meta{
		Title:     SiteName,
		Robots:    DefaultRobots,
		Canonical: canonical,
		OG:        OpenGraph{URL: canonical, Locale: "en_GB", Type: "website"},
		Twitter:   Twitter{Card: "summary"},
	}
}

// Simple sets the title, description and URL, repeated in Open Graph and Twitter.
func (m *Meta) Simple(title, description, url string) {
	m.Title = title
	m.Description = description
	m.OG.Title, m.OG.Description, m.OG.URL = title, description, url
	m.Twitter.Title, m.Twitter.Description = title, description
}

// Crumb is one breadcrumb: Href is site-relative.
type Crumb struct {
	Name string
	Href string
}

// The business and the website are described once, in the website's schema
// part (parts/schema.html), which every page includes; a page's own
// structured data points to them by these ids.
const (
	OrganizationID = "https://www.quickwasters.co.uk/#organization"
	WebSiteID      = "https://www.quickwasters.co.uk/#website"
)

// Lang is the language of every page, as the schema writes it.
const Lang = "en-GB"

// ref points to a node by its id.
func ref(id string) map[string]any { return map[string]any{"@id": id} }

// Graph is a page's structured data: one JSON-LD block of its nodes.
func Graph(nodes ...map[string]any) map[string]any {
	g := make([]any, len(nodes))
	for i, n := range nodes {
		g[i] = n
	}
	return map[string]any{"@context": "https://schema.org", "@graph": g}
}

// BreadcrumbJSONLD builds the page's BreadcrumbList node: Home first, then
// the crumbs, as absolute URLs. pageURL is the page's own address.
func BreadcrumbJSONLD(siteURL, pageURL string, crumbs []Crumb) map[string]any {
	items := []any{map[string]any{"@type": "ListItem", "position": 1, "name": "Home", "item": siteURL + "/"}}
	for i, c := range crumbs {
		items = append(items, map[string]any{
			"@type": "ListItem", "position": i + 2, "name": c.Name, "item": siteURL + c.Href,
		})
	}
	return map[string]any{"@type": "BreadcrumbList", "@id": pageURL + "#breadcrumb", "itemListElement": items}
}
