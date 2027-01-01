package views

import (
	"strings"
	"time"

	"quickwasters-cms/auth"
)

// Shell is the data every full admin page needs.
type Shell struct {
	Title        string
	Path         string
	AssetVersion string
	User         *auth.User
	Flash        *Flash
	Counts       map[string]int // numbers beside sidebar links, by NavItem.Count
}

// Flash is a one-off message shown as a toast after a redirect.
type Flash struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// NavItem is one sidebar link, shown to the roles Access names. Count names the number shown beside it, if any. Also
// names other pages the link stands for, so it's marked while one of them is open (Blog posts for its categories).
type NavItem struct {
	Href, Label, Icon, Count string
	Access                   auth.Access
	Also                     []string
}

// CountNewEnquiries is the count of enquiries waiting for the office.
const CountNewEnquiries = "new-enquiries"

// CountGalleryDrafts is the count of the gallery's photos waiting to be checked.
const CountGalleryDrafts = "gallery-drafts"

// NavCount is the number shown beside a sidebar link; 0 shows none.
func NavCount(shell Shell, item NavItem) int {
	if item.Count == "" {
		return 0
	}
	return shell.Counts[item.Count]
}

// NavGroup is a group of sidebar links, with a label unless it's the first.
type NavGroup struct {
	Label string
	Items []NavItem
}

// Nav is the side navigation, each link with the roles that may use its pages, in the order the pages are used most:
// the office's daily work first, then the website's content, then the owner's pages. Your account (the name at the
// sidebar's foot) and the website are in the foot, not here.
var Nav = []NavGroup{
	{"", []NavItem{
		{Href: "/admin", Label: "Dashboard", Icon: "layout-dashboard", Access: auth.AnyStaff},
	}},
	{"Office", []NavItem{
		{Href: "/admin/enquiries", Label: "Enquiries", Icon: "inbox", Count: CountNewEnquiries, Access: auth.Inbox},
		{Href: "/admin/availability", Label: "Availability bar", Icon: "calendar", Access: auth.Inbox},
		{Href: "/admin/emails", Label: "Sent emails", Icon: "mail", Access: auth.Inbox},
	}},
	{"Website", []NavItem{
		{Href: "/admin/blogs", Label: "Blog posts", Icon: "book-open", Access: auth.Blog, Also: []string{"/admin/blog-categories"}},
		{Href: "/admin/gallery", Label: "Gallery", Icon: "image", Count: CountGalleryDrafts, Access: auth.Gallery},
	}},
	{"Admin", []NavItem{
		{Href: "/admin/staff", Label: "Staff accounts", Icon: "users", Access: auth.OwnerOnly},
		{Href: "/admin/redirects", Label: "Redirects", Icon: "route", Access: auth.OwnerOnly},
		{Href: "/admin/change-log", Label: "Change log", Icon: "clock-3", Access: auth.OwnerOnly},
		{Href: "/admin/settings", Label: "Settings", Icon: "settings", Access: auth.OwnerOnly},
	}},
}

// NavFor is the side navigation u sees: the links their role may use, in the groups that have any.
func NavFor(u *auth.User) []NavGroup {
	var out []NavGroup
	for _, g := range Nav {
		var items []NavItem
		for _, it := range g.Items {
			if u.May(it.Access) {
				items = append(items, it)
			}
		}
		if len(items) > 0 {
			out = append(out, NavGroup{g.Label, items})
		}
	}
	return out
}

// Option is one <option>.
type Option struct{ Value, Label string }

// Tone is a badge colour.
type Tone string

const (
	ToneSuccess Tone = "success"
	ToneWarning Tone = "warning"
	ToneDanger  Tone = "danger"
	ToneInfo    Tone = "info"
	ToneNeutral Tone = "neutral"
	ToneViolet  Tone = "violet"
)

// StatusOption is a filter option with its badge.
type StatusOption struct {
	Value, Label string
	Tone         Tone
}

// London is the time zone admin dates are shown and read in.
var London = func() *time.Location {
	if l, err := time.LoadLocation("Europe/London"); err == nil {
		return l
	}
	return time.UTC
}()

// DateTime formats "2 Oct 2026, 04:57" in London time.
func DateTime(t time.Time) string {
	if t.IsZero() {
		return "Not set"
	}
	return t.In(London).Format("2 Jan 2006, 15:04")
}

// DateTimeInput is a date and time for a datetime-local field, in London
// time: "2026-10-02T04:57".
func DateTimeInput(t time.Time) string { return t.In(London).Format("2006-01-02T15:04") }

// Day formats "2 Oct 2026" in London time.
func Day(t time.Time) string {
	if t.IsZero() {
		return "Not set"
	}
	return t.In(London).Format("2 Jan 2006")
}

// Initials are up to two capital letters of a name.
func Initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		out = append(out, []rune(strings.ToUpper(w))[0])
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// Truncate cuts s to n runes with an ellipsis.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

// FieldErrors are validation messages keyed by form field name.
type FieldErrors map[string]string

// Get returns the error for a field, or "".
func (e FieldErrors) Get(name string) string {
	if e == nil {
		return ""
	}
	return e[name]
}

// Any reports whether there are errors.
func (e FieldErrors) Any() bool { return len(e) > 0 }
