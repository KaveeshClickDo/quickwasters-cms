package views

import (
	"net/url"
	"strconv"
	"strings"

	"quickwasters-cms/repository"
)

// ChangeKinds are the kinds of change the log can show on their own: the part of an action before the dot.
var ChangeKinds = []StatusOption{
	{"session", "Sign-ins and sign-outs", ToneNeutral},
	{"user", "Staff accounts", ToneNeutral},
	{"enquiry", "Enquiries", ToneNeutral},
	{"post", "Blog posts", ToneNeutral},
	{"category", "Blog categories", ToneNeutral},
	{"setting", "Settings", ToneNeutral},
	{"redirect", "Redirects", ToneNeutral},
	{"gallery", "Gallery", ToneNeutral},
}

// ChangeLogData is the change log page.
type ChangeLogData struct {
	ListData
	Who, Kind   string         // the filter: an account's ID and a kind of change
	People      []StatusOption // every account, for the filter
	Page, Pages int
	Rows        []repository.AuditRow
}

// Filtered reports whether the log shows one person's changes or one kind.
func (d ChangeLogData) Filtered() bool { return d.Who != "" || d.Kind != "" }

// PageURL is this filter's page n.
func (d ChangeLogData) PageURL(n int) string {
	v := url.Values{}
	if d.Who != "" {
		v.Set("who", d.Who)
	}
	if d.Kind != "" {
		v.Set("kind", d.Kind)
	}
	if n > 1 {
		v.Set("page", strconv.Itoa(n))
	}
	if len(v) == 0 {
		return "/admin/change-log"
	}
	return "/admin/change-log?" + v.Encode()
}

// PeopleOptions are the log's filter by person: every account, a disabled one marked.
func PeopleOptions(staff []repository.StaffMember) []StatusOption {
	out := make([]StatusOption, 0, len(staff))
	for _, s := range staff {
		label := s.Label()
		if s.Disabled {
			label += " (disabled)"
		}
		out = append(out, StatusOption{Value: s.ID, Label: label, Tone: ToneNeutral})
	}
	return out
}

// ChangeWho is who made a change: their name, or their email when they have no name. A change no one signed in
// made, such as the create-admin command's, has no account.
func ChangeWho(r repository.AuditRow) string {
	switch {
	case r.UserName != "":
		return r.UserName
	case r.UserEmail != "":
		return r.UserEmail
	case r.UserID == "":
		return "No account"
	}
	return "Unknown"
}

// ChangeURL is the admin page of what a change was made to, or "" when it was deleted or has no page.
func ChangeURL(r repository.AuditRow) string {
	if strings.HasSuffix(r.Action, ".delete") || r.SubjectID == "" {
		return ""
	}
	switch r.SubjectType {
	case "enquiry":
		if n, err := strconv.ParseInt(r.SubjectID, 10, 64); err == nil && n > 0 {
			return EnquiryURL(n)
		}
	case "post":
		return "/admin/blogs/" + url.PathEscape(r.SubjectID)
	case "category":
		return "/admin/blog-categories"
	case "setting":
		return "/admin/settings"
	case "redirect":
		return "/admin/redirects"
	case "availability":
		return "/admin/availability"
	case "gallery":
		return "/admin/gallery/" + url.PathEscape(r.SubjectID)
	}
	return ""
}
