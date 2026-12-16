//go:build pg

package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
)

// signedOut sends a request as someone who isn't signed in, with any cookies given.
func (e *env) signedOut(method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	body := strings.NewReader("")
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	e.raw.ServeHTTP(w, r)
	return w
}

// endedLink checks a link that can't be used: it goes, with no token and no link cookie, to the page saying it has
// ended, so no page is ever drawn at a token's address.
func (e *env) endedLink(what, path string) {
	e.t.Helper()
	w := e.signedOut("GET", path, nil)
	flow := path[:strings.LastIndex(path, "/")]
	c := cookieNamed(w, "qw_link")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != flow || c == nil || c.MaxAge >= 0 {
		e.t.Fatalf("%s: %d %q, cookie %+v", what, w.Code, w.Header().Get("Location"), c)
	}
	expect(e.t, what, e.signedOut("GET", flow, nil), 404, "This link has ended")
}

func cookieNamed(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// member finds a staff account by email.
func (e *env) member(email string) repository.StaffMember {
	e.t.Helper()
	staff, err := e.store.AdminStaff(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, m := range staff {
		if strings.EqualFold(m.Email, email) {
			return m
		}
	}
	e.t.Fatalf("no account %s", email)
	return repository.StaffMember{}
}

// lastChange is the newest change the test's owner or the account id made, as "action: summary".
func (e *env) lastChange(id string) string {
	e.t.Helper()
	page, err := e.store.AdminAuditLog(context.Background(), repository.AuditFilter{UserID: id})
	if err != nil || len(page.Rows) == 0 {
		e.t.Fatalf("no changes by %s: %v", id, err)
	}
	return page.Rows[0].Action + ": " + page.Rows[0].Summary
}

// The owner invites someone, who sets a password from the emailed link and is signed in; the link works once.
func TestStaffInvite(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	email := "olive." + time.Now().Format("150405.000000") + "@example.com"

	expect(t, "staff screen", e.get("/admin/staff"), 200, "Staff accounts", "Ada", "(you)", "Invite someone")
	expect(t, "invite form", e.do("GET", "/admin/staff/new", nil), 200, "Invite someone", `name="email"`, "Office: the dashboard and the enquiry inbox")
	expect(t, "checked", e.do("POST", "/admin/staff", url.Values{"name": {""}, "email": {"not an email"}, "role": {"boss"}}), 422, "Choose a role", "Please fix the highlighted fields.")
	if len(e.mail.sent) != 0 {
		t.Fatal("an invite went out before its checks passed")
	}

	expect(t, "invite", e.do("POST", "/admin/staff", url.Values{"name": {"Olive Office"}, "email": {email}, "role": {"office"}}), 204, "Invite sent to "+email)
	if len(e.mail.sent) != 1 {
		t.Fatalf("%d invites sent", len(e.mail.sent))
	}
	inv := e.mail.sent[0]
	if inv.To != email || inv.Name != "Olive Office" || inv.Role != "Office" || inv.Uses != "the dashboard and the enquiry inbox" || inv.InvitedBy != "Ada" ||
		len(inv.Token) != 26 || time.Until(inv.Ends) < 167*time.Hour {
		t.Fatalf("invite %+v", inv)
	}
	olive := e.member(email)
	if olive.Role != auth.RoleOffice || olive.HasPassword || olive.Disabled || olive.InviteEnds == nil {
		t.Fatalf("invited account %+v", olive)
	}
	if got := e.lastChange(e.admin.ID); got != "user.invite: Invited Olive Office ("+email+") with the Office role" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "the list", e.get("/admin/staff"), 200, "Olive Office", "Invited", "Link ends", "Send Olive Office a new invite")
	expect(t, "same email", e.do("POST", "/admin/staff", url.Values{"name": {"Olive Again"}, "email": {strings.ToUpper(email)}, "role": {"crew"}}), 422, "Another account has this email address")

	// The link: the token moves to a cookie for the invite's pages only, and leaves the address.
	w := e.signedOut("GET", "/admin/invite/"+inv.Token, nil)
	link := cookieNamed(w, "qw_link")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/invite" || link == nil || link.Value != inv.Token || link.Path != "/admin/invite" ||
		!link.HttpOnly || link.SameSite != http.SameSiteLaxMode || link.MaxAge != 1800 || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("opening the link: %d %q %+v", w.Code, w.Header().Get("Location"), link)
	}
	e.endedLink("a made-up link", "/admin/invite/AAAAAAAAAAAAAAAAAAAAAAAAAA")
	expect(t, "what to do", e.signedOut("GET", "/admin/invite", nil), 404, "Ask the owner to send you a new invite.")
	expect(t, "the page without the cookie", e.signedOut("GET", "/admin/invite", nil), 404, "This link has ended")
	page := e.signedOut("GET", "/admin/invite", nil, link)
	expect(t, "the page", page, 200, "Set your password", "Welcome, Olive Office.", email, `autocomplete="new-password"`)
	if page.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("cache-control %q", page.Header().Get("Cache-Control"))
	}

	// Checked, then set: the person is signed in, and the link is used up.
	expect(t, "short", e.signedOut("POST", "/admin/invite", url.Values{"password": {"too short"}, "repeat": {"too short"}}, link), 422, "Use at least 12 characters.")
	expect(t, "different", e.signedOut("POST", "/admin/invite", url.Values{"password": {"correct horse battery"}, "repeat": {"correct horse batteries"}}, link), 422, "The two passwords don&#39;t match.")
	w = e.signedOut("POST", "/admin/invite", url.Values{"password": {"correct horse battery"}, "repeat": {"correct horse battery"}}, link)
	session, cleared := cookieNamed(w, auth.CookieName), cookieNamed(w, "qw_link")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/two-step" || session == nil || session.Value == "" || cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("setting the password: %d %q, session %+v, link cookie %+v", w.Code, w.Header().Get("Location"), session, cleared)
	}
	acct, err := e.store.AccountByEmail(ctx, email)
	if err != nil || !auth.CheckPassword(acct.PasswordHash, "correct horse battery") {
		t.Fatalf("password not set: %v", err)
	}
	if s, err := e.store.SessionByHash(ctx, auth.Hash(session.Value), time.Now()); err != nil || s.User.ID != olive.ID || s.MFAAt != nil {
		t.Fatalf("not signed in, up to the second step: %+v %v", s, err)
	}
	if got := e.lastChange(olive.ID); got != "user.join: Set a password from their invite" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "used twice", e.signedOut("POST", "/admin/invite", url.Values{"password": {"another password 1"}, "repeat": {"another password 1"}}, link), 404, "This link has ended")
	e.endedLink("opened again", "/admin/invite/"+inv.Token)
	expect(t, "active now", e.get("/admin/staff"), 200, "Active")
	expect(t, "no new invite once a password is set", e.do("POST", "/admin/staff/"+olive.ID+"/invite", nil), 409, "has set a password already")
}

// A new invite replaces the old one; where emails aren't sent the owner sees the link; a failed email keeps the
// account for another try.
func TestStaffNewInvite(t *testing.T) {
	e := setup(t)
	email := "wren." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "invite", e.do("POST", "/admin/staff", url.Values{"name": {"Wren Writer"}, "email": {email}, "role": {"writer"}}), 204)
	wren := e.member(email)
	expect(t, "new invite", e.do("POST", "/admin/staff/"+wren.ID+"/invite", nil), 204, "Invite sent to "+email)
	if len(e.mail.sent) != 2 || e.mail.sent[1].Token == e.mail.sent[0].Token {
		t.Fatalf("%d invites", len(e.mail.sent))
	}
	e.endedLink("the old link", "/admin/invite/"+e.mail.sent[0].Token)
	expect(t, "the new link", e.signedOut("GET", "/admin/invite/"+e.mail.sent[1].Token, nil), 303)
	if got := e.lastChange(e.admin.ID); got != "user.invite: Sent Wren Writer a new invite" {
		t.Errorf("change log: %s", got)
	}

	e.adm.EmailOff = true
	w := e.do("POST", "/admin/staff/"+wren.ID+"/invite", nil)
	expect(t, "link on screen", w, 200, "Emails aren't sent on this server, so send Wren Writer this link yourself.", "http://localhost:8080/admin/invite/"+e.mail.sent[2].Token)
	if !strings.Contains(w.Header().Get("HX-Trigger"), "refresh") {
		t.Error("the list should refresh behind the link")
	}
	e.adm.EmailOff = false

	e.mail.err = errors.New("the email service is down")
	other := "kit." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "email fails", e.do("POST", "/admin/staff", url.Values{"name": {"Kit Crew"}, "email": {other}, "role": {"crew"}}), 204, "The invite couldn't be emailed")
	if kit := e.member(other); kit.HasPassword || kit.InviteEnds == nil {
		t.Fatalf("the account should wait for a new invite: %+v", kit)
	}
}

// The owner changes names and roles, and disables and enables accounts; the last owner keeps the role, and no one
// disables themselves.
func TestStaffChanges(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	email := "sam." + time.Now().Format("150405.000000") + "@example.com"
	expect(t, "invite", e.do("POST", "/admin/staff", url.Values{"name": {"Sam Office"}, "email": {email}, "role": {"office"}}), 204)
	sam := e.member(email)
	hash, _ := auth.HashPassword("a password for sam")
	if err := e.store.AdminSetPassword(ctx, sam.ID, hash, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateSession(ctx, auth.NewSession{IDHash: auth.Hash("sam-device"), UserID: sam.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	expect(t, "edit form", e.do("GET", "/admin/staff/"+sam.ID+"/edit", nil), 200, "Edit Sam Office", email, `<option value="office" selected>`)
	expect(t, "edit", e.do("PATCH", "/admin/staff/"+sam.ID, url.Values{"name": {"Sam Writer"}, "role": {"writer"}}), 204, "Account saved")
	if m := e.member(email); m.Name != "Sam Writer" || m.Role != auth.RoleWriter || m.Email != email {
		t.Fatalf("edited %+v", m)
	}
	if got := e.lastChange(e.admin.ID); got != "user.update: Renamed “Sam Office” to “Sam Writer” and changed Sam Writer's role from Office to Writer" {
		t.Errorf("change log: %s", got)
	}

	expect(t, "confirm", e.do("GET", "/admin/staff/"+sam.ID+"/disable", nil), 200, "Disable Sam Writer?", "signed out at once", `hx-post="/admin/staff/`+sam.ID+`/disable"`)
	expect(t, "disable", e.do("POST", "/admin/staff/"+sam.ID+"/disable", nil), 204, "Sam Writer's account disabled")
	if _, err := e.store.SessionByHash(ctx, auth.Hash("sam-device"), time.Now()); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("still signed in after being disabled: %v", err)
	}
	if _, err := e.store.AccountByEmail(ctx, email); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("a disabled account can sign in: %v", err)
	}
	expect(t, "the list", e.get("/admin/staff"), 200, "Disabled", "Enable Sam Writer")
	expect(t, "enable", e.do("POST", "/admin/staff/"+sam.ID+"/enable", nil), 204, "Sam Writer's account enabled")
	if got := e.lastChange(e.admin.ID); got != "user.enable: Enabled Sam Writer's account" {
		t.Errorf("change log: %s", got)
	}
	expect(t, "not yourself", e.do("POST", "/admin/staff/"+e.admin.ID+"/disable", nil), 409, "You can't disable your own account.")

	// With every other owner disabled (in this test's transaction only), the test's owner is the last one.
	e.exec("update users set disabled_at = now() where role = 'owner' and id <> $1 and disabled_at is null", e.admin.ID)
	expect(t, "last owner", e.do("PATCH", "/admin/staff/"+e.admin.ID, url.Values{"name": {"Ada"}, "role": {"office"}}), 422, "This is the only owner.")
	if m := e.member(e.admin.Email); m.Role != auth.RoleOwner {
		t.Fatalf("the last owner lost the role: %+v", m)
	}
	// With a second owner, giving up the role sends you to the dashboard, as the staff screen isn't yours now.
	e.exec("update users set role = 'owner' where id = $1", sam.ID)
	w := e.do("PATCH", "/admin/staff/"+e.admin.ID, url.Values{"name": {"Ada"}, "role": {"office"}})
	if w.Code != http.StatusNoContent || w.Header().Get("HX-Redirect") != "/admin" {
		t.Fatalf("giving up the owner's role: %d %q", w.Code, w.Header().Get("HX-Redirect"))
	}
}

// Everyone's own account: their name, their password, which signs out their other devices, and signing those out.
func TestOwnAccount(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("ada's old password")
	if err := e.store.AdminSetPassword(ctx, e.admin.ID, hash, nil); err != nil {
		t.Fatal(err)
	}
	here, there := auth.Hash("ada-here"), auth.Hash("ada-there")
	for _, h := range [][]byte{here, there} {
		if err := e.store.CreateSession(ctx, auth.NewSession{IDHash: h, UserID: e.admin.ID, ExpiresAt: time.Now().Add(time.Hour),
			IP: "203.0.113.7", UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36"}); err != nil {
			t.Fatal(err)
		}
	}
	// From the device with the session "here".
	send := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		body := strings.NewReader("")
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		r := httptest.NewRequest(method, path, body)
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		passed := time.Now()
		r = r.WithContext(auth.WithSession(r.Context(), &auth.Session{User: *e.admin, IDHash: here, MFAAt: &passed}))
		w := httptest.NewRecorder()
		e.raw.ServeHTTP(w, r)
		return w
	}
	signedIn := func(h []byte) bool {
		_, err := e.store.SessionByHash(ctx, h, time.Now())
		return err == nil
	}

	expect(t, "page", send("GET", "/admin/account", nil), 200, "Your account", e.admin.Email, "with the Owner role", "Chrome on Windows", "This device", "203.0.113.7", "Sign out the others")

	expect(t, "no name", send("POST", "/admin/account/name", url.Values{"name": {"  "}}), 422, "Write your name.")
	w := send("POST", "/admin/account/name", url.Values{"name": {"Ada  Lovelace"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/account" {
		t.Fatalf("name: %d %q", w.Code, w.Header().Get("Location"))
	}
	if m := e.member(e.admin.Email); m.Name != "Ada Lovelace" {
		t.Fatalf("name %q", m.Name)
	}
	if got := e.lastChange(e.admin.ID); got != "user.update: Changed their name from “Ada” to “Ada Lovelace”" {
		t.Errorf("change log: %s", got)
	}

	for _, tc := range []struct{ current, password, repeat, problem string }{
		{"wrong password", "a new password 1", "a new password 1", "Your current password is wrong."},
		{"ada's old password", "short", "short", "Use at least 12 characters."},
		{"ada's old password", "a new password 1", "a new password 2", "The two new passwords don&#39;t match."},
	} {
		expect(t, tc.problem, send("POST", "/admin/account/password", url.Values{"current": {tc.current}, "password": {tc.password}, "repeat": {tc.repeat}}), 422, tc.problem)
	}
	if !signedIn(there) {
		t.Fatal("a refused change signed out the other device")
	}
	w = send("POST", "/admin/account/password", url.Values{"current": {"ada's old password"}, "password": {"a new password 1"}, "repeat": {"a new password 1"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("password: %d", w.Code)
	}
	if h, _ := e.store.AdminPasswordHash(ctx, e.admin.ID); !auth.CheckPassword(h, "a new password 1") {
		t.Fatal("password not changed")
	}
	if !signedIn(here) || signedIn(there) {
		t.Fatal("changing the password should keep this device and sign out the other")
	}
	if got := e.lastChange(e.admin.ID); got != "user.password: Changed their password" {
		t.Errorf("change log: %s", got)
	}

	// Signing out the other devices keeps this one.
	if err := e.store.CreateSession(ctx, auth.NewSession{IDHash: there, UserID: e.admin.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if w := send("POST", "/admin/account/sign-out-others", nil); w.Code != http.StatusSeeOther || !signedIn(here) || signedIn(there) {
		t.Fatalf("signing out the others: %d", w.Code)
	}
	if got := e.lastChange(e.admin.ID); got != "session.end_others: Signed out their other devices" {
		t.Errorf("change log: %s", got)
	}
	if body := send("GET", "/admin/account", nil).Body.String(); strings.Contains(body, "Sign out the others") {
		t.Error("no other device is left to sign out")
	}
}
