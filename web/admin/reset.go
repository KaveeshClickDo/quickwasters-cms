package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// "Forgot your password?": the sign-in page's link asks for an email address and, when an account with a password
// has it, emails a link to choose a new one, which works once, for an hour (the link's pages are invite.go's). The
// answer is the same for any address, and the work happens after it, so neither its words nor its time say whether
// an account exists. Wrong passwords lock an account for a while (login.go); a new password unlocks it.

const (
	resetFor        = time.Hour
	maxFailedLogins = 5 // wrong passwords in a row that lock an account
	lockFor         = 15 * time.Minute
)

var resetFlow = linkFlow{
	purpose: repository.LinkReset, path: "/admin/reset", title: "Choose a new password",
	intro: func(u auth.User) string {
		return "Choose a new password for " + u.Email + ". It signs you out everywhere else."
	},
	ask:    "Ask for a new one with Forgot your password? on the sign-in page.",
	action: "user.reset", summary: "Set a new password from a reset link",
}

func (a *Admin) forgotHandlers(mux *http.ServeMux, signedIn func(http.Handler) http.Handler) {
	mux.Handle("GET /admin/forgot", signedIn(http.HandlerFunc(a.showForgot)))
	mux.Handle("POST /admin/forgot", signedIn(http.HandlerFunc(a.forgot)))
	a.linkHandlers(mux, signedIn, resetFlow)
}

func (a *Admin) forgotPage(w http.ResponseWriter, r *http.Request, status int, d views.ForgotData) {
	d.AssetVersion = a.assetVersion
	linkPage(w)
	a.render(w, r, status, views.ForgotPage(d))
}

func (a *Admin) showForgot(w http.ResponseWriter, r *http.Request) {
	a.forgotPage(w, r, http.StatusOK, views.ForgotData{})
}

// forgot answers at once, the same for any address; sendReset does the rest.
func (a *Admin) forgot(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		a.forgotPage(w, r, http.StatusUnprocessableEntity, views.ForgotData{Email: email, Error: "Write your email address."})
		return
	}
	ip := a.clientIP(r)
	if a.ResetLimit != nil && !a.ResetLimit.Allow(ip) {
		a.forgotPage(w, r, http.StatusTooManyRequests, views.ForgotData{Email: email, Error: "Too many requests from here. Please wait a while and try again."})
		return
	}
	// A few links an hour for an address at most; past that, the answer is the same and nothing is sent.
	if a.ResetLimit == nil || a.ResetLimit.Allow("email:"+strings.ToLower(email)) {
		a.background.Add(1)
		go a.sendReset(context.WithoutCancel(r.Context()), email, ip)
	}
	linkPage(w)
	a.render(w, r, http.StatusOK, views.ForgotSentPage(a.assetVersion, email))
}

// sendReset emails the link when an enabled account with a password has the address. Where no email is sent
// (development, or MAIL_OFF on a test site), the link goes to the log instead, for whoever runs the server.
func (a *Admin) sendReset(ctx context.Context, email, ip string) {
	defer a.background.Done()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	acct, err := a.Accounts.AccountByEmail(ctx, email)
	switch {
	case errors.Is(err, repository.ErrNotFound) || err == nil && acct.PasswordHash == "":
		return // no account, a disabled one, or one still waiting for its invite
	case err != nil:
		a.log(slog.LevelError, "admin: password reset", "err", err)
		return
	case a.StaffMail == nil:
		a.log(slog.LevelWarn, "admin: password reset not sent: emails aren't set up")
		return
	}
	token, now := rand.Text(), a.now()
	ends := now.Add(resetFor)
	if err := a.Store.AdminNewLink(ctx, acct.ID, repository.LinkReset, auth.Hash(token), ends, now); err != nil {
		a.log(slog.LevelError, "admin: password reset", "err", err)
		return
	}
	if err := a.Store.AdminRecordAudit(ctx, repository.AuditEntry{Action: "user.reset_link", SubjectType: "user", SubjectID: acct.ID,
		Summary: "A link to choose a new password was emailed to " + acct.DisplayName(), IP: ip}); err != nil {
		a.log(slog.LevelError, "admin: change not recorded", "action", "user.reset_link", "err", err)
	}
	if a.EmailOff {
		a.log(slog.LevelInfo, "emails are off: a password reset link, written here instead", "to", acct.Email, "link", a.StaffMail.ResetURL(token))
	}
	if err := a.StaffMail.SendReset(ctx, services.Reset{To: acct.Email, Name: acct.DisplayName(), Token: token, Ends: ends}); err != nil {
		a.log(slog.LevelError, "admin: password reset email", "user", acct.ID, "err", err)
	}
}

// failedLogin counts a wrong password or code. The one that makes maxFailedLogins in a row locks the account, which
// the change log notes, and it reports true.
func (a *Admin) failedLogin(r *http.Request, acct *repository.Account, now time.Time) bool {
	until, err := a.Accounts.RecordFailedLogin(r.Context(), acct.ID, maxFailedLogins, now.Add(lockFor))
	if err != nil {
		a.log(slog.LevelError, "admin: wrong password not counted", "err", err)
		return false
	}
	if until == nil || !until.After(now) {
		return false
	}
	a.recordAs(r, repository.AuditEntry{Action: "user.lock", SubjectType: "user", SubjectID: acct.ID,
		Summary: acct.DisplayName() + "'s account was locked for 15 minutes after 5 wrong passwords or codes in a row"})
	return true
}

// wrongPassword is the one answer to a wrong email address, password or code, and to a locked account.
const wrongPassword = "Wrong email address or password. After 5 wrong tries in a row, an account is locked for 15 minutes."

// unlockStaff is the owner's unlock for an account locked by wrong passwords.
func (a *Admin) unlockStaff(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "unlock this account", err)
		return
	}
	if err := a.Store.AdminUnlockStaff(r.Context(), m.ID, a.now()); errors.Is(err, repository.ErrNotFound) {
		trigger(w, map[string]any{"toast": views.Flash{Kind: "info", Message: m.Label() + "'s account isn't locked."}, "refresh": true})
		w.WriteHeader(http.StatusConflict)
		return
	} else if err != nil {
		a.serviceError(w, "unlock this account", err)
		return
	}
	a.record(r, "user.unlock", "user", m.ID, "Unlocked "+m.Label()+"'s account")
	saved(w, m.Label()+"'s account unlocked.")
}
