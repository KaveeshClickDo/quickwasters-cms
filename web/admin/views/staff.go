package views

import (
	"bytes"
	"strings"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
)

// roleInfo names each role and says what it uses, as the staff screen and the invite email put it.
var roleInfo = map[string]struct{ Label, Uses string }{
	auth.RoleOwner:  {"Owner", "everything, with the staff accounts, the change log, the enquiries' CSV export and deleting an enquiry"},
	auth.RoleOffice: {"Office", "the dashboard and the enquiry inbox"},
	auth.RoleWriter: {"Writer", "the dashboard and the blog"},
	auth.RoleCrew:   {"Crew", "the dashboard only, for now"},
}

// RoleLabel is a role's name: "Office".
func RoleLabel(role string) string {
	if r, ok := roleInfo[role]; ok {
		return r.Label
	}
	return role
}

// RoleUses is what a role uses: "the dashboard and the enquiry inbox".
func RoleUses(role string) string { return roleInfo[role].Uses }

// RoleOptions are the roles to choose from, each with what it uses.
func RoleOptions() []Option {
	out := make([]Option, 0, len(auth.Roles))
	for _, r := range auth.Roles {
		out = append(out, Option{Value: r, Label: RoleLabel(r) + ": " + RoleUses(r)})
	}
	return out
}

// RoleTone is a role's badge colour.
func RoleTone(role string) Tone {
	switch role {
	case auth.RoleOwner:
		return ToneViolet
	case auth.RoleOffice:
		return ToneInfo
	case auth.RoleWriter:
		return ToneSuccess
	}
	return ToneNeutral
}

// StaffData is the staff screen.
type StaffData struct {
	ListData
	Staff []repository.StaffMember
	Me    string // the signed-in owner's ID: they can't disable themselves
	Now   time.Time
}

// StaffStatus is an account's state and its badge: disabled, locked by wrong passwords, waiting for its invite to be
// used, or active.
func StaffStatus(m repository.StaffMember, now time.Time) StatusOption {
	switch {
	case m.Disabled:
		return StatusOption{"disabled", "Disabled", ToneDanger}
	case m.LockedUntil != nil && m.LockedUntil.After(now):
		return StatusOption{"locked", "Locked", ToneDanger}
	case m.HasPassword:
		return StatusOption{"active", "Active", ToneSuccess}
	case m.InviteEnds != nil && m.InviteEnds.After(now):
		return StatusOption{"invited", "Invited", ToneWarning}
	}
	return StatusOption{"ended", "Invite ended", ToneNeutral}
}

// CanInvite reports whether the owner can send an account a new invite: it's enabled and has no password yet.
func CanInvite(m repository.StaffMember) bool { return !m.Disabled && !m.HasPassword }

// StaffURL is an account's address on the staff screen.
func StaffURL(id string) string { return idURL("/admin/staff", id, "") }

// InviteLinkData is the invite link the owner sees when emails aren't sent (development).
type InviteLinkData struct {
	Name, Email, Link string
	Ends              time.Time
}

// AccountData is the account page.
type AccountData struct {
	User     *auth.User
	TwoStep  repository.TwoStep
	Devices  []repository.Device
	Current  []byte // the hash of this device's session
	NameForm Form
	PassForm Form
	CodeForm Form // new recovery codes
}

// ThisDevice reports whether a device is the one the page was opened on.
func (d AccountData) ThisDevice(dev repository.Device) bool {
	return bytes.Equal(dev.IDHash, d.Current)
}

// Others counts the signed-in devices but this one.
func (d AccountData) Others() int {
	n := 0
	for _, dev := range d.Devices {
		if !d.ThisDevice(dev) {
			n++
		}
	}
	return n
}

// DeviceName is a browser and system, as a user agent names them: "Chrome on Windows".
func DeviceName(ua string) string {
	browser := "A browser"
	for _, b := range []struct{ token, name string }{
		{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"SamsungBrowser/", "Samsung Internet"}, {"Firefox/", "Firefox"},
		{"FxiOS/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
	} {
		if strings.Contains(ua, b.token) {
			browser = b.name
			break
		}
	}
	for _, s := range []struct{ token, name string }{
		{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"},
		{"Mac OS X", "Mac"}, {"Macintosh", "Mac"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"},
	} {
		if strings.Contains(ua, s.token) {
			return browser + " on " + s.name
		}
	}
	return browser
}

// SetPasswordData is the page an emailed link opens to set a password.
type SetPasswordData struct {
	Title, Intro, Action, Email, Error string
	AssetVersion                       string
}
