package web

import (
	"net/http"
	"strings"

	"quickwasters-cms/repository"
)

// Sitemap serves GET /sitemap.xml: the blog, its posts and its categories.
// The website's page files join it later. XML is written in Go, not by a template.
func (h *Handlers) Sitemap(w http.ResponseWriter, r *http.Request) {
	src, err := h.Content.Sitemap(r.Context())
	if err != nil {
		h.Log.Error("sitemap", "err", err)
		http.Error(w, "Error generating sitemap", http.StatusInternalServerError)
		return
	}
	site := h.Config.SiteURL
	entries := []repository.SitemapEntry{{URL: site + "/blog/"}}
	for _, b := range src.Blogs {
		entries = append(entries, repository.SitemapEntry{URL: site + "/" + b.URL + "/", LastMod: b.LastMod})
	}
	for _, c := range src.BlogCategories {
		entries = append(entries, repository.SitemapEntry{URL: site + "/category/" + c.URL + "/", LastMod: c.LastMod})
	}

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">\n")
	for _, e := range entries {
		b.WriteString("  <url>\n    <loc>" + xmlEscape(e.URL) + "</loc>\n")
		if !e.LastMod.IsZero() {
			b.WriteString("    <lastmod>" + e.LastMod.UTC().Format("2006-01-02") + "</lastmod>\n")
		}
		b.WriteString("  </url>\n")
	}
	b.WriteString("</urlset>\n")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

var xmlReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func xmlEscape(s string) string { return xmlReplacer.Replace(s) }
