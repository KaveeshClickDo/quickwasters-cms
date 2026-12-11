// Package web holds the public pages the CMS draws behind the website's nginx:
// the blog, the sitemap and the error pages, plus the form endpoints. Handlers
// build view models; the templates in web/templates hold the markup, and nginx
// fills in the website's shared header and footer (SSI include lines).
package web

import (
	"net/http"
	"time"

	"quickwasters-cms/config"
)

// Site is shared by every page.
type Site struct {
	URL  string // canonical base URL, no trailing slash
	Path string // request path
	Year int
}

// PageData is the envelope every page template receives.
type PageData struct {
	Site      Site
	Meta      Meta
	Crumbs    []Crumb // visible breadcrumb trail after "Home" (empty: none)
	BodyClass string  // the theme's body classes for the page type ("single", "archive", "page")
	Page      any     // the page's own view model
}

// SiteFor builds the Site part of PageData for a request.
func SiteFor(cfg *config.Config, r *http.Request) Site {
	return Site{URL: cfg.SiteURL, Path: r.URL.Path, Year: time.Now().In(cfg.Timezone).Year()}
}
