package views

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"quickwasters-cms/repository"
)

// EnquiryStatuses are the statuses an enquiry moves through, in order, with
// their badges: new ones need the office, a price is waiting on the customer,
// a booking is work won, done is closed.
var EnquiryStatuses = []StatusOption{
	{repository.StatusNew, repository.StatusLabel(repository.StatusNew), ToneWarning},
	{repository.StatusPriceSent, repository.StatusLabel(repository.StatusPriceSent), ToneInfo},
	{repository.StatusBooked, repository.StatusLabel(repository.StatusBooked), ToneSuccess},
	{repository.StatusDone, repository.StatusLabel(repository.StatusDone), ToneNeutral},
	{repository.StatusSpam, repository.StatusLabel(repository.StatusSpam), ToneDanger},
}

// MaxNoteLength is the longest note, in characters.
const MaxNoteLength = 2000

// MaxPriceMessageLength is the longest message sent with a price.
const MaxPriceMessageLength = 5000

// MaxReplySubjectLength is the longest subject a reply may have.
const MaxReplySubjectLength = 150

// CanReply reports whether the office can email the customer of an enquiry:
// it has an email address.
func CanReply(e *repository.AdminEnquiry) bool { return e.Email != "" }

// CanPrice reports whether the office can email a price for an enquiry: it
// has an email address and isn't a data request.
func CanPrice(e *repository.AdminEnquiry) bool {
	return e.Kind != repository.KindDataRequest && e.Email != ""
}

// swapOOB marks an element for HTMX to swap in by its id, beside the main
// answer.
func swapOOB(oob bool) templ.Attributes {
	if oob {
		return templ.Attributes{"hx-swap-oob": "true"}
	}
	return templ.Attributes{}
}

// EnquiryKinds are the forms the inbox can filter by: the ones on the site.
var EnquiryKinds = []StatusOption{
	{repository.KindQuote, "Quote request", ToneNeutral},
	{repository.KindContact, "Contact message", ToneNeutral},
	{repository.KindDataRequest, "Data request", ToneNeutral},
}

// kindLabels name every kind the enquiries table allows, the AI chat's leads
// and trade enquiries too, as the forms' emails name them.
var kindLabels = map[string]string{
	repository.KindQuote: "Quote request", repository.KindContact: "Contact message",
	repository.KindDataRequest: "Data request", "chat": "AI chat", "trade": "Trade enquiry",
}

// KindLabel is what a kind of enquiry is called.
func KindLabel(kind string) string {
	if l, ok := kindLabels[kind]; ok {
		return l
	}
	return kind
}

// StatusOf is a status's label and badge.
func StatusOf(status string) StatusOption {
	for _, s := range EnquiryStatuses {
		if s.Value == status {
			return s
		}
	}
	return StatusOption{status, status, ToneNeutral}
}

// MessageLabel is the question the message column answers on each form.
func MessageLabel(kind string) string {
	switch kind {
	case repository.KindQuote:
		return "Additional notes"
	case repository.KindDataRequest:
		return "Request in detail"
	}
	return "Message"
}

// EnquiriesData is the inbox page.
type EnquiriesData struct {
	ListData
	CanExport             bool // the export is the owner's: it holds every customer's details
	Status, Kind, Borough string
	Boroughs              []string // the boroughs the enquiries have, A to Z
	Page, Pages           int
	Rows                  []repository.AdminEnquiryRow
	ByStatus              map[string]int // how many of each status the other filters match, for the tabs
}

// StatusTab is one of the inbox's status tabs, with how many enquiries it holds under the other filters.
type StatusTab struct {
	Value, Label string
	Count        int
	Chosen       bool
}

// CountID is the id of the tab's count, swapped in after each search or filter (TabCountsOOB).
func (t StatusTab) CountID() string {
	if t.Value == "" {
		return "tab-count-all"
	}
	return "tab-count-" + t.Value
}

// StatusTabs are the inbox's status tabs: every enquiry but spam, then each status, spam last.
func (d EnquiriesData) StatusTabs() []StatusTab {
	all := 0
	for status, n := range d.ByStatus {
		if status != repository.StatusSpam {
			all += n
		}
	}
	tabs := []StatusTab{{Label: "All but spam", Count: all, Chosen: d.Status == ""}}
	for _, s := range EnquiryStatuses {
		tabs = append(tabs, StatusTab{Value: s.Value, Label: s.Label, Count: d.ByStatus[s.Value], Chosen: d.Status == s.Value})
	}
	return tabs
}

// TabCountsOOB names the parts of the inbox swapped in beside its list: the count, and each tab's count.
func TabCountsOOB() string {
	ids := []string{"#result-count", "#tab-count-all"}
	for _, s := range EnquiryStatuses {
		ids = append(ids, "#tab-count-"+s.Value)
	}
	return strings.Join(ids, ",")
}

// FiltersChosen is how many of the inbox's other filters (the form, the borough) are set, shown on the phone's Filters
// button.
func (d EnquiriesData) FiltersChosen() int {
	n := 0
	if d.Kind != "" {
		n++
	}
	if d.Borough != "" {
		n++
	}
	return n
}

// Now is the time the admin counts from, for "12 min ago"; tests set it.
var Now = time.Now

// ReceivedDay is when an enquiry came, for the inbox: minutes ago within the hour, Today or Yesterday in London, and
// the date before that. Its clock time is shown under it.
func ReceivedDay(t time.Time) string {
	now := Now()
	if d := now.Sub(t); d >= 0 && d < time.Hour {
		switch m := int(d.Minutes()); m {
		case 0:
			return "Just now"
		case 1:
			return "1 min ago"
		default:
			return strconv.Itoa(m) + " min ago"
		}
	}
	day := func(x time.Time) string { return x.In(London).Format("2006-01-02") }
	switch day(t) {
	case day(now):
		return "Today"
	case day(now.AddDate(0, 0, -1)):
		return "Yesterday"
	}
	return Day(t)
}

// Filtered reports whether a filter or a search is set.
func (d EnquiriesData) Filtered() bool {
	return d.Status != "" || d.Kind != "" || d.Borough != "" || d.Query != ""
}

// ExportURL is the CSV file of every enquiry this filter matches.
func (d EnquiriesData) ExportURL() string {
	return strings.Replace(InboxURL(d.Status, d.Kind, d.Borough, d.Query, 1), "/admin/enquiries", "/admin/enquiries/export", 1)
}

// PageURL is this filter's page n.
func (d EnquiriesData) PageURL(n int) string {
	return InboxURL(d.Status, d.Kind, d.Borough, d.Query, n)
}

// BoroughOptions are the inbox's borough filter: the boroughs the enquiries have.
func BoroughOptions(boroughs []string) []StatusOption {
	out := make([]StatusOption, 0, len(boroughs))
	for _, b := range boroughs {
		out = append(out, StatusOption{Value: b, Label: b, Tone: ToneNeutral})
	}
	return out
}

// InboxURL is the inbox with a filter, a search and a page.
func InboxURL(status, kind, borough, query string, page int) string {
	v := url.Values{}
	if status != "" {
		v.Set("status", status)
	}
	if kind != "" {
		v.Set("kind", kind)
	}
	if borough != "" {
		v.Set("borough", borough)
	}
	if query != "" {
		v.Set("q", query)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return "/admin/enquiries"
	}
	return "/admin/enquiries?" + v.Encode()
}

// EnquiryURL is an enquiry's page, by the number people use for it.
func EnquiryURL(number int64) string { return "/admin/enquiries/" + strconv.FormatInt(number, 10) }

// EmailKindLabel names a kind of email in an enquiry's history.
func EmailKindLabel(kind string) string {
	switch kind {
	case "office":
		return "Sent to the office"
	case "confirmation":
		return "Confirmation to the customer"
	case "price":
		return "Price emailed"
	case "reply":
		return "Email to the customer"
	}
	return "Email"
}

// EnquiryTitle is how the forms' emails name an enquiry: "Quote request 12".
func EnquiryTitle(kind string, number int64) string {
	return KindLabel(kind) + " " + strconv.FormatInt(number, 10)
}

// EnquirySummary is a line about the job for the inbox: the first two
// answers, then the message.
func EnquirySummary(r repository.AdminEnquiryRow) string {
	var parts []string
	for _, a := range r.Answers {
		if len(parts) == 2 {
			break
		}
		parts = append(parts, strings.Join(strings.Fields(a.A), " "))
	}
	if m := strings.Join(strings.Fields(r.Message), " "); m != "" {
		parts = append(parts, m)
	}
	line := strings.Join(parts, " · ")
	if short := Truncate(line, 90); short != line {
		return strings.TrimRight(strings.TrimSuffix(short, "…"), " .,;:·") + "…"
	}
	return line
}

// Clock formats "15:04" in London time.
func Clock(t time.Time) string { return t.In(London).Format("15:04") }

// MailtoURL writes an email to address, with a subject. The address is
// escaped, so a "?" in it can't add recipients or a body.
func MailtoURL(address, subject string) templ.SafeURL {
	return templ.SafeURL("mailto:" + url.PathEscape(address) + "?subject=" + strings.ReplaceAll(url.QueryEscape(subject), "+", "%20"))
}

// TelURL calls a UK number the way it's dialled at home ("07554002511"); it
// is "" when the number has no digits.
func TelURL(phone string) templ.SafeURL {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' || r == '+' && b.Len() == 0 {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "+44"):
		d = "0" + strings.TrimPrefix(d[3:], "0")
	case strings.HasPrefix(d, "0044"):
		d = "0" + strings.TrimPrefix(d[4:], "0")
	}
	if strings.Trim(d, "+") == "" {
		return ""
	}
	return templ.SafeURL("tel:" + d)
}

// SitePath links a page of the site by its path ("/quote-price/"); it is ""
// for anything else, so a link can't lead to another site.
func SitePath(p string) templ.SafeURL {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t ") {
		return ""
	}
	return templ.SafeURL(p)
}

// FileKind is how the inbox shows a file sent with an enquiry, by the type
// its first bytes showed when it came: "photo" (a preview), "heic" (an
// iPhone photo browsers can't show: downloaded), "video" (played), or ""
// (downloaded as it is).
func FileKind(contentType string) string {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return "photo"
	case "image/heic":
		return "heic"
	case "video/mp4", "video/quicktime", "video/webm", "video/3gpp":
		return "video"
	}
	return ""
}

// FileLabel names the ith file (from 0) of an enquiry: "Photo 2", "Video 1".
func FileLabel(contentType string, i int) string {
	if FileKind(contentType) == "video" {
		return "Video " + strconv.Itoa(i+1)
	}
	if strings.HasPrefix(contentType, "image/") {
		return "Photo " + strconv.Itoa(i+1)
	}
	return "File " + strconv.Itoa(i+1)
}

// FileSize writes a size as people read it: "830 KB", "2.4 MB".
func FileSize(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatInt((n+512)>>10, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// FileURL is a file sent with an enquiry: the file itself (suffix ""), its
// preview ("/preview") or a download ("?download=1").
func FileURL(number int64, fileID, suffix string) templ.SafeURL {
	return templ.SafeURL(EnquiryURL(number) + "/files/" + url.PathEscape(fileID) + suffix)
}

// StatusSteps are the steps an enquiry moves through, in order: every status but spam.
func StatusSteps() []StatusOption {
	var steps []StatusOption
	for _, s := range EnquiryStatuses {
		if s.Value != repository.StatusSpam {
			steps = append(steps, s)
		}
	}
	return steps
}

// StepPassed reports whether step comes before status among the steps; spam has passed none.
func StepPassed(step, status string) bool {
	at, i := -1, -1
	for n, s := range StatusSteps() {
		if s.Value == status {
			at = n
		}
		if s.Value == step {
			i = n
		}
	}
	return at >= 0 && i >= 0 && i < at
}

// NextStep is the status an enquiry usually moves to from status, with its button's words: booked after a new one or
// a price (a price goes with Email price), done after booked, and new again from spam. None once it's done.
func NextStep(status string) StatusOption {
	switch status {
	case repository.StatusNew, repository.StatusPriceSent:
		return StatusOption{Value: repository.StatusBooked, Label: "Mark as booked"}
	case repository.StatusBooked:
		return StatusOption{Value: repository.StatusDone, Label: "Mark as done"}
	case repository.StatusSpam:
		return StatusOption{Value: repository.StatusNew, Label: "Not spam: move to New"}
	}
	return StatusOption{}
}

// HistoryItem is one entry in an enquiry's history: when it came, an email about it, or a note.
type HistoryItem struct {
	Kind  string // "received", "email" or "note"
	At    time.Time
	Email repository.EnquiryEmail
	Note  repository.AdminEnquiryNote
}

// HistoryOf is an enquiry's history, oldest first: when it came, then its emails and the office's notes in the order
// they happened.
func HistoryOf(e *repository.AdminEnquiry, emails []repository.EnquiryEmail) []HistoryItem {
	items := []HistoryItem{{Kind: "received", At: e.CreatedAt}}
	for _, m := range emails {
		items = append(items, HistoryItem{Kind: "email", At: m.At, Email: m})
	}
	for _, n := range e.Notes {
		items = append(items, HistoryItem{Kind: "note", At: n.CreatedAt, Note: n})
	}
	rest := items[1:]
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].At.Before(rest[j].At) })
	return items
}

// IsStatusNote reports whether a note is the one the admin writes when the status changes.
func IsStatusNote(body string) bool { return strings.HasPrefix(body, "Status changed from ") }
