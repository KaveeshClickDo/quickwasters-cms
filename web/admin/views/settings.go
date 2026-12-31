package views

import "quickwasters-cms/repository"

// SettingsData is the owner's Settings page.
type SettingsData struct {
	Settings repository.Settings
	Default  string // the server's CONTACT_TO_EMAIL
	Office   Form   // the office's addresses, as typed when they hold an error
	EmailOff bool   // emails are switched off on this server
	CanTest  bool   // a test email can be sent
}

// OfficeHint says how the box works, and where the emails go when it's empty.
func (d SettingsData) OfficeHint() string {
	where := "the server's address"
	if d.Default != "" {
		where += ", " + d.Default
	}
	return "One address a line, up to 5. Left empty, they go to " + where + ". A customer who replies to the site's emails writes to the first."
}
