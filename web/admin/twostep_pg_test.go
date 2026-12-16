//go:build pg

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/auth"
)

// Two-step login through its pages: set up at the first sign-in from the QR page's key, then a code from the app or a
// recovery code at each sign-in, each working once; wrong codes lock the account; new recovery codes replace the old;
// the owner resets another account's.
func TestTwoStep(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("ada's password 1")
	if err := e.store.AdminSetPassword(ctx, e.admin.ID, hash, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	e.adm.Now = func() time.Time { return now }
	var session *http.Cookie
	signIn := func() {
		t.Helper()
		w := e.signedOut("POST", "/admin/login", url.Values{"email": {e.admin.Email}, "password": {"ada's password 1"}, "next": {"/admin/blogs"}})
		if session = cookieNamed(w, auth.CookieName); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/two-step?next=%2Fadmin%2Fblogs" || session == nil {
			t.Fatalf("password: %d %q", w.Code, w.Header().Get("Location"))
		}
	}
	signOut := func() {
		t.Helper()
		e.signedOut("POST", "/admin/logout", nil, session)
	}
	submit := func(c string) *httptest.ResponseRecorder {
		t.Helper()
		return e.signedOut("POST", "/admin/two-step", url.Values{"code": {c}, "next": {"/admin/blogs"}}, session)
	}
	failed := func() int {
		var n int
		if err := e.tx.QueryRow(ctx, "select failed_logins from users where id = $1", e.admin.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The first sign-in sets it up: the password opens only this page.
	signIn()
	if w := e.signedOut("GET", "/admin/blogs", nil, session); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/two-step?next=%2Fadmin%2Fblogs" {
		t.Fatalf("the admin before the second step: %d %q", w.Code, w.Header().Get("Location"))
	}
	page := e.signedOut("GET", "/admin/two-step?next=%2Fadmin%2Fblogs", nil, session)
	expect(t, "setup page", page, 200, "Set up two-step login", `<svg class="qr-code"`, "Turn on two-step login")
	m := regexp.MustCompile(`<code class="two-step-key">([A-Z2-7 ]+)</code>`).FindStringSubmatch(page.Body.String())
	if m == nil {
		t.Fatal("no key on the setup page")
	}
	secret := strings.ReplaceAll(m[1], " ", "")
	var sealed string
	if err := e.tx.QueryRow(ctx, "select totp_secret from users where id = $1", e.admin.ID).Scan(&sealed); err != nil || !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, secret) {
		t.Fatalf("the secret isn't sealed: %q %v", sealed, err)
	}
	if again := e.signedOut("GET", "/admin/two-step", nil, session); !strings.Contains(again.Body.String(), m[1]) {
		t.Fatal("the key changed when the page opened again")
	}
	totp := func(at time.Time) string {
		c, err := auth.TOTPCode(secret, auth.TOTPStep(at))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	wrongCode := "000000"
	if totp(now) == wrongCode {
		wrongCode = "111111"
	}
	expect(t, "a wrong first code", submit(wrongCode), 422, "That code didn&#39;t work.")
	if failed() != 1 {
		t.Fatalf("a wrong code counted %d", failed())
	}
	w := submit(totp(now))
	expect(t, "set up", w, 200, "Keep these recovery codes", `href="/admin/blogs"`)
	codes := regexp.MustCompile(`<li>([A-Z2-7]{5}-[A-Z2-7]{5})</li>`).FindAllStringSubmatch(w.Body.String(), -1)
	if len(codes) != 10 || failed() != 0 {
		t.Fatalf("%d recovery codes, %d wrong tries kept", len(codes), failed())
	}
	expect(t, "the admin opens", e.signedOut("GET", "/admin/blogs", nil, session), 200, "Blog posts")
	if got := e.lastChange(e.admin.ID); got != "session.start: Signed in" {
		t.Errorf("change log: %s", got)
	}
	signOut()

	// After that, a code from the app, once.
	signIn()
	expect(t, "the code page", e.signedOut("GET", "/admin/two-step", nil, session), 200, "Two-step login", "Type the 6-digit code", "recovery codes instead")
	expect(t, "the setup code again", submit(totp(now)), 422, "That code didn&#39;t work.")
	now = now.Add(30 * time.Second)
	w = submit(totp(now))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/blogs" {
		t.Fatalf("a code: %d %q", w.Code, w.Header().Get("Location"))
	}
	signOut()

	// A recovery code, once, however it's typed.
	signIn()
	w = submit(" " + strings.ToLower(strings.ReplaceAll(codes[0][1], "-", " ")) + " ")
	if w.Code != http.StatusSeeOther || !strings.Contains(e.lastChange(e.admin.ID), "Signed in with a recovery code (9 left)") {
		t.Fatalf("a recovery code: %d, %s", w.Code, e.lastChange(e.admin.ID))
	}
	signOut()
	signIn()
	expect(t, "the recovery code again", submit(codes[0][1]), 422, "That code didn&#39;t work.")

	// Five wrong codes in a row lock the account and end the sign-in.
	for range 3 {
		submit(wrongCode)
	}
	w = submit(wrongCode)
	expect(t, "locked", w, 401, "After 5 wrong tries in a row, an account is locked for 15 minutes.")
	if acct, _ := e.store.AccountByEmail(ctx, e.admin.Email); !acct.Locked(time.Now()) {
		t.Fatal("not locked after 5 wrong codes")
	}
	if _, err := e.store.SessionByHash(ctx, auth.Hash(session.Value), time.Now()); err == nil {
		t.Fatal("the sign-in went on after the lock")
	}
	e.exec("update users set locked_until = null, failed_logins = 0 where id = $1", e.admin.ID)

	// New recovery codes, after the password; the old ones stop working.
	expect(t, "account", e.get("/admin/account"), 200, "Two-step login", "9 recovery codes left", "Make new recovery codes")
	expect(t, "a wrong password", e.do("POST", "/admin/account/recovery-codes", url.Values{"password_now": {"nope"}}), 422, "Your password is wrong.")
	r := e.do("POST", "/admin/account/recovery-codes", url.Values{"password_now": {"ada's password 1"}})
	expect(t, "new codes", r, 200, "Keep these recovery codes", "Your old codes no longer work.")
	fresh := regexp.MustCompile(`<li>([A-Z2-7]{5}-[A-Z2-7]{5})</li>`).FindAllStringSubmatch(r.Body.String(), -1)
	if len(fresh) != 10 {
		t.Fatalf("%d new codes", len(fresh))
	}
	signIn()
	expect(t, "an old code", submit(codes[1][1]), 422, "That code didn&#39;t work.")
	if w := submit(fresh[0][1]); w.Code != http.StatusSeeOther {
		t.Fatalf("a new code: %d", w.Code)
	}

	// The owner resets another account's two-step login: signed out, set up again at the next sign-in.
	email := "sam." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "invite", e.do("POST", "/admin/staff", url.Values{"name": {"Sam"}, "email": {email}, "role": {"office"}}), 204)
	sam := e.member(email)
	e.exec("update users set password_hash = 'x', totp_secret = 'v1:x', totp_enabled_at = now() where id = $1", sam.ID)
	e.exec("insert into recovery_codes (user_id, code_hash) values ($1, $2)", sam.ID, auth.RecoveryHash("AAAAA-BBBBB"))
	e.exec("insert into sessions (id_hash, user_id, expires_at, mfa_at) values ($1, $2, now() + interval '1 hour', now())", auth.Hash("sam-phone"), sam.ID)
	expect(t, "the list", e.get("/admin/staff"), 200, "Two-step login on", "Reset Sam&#39;s two-step login")
	expect(t, "confirm", e.do("GET", "/admin/staff/"+sam.ID+"/two-step", nil), 200, "Reset Sam&#39;s two-step login?", "For a lost phone.")
	expect(t, "reset", e.do("POST", "/admin/staff/"+sam.ID+"/two-step", nil), 204, "Sam's two-step login reset.")
	ts, err := e.store.AdminTwoStep(ctx, sam.ID)
	if err != nil || ts.EnabledAt != nil || ts.Secret != "" || ts.RecoveryLeft != 0 {
		t.Fatalf("after the reset: %+v %v", ts, err)
	}
	if _, err := e.store.SessionByHash(ctx, auth.Hash("sam-phone"), time.Now()); err == nil {
		t.Fatal("Sam is still signed in")
	}
	if got := e.lastChange(e.admin.ID); got != "user.two_step_reset: Reset Sam's two-step login" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "not your own", e.do("POST", "/admin/staff/"+e.admin.ID+"/two-step", nil), 409, "Another owner has to reset your two-step login.")
}
