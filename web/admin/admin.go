// Package admin is the content admin at /admin (Go + templ + HTMX). Staff sign
// in at /admin/login; each address is open to the roles it names (access.go).
// CSRF is covered by the server-wide http.CrossOriginProtection. Every write
// purges the public page cache.
package admin

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/httpx"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/storage"
	"quickwasters-cms/web/admin/views"
)

//go:embed static
var staticFiles embed.FS

// Purger clears the public page cache.
type Purger interface{ Purge() }

// Notices tells search engines which of the site's pages changed (IndexNow).
type Notices interface{ Changed(paths ...string) }

// Admin serves /admin.
type Admin struct {
	Store    Store
	Uploader *services.ImageUploader // nil: uploads unavailable
	// Preview draws a post as its page will look (web.Handlers.BlogPreview),
	// for the editor's Preview; nil: no preview.
	Preview func(w http.ResponseWriter, r *http.Request, b *repository.Blog, note string)
	Files   storage.Store // deletes replaced and removed images; may be nil
	Cache   Purger
	// IndexNow tells search engines when a post's pages change; nil: off.
	IndexNow Notices
	Prices   PriceSender  // emails prices from the enquiry inbox; nil: not set up
	Private  PrivateFiles // customers' photos and videos; nil: not shown
	Log      *slog.Logger
	Secure   bool
	// SiteDir is the website's site/ folder; a post can't take the address
	// of a page there. Empty: only the site's own addresses are checked.
	SiteDir string

	// Sign-in.
	Sessions   *auth.Sessions
	Accounts   repository.Accounts
	LoginLimit *httpx.Limiter
	ClientIP   func(*http.Request) string // nil: the connection address

	// Staff accounts.
	StaffMail StaffMailer // emails invites; nil: not set up
	// EmailOff: emails only go to the log (development), so the owner is shown an invite's link to pass on.
	EmailOff bool
	// Settings: the server's CONTACT_TO_EMAIL, where the forms' emails go when Settings names none, and what emails
	// a test from there (nil: not set up).
	OfficeDefault string
	TestMail      TestMailer
	TwoStepBox    *auth.SecretBox  // seals the two-step secrets
	ResetLimit    *httpx.Limiter   // "Forgot your password?" requests, by address and by email; nil: none
	Now           func() time.Time // nil: time.Now

	assetVersion string
	routeAccess  map[string]auth.Access // the guarded addresses' roles, for the tests
	previewMu    sync.Mutex             // photo previews are made one at a time
	background   sync.WaitGroup         // emails sent after the answer (password resets); tests wait for them
}

// Handler returns the /admin routes: the sign-in pages, and the rest for signed-in staff by role.
func (a *Admin) Handler() http.Handler {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	a.assetVersion = assetHash(sub)
	static := http.StripPrefix("/admin/static/", http.FileServer(http.FS(sub)))

	mux := http.NewServeMux()
	mux.Handle("GET /admin/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		static.ServeHTTP(w, r)
	}))
	// Every address but the static files looks up who is signed in.
	signedIn := a.Sessions.Middleware
	mux.Handle("GET /admin/login", signedIn(http.HandlerFunc(a.showLogin)))
	mux.Handle("POST /admin/login", signedIn(http.HandlerFunc(a.login)))
	mux.Handle("POST /admin/logout", signedIn(http.HandlerFunc(a.logout)))
	a.linkHandlers(mux, signedIn, inviteFlow)
	a.forgotHandlers(mux, signedIn)
	a.twoStepHandlers(mux, signedIn)
	guarded := &routeTable{a: a, mux: http.NewServeMux(), access: map[string]auth.Access{}}
	a.routes(guarded)
	a.routeAccess = guarded.access
	mux.Handle("/admin", signedIn(a.requireStaff(guarded.mux)))
	mux.Handle("/admin/", signedIn(a.requireStaff(guarded.mux)))
	return mux
}

func assetHash(fsys fs.FS) string {
	h := sha256.New()
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(fsys, p)
			h.Write([]byte(p))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// redirect performs a full-page redirect for normal and HTMX requests.
func (a *Admin) redirect(w http.ResponseWriter, r *http.Request, target string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// render writes a templ component as HTML.
func (a *Admin) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil && a.Log != nil {
		a.Log.Error("admin render", "path", r.URL.Path, "err", err)
	}
}

// page renders content inside the admin shell.
func (a *Admin) page(w http.ResponseWriter, r *http.Request, title string, content templ.Component) {
	a.pageStatus(w, r, http.StatusOK, title, content)
}

// pageStatus renders content inside the admin shell with the given status.
func (a *Admin) pageStatus(w http.ResponseWriter, r *http.Request, status int, title string, content templ.Component) {
	shell := views.Shell{Title: title, Path: r.URL.Path, AssetVersion: a.assetVersion, User: auth.FromContext(r.Context()), Flash: a.takeFlash(w, r), Counts: a.navCounts(r)}
	collapsed := false
	if c, err := r.Cookie(sidebarCookie); err == nil && c.Value == "1" {
		collapsed = true
	}
	ctx := templ.WithChildren(r.Context(), content)
	a.render(w, r.WithContext(ctx), status, views.Page(shell, collapsed))
}

// navCounts are the numbers the sidebar shows beside its links: the new
// enquiries, for the roles that use the inbox, and the gallery's photos waiting
// to be checked, for those who check them. A failed count leaves the number
// out; the page still opens.
func (a *Admin) navCounts(r *http.Request) map[string]int {
	u := auth.FromContext(r.Context())
	if a.Store == nil {
		return nil
	}
	counts := map[string]int{}
	if u.May(auth.Inbox) {
		if n, err := a.Store.AdminCountNewEnquiries(r.Context()); err != nil {
			a.log(slog.LevelWarn, "admin: new enquiries count", "err", err)
		} else {
			counts[views.CountNewEnquiries] = n
		}
	}
	if u.May(auth.GalleryCheck) {
		if n, err := a.Store.AdminCountGalleryDrafts(r.Context()); err != nil {
			a.log(slog.LevelWarn, "admin: gallery drafts count", "err", err)
		} else {
			counts[views.CountGalleryDrafts] = n
		}
	}
	return counts
}

const (
	flashCookie   = "admin_flash"
	sidebarCookie = "admin_sidebar"
)

func (a *Admin) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/admin", MaxAge: maxAge, HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode})
}

// flash stores a toast for the next full page (after a redirect).
func (a *Admin) flash(w http.ResponseWriter, kind, message string) {
	data, _ := json.Marshal(views.Flash{Kind: kind, Message: message})
	a.setCookie(w, flashCookie, base64.RawURLEncoding.EncodeToString(data), 60)
}

func (a *Admin) takeFlash(w http.ResponseWriter, r *http.Request) *views.Flash {
	c, err := r.Cookie(flashCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	a.setCookie(w, flashCookie, "", -1)
	data, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	var f views.Flash
	if json.Unmarshal(data, &f) != nil || f.Message == "" {
		return nil
	}
	return &f
}

func (a *Admin) sidebarPreference(w http.ResponseWriter, r *http.Request) {
	value := "0"
	if r.FormValue("collapsed") == "true" {
		value = "1"
	}
	a.setCookie(w, sidebarCookie, value, 365*24*3600)
	w.WriteHeader(http.StatusNoContent)
}

// changed runs after every successful write: the public site must show it.
func (a *Admin) changed() {
	if a.Cache != nil {
		a.Cache.Purge()
	}
}

// removeFiles deletes stored images (and their variants) that are no longer
// referenced. Failures are logged, never shown: the content change stands.
func (a *Admin) removeFiles(ctx context.Context, urls ...string) {
	if a.Files == nil {
		return
	}
	for _, u := range urls {
		if u == "" {
			continue
		}
		if err := storage.DeleteWithVariants(ctx, a.Files, u); err != nil && a.Log != nil {
			a.Log.Warn("admin: image not deleted", "url", u, "err", err)
		}
	}
}

func trimAll(values url.Values) {
	for k, vs := range values {
		for i := range vs {
			vs[i] = strings.TrimSpace(vs[i])
		}
		values[k] = vs
	}
}
