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
		{"signed out photo", nil, false, "GET", "/admin/enquiries/12/files/a1/preview", http.StatusSeeOther, "/admin/login?next=%2Fadmin%2Fenquiries%2F12%2Ffiles%2Fa1%2Fpreview"},
		{"staff without admin access, photo", &auth.User{ID: "u1", Role: auth.RoleCrew}, false, "GET", "/admin/enquiries/12/files/a1", http.StatusSeeOther, "/admin/login"},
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
