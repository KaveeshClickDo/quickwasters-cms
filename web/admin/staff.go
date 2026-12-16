package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// The staff screen, the owner's: who can sign in and with which role. An invite makes an account with no password
// and emails a link to set one (invite.go). The last enabled owner can't be disabled or given another role.

// StaffMailer emails staff their links (services.StaffMail).
type StaffMailer interface {
	SendInvite(ctx context.Context, inv services.Invite) error
	InviteURL(token string) string
	SendReset(ctx context.Context, r services.Reset) error
	ResetURL(token string) string
}

// inviteFor is how long an invite's link works.
const inviteFor = 7 * 24 * time.Hour

func (a *Admin) staffRoutes(t *routeTable) {
	t.handle("GET /admin/staff", auth.OwnerOnly, a.staffPage)
	t.handle("GET /admin/staff/new", auth.OwnerOnly, a.inviteForm)
	t.handle("POST /admin/staff", auth.OwnerOnly, a.inviteStaff)
	t.handle("GET /admin/staff/{id}/edit", auth.OwnerOnly, a.editStaffForm)
	t.handle("PATCH /admin/staff/{id}", auth.OwnerOnly, a.updateStaff)
	t.handle("POST /admin/staff/{id}/invite", auth.OwnerOnly, a.newInvite)
	t.handle("GET /admin/staff/{id}/disable", auth.OwnerOnly, a.confirmDisableStaff)
	t.handle("POST /admin/staff/{id}/disable", auth.OwnerOnly, a.disableStaff)
	t.handle("POST /admin/staff/{id}/enable", auth.OwnerOnly, a.enableStaff)
	t.handle("POST /admin/staff/{id}/unlock", auth.OwnerOnly, a.unlockStaff)
	t.handle("GET /admin/staff/{id}/two-step", auth.OwnerOnly, a.confirmResetTwoStep)
	t.handle("POST /admin/staff/{id}/two-step", auth.OwnerOnly, a.resetTwoStep)
}

func (a *Admin) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Admin) staffPage(w http.ResponseWriter, r *http.Request) {
	staff, err := a.Store.AdminStaff(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	count := strconv.Itoa(len(staff)) + " accounts"
	if len(staff) == 1 {
		count = "1 account"
	}
	a.page(w, r, "Staff accounts", views.StaffPage(views.StaffData{
		ListData: views.ListData{Path: r.URL.RequestURI(), Count: count, Total: len(staff)},
		Staff:    staff, Me: staffID(r), Now: a.now(),
	}))
}

type staffDTO struct {
	Name  string `json:"name" binding:"required,max=120"`
	Email string `json:"email" binding:"required,email,max=254"`
	Role  string `json:"role" binding:"required"`
}

// readStaffForm reads an invite or an edit. On a problem it has answered and returns false.
func readStaffForm(w http.ResponseWriter, r *http.Request, d *staffDTO) (views.Form, bool) {
	if !readSmallForm(w, r) {
		return views.Form{}, false
	}
	trimAll(r.PostForm)
	f := views.Form{Values: r.PostForm}
	f.Errors = validateForm(d, decodeForm(r.PostForm, d))
	if !auth.KnownRole(d.Role) && f.Errors.Get("role") == "" {
		f.Errors["role"] = "Choose a role"
	}
	return f, true
}

func (a *Admin) inviteForm(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusOK, views.StaffInviteModal(views.Form{Action: "/admin/staff", Method: "post", Values: url.Values{}}))
}

// inviteStaff makes the account and emails its invite.
func (a *Admin) inviteStaff(w http.ResponseWriter, r *http.Request) {
	var d staffDTO
	f, ok := readStaffForm(w, r, &d)
	if !ok {
		return
	}
	f.Action, f.Method = "/admin/staff", "post"
	if f.Errors.Any() {
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.StaffInviteForm(f))
		return
	}
	token, now := rand.Text(), a.now()
	ends := now.Add(inviteFor)
	id, err := a.Store.AdminInviteStaff(r.Context(), repository.StaffInput{Name: d.Name, Email: d.Email, Role: d.Role}, auth.Hash(token), ends, now)
	if err != nil {
		if duplicateField(err, f.Errors) {
			f.Errors["email"] = "Another account has this email address"
			a.render(w, r, http.StatusUnprocessableEntity, views.StaffInviteForm(f))
			return
		}
		a.serviceError(w, "make the account", err)
		return
	}
	a.record(r, "user.invite", "user", id, "Invited "+d.Name+" ("+d.Email+") with the "+views.RoleLabel(d.Role)+" role")
	a.sendInvite(w, r, repository.StaffMember{ID: id, Name: d.Name, Email: d.Email, Role: d.Role}, token, ends, false)
}

// newInvite sends an account that has no password yet a new invite, in place of the old one.
func (a *Admin) newInvite(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "send the invite", err)
		return
	}
	if !views.CanInvite(m) {
		message := m.Label() + " has set a password already."
		if m.Disabled {
			message = "Enable the account first."
		}
		toast(w, "error", message)
		w.WriteHeader(http.StatusConflict)
		return
	}
	token, now := rand.Text(), a.now()
	ends := now.Add(inviteFor)
	if err := a.Store.AdminNewLink(r.Context(), m.ID, repository.LinkInvite, auth.Hash(token), ends, now); err != nil {
		a.serviceError(w, "send the invite", err)
		return
	}
	a.record(r, "user.invite", "user", m.ID, "Sent "+m.Label()+" a new invite")
	a.sendInvite(w, r, m, token, ends, true)
}

// sendInvite emails an invite and answers: the list refreshed with a toast, or where emails aren't sent, the link
// for the owner to pass on (in the invite's pop-up, or a new one).
func (a *Admin) sendInvite(w http.ResponseWriter, r *http.Request, m repository.StaffMember, token string, ends time.Time, newModal bool) {
	if a.StaffMail == nil {
		trigger(w, map[string]any{"toast": views.Flash{Kind: "error", Message: "Emails aren't set up on this server, so the invite wasn't sent."}, "refresh": true})
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	inviter := auth.FromContext(r.Context())
	err := a.StaffMail.SendInvite(r.Context(), services.Invite{To: m.Email, Name: m.Label(), Role: views.RoleLabel(m.Role), Uses: views.RoleUses(m.Role),
		InvitedBy: inviter.DisplayName(), Token: token, Ends: ends})
	if err != nil {
		a.log(slog.LevelError, "admin: invite email", "user", m.ID, "err", err)
		trigger(w, map[string]any{
			"toast":       views.Flash{Kind: "error", Message: "The invite couldn't be emailed. Send a new invite from the list to try again."},
			"refresh":     true,
			"close-modal": true,
		})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if a.EmailOff {
		link := views.InviteLinkData{Name: m.Label(), Email: m.Email, Link: a.StaffMail.InviteURL(token), Ends: ends}
		trigger(w, map[string]any{"refresh": true})
		if newModal {
			a.render(w, r, http.StatusOK, views.InviteLinkModal(link))
		} else {
			a.render(w, r, http.StatusOK, views.InviteLinkPanel(link))
		}
		return
	}
	saved(w, "Invite sent to "+m.Email+".")
}

func (a *Admin) editStaffForm(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Account"))
		return
	} else if err != nil {
		a.serviceError(w, "open this account", err)
		return
	}
	a.render(w, r, http.StatusOK, views.StaffEditModal(m, views.Form{Action: views.StaffURL(m.ID), Method: "patch", Values: url.Values{"name": {m.Name}, "role": {m.Role}}}))
}

// updateStaff changes an account's name and role.
func (a *Admin) updateStaff(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "save this account", err)
		return
	}
	d := staffDTO{Email: m.Email}
	f, ok := readStaffForm(w, r, &d)
	if !ok {
		return
	}
	f.Action, f.Method = views.StaffURL(m.ID), "patch"
	delete(f.Errors, "email") // the email isn't on this form
	if f.Errors.Any() {
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.StaffEditForm(f))
		return
	}
	err = a.Store.AdminUpdateStaff(r.Context(), m.ID, repository.StaffInput{Name: d.Name, Role: d.Role})
	if errors.Is(err, repository.ErrLastOwner) {
		f.Errors["role"] = "This is the only owner. Give another account the Owner role first."
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.StaffEditForm(f))
		return
	} else if err != nil {
		a.serviceError(w, "save this account", err)
		return
	}
	var changes []string
	if d.Name != m.Name {
		changes = append(changes, "renamed "+quoted(m.Label())+" to "+quoted(d.Name))
	}
	if d.Role != m.Role {
		changes = append(changes, "changed "+d.Name+"'s role from "+views.RoleLabel(m.Role)+" to "+views.RoleLabel(d.Role))
	}
	if len(changes) > 0 {
		summary := strings.Join(changes, " and ")
		a.record(r, "user.update", "user", m.ID, strings.ToUpper(summary[:1])+summary[1:])
	}
	if m.ID == staffID(r) && d.Role != auth.RoleOwner {
		// They've given up the owner's role, and with it this screen.
		a.flash(w, "success", "Saved. Your role is "+views.RoleLabel(d.Role)+" now.")
		a.redirect(w, r, "/admin")
		return
	}
	saved(w, "Account saved")
}

func (a *Admin) confirmDisableStaff(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Account"))
		return
	} else if err != nil {
		a.serviceError(w, "open this account", err)
		return
	}
	a.render(w, r, http.StatusOK, views.ConfirmAction("Disable "+m.Label()+"?",
		m.Label()+" is signed out at once and can't sign in until the account is enabled again. Their changes stay in the change log.",
		views.StaffURL(m.ID)+"/disable", "Disable", "Disabling…"))
}

// disableStaff disables an account, which signs it out at once. No one can disable themselves, and the last owner
// can't be.
func (a *Admin) disableStaff(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "disable this account", err)
		return
	}
	if m.ID == staffID(r) {
		toast(w, "error", "You can't disable your own account.")
		w.WriteHeader(http.StatusConflict)
		return
	}
	switch err := a.Store.AdminDisableStaff(r.Context(), m.ID); {
	case errors.Is(err, repository.ErrLastOwner):
		toast(w, "error", m.Label()+" is the only owner. Give another account the Owner role first.")
		w.WriteHeader(http.StatusConflict)
		return
	case err != nil:
		a.serviceError(w, "disable this account", err)
		return
	}
	a.record(r, "user.disable", "user", m.ID, "Disabled "+m.Label()+"'s account")
	saved(w, m.Label()+"'s account disabled")
}

// enableStaff enables a disabled account again.
func (a *Admin) enableStaff(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "enable this account", err)
		return
	}
	if err := a.Store.AdminEnableStaff(r.Context(), m.ID); err != nil {
		a.serviceError(w, "enable this account", err)
		return
	}
	a.record(r, "user.enable", "user", m.ID, "Enabled "+m.Label()+"'s account")
	message := m.Label() + "'s account enabled"
	if !m.HasPassword {
		message += ". Send a new invite: the old one ended when it was disabled"
	}
	saved(w, message+".")
}

func (a *Admin) confirmResetTwoStep(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Account"))
		return
	} else if err != nil {
		a.serviceError(w, "open this account", err)
		return
	}
	a.render(w, r, http.StatusOK, views.ConfirmAction("Reset "+m.Label()+"'s two-step login?",
		"For a lost phone. "+m.Label()+" is signed out at once, their recovery codes stop working, and they set up two-step login again at their next sign-in.",
		views.StaffURL(m.ID)+"/two-step", "Reset", "Resetting…"))
}

// resetTwoStep turns an account's two-step login off, for a lost phone: it's set up again at the next sign-in. Your
// own needs another owner.
func (a *Admin) resetTwoStep(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.AdminStaffMember(r.Context(), r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "reset two-step login", err)
		return
	}
	if m.ID == staffID(r) {
		toast(w, "error", "Another owner has to reset your two-step login.")
		w.WriteHeader(http.StatusConflict)
		return
	}
	if err := a.Store.AdminResetTwoStep(r.Context(), m.ID); err != nil {
		a.serviceError(w, "reset two-step login", err)
		return
	}
	a.record(r, "user.two_step_reset", "user", m.ID, "Reset "+m.Label()+"'s two-step login")
	saved(w, m.Label()+"'s two-step login reset. They set it up again at their next sign-in.")
}
