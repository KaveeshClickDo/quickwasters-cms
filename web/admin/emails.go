package admin

import (
	"net/http"
	"strconv"
	"strings"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The sending log, for the office: every email kept about an enquiry, newest first, and what became of it. A form's
// email that couldn't be sent is tried again for about a day (services.Outbox), and Try again brings its next try
// forward, on the enquiry's page or here.
func (a *Admin) emailRoutes(t *routeTable) {
	t.handle("GET /admin/emails", auth.Inbox, a.emailsPage)
	t.handle("POST /admin/enquiries/{number}/emails/{id}/retry", auth.Inbox, a.retryEmail)
}

// emailsPage lists the emails newest first, every one or one status's and kind's.
func (a *Admin) emailsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := repository.EmailFilter{Status: knownOption(q.Get("status"), views.EmailStatuses), Kind: knownOption(q.Get("kind"), views.EmailKinds), Query: q.Get("q")}
	var err error
	if f.Page, err = strconv.Atoi(q.Get("page")); err != nil || f.Page < 1 {
		f.Page = 1
	}
	res, err := a.Store.AdminEmails(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	count := strconv.Itoa(res.Total) + " emails"
	if res.Total == 1 {
		count = "1 email"
	}
	a.page(w, r, "Sent emails", views.EmailsPage(views.EmailsData{
		ListData: views.ListData{Path: r.URL.RequestURI(), Query: f.Query, Count: count, Total: res.Total},
		Status:   f.Status, Kind: f.Kind,
		Page: f.Page, Pages: (res.Total + repository.EmailPageSize - 1) / repository.EmailPageSize, Rows: res.Rows,
	}))
}

// retryEmail has a form's email that wasn't sent tried again at the sender's next round. From the enquiry's page it
// answers with the enquiry's emails; from the sending log it goes back there.
func (a *Admin) retryEmail(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	number, _ := strconv.ParseInt(r.PathValue("number"), 10, 64)
	kind, err := a.Store.AdminRetryEmail(r.Context(), number, r.PathValue("id"))
	if err != nil {
		a.serviceError(w, "try the email again", err)
		return
	}
	a.record(r, "enquiry.email_retry", "enquiry", strconv.FormatInt(number, 10),
		"Had "+views.RetriedEmailName(kind)+" of "+enquiryName(number)+" tried again")
	const done = "It will be tried again within a minute."
	if r.PostFormValue("from") == "log" {
		back := r.PostFormValue("back")
		if !strings.HasPrefix(back, "/admin/emails") {
			back = "/admin/emails"
		}
		a.flash(w, "success", done)
		a.redirect(w, r, back)
		return
	}
	e, err := a.Store.AdminEnquiry(r.Context(), number)
	if err != nil {
		a.serviceError(w, "show the history", err)
		return
	}
	emails, err := a.Store.AdminEnquiryEmails(r.Context(), number)
	if err != nil {
		a.serviceError(w, "show the emails", err)
		return
	}
	toast(w, "success", done)
	a.render(w, r, http.StatusOK, views.EnquiryTimeline(e, emails, false))
}
