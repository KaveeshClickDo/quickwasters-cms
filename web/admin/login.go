package admin

import (
	"errors"
	"log/slog"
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
	if auth.FromContext(r.Context()) != nil {
		http.Redirect(w, r, firstNonEmpty(next, "/admin"), http.StatusSeeOther)
		return
	}
	a.loginPage(w, r, http.StatusOK, views.LoginData{Next: next})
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
	if !a.LoginLimit.Allow(a.clientIP(r)) || !a.LoginLimit.Allow("email:"+strings.ToLower(email)) {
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
	// A locked account is refused even with the right password, with the same answer, so the answer never says
	// whether an account exists or is locked; the password is checked anyway, for the same time.
	now := a.now()
	right := acct != nil && auth.CheckPassword(acct.PasswordHash, password)
	if acct == nil || !right || acct.Locked(now) || !auth.KnownRole(acct.Role) {
		if acct != nil && !right && !acct.Locked(now) {
			a.failedLogin(r, acct, now)
		}
		d.Error = "Wrong email address or password. After 5 wrong tries in a row, an account is locked for 15 minutes."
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
	a.recordAs(r, repository.AuditEntry{UserID: acct.ID, Action: "session.start", SubjectType: "user", SubjectID: acct.ID, Summary: "Signed in"})
	httpx.Redirect(w, r, firstNonEmpty(d.Next, "/admin"), http.StatusSeeOther)
}

// logout serves POST /admin/logout: the session is deleted, so the cookie is worth nothing even if a copy is kept.
func (a *Admin) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.Sessions.End(w, r); err != nil {
		a.log(slog.LevelError, "admin sign-out", "err", err)
	} else if u := auth.FromContext(r.Context()); u != nil {
		a.record(r, "session.end", "user", u.ID, "Signed out")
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
