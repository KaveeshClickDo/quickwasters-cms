package cache

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func page(calls *atomic.Int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch r.URL.Path {
		case "/missing":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
		case "/json":
			w.Header().Set("Content-Type", "application/json")
		case "/no-store", "/private":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", strings.TrimPrefix(r.URL.Path, "/"))
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		fmt.Fprintf(w, "render %d of %s", n, r.URL.String())
	})
}

func allowAll(string) bool { return true }

func do(h http.Handler, method, target string, mod func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHitMissAndPurge(t *testing.T) {
	var calls atomic.Int64
	c := New(100, 1<<20)
	h := c.Middleware(allowAll)(page(&calls))

	first := do(h, "GET", "/blog/", nil)
	second := do(h, "GET", "/blog/", nil)
	if calls.Load() != 1 || first.Body.String() != second.Body.String() || second.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("calls=%d first=%q second=%q", calls.Load(), first.Body, second.Body)
	}
	if got := second.Header().Get("Cache-Control"); got != "public, max-age=0, must-revalidate" {
		t.Errorf("Cache-Control = %q", got)
	}
	c.Purge()
	do(h, "GET", "/blog/", nil)
	if calls.Load() != 2 {
		t.Fatalf("after Purge the page must render again, calls=%d", calls.Load())
	}
}

func TestNeverCached(t *testing.T) {
	var calls atomic.Int64
	c := New(100, 1<<20)
	allow := func(p string) bool { return p != "/contact-us/" }
	h := c.Middleware(allow)(page(&calls))
	for _, tc := range []struct {
		name, method, target string
		mod                  func(*http.Request)
	}{
		{"post", "POST", "/blog/", nil},
		{"not on the allow-list", "GET", "/contact-us/", nil},
		{"error response", "GET", "/missing", nil},
		{"not html or xml", "GET", "/json", nil},
		{"Cache-Control: no-store", "GET", "/no-store", nil},
		{"Cache-Control: private", "GET", "/private", nil},
	} {
		before := calls.Load()
		do(h, tc.method, tc.target, tc.mod)
		do(h, tc.method, tc.target, tc.mod)
		if calls.Load()-before != 2 {
			t.Errorf("%s: served from cache", tc.name)
		}
	}
	if n, _, _ := c.Stats(); n != 0 {
		t.Errorf("%d entries stored, want 0", n)
	}
}

func TestQueryNormalisation(t *testing.T) {
	for in, want := range map[string]string{
		"/blog/":                    "/blog/",
		"/blog/?sort=&page=2&q=abc": "/blog/?page=2&q=abc",
		"/blog/?q=abc&page=2":       "/blog/?page=2&q=abc",
		"/blog/?a=&b=":              "/blog/",
		"/blog/?q=a%20b":            "/blog/?q=a+b",
	} {
		u, _ := url.Parse(in)
		if got := Key(u); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestETagRevalidation(t *testing.T) {
	var calls atomic.Int64
	h := New(100, 1<<20).Middleware(allowAll)(page(&calls))
	first := do(h, "GET", "/", nil)
	etag := first.Header().Get("ETag")
	if etag == "" || first.Code != 200 {
		t.Fatalf("no ETag: %v", first.Header())
	}
	for _, header := range []string{etag, "W/" + etag, `"other", ` + etag} {
		again := do(h, "GET", "/", func(r *http.Request) { r.Header.Set("If-None-Match", header) })
		if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("If-None-Match %s: %d %q", header, again.Code, again.Body)
		}
	}
	miss := do(h, "GET", "/", func(r *http.Request) { r.Header.Set("If-None-Match", `"stale"`) })
	if miss.Code != 200 {
		t.Errorf("stale ETag: %d", miss.Code)
	}
}

func TestEviction(t *testing.T) {
	var calls atomic.Int64
	c := New(2, 1<<20)
	h := c.Middleware(allowAll)(page(&calls))
	do(h, "GET", "/a", nil)
	do(h, "GET", "/b", nil)
	do(h, "GET", "/a", nil) // /a is now most recently used
	do(h, "GET", "/c", nil) // evicts /b
	if n, _, _ := c.Stats(); n != 2 {
		t.Fatalf("entries = %d", n)
	}
	before := calls.Load()
	do(h, "GET", "/a", nil)
	if calls.Load() != before {
		t.Error("/a was evicted")
	}
	do(h, "GET", "/b", nil)
	if calls.Load() != before+1 {
		t.Error("/b was not evicted")
	}

	big := New(10, 80) // single items over 10 bytes are not stored
	hb := big.Middleware(allowAll)(page(&calls))
	do(hb, "GET", "/"+strings.Repeat("x", 20), nil)
	if n, _, _ := big.Stats(); n != 0 {
		t.Error("oversized body was stored")
	}
}

func TestNilCacheIsPassThrough(t *testing.T) {
	var calls atomic.Int64
	var c *Cache
	h := c.Middleware(allowAll)(page(&calls))
	do(h, "GET", "/", nil)
	do(h, "GET", "/", nil)
	c.Purge()
	if calls.Load() != 2 {
		t.Fatal("nil cache must not cache")
	}
}
