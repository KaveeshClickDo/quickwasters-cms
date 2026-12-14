package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The enquiry inbox: what the website's forms send, for the office.

func (a *Admin) enquiryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/enquiries", a.enquiriesPage)
	mux.HandleFunc("GET /admin/enquiries/{number}", a.enquiryPage)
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
