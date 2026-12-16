package admin

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"quickwasters-cms/auth"
	"quickwasters-cms/web/admin/views"
)

// Everyone's own account: their name, their password, and the devices they're signed in on.

func (a *Admin) accountRoutes(t *routeTable) {
	t.handle("GET /admin/account", auth.AnyStaff, a.accountPage)
	t.handle("POST /admin/account/name", auth.AnyStaff, a.saveOwnName)
	t.handle("POST /admin/account/password", auth.AnyStaff, a.changeOwnPassword)
	t.handle("POST /admin/account/sign-out-others", auth.AnyStaff, a.signOutOthers)
	t.handle("POST /admin/account/recovery-codes", auth.AnyStaff, a.newRecoveryCodes)
}

// accountPage draws the page, with a form's errors when one was refused.
func (a *Admin) accountPage(w http.ResponseWriter, r *http.Request) {
	a.drawAccount(w, r, http.StatusOK, views.Form{}, views.Form{}, views.Form{})
}

func (a *Admin) drawAccount(w http.ResponseWriter, r *http.Request, status int, name, pass, codes views.Form) {
	u := auth.FromContext(r.Context())
	devices, err := a.Store.AdminDevices(r.Context(), u.ID, a.now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ts, err := a.Store.AdminTwoStep(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if name.Values == nil {
		name.Values = url.Values{"name": {u.Name}}
	}
	d := views.AccountData{User: u, TwoStep: ts, Devices: devices, NameForm: name, PassForm: pass, CodeForm: codes}
	if s := auth.SessionFromContext(r.Context()); s != nil {
		d.Current = s.IDHash
	}
	a.pageStatus(w, r, status, "Your account", views.AccountPage(d))
}

// saveOwnName changes the signed-in person's name.
func (a *Admin) saveOwnName(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	u := auth.FromContext(r.Context())
	name := strings.Join(strings.Fields(r.PostFormValue("name")), " ")
	f := views.Form{Values: url.Values{"name": {name}}, Errors: views.FieldErrors{}}
	switch {
	case name == "":
		f.Errors["name"] = "Write your name."
	case utf8.RuneCountInString(name) > 120:
		f.Errors["name"] = "Keep it to 120 characters."
	}
	if f.Errors.Any() {
		a.drawAccount(w, r, http.StatusUnprocessableEntity, f, views.Form{}, views.Form{})
		return
	}
	if name != u.Name {
		if err := a.Store.AdminSetName(r.Context(), u.ID, name); err != nil {
			a.fail(w, r, err)
			return
		}
		a.record(r, "user.update", "user", u.ID, "Changed their name from "+quoted(u.DisplayName())+" to "+quoted(name))
	}
	a.flash(w, "success", "Name saved.")
	a.redirect(w, r, "/admin/account")
}

// changeOwnPassword sets a new password after checking the current one, and signs the person out on their other
// devices. Wrong current passwords count against the sign-in limit, by account.
func (a *Admin) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	u := auth.FromContext(r.Context())
	refuse := func(problem string) {
		a.drawAccount(w, r, http.StatusUnprocessableEntity, views.Form{}, views.Form{Error: problem}, views.Form{})
	}
	if a.LoginLimit != nil && !a.LoginLimit.Allow("password:"+u.ID) {
		refuse("Too many tries. Please wait a few minutes and try again.")
		return
	}
	hash, err := a.Store.AdminPasswordHash(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !auth.CheckPassword(hash, r.PostFormValue("current")) {
		refuse("Your current password is wrong.")
		return
	}
	password := r.PostFormValue("password")
	problem := auth.PasswordProblem(password)
	switch {
	case problem != "":
		refuse(problem)
		return
	case password != r.PostFormValue("repeat"):
		refuse("The two new passwords don't match.")
		return
	}
	newHash, err := auth.HashPassword(password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var keep []byte
	if s := auth.SessionFromContext(r.Context()); s != nil {
		keep = s.IDHash
	}
	if err := a.Store.AdminSetPassword(r.Context(), u.ID, newHash, keep); err != nil {
		a.fail(w, r, err)
		return
	}
	a.record(r, "user.password", "user", u.ID, "Changed their password")
	a.flash(w, "success", "Password changed. You're signed out on your other devices.")
	a.redirect(w, r, "/admin/account")
}

// signOutOthers signs the person out everywhere but here.
func (a *Admin) signOutOthers(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	s := auth.SessionFromContext(r.Context())
	if s == nil {
		a.redirect(w, r, "/admin/login")
		return
	}
	if err := a.Accounts.DeleteUserSessions(r.Context(), u.ID, s.IDHash); err != nil {
		a.fail(w, r, err)
		return
	}
	a.record(r, "session.end_others", "user", u.ID, "Signed out their other devices")
	a.flash(w, "success", "You're signed out on your other devices.")
	a.redirect(w, r, "/admin/account")
}

// newRecoveryCodes replaces the person's recovery codes, after their password, and shows the new ones once.
func (a *Admin) newRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	u := auth.FromContext(r.Context())
	refuse := func(problem string) {
		a.drawAccount(w, r, http.StatusUnprocessableEntity, views.Form{}, views.Form{}, views.Form{Error: problem})
	}
	if a.LoginLimit != nil && !a.LoginLimit.Allow("password:"+u.ID) {
		refuse("Too many tries. Please wait a few minutes and try again.")
		return
	}
	hash, err := a.Store.AdminPasswordHash(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !auth.CheckPassword(hash, r.PostFormValue("password_now")) {
		refuse("Your password is wrong.")
		return
	}
	codes := auth.NewRecoveryCodes()
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = auth.RecoveryHash(c)
	}
	if err := a.Store.AdminNewRecoveryCodes(r.Context(), u.ID, hashes); err != nil {
		a.fail(w, r, err)
		return
	}
	a.record(r, "user.recovery_codes", "user", u.ID, "Made new recovery codes")
	a.page(w, r, "Your recovery codes", views.AccountRecoveryCodes(codes))
}
