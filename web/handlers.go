package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"quickwasters-cms/config"
	"quickwasters-cms/httpx"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/storage"
)

// Handlers serve the public pages and forms.
type Handlers struct {
	Config  *config.Config
	Views   *Views
	Content repository.Content
	Images  ImageVariants
	Log     *slog.Logger

	Secret       []byte               // signs form stamps (the session secret)
	Enquiries    *services.Enquiries  // the emails about what the forms send
	EnquiryStore repository.Enquiries // keeps what the forms send
	Private      storage.Private      // keeps the photos and videos sent with them
	Boroughs     BoroughFinder        // finds a quote's borough from its postcode; nil: no lookup
	ClientIP     func(*http.Request) string
	FormLimit    *httpx.Limiter       // forms per address
	Crawlers     CrawlerSettings      // the AI crawler switches for robots.txt; nil: both on
	Availability AvailabilitySettings // the availability bar; nil: none
	GalleryJobs  GallerySource        // the gallery page's jobs; nil: no gallery
	Now          func() time.Time     // tests; nil means time.Now
}

// CrawlerSettings says whether robots.txt lets AI search engines and AI training crawlers in (the owner's
// Settings, repository.Postgres).
type CrawlerSettings interface {
	AISwitches(ctx context.Context) (search, training bool, err error)
}

func (h *Handlers) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Handlers) clientIP(r *http.Request) string {
	if h.ClientIP == nil {
		return r.RemoteAddr
	}
	return h.ClientIP(r)
}

// render fills the shared parts of PageData and draws a page. A page that
// names no body class is a plain page in the blog's look: a banner with its
// heading, then its text (the 404, error and form result pages).
func (h *Handlers) render(w http.ResponseWriter, r *http.Request, status int, page string, d PageData) {
	d.Site = SiteFor(h.Config, r)
	if d.Meta.Title == "" {
		d.Meta = DefaultMeta(h.Config.SiteURL + r.URL.Path)
	}
	if d.BodyClass == "" {
		d.BodyClass = "qw-blog qw-simple"
	}
	h.Views.Render(w, status, page, d)
}

// NotFoundPage is the 404 page's view model: Gone says the page was removed
// for good (410).
type NotFoundPage struct{ Gone bool }

// NotFound draws the 404 page.
func (h *Handlers) NotFound(w http.ResponseWriter, r *http.Request) {
	m := DefaultMeta("")
	m.Title = PageTitle("Page not found")
	m.Robots = "noindex"
	h.render(w, r, http.StatusNotFound, "not-found.html", PageData{Meta: m, Page: NotFoundPage{}})
}

// Gone draws the 404 page for an address that is gone for good (410), so
// search engines drop it sooner.
func (h *Handlers) Gone(w http.ResponseWriter, r *http.Request) {
	m := DefaultMeta("")
	m.Title = PageTitle("Page removed")
	m.Robots = "noindex"
	h.render(w, r, http.StatusGone, "not-found.html", PageData{Meta: m, Page: NotFoundPage{Gone: true}})
}

// ServerError draws the 500 page.
func (h *Handlers) ServerError(w http.ResponseWriter, r *http.Request) {
	m := DefaultMeta("")
	m.Title = PageTitle("Something went wrong")
	m.Robots = "noindex"
	h.render(w, r, http.StatusInternalServerError, "error.html", PageData{Meta: m})
}

// fail answers a repository error: not found → 404, anything else → logged 500.
func (h *Handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		h.NotFound(w, r)
		return
	}
	h.Log.Error("request failed", "path", r.URL.Path, "err", err)
	h.ServerError(w, r)
}

// Fallback answers every address no route claims. nginx sends here each
// address the website has no file for: a single-segment address ending in a
// slash is a blog post ("/post-name/"); anything else is an old address or the
// 404 page.
func (h *Handlers) Fallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.NotFound(w, r)
		return
	}
	if slug, ok := postSlug(r.URL.Path); ok {
		blog, err := h.Content.BlogBySlug(r.Context(), slug)
		if err == nil {
			h.BlogPost(w, r, blog)
			return
		}
		if !errors.Is(err, repository.ErrNotFound) {
			h.fail(w, r, err)
			return
		}
	}
	h.oldAddress(w, r)
}

// postSlug reads "/post-name/" as the slug "post-name".
func postSlug(p string) (string, bool) {
	s, ok := strings.CutPrefix(p, "/")
	if !ok {
		return "", false
	}
	s, ok = strings.CutSuffix(s, "/")
	if !ok || s == "" || strings.Contains(s, "/") {
		return "", false
	}
	return s, true
}
