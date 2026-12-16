package httpx

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tag(name string, order *[]string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*order = append(*order, name)
			next.ServeHTTP(w, r)
		})
	}
}

func TestChainAndGroupOrder(t *testing.T) {
	var order []string
	mux := http.NewServeMux()
	g := NewGroup(mux, tag("outer", &order)).With(tag("inner", &order))
	g.HandleFunc("GET /admin/blogs/{id}", func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler:"+r.PathValue("id"))
	})
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/admin/blogs/42", nil))
	if got := strings.Join(order, ","); got != "outer,inner,handler:42" {
		t.Fatalf("order = %s", got)
	}
}

func TestRecover(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	themed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, "themed 500")
	})
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }), Recover(log, themed))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || rec.Body.String() != "themed 500" || !strings.Contains(logs.String(), "boom") {
		t.Fatalf("got %d %q, log %q", rec.Code, rec.Body.String(), logs.String())
	}

	// Already-written responses are left alone (no second header).
	h = Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "partial")
		panic("late")
	}), Recover(log, themed))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Body.String() != "partial" {
		t.Fatalf("late panic body = %q", rec.Body.String())
	}
}

func TestLoggerNeverLogsQueryStrings(t *testing.T) {
	var logs bytes.Buffer
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }),
		Logger(slog.New(slog.NewTextHandler(&logs, nil)), func(*http.Request) string { return "1.2.3.4" }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/auth/google/callback?code=SECRET&state=x", nil))
	out := logs.String()
	if strings.Contains(out, "SECRET") || !strings.Contains(out, "path=/auth/google/callback") || !strings.Contains(out, "status=201") || !strings.Contains(out, "ip=1.2.3.4") {
		t.Fatalf("log = %q", out)
	}
}

// An emailed link's token is in its address: the log shows only where it was.
func TestLoggerHidesSecretPaths(t *testing.T) {
	var logs bytes.Buffer
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}),
		Logger(slog.New(slog.NewTextHandler(&logs, nil)), func(*http.Request) string { return "1.2.3.4" }, "/admin/invite/"))
	for _, p := range []string{"/admin/invite/SECRETTOKEN", "/admin/invite", "/admin/invite/"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	out := logs.String()
	if strings.Contains(out, "SECRET") || !strings.Contains(out, "path=/admin/invite/…") || !strings.Contains(out, "path=/admin/invite ") || !strings.Contains(out, "path=/admin/invite/ ") {
		t.Fatalf("log = %q", out)
	}
}

func TestClientIP(t *testing.T) {
	ip := ClientIP([]string{"127.0.0.1", "::1"})
	for _, tc := range []struct{ remote, xff, want string }{
		{"203.0.113.9:5000", "", "203.0.113.9"},
		{"203.0.113.9:5000", "1.1.1.1", "203.0.113.9"},              // untrusted peer: header ignored
		{"127.0.0.1:5000", "198.51.100.7", "198.51.100.7"},          // via Nginx
		{"127.0.0.1:5000", "6.6.6.6, 198.51.100.7", "198.51.100.7"}, // spoofed left-most entry ignored
		{"[::1]:5000", "2001:db8::1", "2001:db8::1"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"127.0.0.1:5000", "garbage", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		if tc.xff != "" {
			r.Header.Set("X-Forwarded-For", tc.xff)
		}
		if got := ip(r); got != tc.want {
			t.Errorf("remote %s xff %q = %s, want %s", tc.remote, tc.xff, got, tc.want)
		}
	}
}

func TestRedirectIsLocalOnly(t *testing.T) {
	for in, want := range map[string]string{"/blog/": "/blog/", "https://evil.example": "/", "//evil.example": "/", "/\\evil": "/"} {
		rec := httptest.NewRecorder()
		Redirect(rec, httptest.NewRequest("GET", "/", nil), in, http.StatusSeeOther)
		if got := rec.Header().Get("Location"); got != want {
			t.Errorf("Redirect(%q) Location = %q, want %q", in, got, want)
		}
	}
}

func TestJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	JSON(rec, 202, map[string]string{"a": "<b>"})
	if rec.Code != 202 || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" || strings.Contains(rec.Body.String(), "<") || !strings.Contains(rec.Body.String(), "u003c") {
		t.Fatalf("%d %q %q", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	first, second, third := l.Allow("a"), l.Allow("a"), l.Allow("a")
	if !first || !second || third {
		t.Fatal("third event in the window allowed")
	}
	if !l.Allow("b") {
		t.Fatal("keys share a window")
	}
	now = now.Add(time.Minute)
	if !l.Allow("a") {
		t.Fatal("window did not reset")
	}
}
