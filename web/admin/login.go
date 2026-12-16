package admin

import (
	"errors"
	"net/http"
	"strings"

	"quickwasters-cms/auth"
	"quickwasters-cms/httpx"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// Staff sign in at /admin/login. There are no visitor accounts.

// safeNext keeps only admin paths, so ?next= cannot send people elsewhere.
func safeNext(p string) string {
	if p != "/admin" && !strings.HasPrefix(p, "/admin/") || strings.HasPrefix(p, "/admin/login") || strings.HasPrefix(p, "/admin/logout") {
		return ""
	}
	return p
}

func (a *Admin) loginPage(w http.ResponseWriter, r *http.Request, status int, d views.LoginData) {
	d.AssetVersion = a.assetVersion
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	a.render(w, r, status, views.LoginPage(d))
}

// showLogin serves GET /admin/login.
func (a *Admin) showLogin(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	switch u := auth.FromContext(r.Context()); {
	case u.IsAdmin():
		http.Redirect(w, r, firstNonEmpty(next, "/admin"), http.StatusSeeOther)
	case u != nil:
		a.loginPage(w, r, http.StatusForbidden, views.LoginData{SignedInAs: u.Email})
	default:
		a.loginPage(w, r, http.StatusOK, views.LoginData{Next: next})
	}
}

// login serves POST /admin/login: email and password.
func (a *Admin) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	d := views.LoginData{Email: email, Next: safeNext(r.PostFormValue("next"))}
	if email == "" || password == "" {
		d.Error = "Enter your email address and password."
		a.loginPage(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	ip := r.RemoteAddr
	if a.ClientIP != nil {
		ip = a.ClientIP(r)
	}
	if !a.LoginLimit.Allow(ip) || !a.LoginLimit.Allow("email:"+strings.ToLower(email)) {
		d.Error = "Too many sign-in attempts. Please wait a few minutes and try again."
		a.loginPage(w, r, http.StatusTooManyRequests, d)
		return
	}
	acct, err := a.Accounts.AccountByEmail(r.Context(), email)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		auth.CheckUnknown(password) // same time as a wrong password
	case err != nil:
		if a.Log != nil {
			a.Log.Error("admin sign-in", "err", err)
		}
		d.Error = "Signing in failed. Please try again."
		a.loginPage(w, r, http.StatusInternalServerError, d)
		return
	}
	if acct == nil || !auth.CheckPassword(acct.PasswordHash, password) || !acct.IsAdmin() {
		d.Error = "Wrong email address or password."
		a.loginPage(w, r, http.StatusUnauthorized, d)
		return
	}
	if err := a.Sessions.Start(w, r, &acct.User); err != nil {
		if a.Log != nil {
			a.Log.Error("admin sign-in", "err", err)
		}
		d.Error = "Signing in failed. Please try again."
		a.loginPage(w, r, http.StatusInternalServerError, d)
		return
	}
	httpx.Redirect(w, r, firstNonEmpty(d.Next, "/admin"), http.StatusSeeOther)
}

// logout serves POST /admin/logout: the session is deleted, so the cookie is worth nothing even if a copy is kept.
func (a *Admin) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.Sessions.End(w, r); err != nil && a.Log != nil {
		a.Log.Error("admin sign-out", "err", err)
	}
	a.redirect(w, r, "/admin/login")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
