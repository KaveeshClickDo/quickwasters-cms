package views

import "quickwasters-cms/repository"

// MaxOfficeEmails is how many addresses the forms' emails may go to.
const MaxOfficeEmails = 5

// SettingsData is the owner's Settings page.
type SettingsData struct {
	Settings repository.Settings
	Default  string // the server's CONTACT_TO_EMAIL
	Office   Form   // the office's addresses, as typed when they hold an error
	EmailOff bool   // emails are switched off on this server
	CanTest  bool   // a test email can be sent
}

// OfficeRows are the office's addresses, one box each: as typed when they hold an error, or as saved, and one empty
// box when there are none.
func (d SettingsData) OfficeRows() []string {
	var rows []string
	for _, addr := range d.Office.Values["office_email"] {
		if addr != "" {
			rows = append(rows, addr)
		}
	}
	if len(rows) == 0 {
		return []string{""}
	}
	return rows
}

// OfficeHint says how the boxes work, and where the emails go when they're empty.
func (d SettingsData) OfficeHint() string {
	where := "the server's address"
	if d.Default != "" {
		where += ", " + d.Default
	}
	return "Up to 5, one to a box. With none, they go to " + where + "."
}
