package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The second step of signing in. Every account has two-step login: after the password (or a password set from an
// emailed link), the session opens only /admin/two-step, which sets up an authenticator app the first time and asks
// for its code after that, or for a recovery code. With the step passed, the session opens the admin. Wrong codes
// count with wrong passwords towards the lock (reset.go).

// totpIssuer names the admin in the authenticator app.
const totpIssuer = "Quick Wasters"

func (a *Admin) twoStepHandlers(mux *http.ServeMux, signedIn func(http.Handler) http.Handler) {
	mux.Handle("GET /admin/two-step", signedIn(http.HandlerFunc(a.showTwoStep)))
	mux.Handle("POST /admin/two-step", signedIn(http.HandlerFunc(a.twoStep)))
}

// twoStepURL is the second step's page, then next.
func twoStepURL(next string) string {
	if next = safeNext(next); next == "" || next == "/admin" {
		return "/admin/two-step"
	}
	return "/admin/two-step?next=" + url.QueryEscape(next)
}

// pendingSession is the session waiting for its second step, and its account's two-step login. Otherwise it has
// answered: no session goes to the sign-in page, a passed one on to the admin.
func (a *Admin) pendingSession(w http.ResponseWriter, r *http.Request) (*auth.Session, repository.TwoStep, bool) {
	linkPage(w)
	s := auth.SessionFromContext(r.Context())
	if s == nil {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return nil, repository.TwoStep{}, false
	}
	if s.MFAAt != nil {
		http.Redirect(w, r, firstNonEmpty(safeNext(r.FormValue("next")), "/admin"), http.StatusSeeOther)
		return nil, repository.TwoStep{}, false
	}
	ts, err := a.Store.AdminTwoStep(r.Context(), s.User.ID)
	switch {
	case errors.Is(err, repository.ErrNotFound): // disabled meanwhile
		_ = a.Sessions.End(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return nil, repository.TwoStep{}, false
	case err != nil:
		a.log(slog.LevelError, "admin: two-step login", "err", err)
		http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
		return nil, repository.TwoStep{}, false
	case ts.LockedUntil != nil && ts.LockedUntil.After(a.now()): // locked meanwhile, by wrong codes or passwords
		_ = a.Sessions.End(w, r)
		a.loginPage(w, r, http.StatusUnauthorized, views.LoginData{Error: wrongPassword})
		return nil, repository.TwoStep{}, false
	}
	return s, ts, true
}

func (a *Admin) twoStepPage(w http.ResponseWriter, r *http.Request, s *auth.Session, ts repository.TwoStep, status int, problem string) {
	d := views.TwoStepData{Setup: ts.EnabledAt == nil, Email: s.User.Email, Next: safeNext(r.FormValue("next")), Error: problem, AssetVersion: a.assetVersion}
	if d.Setup {
		secret, err := a.pendingSecret(r, s.User.ID, ts)
		if err == nil {
			d.Key = views.KeyGroups(secret)
			d.QR, err = views.QRCode(auth.TOTPURI(totpIssuer, s.User.Email, secret), "A QR code for your authenticator app")
		}
		if err != nil {
			a.log(slog.LevelError, "admin: two-step setup", "err", err)
			http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
			return
		}
	}
	a.render(w, r, status, views.TwoStepPage(d))
}

// pendingSecret is the secret of an account setting up two-step login: the one kept since its first visit, or a new
// one. A secret sealed under another key (TOTP_KEY changed) is replaced.
func (a *Admin) pendingSecret(r *http.Request, userID string, ts repository.TwoStep) (string, error) {
	if ts.Secret != "" {
		if secret, err := a.TwoStepBox.Open(userID, ts.Secret); err == nil {
			return secret, nil
		}
	}
	secret := auth.NewTOTPSecret()
	return secret, a.Store.AdminSetPendingSecret(r.Context(), userID, a.TwoStepBox.Seal(userID, secret))
}

func (a *Admin) showTwoStep(w http.ResponseWriter, r *http.Request) {
	if s, ts, ok := a.pendingSession(w, r); ok {
		a.twoStepPage(w, r, s, ts, http.StatusOK, "")
	}
}

// twoStep checks the code: the first one from a new app turns two-step login on; after that, a code from the app or a
// recovery code completes the sign-in.
func (a *Admin) twoStep(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	s, ts, ok := a.pendingSession(w, r)
	if !ok {
		return
	}
	if a.LoginLimit != nil && !a.LoginLimit.Allow("code:"+s.User.ID) {
		a.twoStepPage(w, r, s, ts, http.StatusTooManyRequests, "Too many tries. Please wait a few minutes and try again.")
		return
	}
	code, now := r.PostFormValue("code"), a.now()
	if ts.EnabledAt == nil {
		a.setUpTwoStep(w, r, s, ts, code, now)
		return
	}
	var passed, recovery bool
	var err error
	if auth.LooksLikeTOTP(code) {
		secret, openErr := a.TwoStepBox.Open(s.User.ID, ts.Secret)
		if openErr != nil {
			a.log(slog.LevelError, "admin: two-step secret can't be opened: has TOTP_KEY changed?", "user", s.User.ID)
		} else if step := auth.CheckTOTP(secret, code, now, ts.LastStep); step > 0 {
			passed, err = a.Store.AdminPassWithCode(r.Context(), s.User.ID, step, s.IDHash, now)
		}
	} else {
		recovery = true
		passed, err = a.Store.AdminPassWithRecoveryCode(r.Context(), s.User.ID, auth.RecoveryHash(code), s.IDHash, now)
	}
	if err != nil {
		a.log(slog.LevelError, "admin: two-step login", "err", err)
		a.twoStepPage(w, r, s, ts, http.StatusInternalServerError, "Signing in failed. Please try again.")
		return
	}
	if !passed {
		a.wrongCode(w, r, s, ts, now, "That code didn't work. Check the time on your phone is right, or type one of your recovery codes.")
		return
	}
	summary := "Signed in"
	if recovery {
		left := ts.RecoveryLeft - 1
		summary = "Signed in with a recovery code (" + strconv.Itoa(left) + " left)"
		a.flash(w, "info", "You used a recovery code: "+strconv.Itoa(left)+" left. Make new ones on your account page.")
	}
	a.recordAs(r, repository.AuditEntry{UserID: s.User.ID, Action: "session.start", SubjectType: "user", SubjectID: s.User.ID, Summary: summary})
	http.Redirect(w, r, firstNonEmpty(safeNext(r.PostFormValue("next")), "/admin"), http.StatusSeeOther)
}

// setUpTwoStep turns two-step login on when the code from the new app is right, and shows the recovery codes, once.
func (a *Admin) setUpTwoStep(w http.ResponseWriter, r *http.Request, s *auth.Session, ts repository.TwoStep, code string, now time.Time) {
	secret, err := a.TwoStepBox.Open(s.User.ID, ts.Secret)
	if ts.Secret == "" || err != nil {
		a.twoStepPage(w, r, s, ts, http.StatusUnprocessableEntity, "Scan the code again: it has changed.")
		return
	}
	step := auth.CheckTOTP(secret, code, now, 0)
	if step == 0 {
		a.wrongCode(w, r, s, ts, now, "That code didn't work. Check you added the code above, and the time on your phone is right.")
		return
	}
	codes := auth.NewRecoveryCodes()
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = auth.RecoveryHash(c)
	}
	if err := a.Store.AdminEnableTwoStep(r.Context(), s.User.ID, step, hashes, s.IDHash, now); errors.Is(err, repository.ErrNotFound) {
		http.Redirect(w, r, twoStepURL(r.PostFormValue("next")), http.StatusSeeOther) // turned on meanwhile
		return
	} else if err != nil {
		a.log(slog.LevelError, "admin: two-step setup", "err", err)
		a.twoStepPage(w, r, s, ts, http.StatusInternalServerError, "Setting it up failed. Please try again.")
		return
	}
	a.recordAs(r, repository.AuditEntry{UserID: s.User.ID, Action: "user.two_step", SubjectType: "user", SubjectID: s.User.ID, Summary: "Set up two-step login"})
	a.recordAs(r, repository.AuditEntry{UserID: s.User.ID, Action: "session.start", SubjectType: "user", SubjectID: s.User.ID, Summary: "Signed in"})
	a.render(w, r, http.StatusOK, views.RecoveryCodesPage(views.RecoveryCodesData{
		Codes: codes, Next: firstNonEmpty(safeNext(r.PostFormValue("next")), "/admin"), AssetVersion: a.assetVersion,
	}))
}

// wrongCode counts a wrong code with the wrong passwords: the one that locks the account also ends this sign-in.
func (a *Admin) wrongCode(w http.ResponseWriter, r *http.Request, s *auth.Session, ts repository.TwoStep, now time.Time, problem string) {
	if a.failedLogin(r, &repository.Account{User: s.User}, now) {
		_ = a.Sessions.End(w, r)
		a.loginPage(w, r, http.StatusUnauthorized, views.LoginData{Error: wrongPassword})
		return
	}
	a.twoStepPage(w, r, s, ts, http.StatusUnprocessableEntity, problem)
}
