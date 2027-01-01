package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// PriceSender emails a customer a price, or any reply (services.Enquiries).
type PriceSender interface {
	SendPrice(ctx context.Context, p services.PriceEmail) error
	SendReply(ctx context.Context, p services.ReplyEmail) error
}

// The enquiry inbox: what the website's forms send, for the office.

func (a *Admin) enquiryRoutes(t *routeTable) {
	t.handle("GET /admin/enquiries", auth.Inbox, a.enquiriesPage)
	t.handle("GET /admin/enquiries/export", auth.OwnerOnly, a.exportEnquiries)
	t.handle("GET /admin/enquiries/{number}", auth.Inbox, a.enquiryPage)
	t.handle("POST /admin/enquiries/status", auth.Inbox, a.setEnquiriesStatus)
	t.handle("POST /admin/enquiries/{number}/status", auth.Inbox, a.setEnquiryStatus)
	t.handle("POST /admin/enquiries/{number}/notes", auth.Inbox, a.addEnquiryNote)
	t.handle("GET /admin/enquiries/{number}/price", auth.Inbox, a.priceForm)
	t.handle("POST /admin/enquiries/{number}/price", auth.Inbox, a.sendPrice)
	t.handle("GET /admin/enquiries/{number}/reply", auth.Inbox, a.replyForm)
	t.handle("POST /admin/enquiries/{number}/reply", auth.Inbox, a.sendReply)
	a.enquiryFileRoutes(t)
}

// knownOption keeps value only when it's one of the options, so an odd
// address shows everything rather than nothing.
func knownOption(value string, options []views.StatusOption) string {
	for _, o := range options {
		if o.Value == value {
			return value
		}
	}
	return ""
}

// enquiryFilter reads the inbox's filter from its address. A borough is kept
// only when an enquiry has it (boroughs), as a status or form must be known.
func enquiryFilter(r *http.Request, boroughs []string) repository.EnquiryFilter {
	q := r.URL.Query()
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	borough := q.Get("borough")
	if !slices.Contains(boroughs, borough) {
		borough = ""
	}
	return repository.EnquiryFilter{
		Status:  knownOption(q.Get("status"), views.EnquiryStatuses),
		Kind:    knownOption(q.Get("kind"), views.EnquiryKinds),
		Borough: borough,
		Query:   q.Get("q"),
		Page:    page,
	}
}

func (a *Admin) enquiriesPage(w http.ResponseWriter, r *http.Request) {
	boroughs, err := a.Store.AdminEnquiryBoroughs(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f := enquiryFilter(r, boroughs)
	res, err := a.Store.AdminEnquiries(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	count := strconv.Itoa(res.Total) + " enquiries"
	if res.Total == 1 {
		count = "1 enquiry"
	}
	pages := (res.Total + repository.InboxPageSize - 1) / repository.InboxPageSize
	a.page(w, r, "Enquiries", views.EnquiriesPage(views.EnquiriesData{
		ListData:  views.ListData{Path: r.URL.RequestURI(), Query: f.Query, Count: count, Total: res.Total},
		CanExport: auth.FromContext(r.Context()).May(auth.OwnerOnly),
		Status:    f.Status, Kind: f.Kind, Borough: f.Borough, Boroughs: boroughs, Page: f.Page, Pages: pages, Rows: res.Rows,
		ByStatus: res.ByStatus,
	}))
}

func (a *Admin) enquiryPage(w http.ResponseWriter, r *http.Request) {
	e, err := a.enquiry(r)
	if errors.Is(err, repository.ErrNotFound) {
		a.pageStatus(w, r, http.StatusNotFound, "Not found", views.EmptyStateNotFound())
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	emails, err := a.Store.AdminEnquiryEmails(r.Context(), e.Number)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.page(w, r, views.EnquiryTitle(e.Kind, e.Number), views.EnquiryPage(views.EnquiryData{Enquiry: e, Back: inboxBack(r), FilesShown: a.Private != nil,
		CanDelete: auth.FromContext(r.Context()).May(auth.OwnerOnly), Emails: emails}))
}

// enquiry is the enquiry the address names by its number.
func (a *Admin) enquiry(r *http.Request) (*repository.AdminEnquiry, error) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || number <= 0 {
		return nil, repository.ErrNotFound
	}
	return a.Store.AdminEnquiry(r.Context(), number)
}

// inboxBack is the inbox the enquiry was opened from, with its filter and
// page, or the whole inbox.
func inboxBack(r *http.Request) string {
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host && u.Path == "/admin/enquiries" {
		return u.RequestURI()
	}
	return "/admin/enquiries"
}

// staffID is the signed-in staff member's ID, for the notes they write.
func staffID(r *http.Request) string {
	if u := auth.FromContext(r.Context()); u != nil {
		return u.ID
	}
	return ""
}

// readSmallForm reads a form with no files. On a problem it has already
// answered and returns false.
func readSmallForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		toast(w, "error", "The form could not be read. Please try again.")
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

// setEnquiryStatus moves an enquiry to the status of the button pressed, and
// answers with its status and its history, the change noted.
func (a *Admin) setEnquiryStatus(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	status := knownOption(r.PostFormValue("status"), views.EnquiryStatuses)
	if status == "" {
		toast(w, "error", "Choose a status.")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	number, _ := strconv.ParseInt(r.PathValue("number"), 10, 64)
	changed, err := a.Store.AdminSetEnquiryStatus(r.Context(), number, status, staffID(r))
	if err != nil {
		a.serviceError(w, "change the status", err)
		return
	}
	if changed {
		a.record(r, "enquiry.status", "enquiry", strconv.FormatInt(number, 10), "Moved "+enquiryName(number)+" to "+repository.StatusLabel(status))
	}
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "show the change", err)
		return
	}
	emails, err := a.Store.AdminEnquiryEmails(r.Context(), e.Number)
	if err != nil {
		a.serviceError(w, "show the change", err)
		return
	}
	if changed {
		toast(w, "success", "Moved to "+repository.StatusLabel(status)+".")
	} else {
		toast(w, "info", "It was "+repository.StatusLabel(status)+" already.")
	}
	a.render(w, r, http.StatusOK, templ.Join(views.EnquiryStatus(e), views.EnquiryTimeline(e, emails, true)))
}

// setEnquiriesStatus moves the enquiries ticked in the inbox to one status: each change noted on the enquiry with who
// made it, and in the change log, as one at a time is. An enquiry gone meanwhile is left out. It answers with a toast,
// and the inbox draws its list again.
func (a *Admin) setEnquiriesStatus(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	status := knownOption(r.PostFormValue("status"), views.EnquiryStatuses)
	var numbers []int64
	for _, v := range r.PostForm["number"] {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 && !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	if status == "" || len(numbers) == 0 || len(numbers) > repository.InboxPageSize {
		toast(w, "error", "Tick the enquiries, then choose where they go.")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	moved := 0
	for _, n := range numbers {
		changed, err := a.Store.AdminSetEnquiryStatus(r.Context(), n, status, staffID(r))
		if errors.Is(err, repository.ErrNotFound) {
			continue
		} else if err != nil {
			a.serviceError(w, "change the statuses", err)
			return
		}
		if changed {
			moved++
			a.record(r, "enquiry.status", "enquiry", strconv.FormatInt(n, 10), "Moved "+enquiryName(n)+" to "+repository.StatusLabel(status))
		}
	}
	label := repository.StatusLabel(status)
	message := "Moved " + strconv.Itoa(moved) + " enquiries to " + label + "."
	switch {
	case moved == 0:
		message = "They were " + label + " already."
	case moved == 1:
		message = "Moved 1 enquiry to " + label + "."
	}
	trigger(w, map[string]any{"toast": views.Flash{Kind: "success", Message: message}, "refresh": true})
	w.WriteHeader(http.StatusNoContent)
}

// addEnquiryNote adds the signed-in staff member's note to an enquiry and
// answers with its notes.
func (a *Admin) addEnquiryNote(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "add the note", err)
		return
	}
	body := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("body"), "\r\n", "\n"))
	f := views.Form{Values: url.Values{"body": {body}}, Errors: views.FieldErrors{}}
	switch {
	case body == "":
		f.Errors["body"] = "Write the note first."
	case utf8.RuneCountInString(body) > views.MaxNoteLength:
		f.Errors["body"] = "Keep a note to " + strconv.Itoa(views.MaxNoteLength) + " characters."
	}
	emails, err := a.Store.AdminEnquiryEmails(r.Context(), e.Number)
	if err != nil {
		a.serviceError(w, "show the history", err)
		return
	}
	if f.Errors.Any() {
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryHistory(e, emails, f))
		return
	}
	if err := a.Store.AdminAddEnquiryNote(r.Context(), e.Number, staffID(r), body); err != nil {
		a.serviceError(w, "add the note", err)
		return
	}
	a.record(r, "enquiry.note", "enquiry", strconv.FormatInt(e.Number, 10), "Added a note to "+enquiryName(e.Number))
	if e, err = a.enquiry(r); err != nil {
		a.serviceError(w, "show the note", err)
		return
	}
	toast(w, "success", "Note added.")
	a.render(w, r, http.StatusOK, views.EnquiryHistory(e, emails, views.Form{}))
}

// maxPricePence is the largest price the office can send: £100,000.
const maxPricePence = 100_000_00

// poundsRE is a price in pounds: 120, 120.5, 120.50, 1200 or 1,200.
var poundsRE = regexp.MustCompile(`^(\d{1,7}|\d{1,3}(?:,\d{3})+)(?:\.(\d{1,2}))?$`)

// parsePounds reads a price in pounds ("£120", "1,200", "120.50") as pence.
func parsePounds(s string) (int64, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "£"))
	m := poundsRE.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	pounds, err := strconv.ParseInt(strings.ReplaceAll(m[1], ",", ""), 10, 64)
	if err != nil {
		return 0, false
	}
	pence := int64(0)
	if m[2] != "" {
		pence, _ = strconv.ParseInt((m[2] + "0")[:2], 10, 64)
	}
	total := pounds*100 + pence
	return total, total > 0
}

func priceFormFor(e *repository.AdminEnquiry) views.Form {
	return views.Form{Action: views.EnquiryURL(e.Number) + "/price", Method: "post"}
}

// priceEnquiry is the enquiry an "Email price" request is for, when a price
// can be emailed for it. Otherwise it has already answered and returns nil.
func (a *Admin) priceEnquiry(w http.ResponseWriter, r *http.Request) *repository.AdminEnquiry {
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "open this enquiry", err)
		return nil
	}
	if !views.CanPrice(e) {
		toast(w, "error", "A price can't be emailed for this enquiry: it's a data request, or it has no email address.")
		w.WriteHeader(http.StatusConflict)
		return nil
	}
	return e
}

// priceForm opens the "Email price" pop-up, with the reply the office starts from.
func (a *Admin) priceForm(w http.ResponseWriter, r *http.Request) {
	e := a.priceEnquiry(w, r)
	if e == nil {
		return
	}
	f := priceFormFor(e)
	f.Values = url.Values{"message": {services.DefaultPriceMessage}}
	a.render(w, r, http.StatusOK, views.EnquiryPriceModal(e, f))
}

// sendPrice emails the price, then keeps it and notes it. When the email
// can't be sent, nothing changes and the pop-up says so.
func (a *Admin) sendPrice(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	e := a.priceEnquiry(w, r)
	if e == nil {
		return
	}
	trimAll(r.PostForm)
	f := priceFormFor(e)
	f.Values, f.Errors = r.PostForm, views.FieldErrors{}
	pence, ok := parsePounds(f.Value("price"))
	switch {
	case !ok:
		f.Errors["price"] = "Write the price in pounds, such as 120 or 120.50."
	case pence > maxPricePence:
		f.Errors["price"] = "That's more than £100,000. Check the price."
	}
	message := strings.ReplaceAll(f.Value("message"), "\r\n", "\n")
	switch {
	case message == "":
		f.Errors["message"] = "Write the message."
	case utf8.RuneCountInString(message) > views.MaxPriceMessageLength:
		f.Errors["message"] = "Keep the message to " + strconv.Itoa(views.MaxPriceMessageLength) + " characters."
	}
	if f.Errors.Any() {
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryPriceForm(e, f))
		return
	}
	if a.Prices == nil {
		f.Error = "Emails aren't set up on this server, so the price wasn't sent."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryPriceForm(e, f))
		return
	}
	if err := a.Prices.SendPrice(r.Context(), services.PriceEmail{Number: e.Number, Name: e.Name, Email: e.Email, Pence: pence, Message: message, SentBy: staffID(r)}); err != nil {
		if a.Log != nil {
			a.Log.Error("admin: price email", "enquiry", e.Number, "err", err)
		}
		f.Error = "The email couldn't be sent, so nothing has changed. Please try again."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryPriceForm(e, f))
		return
	}
	price := services.Pounds(pence)
	summary := "Emailed a price of " + price + " for " + enquiryName(e.Number)
	if _, err := a.Store.AdminRecordPrice(r.Context(), e.Number, int32(pence), staffID(r), "Emailed a price of "+price+" to "+e.Email+"."); err != nil {
		// The customer has the email: close the pop-up, so it isn't sent twice.
		if a.Log != nil {
			a.Log.Error("admin: price emailed but not kept", "enquiry", e.Number, "err", err)
		}
		a.record(r, "enquiry.price", "enquiry", strconv.FormatInt(e.Number, 10), summary+", but it couldn't be kept with the enquiry")
		a.flash(w, "error", "The price of "+price+" was emailed, but it couldn't be kept here. Add a note with the price.")
		a.redirect(w, r, views.EnquiryURL(e.Number))
		return
	}
	a.record(r, "enquiry.price", "enquiry", strconv.FormatInt(e.Number, 10), summary)
	a.flash(w, "success", "Price of "+price+" emailed to "+e.Email+".")
	a.redirect(w, r, views.EnquiryURL(e.Number))
}

func replyFormFor(e *repository.AdminEnquiry) views.Form {
	return views.Form{Action: views.EnquiryURL(e.Number) + "/reply", Method: "post"}
}

// replyEnquiry is the enquiry a "Reply" request is for, when it has an email
// address. Otherwise it has already answered and returns nil.
func (a *Admin) replyEnquiry(w http.ResponseWriter, r *http.Request) *repository.AdminEnquiry {
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "open this enquiry", err)
		return nil
	}
	if !views.CanReply(e) {
		toast(w, "error", "This enquiry has no email address to reply to.")
		w.WriteHeader(http.StatusConflict)
		return nil
	}
	return e
}

// replyForm opens the "Reply" pop-up.
func (a *Admin) replyForm(w http.ResponseWriter, r *http.Request) {
	e := a.replyEnquiry(w, r)
	if e == nil {
		return
	}
	f := replyFormFor(e)
	f.Values = url.Values{"subject": {services.ReplySubject(e.Number)}}
	a.render(w, r, http.StatusOK, views.EnquiryReplyModal(e, f))
}

// sendReply emails the office's message to the customer from the site's
// address, with replies going to the office. The email is kept with the
// enquiry's emails, so there's no note.
func (a *Admin) sendReply(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	e := a.replyEnquiry(w, r)
	if e == nil {
		return
	}
	trimAll(r.PostForm)
	f := replyFormFor(e)
	f.Values, f.Errors = r.PostForm, views.FieldErrors{}
	subject := strings.Join(strings.Fields(f.Value("subject")), " ")
	switch {
	case subject == "":
		f.Errors["subject"] = "Write the subject."
	case utf8.RuneCountInString(subject) > views.MaxReplySubjectLength:
		f.Errors["subject"] = "Keep the subject to " + strconv.Itoa(views.MaxReplySubjectLength) + " characters."
	}
	message := strings.ReplaceAll(f.Value("message"), "\r\n", "\n")
	switch {
	case message == "":
		f.Errors["message"] = "Write the message."
	case utf8.RuneCountInString(message) > views.MaxPriceMessageLength:
		f.Errors["message"] = "Keep the message to " + strconv.Itoa(views.MaxPriceMessageLength) + " characters."
	}
	if f.Errors.Any() {
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryReplyForm(e, f))
		return
	}
	if a.Prices == nil {
		f.Error = "Emails aren't set up on this server, so the email wasn't sent."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryReplyForm(e, f))
		return
	}
	if err := a.Prices.SendReply(r.Context(), services.ReplyEmail{Number: e.Number, Name: e.Name, Email: e.Email, Subject: subject, Message: message, SentBy: staffID(r)}); err != nil {
		if a.Log != nil {
			a.Log.Error("admin: reply email", "enquiry", e.Number, "err", err)
		}
		f.Error = "The email couldn't be sent. Please try again."
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryReplyForm(e, f))
		return
	}
	a.record(r, "enquiry.reply", "enquiry", strconv.FormatInt(e.Number, 10), "Emailed the customer of "+enquiryName(e.Number))
	a.flash(w, "success", "Email sent to "+e.Email+".")
	a.redirect(w, r, views.EnquiryURL(e.Number))
}
