package admin

import (
	"errors"
	"log/slog"
	"net/http"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The emailed links that set a password: an invite (here) or a reset (reset.go). The link's address holds its token; the first visit moves the token to a
// short-lived cookie and sends the browser to the same page without it, so the token leaves the address bar and
// is never in a Referer header (as Django does with its reset links). Only the token's hash is kept, the link works
// once, and the server's request log hides the token (LinkPaths).

// LinkPaths are the addresses whose last part is an emailed link's token, for the request log to hide.
var LinkPaths = []string{"/admin/invite/", "/admin/reset/"}

// linkCookie keeps a link's token while its page is open.
const (
	linkCookie = "qw_link"
	linkFor    = 30 * 60 // seconds: time enough to choose a password
)

// linkFlow is one kind of emailed link: where it lives and what its pages say.
type linkFlow struct {
	purpose, path string
	title         string
	intro         func(u auth.User) string
	ask           string // on the "ended" page: how to get a new link
	action        string // the change log's action once it's used
	summary       string
}

var inviteFlow = linkFlow{
	purpose: repository.LinkInvite, path: "/admin/invite", title: "Set your password",
	intro: func(u auth.User) string {
		return "Welcome, " + u.DisplayName() + ". Choose a password for " + u.Email + " to sign in to the Quick Wasters admin."
	},
	ask:    "Ask the owner to send you a new invite.",
	action: "user.join", summary: "Set a password from their invite",
}

func (a *Admin) linkHandlers(mux *http.ServeMux, signedIn func(http.Handler) http.Handler, flow linkFlow) {
	mux.Handle("GET "+flow.path+"/{token}", signedIn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.openLink(w, r, flow) })))
	mux.Handle("GET "+flow.path, signedIn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.showLink(w, r, flow) })))
	mux.Handle("POST "+flow.path, signedIn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.useLink(w, r, flow) })))
}

// linkPage sets the headers every link page has: never kept, never indexed, never sent on as a Referer.
func linkPage(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (a *Admin) setLinkCookie(w http.ResponseWriter, flow linkFlow, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: linkCookie, Value: token, Path: flow.path, MaxAge: maxAge, HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode})
}

// linkEnded says the link can't be used.
func (a *Admin) linkEnded(w http.ResponseWriter, r *http.Request, flow linkFlow) {
	linkPage(w)
	a.render(w, r, http.StatusNotFound, views.LinkEndedPage(a.assetVersion, flow.ask))
}

// linkFailed is a database failure on a link page. The address is left out of the log: it may hold the token.
func (a *Admin) linkFailed(w http.ResponseWriter, r *http.Request, err error) {
	a.log(slog.LevelError, "admin: emailed link", "err", err)
	linkPage(w)
	http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
}

// openLink serves the link from the email: a token that can be used moves to the cookie, and the browser to the
// page without it. One that can't goes there too, with no cookie, to be told the link has ended: no page is ever
// drawn at a token's address, as its own requests for stylesheets and scripts would send the address on as their
// Referer (nginx sends its own Referrer-Policy, which keeps the whole address within the site).
func (a *Admin) openLink(w http.ResponseWriter, r *http.Request, flow linkFlow) {
	token := r.PathValue("token")
	if _, _, err := a.Store.LinkAccount(r.Context(), auth.Hash(token), flow.purpose, a.now()); errors.Is(err, repository.ErrNotFound) {
		linkPage(w)
		a.setLinkCookie(w, flow, "", -1)
		http.Redirect(w, r, flow.path, http.StatusSeeOther)
		return
	} else if err != nil {
		a.linkFailed(w, r, err)
		return
	}
	linkPage(w)
	a.setLinkCookie(w, flow, token, linkFor)
	http.Redirect(w, r, flow.path, http.StatusSeeOther)
}

// linkAccount is the account the cookie's link is for, while it can be used. Otherwise it has answered.
func (a *Admin) linkAccount(w http.ResponseWriter, r *http.Request, flow linkFlow) (auth.User, string, bool) {
	c, err := r.Cookie(linkCookie)
	if err != nil || c.Value == "" {
		a.linkEnded(w, r, flow)
		return auth.User{}, "", false
	}
	u, _, err := a.Store.LinkAccount(r.Context(), auth.Hash(c.Value), flow.purpose, a.now())
	if errors.Is(err, repository.ErrNotFound) {
		a.setLinkCookie(w, flow, "", -1)
		a.linkEnded(w, r, flow)
		return auth.User{}, "", false
	} else if err != nil {
		a.linkFailed(w, r, err)
		return auth.User{}, "", false
	}
	return u, c.Value, true
}

func (a *Admin) linkForm(w http.ResponseWriter, r *http.Request, flow linkFlow, u auth.User, status int, problem string) {
	linkPage(w)
	a.render(w, r, status, views.SetPasswordPage(views.SetPasswordData{
		Title: flow.title, Intro: flow.intro(u), Action: flow.path, Email: u.Email, Error: problem, AssetVersion: a.assetVersion,
	}))
}

// showLink asks for the new password.
func (a *Admin) showLink(w http.ResponseWriter, r *http.Request, flow linkFlow) {
	if u, _, ok := a.linkAccount(w, r, flow); ok {
		a.linkForm(w, r, flow, u, http.StatusOK, "")
	}
}

// useLink sets the password, uses up the link, and signs the person in.
func (a *Admin) useLink(w http.ResponseWriter, r *http.Request, flow linkFlow) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	u, token, ok := a.linkAccount(w, r, flow)
	if !ok {
		return
	}
	password := r.PostFormValue("password")
	problem := auth.PasswordProblem(password)
	if problem == "" && password != r.PostFormValue("repeat") {
		problem = "The two passwords don't match."
	}
	if problem != "" {
		a.linkForm(w, r, flow, u, http.StatusUnprocessableEntity, problem)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		a.linkFailed(w, r, err)
		return
	}
	u, err = a.Store.UseLink(r.Context(), auth.Hash(token), flow.purpose, hash, a.now())
	if errors.Is(err, repository.ErrNotFound) {
		a.setLinkCookie(w, flow, "", -1)
		a.linkEnded(w, r, flow)
		return
	} else if err != nil {
		a.linkFailed(w, r, err)
		return
	}
	a.setLinkCookie(w, flow, "", -1)
	a.recordAs(r, repository.AuditEntry{UserID: u.ID, Action: flow.action, SubjectType: "user", SubjectID: u.ID, Summary: flow.summary})
	if err := a.Sessions.Start(w, r, &u); err != nil {
		// The password is set: they can sign in with it.
		a.log(slog.LevelError, "admin: sign-in after an emailed link", "err", err)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	// A new password never skips the second step.
	a.flash(w, "success", "Your password is set. Welcome to the admin, "+u.DisplayName()+".")
	http.Redirect(w, r, twoStepURL(""), http.StatusSeeOther)
}
