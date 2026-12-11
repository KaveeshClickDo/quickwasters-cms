package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"quickwasters-cms/repository"
)

// BlogSitemap serves GET /sitemap-blog.xml: /blog/, the posts that may be
// indexed and the categories with posts, each with when its content last
// changed (/blog/: the newest change among the posts). The website's
// /sitemap.xml lists it next to the sitemap of its own pages. XML is written
// in Go, not by a template.
func (h *Handlers) BlogSitemap(w http.ResponseWriter, r *http.Request) {
	src, err := h.Content.Sitemap(r.Context())
	if err != nil {
		h.Log.Error("sitemap", "err", err)
		http.Error(w, "Error generating sitemap", http.StatusInternalServerError)
		return
	}
	site := h.Config.SiteURL
	blog := repository.SitemapEntry{URL: site + "/blog/"}
	entries := []repository.SitemapEntry{}
	for _, b := range src.Blogs {
		entries = append(entries, repository.SitemapEntry{URL: site + "/" + b.URL + "/", LastMod: b.LastMod})
	}
	for _, c := range src.BlogCategories {
		entries = append(entries, repository.SitemapEntry{URL: site + "/category/" + c.URL + "/", LastMod: c.LastMod})
		if c.LastMod.After(blog.LastMod) {
			blog.LastMod = c.LastMod // every post has a category
		}
	}
	entries = append([]repository.SitemapEntry{blog}, entries...)

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">\n")
	for _, e := range entries {
		b.WriteString("  <url>\n    <loc>" + xmlEscape(e.URL) + "</loc>\n")
		if !e.LastMod.IsZero() {
			b.WriteString("    <lastmod>" + lastMod(e.LastMod) + "</lastmod>\n")
		}
		b.WriteString("  </url>\n")
	}
	b.WriteString("</urlset>\n")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

// lastMod writes a sitemap date: a date and time with its time zone, in UTC
// (2026-12-10T09:33:00+00:00), as search engines ask.
func lastMod(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05-07:00") }

// Robots serves GET /robots.txt: crawlers may read every page, but not the
// form handlers under /api/, and the sitemap is named.
func (h *Handlers) Robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /api/\n\nSitemap: %s/sitemap.xml\n", h.Config.SiteURL)
}

var xmlReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func xmlEscape(s string) string { return xmlReplacer.Replace(s) }
