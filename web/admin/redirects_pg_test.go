//go:build pg

package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"quickwasters-cms/repository"
)

// The owner's redirects screen: the rules listed with their hits; a new rule kept, the site's own address made a
// path, and written in the change log; a rule refused where it wouldn't be one hop to somewhere, or would never be
// used; a 410 without a target; a change keeping the hits; and a rule deleted.
func TestRedirectsScreen(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.exec("delete from redirects")
	logged := func(summary string) bool {
		var n int
		if err := e.tx.QueryRow(ctx, "select count(*) from audit_log where action like 'redirect.%' and summary = $1", summary).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	rule := func(from string) repository.AdminRedirect {
		t.Helper()
		p, err := e.store.AdminRedirects(ctx, repository.RedirectFilter{Q: from})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range p.Rows {
			if m.From == from {
				return m
			}
		}
		t.Fatalf("no rule from %s", from)
		return repository.AdminRedirect{}
	}
	form := func(from, to, status string) url.Values {
		return url.Values{"from": {from}, "to": {to}, "status": {status}, "enabled": {"false", "true"}}
	}
	expect(t, "none yet", e.get("/admin/redirects"), 200, "<h1", "Redirects", "No rules yet", `hx-get="/admin/redirects/new"`)

	v := form("/Old_Page.php", "https://www.quickwasters.co.uk/new-page/", "301")
	v.Set("note", "from the old site")
	expect(t, "new", e.do("POST", "/admin/redirects", v), 204, "Redirect created")
	if m := rule("/Old_Page.php"); m.To != "/new-page/" || m.Status != 301 || !m.Enabled || m.Note != "from the old site" {
		t.Errorf("kept %+v", m)
	}
	if !logged("Added the redirect from /Old_Page.php to /new-page/") {
		t.Error("not in the change log")
	}

	expect(t, "a category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Garden Waste"}}), 204)
	for _, c := range []struct {
		what  string
		v     url.Values
		words string
	}{
		{"no slash", form("old-page", "/new-page/", "301"), "Start with a slash"},
		{"the site's own", form("/admin/old", "/new-page/", "301"), "The site answers this address itself."},
		{"a page there", form("/house-clearance/", "/new-page/", "301"), "lives at this address"},
		{"a category there", form("/category/garden-waste/", "/new-page/", "301"), "lives at this address"},
		{"the same start in another case", form("/old_page.PHP", "/elsewhere/", "301"), "Another rule starts here already: /Old_Page.php."},
		{"a start another rule leads to", form("/new-page/", "/elsewhere/", "301"), "Another rule leads here"},
		{"a target where a rule starts", form("/older/", "/OLD_PAGE.php", "301"), "Another rule starts at this address"},
		{"to itself", form("/a/", "/A/", "301"), "It can&#39;t lead to itself."},
		{"nowhere to go", form("/b/", "", "301"), "Write where it goes"},
		{"another site without https", form("/c/", "www.example.com/x", "301"), "starts with a slash; one on another site with https://"},
		{"an answer the screen doesn't give", form("/d/", "/new-page/", "307"), ""},
	} {
		expect(t, c.what, e.do("POST", "/admin/redirects", c.v), 422, c.words)
	}

	expect(t, "a 410", e.do("POST", "/admin/redirects", form("/gone/", "/x/", "410")), 204)
	if m := rule("/gone/"); m.To != "" || m.Status != 410 {
		t.Errorf("a 410 kept %+v", m)
	}
	old := rule("/Old_Page.php")
	e.exec("update redirects set hits = 5, last_hit_at = now() where id = $1", old.ID)
	expect(t, "the edit form", e.do("GET", "/admin/redirects/"+old.ID+"/edit", nil), 200, "/Old_Page.php", "from the old site")
	expect(t, "changed", e.do("PATCH", "/admin/redirects/"+old.ID, form("/Old_Page.php", "/newer-page/", "301")), 204, "Redirect updated")
	if m := rule("/Old_Page.php"); m.To != "/newer-page/" || m.Hits != 5 || m.Note != "" {
		t.Errorf("changed %+v", m)
	}
	list := e.get("/admin/redirects").Body.String()
	for _, w := range []string{"/Old_Page.php", "/newer-page/", "Gone (410)", "2 rules", "Never"} {
		if !strings.Contains(list, w) {
			t.Errorf("the list lacks %q", w)
		}
	}
	expect(t, "searched", e.get("/admin/redirects?q=newer"), 200, "1 rule")
	expect(t, "gone ones", e.get("/admin/redirects?state=gone"), 200, "1 rule", "/gone/")

	gone := rule("/gone/")
	expect(t, "the question", e.do("GET", "/admin/redirects/"+gone.ID+"/delete", nil), 200, "Delete the redirect from /gone/?")
	expect(t, "deleted", e.do("DELETE", "/admin/redirects/"+gone.ID, nil), 204, "Redirect deleted")
	if !logged("Deleted the redirect from /gone/ (gone)") {
		t.Error("the deletion isn't in the change log")
	}
}
