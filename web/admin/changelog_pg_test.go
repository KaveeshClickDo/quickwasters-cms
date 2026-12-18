//go:build pg

package admin

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"quickwasters-cms/repository"
)

// Every change in the admin is in the change log once it has happened, by whoever made it and from where, and an
// enquiry is named only by its number. The owner's page lists it newest first, by person and by kind.
func TestChangeLog(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// The changes this test's member of staff made, oldest first.
	changes := func() []repository.AuditRow {
		t.Helper()
		page, err := e.store.AdminAuditLog(ctx, repository.AuditFilter{UserID: e.admin.ID})
		if err != nil {
			t.Fatal(err)
		}
		rows := page.Rows
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
		return rows
	}

	// The blog.
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Furniture"}}), 204)
	cat := e.category("Furniture").ID
	expect(t, "refused", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Gardens"}, "slug": {"Not A Slug"}}), 422)
	expect(t, "rename", e.do("PATCH", "/admin/blog-categories/"+cat, url.Values{"name": {"Sofas"}, "slug": {"sofas"}}), 204)
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Old sofas"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}})
	expect(t, "post", w, 204)
	post := regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	expect(t, "details", e.do("POST", "/admin/blogs/"+post+"/details", url.Values{"title": {"Older sofas"}, "slug": {"old-sofas"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}}), 200)
	expect(t, "seo", e.do("POST", "/admin/blogs/"+post+"/seo", url.Values{"seo_title": {"Old sofas - Quickwasters"}}), 200)
	expect(t, "image", e.upload("/admin/blogs/"+post+"/image", map[string]string{"alt": "A sofa"}, "image"), 200)
	expect(t, "delete post", e.do("DELETE", "/admin/blogs/"+post, nil), 204)
	expect(t, "delete category", e.do("DELETE", "/admin/blog-categories/"+cat, nil), 204)

	// The enquiries: a status, the same status again (no change), a note, a price, an export and a delete.
	quote, contact, _ := e.threeEnquiries()
	q, c := strconv.FormatInt(quote, 10), strconv.FormatInt(contact, 10)
	page := "/admin/enquiries/" + q
	expect(t, "status", e.do("POST", page+"/status", url.Values{"status": {"booked"}}), 200)
	expect(t, "same status", e.do("POST", page+"/status", url.Values{"status": {"booked"}}), 200, "It was Booked already.")
	expect(t, "note", e.do("POST", page+"/notes", url.Values{"body": {"Jane says ring first"}}), 200)
	expect(t, "price", e.do("POST", page+"/price", url.Values{"price": {"245"}, "message": {"Thanks, Jane."}}), 204)
	expect(t, "export", e.get("/admin/enquiries/export?status=booked&q=jane"), 200, "Jane Smith")
	expect(t, "delete enquiry", e.do("DELETE", "/admin/enquiries/"+c, nil), 204)

	want := []struct{ action, subject, summary string }{
		{"category.create", cat, "Created the blog category “Furniture”"},
		{"category.update", cat, "Saved the blog category “Sofas”"},
		{"post.create", post, "Created the post “Old sofas”"},
		{"post.update", post, "Saved the post “Older sofas”, renamed from “Old sofas”"},
		{"post.seo", post, "Saved the SEO fields of “Older sofas”"},
		{"post.image", post, "Changed the cover image of “Older sofas”"},
		{"post.delete", post, "Deleted the post “Older sofas”"},
		{"category.delete", cat, "Deleted the blog category “Sofas”"},
		{"enquiry.status", q, "Moved enquiry " + q + " to Booked"},
		{"enquiry.note", q, "Added a note to enquiry " + q},
		{"enquiry.price", q, "Emailed a price of £245 for enquiry " + q},
		{"enquiry.export", "", "Exported 1 enquiry to a CSV file (status Booked, a search)"},
		{"enquiry.delete", c, "Deleted enquiry " + c + " (Contact message)"},
	}
	got := changes()
	if len(got) != len(want) {
		var lines []string
		for _, r := range got {
			lines = append(lines, r.Action+": "+r.Summary)
		}
		t.Fatalf("%d changes, want %d:\n%s", len(got), len(want), strings.Join(lines, "\n"))
	}
	for i, w := range want {
		r := got[i]
		if r.Action != w.action || r.SubjectID != w.subject || r.Summary != w.summary || r.UserName != "Ada" || r.IP != "192.0.2.1" {
			t.Errorf("change %d: %s %q %q by %q from %q; want %s %q %q", i, r.Action, r.SubjectID, r.Summary, r.UserName, r.IP, w.action, w.subject, w.summary)
		}
	}

	// The owner's page, with the filter by person; nothing of the customers' but their enquiries' numbers.
	mine := "/admin/change-log?who=" + e.admin.ID
	body := e.get(mine).Body.String()
	expect(t, "the log", e.get(mine), 200, "Change log", "13 changes", "Deleted enquiry "+c+" (Contact message)",
		`href="/admin/enquiries/`+q+`">Moved enquiry `+q+` to Booked</a>`, `href="/admin/blogs/`+post+`">Created the post “Old sofas”</a>`,
		`<option value="`+e.admin.ID+`" selected>Ada</option>`, "192.0.2.1")
	for _, private := range []string{"Jane", "jane@example.com", "Bob", "ring first", "Thanks,"} {
		if strings.Contains(body, private) {
			t.Errorf("the log shows %q", private)
		}
	}
	if strings.Contains(body, `href="/admin/blogs/`+post+`">Deleted`) || strings.Contains(body, `href="/admin/enquiries/`+c+`"`) {
		t.Error("a deleted post or enquiry is linked")
	}
	expect(t, "one kind", e.get(mine+"&kind=enquiry"), 200, "5 changes", `<option value="enquiry" selected>Enquiries</option>`)
	if body := e.get(mine + "&kind=post").Body.String(); strings.Contains(body, "enquiry "+q) || !strings.Contains(body, "5 changes") {
		t.Error("the kind filter")
	}
	if w := e.get("/admin/change-log?kind=nope&who=nobody"); w.Code != 200 || strings.Contains(w.Body.String(), " selected>") || !strings.Contains(w.Body.String(), "Signed") && !strings.Contains(w.Body.String(), "Moved enquiry "+q) {
		t.Errorf("an unknown kind and person should show everything: %d", w.Code)
	}
	expect(t, "past the end", e.get(mine+"&page=9"), 200, "No matches")

	// A page holds 50 changes; the pager keeps the filter.
	for i := range 40 {
		if err := e.store.AdminRecordAudit(ctx, repository.AuditEntry{UserID: e.admin.ID, Action: "post.update", Summary: "Saved " + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, "page 1", e.get(mine), 200, "53 changes", "Page 1 of 2", `href="/admin/change-log?page=2&amp;who=`+e.admin.ID+`"`)
	expect(t, "page 2", e.get(mine+"&page=2"), 200, "Page 2 of 2", "Created the blog category “Furniture”", `href="/admin/change-log?who=`+e.admin.ID+`"`)
}
