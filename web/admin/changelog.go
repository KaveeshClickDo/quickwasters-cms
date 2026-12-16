package admin

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The change log: who changed what in the admin, for the owner. Each change is recorded once it has happened, with
// who was signed in and the address they came from. An enquiry is named by its number, never by the customer's
// details.

func (a *Admin) changeLogRoutes(t *routeTable) {
	t.handle("GET /admin/change-log", auth.OwnerOnly, a.changeLogPage)
}

// record adds a change by the signed-in person to the log.
func (a *Admin) record(r *http.Request, action, subjectType, subjectID, summary string) {
	var userID string
	if u := auth.FromContext(r.Context()); u != nil {
		userID = u.ID
	}
	a.recordAs(r, repository.AuditEntry{UserID: userID, Action: action, SubjectType: subjectType, SubjectID: subjectID, Summary: summary})
}

// recordAs adds a change to the log, from the request's address. The change has happened, so a failure is only
// logged, and the request ending early doesn't stop it.
func (a *Admin) recordAs(r *http.Request, e repository.AuditEntry) {
	if a.Store == nil {
		return
	}
	e.IP = a.clientIP(r)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	if err := a.Store.AdminRecordAudit(ctx, e); err != nil {
		a.log(slog.LevelError, "admin: change not recorded", "action", e.Action, "subject", e.SubjectID, "err", err)
	}
}

// clientIP is the address a request came from, as the server's trusted proxies give it.
func (a *Admin) clientIP(r *http.Request) string {
	if a.ClientIP != nil {
		return a.ClientIP(r)
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// quoted is a title or name in quotes, as the log writes them.
func quoted(s string) string { return "\u201c" + s + "\u201d" }

// enquiryName is how the log names an enquiry: by its number only.
func enquiryName(number int64) string { return "enquiry " + strconv.FormatInt(number, 10) }

// changeLogPage lists the changes newest first, one person's or everyone's, of one kind or every kind.
func (a *Admin) changeLogPage(w http.ResponseWriter, r *http.Request) {
	staff, err := a.Store.AdminStaff(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	f := repository.AuditFilter{Kind: knownOption(q.Get("kind"), views.ChangeKinds)}
	if who := q.Get("who"); slices.ContainsFunc(staff, func(s repository.StaffMember) bool { return s.ID == who }) {
		f.UserID = who
	}
	if f.Page, err = strconv.Atoi(q.Get("page")); err != nil || f.Page < 1 {
		f.Page = 1
	}
	res, err := a.Store.AdminAuditLog(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	count := strconv.Itoa(res.Total) + " changes"
	if res.Total == 1 {
		count = "1 change"
	}
	a.page(w, r, "Change log", views.ChangeLogPage(views.ChangeLogData{
		ListData: views.ListData{Path: r.URL.RequestURI(), Count: count, Total: res.Total},
		Who:      f.UserID, Kind: f.Kind, People: views.PeopleOptions(staff),
		Page: f.Page, Pages: (res.Total + repository.AuditPageSize - 1) / repository.AuditPageSize, Rows: res.Rows,
	}))
}
