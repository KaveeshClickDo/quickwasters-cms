//go:build pg

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/httpx"
	"quickwasters-cms/repository"
)

// "Forgot your password?" answers the same for any address and emails a link only to an enabled account with a
// password. The link works once, for an hour; the new password signs the account out everywhere else, unlocks it, and
// signs it in here.
func TestPasswordReset(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	old, _ := auth.HashPassword("ada's old password")
	if err := e.store.AdminSetPassword(ctx, e.admin.ID, old, nil); err != nil {
		t.Fatal(err)
	}
	e.exec("update users set locked_until = now() + interval '10 minutes' where id = $1", e.admin.ID)
	if err := e.store.CreateSession(ctx, auth.NewSession{IDHash: auth.Hash("ada-laptop"), UserID: e.admin.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	invited := "ivy." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "an invited account", e.do("POST", "/admin/staff", url.Values{"name": {"Ivy"}, "email": {invited}, "role": {"crew"}}), 204)

	expect(t, "the form", e.signedOut("GET", "/admin/forgot", nil), 200, "Forgot your password?", `action="/admin/forgot"`)
	expect(t, "not an address", e.signedOut("POST", "/admin/forgot", url.Values{"email": {"ada"}}), 422, "Write your email address.")
	var answers []string
	for _, email := range []string{"nobody." + time.Now().Format("150405.000000") + "@example.com", invited, strings.ToUpper(e.admin.Email)} {
		w := e.signedOut("POST", "/admin/forgot", url.Values{"email": {email}})
		expect(t, "the answer for "+email, w, 200, "Check your email", "If an account has the address "+email)
		if w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Error("the answer's referrer policy")
		}
		answers = append(answers, strings.Replace(w.Body.String(), email, "", 1))
		e.adm.background.Wait() // the email goes after the answer, on this test's one transaction
	}
	if answers[0] != answers[1] || answers[1] != answers[2] {
		t.Error("the answer differs by address")
	}
	if len(e.mail.resets) != 1 || e.mail.resets[0].To != e.admin.Email || e.mail.resets[0].Name != "Ada" || len(e.mail.resets[0].Token) != 26 ||
		time.Until(e.mail.resets[0].Ends) > time.Hour || time.Until(e.mail.resets[0].Ends) < 59*time.Minute {
		t.Fatalf("resets sent: %+v", e.mail.resets)
	}
	token := e.mail.resets[0].Token
	page, err := e.store.AdminAuditLog(ctx, repository.AuditFilter{Kind: "user"})
	if err != nil || len(page.Rows) == 0 || page.Rows[0].Action != "user.reset_link" || page.Rows[0].SubjectID != e.admin.ID || page.Rows[0].UserID != "" {
		t.Fatalf("change log: %+v %v", page.Rows[:min(1, len(page.Rows))], err)
	}

	// The link: an hour, its own cookie path, once.
	e.adm.Now = func() time.Time { return time.Now().Add(61 * time.Minute) }
	expect(t, "an hour later", e.signedOut("GET", "/admin/reset/"+token, nil), 404, "This link has ended", "Forgot your password? on the sign-in page")
	e.adm.Now = nil
	w := e.signedOut("GET", "/admin/reset/"+token, nil)
	link := cookieNamed(w, "qw_link")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/reset" || link == nil || link.Path != "/admin/reset" {
		t.Fatalf("opening the link: %d %q %+v", w.Code, w.Header().Get("Location"), link)
	}
	expect(t, "the page", e.signedOut("GET", "/admin/reset", nil, link), 200, "Choose a new password", "Choose a new password for "+e.admin.Email)
	expect(t, "an invite's page refuses it", e.signedOut("GET", "/admin/invite", nil, &http.Cookie{Name: "qw_link", Value: token}), 404, "This link has ended")
	w = e.signedOut("POST", "/admin/reset", url.Values{"password": {"ada's new password"}, "repeat": {"ada's new password"}}, link)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/two-step" || cookieNamed(w, auth.CookieName) == nil {
		t.Fatalf("setting the password: %d %q", w.Code, w.Header().Get("Location"))
	}
	acct, err := e.store.AccountByEmail(ctx, e.admin.Email)
	if err != nil || !auth.CheckPassword(acct.PasswordHash, "ada's new password") || acct.Locked(time.Now()) {
		t.Fatalf("after the reset: %+v %v", acct, err)
	}
	if _, err := e.store.SessionByHash(ctx, auth.Hash("ada-laptop"), time.Now()); err == nil {
		t.Fatal("the reset kept the other device signed in")
	}
	if got := e.lastChange(e.admin.ID); got != "user.reset: Set a new password from a reset link" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "used twice", e.signedOut("GET", "/admin/reset/"+token, nil), 404, "This link has ended")
}

// A few links an hour for an address; past that the answer is the same and nothing is sent. Too many requests from
// one place are refused.
func TestPasswordResetLimits(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("ada's password 1")
	if err := e.store.AdminSetPassword(ctx, e.admin.ID, hash, nil); err != nil {
		t.Fatal(err)
	}
	e.adm.ResetLimit = httpx.NewLimiter(2, time.Hour)
	ask := func(ip, email string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/admin/forgot", strings.NewReader(url.Values{"email": {email}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = ip + ":4000"
		w := httptest.NewRecorder()
		e.raw.ServeHTTP(w, r)
		e.adm.background.Wait()
		return w
	}
	// Two links an hour for the address, asked from three places: the third gets the same answer and no email.
	for _, ip := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		expect(t, "asking from "+ip, ask(ip, e.admin.Email), 200, "Check your email")
	}
	if len(e.mail.resets) != 2 {
		t.Fatalf("%d links sent, want 2", len(e.mail.resets))
	}
	// Two requests an hour from a place: the third is refused, whatever the address.
	ask("203.0.113.9", "a@example.com")
	ask("203.0.113.9", "b@example.com")
	expect(t, "a third from one place", ask("203.0.113.9", "c@example.com"), 429, "Too many requests from here.")
}

// The owner unlocks an account that wrong passwords locked.
func TestUnlock(t *testing.T) {
	e := setup(t)
	email := "sam." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "invite", e.do("POST", "/admin/staff", url.Values{"name": {"Sam"}, "email": {email}, "role": {"office"}}), 204)
	sam := e.member(email)
	e.exec("update users set locked_until = now() + interval '15 minutes', password_hash = 'x' where id = $1", sam.ID)
	expect(t, "the list", e.get("/admin/staff"), 200, "Locked", "after 5 wrong passwords", "Unlock Sam")
	expect(t, "unlock", e.do("POST", "/admin/staff/"+sam.ID+"/unlock", nil), 204, "Sam's account unlocked.")
	if m := e.member(email); m.LockedUntil != nil {
		t.Fatalf("still locked: %+v", m)
	}
	if got := e.lastChange(e.admin.ID); got != "user.unlock: Unlocked Sam's account" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "not locked", e.do("POST", "/admin/staff/"+sam.ID+"/unlock", nil), 409, "Sam's account isn't locked.")
}
