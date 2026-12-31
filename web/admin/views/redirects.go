package views

import (
	"net/url"
	"strconv"

	"quickwasters-cms/repository"
)

// RedirectStates are the redirects screen's filter.
var RedirectStates = []StatusOption{
	{"on", "Sending on", ToneSuccess},
	{"gone", "Gone (410)", ToneNeutral},
	{"off", "Switched off", ToneWarning},
}

// RedirectStatuses are what a rule answers.
var RedirectStatuses = []Option{
	{Value: "301", Label: "301: moved for good (what search engines follow)"},
	{Value: "302", Label: "302: moved for now"},
	{Value: "410", Label: "410: gone for good, nowhere to send it"},
}

// RedirectsData is the redirects screen.
type RedirectsData struct {
	ListData
	State       string
	Page, Pages int
	Rows        []repository.AdminRedirect
}

// Filtered reports whether the screen shows a search or one state.
func (d RedirectsData) Filtered() bool { return d.Query != "" || d.State != "" }

// PageURL is this search's page n.
func (d RedirectsData) PageURL(n int) string {
	v := url.Values{}
	if d.Query != "" {
		v.Set("q", d.Query)
	}
	if d.State != "" {
		v.Set("state", d.State)
	}
	if n > 1 {
		v.Set("page", strconv.Itoa(n))
	}
	if len(v) == 0 {
		return "/admin/redirects"
	}
	return "/admin/redirects?" + v.Encode()
}

// RedirectName is a rule in words, for the change log: "from /a/ to /b/", or "from /a/ (gone)".
func RedirectName(from, to string, status int) string {
	if status == repository.RedirectGone {
		return "from " + from + " (gone)"
	}
	return "from " + from + " to " + to
}

// HitCount is a rule's hits, written as a number.
func HitCount(n int64) string { return strconv.FormatInt(n, 10) }
