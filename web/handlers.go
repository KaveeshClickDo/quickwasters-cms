package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"quickwasters-cms/config"
	"quickwasters-cms/httpx"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
)

// Handlers serve the public pages and forms.
type Handlers struct {
	Config  *config.Config
	Views   *Views
	Content repository.Content
	Images  ImageVariants
	Log     *slog.Logger

	Secret       []byte // signs form stamps (the session secret)
	Contact      *services.Contact
	ClientIP     func(*http.Request) string
	ContactLimit *httpx.Limiter
	Now          func() time.Time // tests; nil means time.Now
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
// names no body class gets the theme's plain page's ("page").
func (h *Handlers) render(w http.ResponseWriter, r *http.Request, status int, page string, d PageData) {
	d.Site = SiteFor(h.Config, r)
	if d.Meta.Title == "" {
		d.Meta = DefaultMeta(h.Config.SiteURL + r.URL.Path)
	}
	if d.BodyClass == "" {
		d.BodyClass = "page"
	}
	h.Views.Render(w, status, page, d)
}

// NotFound draws the 404 page.
func (h *Handlers) NotFound(w http.ResponseWriter, r *http.Request) {
	m := DefaultMeta("")
	m.Title = PageTitle("Page not found")
	m.Robots = "noindex"
	h.render(w, r, http.StatusNotFound, "not-found.html", PageData{Meta: m})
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
// slash is a blog post ("/post-name/"); anything else is the 404 page.
func (h *Handlers) Fallback(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if slug, ok := postSlug(r.URL.Path); ok {
			h.BlogPost(w, r, slug)
			return
		}
	}
	h.NotFound(w, r)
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
