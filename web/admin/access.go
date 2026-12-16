package admin

import (
	"net/http"
	"net/url"

	"quickwasters-cms/auth"
	"quickwasters-cms/web/admin/views"
)

// Who may use what. Every signed-in member of staff gets past requireStaff; each address then names the roles that
// may use it (auth.AnyStaff, auth.Inbox, auth.Blog or auth.OwnerOnly), and anyone else gets "no access".

// routeTable registers the admin's guarded addresses, each with the roles that may use it. There is no other way to
// add one, so none can be left without its roles.
type routeTable struct {
	a      *Admin
	mux    *http.ServeMux
	access map[string]auth.Access // by pattern, for the tests
}

func (t *routeTable) handle(pattern string, access auth.Access, h http.HandlerFunc) {
	if len(access) == 0 {
		panic("admin: " + pattern + " names no roles")
	}
	t.access[pattern] = access
	t.mux.Handle(pattern, t.a.allow(access, h))
}

// requireStaff sends signed-out visitors to /admin/login, and those who have given only their password to the second
// step, with the page they asked for when it was a page.
func (a *Admin) requireStaff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		u := auth.FromContext(r.Context())
		if u == nil || !auth.KnownRole(u.Role) {
			target := "/admin/login"
			if r.Method == http.MethodGet && u == nil {
				target += "?next=" + url.QueryEscape(r.URL.RequestURI())
			}
			a.redirect(w, r, target)
			return
		}
		// The password alone opens only the second step (twostep.go).
		if s := auth.SessionFromContext(r.Context()); s.MFAAt == nil {
			target := "/admin/two-step"
			if r.Method == http.MethodGet {
				target = twoStepURL(r.URL.RequestURI())
			}
			a.redirect(w, r, target)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allow lets through only the roles access names.
func (a *Admin) allow(access auth.Access, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !auth.FromContext(r.Context()).May(access) {
			a.forbidden(w, r)
			return
		}
		h(w, r)
	})
}

// forbidden answers a request the person's role doesn't allow: a page saying so, or for a form or HTMX request a
// short message.
func (a *Admin) forbidden(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || isHTMX(r) {
		http.Error(w, "Your role doesn't allow this.", http.StatusForbidden)
		return
	}
	a.pageStatus(w, r, http.StatusForbidden, "No access", views.EmptyStateForbidden())
}
