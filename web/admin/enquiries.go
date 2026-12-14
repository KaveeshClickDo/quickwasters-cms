package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The enquiry inbox: what the website's forms send, for the office.

func (a *Admin) enquiryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/enquiries", a.enquiriesPage)
	mux.HandleFunc("GET /admin/enquiries/{number}", a.enquiryPage)
	mux.HandleFunc("POST /admin/enquiries/{number}/status", a.setEnquiryStatus)
	mux.HandleFunc("POST /admin/enquiries/{number}/notes", a.addEnquiryNote)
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

// enquiryFilter reads the inbox's filter from its address.
func enquiryFilter(r *http.Request) repository.EnquiryFilter {
	q := r.URL.Query()
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	return repository.EnquiryFilter{
		Status: knownOption(q.Get("status"), views.EnquiryStatuses),
		Kind:   knownOption(q.Get("kind"), views.EnquiryKinds),
		Query:  q.Get("q"),
		Page:   page,
	}
}

func (a *Admin) enquiriesPage(w http.ResponseWriter, r *http.Request) {
	f := enquiryFilter(r)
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
		ListData: views.ListData{Path: r.URL.RequestURI(), Query: f.Query, Count: count, Total: res.Total},
		Status:   f.Status, Kind: f.Kind, Page: f.Page, Pages: pages, Rows: res.Rows,
	}))
}

func (a *Admin) enquiryPage(w http.ResponseWriter, r *http.Request) {
	e, err := a.enquiry(r)
	if errors.Is(err, repository.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		a.page(w, r, "Not found", views.EmptyStateNotFound())
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	a.page(w, r, views.EnquiryTitle(e.Kind, e.Number), views.EnquiryPage(views.EnquiryData{Enquiry: e, Back: inboxBack(r)}))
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
// answers with its status and notes, the change noted.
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
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "show the change", err)
		return
	}
	if changed {
		toast(w, "success", "Moved to "+repository.StatusLabel(status)+".")
	} else {
		toast(w, "info", "It was "+repository.StatusLabel(status)+" already.")
	}
	a.render(w, r, http.StatusOK, templ.Join(views.EnquiryStatus(e), views.EnquiryNoteList(e, true)))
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
	if f.Errors.Any() {
		a.render(w, r, http.StatusUnprocessableEntity, views.EnquiryNotes(e, f))
		return
	}
	if err := a.Store.AdminAddEnquiryNote(r.Context(), e.Number, staffID(r), body); err != nil {
		a.serviceError(w, "add the note", err)
		return
	}
	if e, err = a.enquiry(r); err != nil {
		a.serviceError(w, "show the note", err)
		return
	}
	toast(w, "success", "Note added.")
	a.render(w, r, http.StatusOK, views.EnquiryNotes(e, views.Form{}))
}
