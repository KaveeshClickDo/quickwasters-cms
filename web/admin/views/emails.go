package views

import (
	"net/url"
	"strconv"
	"time"

	"quickwasters-cms/repository"
)

// ---- The sending log ---------------------------------------------------------------

// EmailStatuses are what became of an email, for the sending log's filter and badges.
var EmailStatuses = []StatusOption{
	{repository.EmailSent, "Sent", ToneSuccess},
	{repository.EmailPending, "Sending again", ToneWarning},
	{repository.EmailFailed, "Not sent", ToneDanger},
	{repository.EmailSkipped, "Switched off", ToneNeutral},
}

// EmailKinds are the kinds of email, for the sending log's filter.
var EmailKinds = []StatusOption{
	{"office", "To the office", ToneNeutral},
	{"confirmation", "Customers' confirmations", ToneNeutral},
	{"price", "Prices", ToneNeutral},
	{"reply", "Emails to customers", ToneNeutral},
}

// EmailsData is the sending log's page.
type EmailsData struct {
	ListData
	Status, Kind string // the filter
	Page, Pages  int
	Rows         []repository.EmailRow
}

// Filtered reports whether the log shows one status, one kind or a search.
func (d EmailsData) Filtered() bool { return d.Status != "" || d.Kind != "" || d.Query != "" }

// PageURL is this filter's page n.
func (d EmailsData) PageURL(n int) string {
	v := url.Values{}
	if d.Status != "" {
		v.Set("status", d.Status)
	}
	if d.Kind != "" {
		v.Set("kind", d.Kind)
	}
	if d.Query != "" {
		v.Set("q", d.Query)
	}
	if n > 1 {
		v.Set("page", strconv.Itoa(n))
	}
	if len(v) == 0 {
		return "/admin/emails"
	}
	return "/admin/emails?" + v.Encode()
}

// EmailStatusBadge is an email's status as a badge's tone and words, a sent one's green like the others' colours.
func EmailStatusBadge(status string) (Tone, string) {
	for _, o := range EmailStatuses {
		if o.Value == status {
			return o.Tone, o.Label
		}
	}
	return "", ""
}

// CanRetry reports whether Try again shows: a form's email that wasn't sent.
func CanRetry(fromForm bool, status string) bool {
	return fromForm && (status == repository.EmailPending || status == repository.EmailFailed)
}

// RetriedEmailName names a form's email for the change log.
func RetriedEmailName(kind string) string {
	if kind == "confirmation" {
		return "the customer's confirmation"
	}
	return "the email to the office"
}

// EmailProblem says what became of an email that wasn't sent: "" for a sent one.
func EmailProblem(status, reason string, fromForm bool, tries int, next time.Time) string {
	switch status {
	case repository.EmailSkipped:
		return "Emails are switched off on this server, so it went nowhere."
	case repository.EmailPending:
		s := "Not sent yet, tried " + Times(tries) + ": it's tried again at " + Clock(next) + " on " + Day(next) + "."
		if reason != "" {
			s += " The last try: " + reason
		}
		return s
	case repository.EmailFailed:
		if fromForm && tries > 1 {
			return "Tried " + Times(tries) + " without being sent. The last try: " + reason
		}
		return reason
	}
	return ""
}

// Times is a number of tries in words: once, twice, 3 times.
func Times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return strconv.Itoa(n) + " times"
}
