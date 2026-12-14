package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quickwasters-cms/auth"
)

// The guard runs before any store call, so a nil store is enough here.
func TestOnlyAdminsGetIn(t *testing.T) {
	h := (&Admin{}).Handler()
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
		{"staff without admin access, inbox", &auth.User{ID: "u1", Role: auth.RoleWriter}, false, "GET", "/admin/enquiries", http.StatusSeeOther, "/admin/login"},
		{"staff without admin access", &auth.User{ID: "u1", Role: auth.RoleCrew}, false, "GET", "/admin", http.StatusSeeOther, "/admin/login"},
		{"staff without admin access, htmx delete", &auth.User{ID: "u1", Role: auth.RoleCrew}, true, "DELETE", "/admin/blogs/x", http.StatusNoContent, ""},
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
		if tc.htmx && w.Header().Get("HX-Redirect") != "/admin/login" {
			t.Errorf("%s: HX-Redirect %q", tc.name, w.Header().Get("HX-Redirect"))
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: cache-control %q", tc.name, w.Header().Get("Cache-Control"))
		}
	}
	// Static files are public (no secrets) and long-cached.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/admin/static/admin.css", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("static: %d %v", w.Code, w.Header())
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
