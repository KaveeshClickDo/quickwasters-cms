package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quickwasters-cms/auth"
	"quickwasters-cms/web/admin/views"
)

// The guard and the role checks run before any store call, so a nil store is enough here.
func TestSignedOutAndRefused(t *testing.T) {
	h := (&Admin{}).Handler()
	crew := &auth.User{ID: "u1", Role: auth.RoleCrew}
	writer := &auth.User{ID: "u2", Role: auth.RoleWriter}
	office := &auth.User{ID: "u3", Role: auth.RoleOffice}
	for _, tc := range []struct {
		name   string
		user   *auth.User
		htmx   bool
		method string
		path   string
		code   int
		loc    string
	}{
		{"signed out", nil, false, "GET", "/admin/blogs?tab=x", http.StatusSeeOther, "/admin/login?next=%2Fadmin%2Fblogs%3Ftab%3Dx"},
		{"signed out post", nil, false, "POST", "/admin/blogs", http.StatusSeeOther, "/admin/login"},
		{"signed out inbox", nil, false, "GET", "/admin/enquiries?status=new", http.StatusSeeOther, "/admin/login?next=%2Fadmin%2Fenquiries%3Fstatus%3Dnew"},
		{"signed out enquiry", nil, false, "GET", "/admin/enquiries/12", http.StatusSeeOther, "/admin/login?next=%2Fadmin%2Fenquiries%2F12"},
		{"signed out photo", nil, false, "GET", "/admin/enquiries/12/files/a1/preview", http.StatusSeeOther, "/admin/login?next=%2Fadmin%2Fenquiries%2F12%2Ffiles%2Fa1%2Fpreview"},
		{"signed out, htmx delete", nil, true, "DELETE", "/admin/blogs/x", http.StatusNoContent, ""},
		{"a role the admin doesn't know", &auth.User{ID: "u9", Role: "admin"}, false, "GET", "/admin", http.StatusSeeOther, "/admin/login"},
		{"crew, a customer's photo", crew, false, "GET", "/admin/enquiries/12/files/a1", http.StatusForbidden, ""},
		{"crew, the blog", crew, false, "GET", "/admin/blogs", http.StatusForbidden, ""},
		{"crew, htmx delete", crew, true, "DELETE", "/admin/blogs/x", http.StatusForbidden, ""},
		{"writer, the inbox", writer, false, "GET", "/admin/enquiries", http.StatusForbidden, ""},
		{"writer, a photo preview", writer, false, "GET", "/admin/enquiries/12/files/a1/preview", http.StatusForbidden, ""},
		{"office, the blog", office, false, "GET", "/admin/blogs", http.StatusForbidden, ""},
		{"office, a new category", office, false, "POST", "/admin/blog-categories", http.StatusForbidden, ""},
		{"office, the export", office, false, "GET", "/admin/enquiries/export?status=new", http.StatusForbidden, ""},
		{"office, deleting an enquiry", office, true, "DELETE", "/admin/enquiries/12", http.StatusForbidden, ""},
		{"office, the delete dialog", office, true, "GET", "/admin/enquiries/12/delete", http.StatusForbidden, ""},
		{"office, the change log", office, false, "GET", "/admin/change-log", http.StatusForbidden, ""},
		{"writer, the change log", writer, false, "GET", "/admin/change-log?who=u1", http.StatusForbidden, ""},
		{"office, the staff screen", office, false, "GET", "/admin/staff", http.StatusForbidden, ""},
		{"writer, an invite", writer, true, "POST", "/admin/staff", http.StatusForbidden, ""},
		{"crew, disabling someone", crew, true, "POST", "/admin/staff/u2/disable", http.StatusForbidden, ""},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.user != nil {
			r = r.WithContext(auth.WithUser(r.Context(), tc.user))
		}
		if tc.htmx {
			r.Header.Set("HX-Request", "true")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || (tc.loc != "" && w.Header().Get("Location") != tc.loc) {
			t.Errorf("%s: %d → %q", tc.name, w.Code, w.Header().Get("Location"))
		}
		if tc.user == nil && tc.htmx && w.Header().Get("HX-Redirect") != "/admin/login" {
			t.Errorf("%s: HX-Redirect %q", tc.name, w.Header().Get("HX-Redirect"))
		}
		if tc.code == http.StatusForbidden && tc.method == "GET" && !tc.htmx {
			// A page saying so, in the shell with the links the role may use.
			body := w.Body.String()
			if !strings.Contains(body, "You can&#39;t open this page") || strings.Contains(body, `href="/admin/enquiries"`) != tc.user.May(auth.Inbox) {
				t.Errorf("%s: the no-access page", tc.name)
			}
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: cache-control %q", tc.name, w.Header().Get("Cache-Control"))
		}
	}
	// Until the second step, a session opens only that step, with the page asked for kept for after it.
	for _, tc := range []struct{ method, path, loc string }{
		{"GET", "/admin/blogs?tab=x", "/admin/two-step?next=%2Fadmin%2Fblogs%3Ftab%3Dx"},
		{"GET", "/admin", "/admin/two-step"},
		{"POST", "/admin/staff", "/admin/two-step"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r = r.WithContext(auth.WithSession(r.Context(), &auth.Session{User: auth.User{ID: "u2", Role: auth.RoleOwner}}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != tc.loc {
			t.Errorf("%s %s before the second step: %d %q", tc.method, tc.path, w.Code, w.Header().Get("Location"))
		}
	}
	// An emailed link's page with no link behind it says the link has ended, signed in or not.
	for _, u := range []*auth.User{nil, office} {
		r := httptest.NewRequest("GET", "/admin/invite", nil)
		if u != nil {
			r = r.WithContext(auth.WithUser(r.Context(), u))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "This link has ended") || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("an invite page without its link: %d", w.Code)
		}
	}
	// Static files are public (no secrets) and long-cached.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/admin/static/admin.css", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("static: %d %v", w.Code, w.Header())
	}
}

// Every admin address names the roles that may use it. A new address fails here until it's in this table, so who
// may use it is decided, not left to chance.
func TestEveryAddressNamesItsRoles(t *testing.T) {
	a := &Admin{}
	a.Handler()
	want := map[string]auth.Access{
		"GET /admin":                      auth.AnyStaff,
		"GET /admin/{$}":                  auth.AnyStaff,
		"POST /admin/preferences/sidebar": auth.AnyStaff,
		"/admin/":                         auth.AnyStaff,

		// Everyone's own account.
		"GET /admin/account":                  auth.AnyStaff,
		"POST /admin/account/name":            auth.AnyStaff,
		"POST /admin/account/password":        auth.AnyStaff,
		"POST /admin/account/sign-out-others": auth.AnyStaff,
		"POST /admin/account/recovery-codes":  auth.AnyStaff,

		"GET /admin/blogs":                 auth.Blog,
		"GET /admin/blogs/new":             auth.Blog,
		"POST /admin/blogs":                auth.Blog,
		"GET /admin/blogs/{id}":            auth.Blog,
		"POST /admin/blogs/{id}/details":   auth.Blog,
		"POST /admin/blogs/{id}/image":     auth.Blog,
		"POST /admin/blogs/{id}/pictures":  auth.Blog,
		"POST /admin/blogs/{id}/seo":       auth.Blog,
		"GET /admin/blogs/{id}/publish":    auth.Blog,
		"POST /admin/blogs/{id}/publish":   auth.Blog,
		"GET /admin/blogs/{id}/unpublish":  auth.Blog,
		"POST /admin/blogs/{id}/unpublish": auth.Blog,
		"GET /admin/blogs/{id}/preview":    auth.Blog,
		"GET /admin/blogs/{id}/delete":     auth.Blog,
		"DELETE /admin/blogs/{id}":         auth.Blog,

		"GET /admin/blog-categories":             auth.Blog,
		"GET /admin/blog-categories/new":         auth.Blog,
		"POST /admin/blog-categories":            auth.Blog,
		"GET /admin/blog-categories/{id}/edit":   auth.Blog,
		"PATCH /admin/blog-categories/{id}":      auth.Blog,
		"GET /admin/blog-categories/{id}/delete": auth.Blog,
		"DELETE /admin/blog-categories/{id}":     auth.Blog,

		"GET /admin/redirects":             auth.OwnerOnly,
		"GET /admin/redirects/new":         auth.OwnerOnly,
		"POST /admin/redirects":            auth.OwnerOnly,
		"GET /admin/redirects/{id}/edit":   auth.OwnerOnly,
		"PATCH /admin/redirects/{id}":      auth.OwnerOnly,
		"GET /admin/redirects/{id}/delete": auth.OwnerOnly,
		"DELETE /admin/redirects/{id}":     auth.OwnerOnly,

		// The gallery: the crew upload; the office and the owner check and publish.
		"GET /admin/gallery":               auth.Gallery,
		"GET /admin/gallery/new":           auth.Gallery,
		"POST /admin/gallery":              auth.Gallery,
		"GET /admin/gallery/{id}":          auth.Gallery,
		"POST /admin/gallery/{id}":         auth.Gallery,
		"GET /admin/gallery/{id}/delete":   auth.Gallery,
		"DELETE /admin/gallery/{id}":       auth.Gallery,
		"POST /admin/gallery/{id}/publish": auth.GalleryCheck,

		"GET /admin/enquiries":                             auth.Inbox,
		"GET /admin/emails":                                auth.Inbox,
		"GET /admin/availability":                          auth.Inbox,
		"POST /admin/availability":                         auth.Inbox,
		"POST /admin/availability/remove":                  auth.Inbox,
		"GET /admin/settings":                              auth.OwnerOnly,
		"POST /admin/settings/office-emails":               auth.OwnerOnly,
		"POST /admin/settings/test-email":                  auth.OwnerOnly,
		"POST /admin/settings/ai":                          auth.OwnerOnly,
		"POST /admin/enquiries/{number}/emails/{id}/retry": auth.Inbox,
		"GET /admin/enquiries/{number}":                    auth.Inbox,
		"POST /admin/enquiries/status":                     auth.Inbox,
		"POST /admin/enquiries/{number}/status":            auth.Inbox,
		"POST /admin/enquiries/{number}/notes":             auth.Inbox,
		"GET /admin/enquiries/{number}/price":              auth.Inbox,
		"POST /admin/enquiries/{number}/price":             auth.Inbox,
		"GET /admin/enquiries/{number}/reply":              auth.Inbox,
		"POST /admin/enquiries/{number}/reply":             auth.Inbox,
		"GET /admin/enquiries/{number}/files/{id}":         auth.Inbox,
		"GET /admin/enquiries/{number}/files/{id}/preview": auth.Inbox,

		// Customers' details in bulk, or gone for good: the owner's.
		"GET /admin/enquiries/export":          auth.OwnerOnly,
		"GET /admin/enquiries/{number}/delete": auth.OwnerOnly,
		"DELETE /admin/enquiries/{number}":     auth.OwnerOnly,

		// Who can sign in, and who did what: the owner's.
		"GET /admin/staff":                auth.OwnerOnly,
		"GET /admin/staff/new":            auth.OwnerOnly,
		"POST /admin/staff":               auth.OwnerOnly,
		"GET /admin/staff/{id}/edit":      auth.OwnerOnly,
		"PATCH /admin/staff/{id}":         auth.OwnerOnly,
		"POST /admin/staff/{id}/invite":   auth.OwnerOnly,
		"GET /admin/staff/{id}/disable":   auth.OwnerOnly,
		"POST /admin/staff/{id}/disable":  auth.OwnerOnly,
		"POST /admin/staff/{id}/enable":   auth.OwnerOnly,
		"POST /admin/staff/{id}/unlock":   auth.OwnerOnly,
		"GET /admin/staff/{id}/two-step":  auth.OwnerOnly,
		"POST /admin/staff/{id}/two-step": auth.OwnerOnly,
		"GET /admin/change-log":           auth.OwnerOnly,
	}
	for p, got := range a.routeAccess {
		w, ok := want[p]
		if !ok {
			t.Errorf("%s: not in this test's table; add it with the roles that may use it", p)
		} else if strings.Join(got, ",") != strings.Join(w, ",") {
			t.Errorf("%s: open to %v, want %v", p, got, w)
		}
	}
	for p := range want {
		if _, ok := a.routeAccess[p]; !ok {
			t.Errorf("%s: no longer registered", p)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("an address with no roles was registered")
		}
	}()
	(&routeTable{a: a, mux: http.NewServeMux(), access: map[string]auth.Access{}}).handle("GET /admin/x", nil, func(http.ResponseWriter, *http.Request) {})
}

// The sidebar shows each role the links it may use, in the order they're used most, and hides a group with none. Your
// account and the website are in the sidebar's foot, the blog's categories on the posts page.
func TestNavFollowsTheRole(t *testing.T) {
	labels := func(u *auth.User) string {
		var l []string
		for _, g := range views.NavFor(u) {
			for _, it := range g.Items {
				if g.Label == "" {
					l = append(l, it.Label)
				} else {
					l = append(l, g.Label+"/"+it.Label)
				}
			}
		}
		return strings.Join(l, ", ")
	}
	for role, want := range map[string]string{
		auth.RoleOwner:  "Dashboard, Office/Enquiries, Office/Availability bar, Office/Sent emails, Website/Blog posts, Website/Gallery, Admin/Staff accounts, Admin/Redirects, Admin/Change log, Admin/Settings",
		auth.RoleOffice: "Dashboard, Office/Enquiries, Office/Availability bar, Office/Sent emails, Website/Gallery",
		auth.RoleWriter: "Dashboard, Website/Blog posts",
		auth.RoleCrew:   "Dashboard, Website/Gallery",
	} {
		if got := labels(&auth.User{Role: role}); got != want {
			t.Errorf("%s: %s", role, got)
		}
	}
	if got := labels(nil); got != "" {
		t.Errorf("signed out: %s", got)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Sofa & Bed – 2 Items!":  "sofa-bed-2-items",
		"  Café Clearance ":      "cafe-clearance",
		"---":                    "",
		"Do you take old paint?": "do-you-take-old-paint",
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
	if !validSlug("a-b-1") || validSlug("A-b") || validSlug("a--b") || validSlug("-a") {
		t.Error("validSlug")
	}
}

func TestRichTextEmpty(t *testing.T) {
	for html, want := range map[string]bool{"": true, "<p><br></p>": true, "<p>&nbsp;</p>": true, "<p>x</p>": false, `<p><img src="data:x"></p>`: false} {
		if richTextEmpty(html) != want {
			t.Errorf("richTextEmpty(%q) != %v", html, want)
		}
	}
}

func TestParsePounds(t *testing.T) {
	for in, want := range map[string]int64{
		"120": 12000, "£120": 12000, " £ 120.5 ": 12050, "120.50": 12050, "120.05": 12005, "1,200": 120000,
		"1,200.99": 120099, "0.01": 1, "9999999": 999999900,
	} {
		if got, ok := parsePounds(in); !ok || got != want {
			t.Errorf("parsePounds(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "0", "0.00", "-5", "abc", "12.345", "1,20", "12,0000", "£", "1e3", "120.", ".5", "10000000"} {
		if got, ok := parsePounds(in); ok {
			t.Errorf("parsePounds(%q) = %d, want refused", in, got)
		}
	}
}

func TestSafeCell(t *testing.T) {
	for in, want := range map[string]string{
		"=HYPERLINK(\"http://x\")": "'=HYPERLINK(\"http://x\")", "+44 7700 900123": "'+44 7700 900123", "-2+3": "'-2+3",
		"@SUM(A1)": "'@SUM(A1)", "\tx": "'\tx", "\rx": "'\rx", "Jane": "Jane", "": "", "07700 900123": "07700 900123", "12.50": "12.50",
	} {
		if got := safeCell(in); got != want {
			t.Errorf("safeCell(%q) = %q, want %q", in, got, want)
		}
	}
}
