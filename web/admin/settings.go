package admin

import (
	"context"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"quickwasters-cms/auth"
	"quickwasters-cms/web/admin/views"
)

// TestMailer emails a test from Settings to where the forms' emails go (services.Enquiries).
type TestMailer interface {
	SendTest(ctx context.Context, to []string, by string) error
}

// maxOfficeEmails is how many addresses the forms' emails may go to.
const maxOfficeEmails = 5

// Settings, for the owner: where the forms' emails go, kept in the database and written in the change log, with a
// test email to check they arrive. The server's CONTACT_TO_EMAIL is the default; the sender stays a server setting,
// as it must be on the domain the email service has verified.
func (a *Admin) settingsRoutes(t *routeTable) {
	t.handle("GET /admin/settings", auth.OwnerOnly, a.settingsPage)
	t.handle("POST /admin/settings/office-emails", auth.OwnerOnly, a.saveOfficeEmails)
	t.handle("POST /admin/settings/test-email", auth.OwnerOnly, a.sendTestEmail)
	t.handle("POST /admin/settings/ai", auth.OwnerOnly, a.saveAISwitches)
}

// saveAISwitches keeps whether robots.txt lets AI search engines and AI training crawlers in.
func (a *Admin) saveAISwitches(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	search, training := r.PostFormValue("ai_search") == "on", r.PostFormValue("ai_training") == "on"
	cur, err := a.Store.AdminSettings(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if search != cur.AISearch || training != cur.AITraining {
		if err := a.Store.AdminSetAISwitches(r.Context(), search, training, staffID(r)); err != nil {
			a.fail(w, r, err)
			return
		}
		onOff := func(on bool) string {
			if on {
				return "on"
			}
			return "off"
		}
		if search != cur.AISearch {
			a.record(r, "setting.ai_search", "setting", "ai_search", "Turned AI search "+onOff(search))
		}
		if training != cur.AITraining {
			a.record(r, "setting.ai_training", "setting", "ai_training", "Turned AI training "+onOff(training))
		}
	}
	a.flash(w, "success", "Saved: robots.txt says so from now on.")
	a.redirect(w, r, "/admin/settings")
}

func (a *Admin) settingsPage(w http.ResponseWriter, r *http.Request) {
	a.drawSettings(w, r, http.StatusOK, views.Form{})
}

// drawSettings shows the settings, with the office's addresses as office has them when it holds an error.
func (a *Admin) drawSettings(w http.ResponseWriter, r *http.Request, status int, office views.Form) {
	s, err := a.Store.AdminSettings(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if office.Values == nil {
		office.Values = url.Values{"office_emails": {strings.Join(s.OfficeEmails, "\n")}}
	}
	a.pageStatus(w, r, status, "Settings", views.SettingsPage(views.SettingsData{Settings: s, Default: a.OfficeDefault, Office: office,
		EmailOff: a.EmailOff, CanTest: a.TestMail != nil}))
}

// officeAddresses reads the addresses from the box, one a line or separated by commas, each checked, without repeats.
func officeAddresses(in string) ([]string, string) {
	out := []string{}
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(in, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ';' }) {
		addr := strings.TrimSpace(f)
		if addr == "" {
			continue
		}
		if p, err := mail.ParseAddress(addr); err != nil || p.Address != addr {
			return nil, quoted(addr) + " isn't an email address."
		}
		if seen[strings.ToLower(addr)] {
			continue
		}
		seen[strings.ToLower(addr)] = true
		out = append(out, addr)
	}
	if len(out) > maxOfficeEmails {
		return nil, "Up to 5 addresses."
	}
	return out, ""
}

// officeDescription names where the forms' emails go, for the change log and the messages.
func (a *Admin) officeDescription(addrs []string) string {
	if len(addrs) > 0 {
		return strings.Join(addrs, ", ")
	}
	if a.OfficeDefault != "" {
		return "the server's address, " + a.OfficeDefault
	}
	return "the server's address"
}

func (a *Admin) saveOfficeEmails(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	raw := r.PostFormValue("office_emails")
	addrs, problem := officeAddresses(raw)
	if problem != "" {
		a.drawSettings(w, r, http.StatusUnprocessableEntity, views.Form{Values: url.Values{"office_emails": {raw}}, Errors: views.FieldErrors{"office_emails": problem}})
		return
	}
	cur, err := a.Store.AdminSettings(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !slices.Equal(cur.OfficeEmails, addrs) {
		if err := a.Store.AdminSetOfficeEmails(r.Context(), addrs, staffID(r)); err != nil {
			a.fail(w, r, err)
			return
		}
		a.record(r, "setting.office_emails", "setting", "office_emails", "Had the forms' emails sent to "+a.officeDescription(addrs))
	}
	a.flash(w, "success", "Saved: the forms' emails go to "+a.officeDescription(addrs)+".")
	a.redirect(w, r, "/admin/settings")
}

// sendTestEmail emails a test to where the forms' emails go now.
func (a *Admin) sendTestEmail(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	s, err := a.Store.AdminSettings(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	to := s.OfficeEmails
	if len(to) == 0 && a.OfficeDefault != "" {
		to = []string{a.OfficeDefault}
	}
	switch {
	case a.TestMail == nil || len(to) == 0:
		a.flash(w, "error", "Emails aren't set up on this server, so no test could be sent.")
	case a.EmailOff:
		a.flash(w, "info", "Emails are switched off on this server, so the test went nowhere.")
	default:
		if err := a.TestMail.SendTest(r.Context(), to, auth.FromContext(r.Context()).DisplayName()); err != nil {
			a.log(slog.LevelWarn, "admin: test email not sent", "err", err)
			a.flash(w, "error", "The test email couldn't be sent: "+err.Error())
			break
		}
		a.record(r, "setting.test_email", "setting", "office_emails", "Sent a test email to "+strings.Join(to, ", "))
		a.flash(w, "success", "A test email went to "+strings.Join(to, ", ")+". It may take a minute to arrive.")
	}
	a.redirect(w, r, "/admin/settings")
}
