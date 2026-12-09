package web

import "strings"

// Meta is everything the SEO head (layout/seo-head.html) prints. Handlers
// start from DefaultMeta and override per page.
type Meta struct {
	Title       string // the full <title>, suffix included
	Description string
	Robots      string // "index, follow" unless a page says otherwise
	Canonical   string // absolute URL

	OG      OpenGraph
	Twitter Twitter
	Article *Article // og:type article pages (blog posts)

	// JSONLD blocks printed in the head, in order. Each is a value that
	// marshals to JSON (a map, a struct, or json.RawMessage from the database).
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

// SiteName is the name the current site uses in its titles ("Blog - Quickwasters").
const SiteName = "Quickwasters"

// PageTitle applies the current site's title pattern ("%s - Quickwasters").
// A title that already ends with the suffix is left alone.
func PageTitle(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return SiteName
	}
	if strings.HasSuffix(t, "- "+SiteName) {
		return t
	}
	return t + " - " + SiteName
}

// DefaultMeta is the metadata a page gets when it sets nothing itself.
// canonical is the page's own absolute URL.
func DefaultMeta(canonical string) Meta {
	return Meta{
		Title:     SiteName,
		Robots:    "index, follow",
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

// BreadcrumbJSONLD builds the BreadcrumbList schema: Home first, absolute URLs.
func BreadcrumbJSONLD(siteURL string, crumbs []Crumb) map[string]any {
	items := []any{map[string]any{"@type": "ListItem", "position": 1, "name": "Home", "item": siteURL + "/"}}
	for i, c := range crumbs {
		items = append(items, map[string]any{
			"@type": "ListItem", "position": i + 2, "name": c.Name, "item": siteURL + c.Href,
		})
	}
	return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": items}
}
