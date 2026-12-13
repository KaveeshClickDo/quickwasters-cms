package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/cache"
	"quickwasters-cms/config"
	"quickwasters-cms/mail"
	"quickwasters-cms/repository"
	"quickwasters-cms/repository/fake"
	"quickwasters-cms/storage"
	"quickwasters-cms/web/admin"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

// fakeAdmin serves the dashboard counts; the admin package tests the rest.
type fakeAdmin struct{ admin.Store }

func (fakeAdmin) AdminCounts(context.Context) (repository.AdminCounts, error) {
	return repository.AdminCounts{Blogs: 2, BlogCategories: 1, Users: 2}, nil
}

var day = time.Date(2026, 5, 6, 14, 3, 42, 0, time.UTC)

func content() *fake.Content {
	return &fake.Content{
		Blogs: []repository.Blog{{
			BlogCard: repository.BlogCard{ID: "b1", Slug: "sofa-disposal-tips", Title: "Sofa <disposal> tips", Summary: "What to do with an old sofa.", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day},
			Content:  `<p>Words here</p><img src="javascript:alert(1)"><script>alert(1)</script>`,
			SEOTitle: "Sofa Disposal Tips - Quickwasters", MetaDescription: "How to get rid of a sofa.", CategoryID: "bc1", UpdatedAt: day,
			StructuredData: json.RawMessage(`{"@type":"BlogPosting","headline":"</script><b>x</b>"}`),
		}, {
			BlogCard: repository.BlogCard{ID: "b2", Slug: "no-seo", Title: "A post without SEO fields", Summary: "Its summary.", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day.Add(-time.Hour),
				ImageURL: "/wp-content/uploads/2016/09/a.jpg"}, // a cover moved from WordPress: a file on the site
			Content: "<p>Text</p>", CategoryID: "bc1", UpdatedAt: day,
		}, {
			BlogCard: repository.BlogCard{ID: "b3", Slug: "hidden-post", Title: "Hidden from Google", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day.Add(-2 * time.Hour)},
			Content:  "<p>Text</p>", CategoryID: "bc1", UpdatedAt: day, Noindex: true,
		}},
		BlogCats: []repository.BlogCategory{{ID: "bc1", Name: "Furniture", Slug: "furniture", Description: "Furniture removal."}, {ID: "bc2", Name: "Empty", Slug: "empty"}},
	}
}

// env is one test server with its fakes.
type env struct {
	h        http.Handler
	logs     *bytes.Buffer
	accounts *fake.Accounts
	mail     *sentMail
	now      time.Time
}

type sentMail struct {
	mu   sync.Mutex
	msgs []mail.Message
}

func (s *sentMail) Send(_ context.Context, m mail.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, m)
	return nil
}

var testSecret = []byte(strings.Repeat("t", 32))

func newEnv(t *testing.T, dbErr error, c *cache.Cache, data *fake.Content, settings ...func(*config.Config)) *env {
	t.Helper()
	cfg := &config.Config{Env: "prod", SiteURL: "https://www.example.test", Timezone: time.UTC, TrustedProxies: []string{"127.0.0.1"},
		Contact: config.ContactConfig{ToEmail: "office@example.test", FromEmail: "website@example.test"}}
	for _, set := range settings {
		set(cfg)
	}
	log := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(log, nil))
	views, err := Templates(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword("correct horse")
	e := &env{logs: log, mail: &sentMail{}, now: time.Now(),
		accounts: &fake.Accounts{Users: []repository.Account{
			{User: auth.User{ID: "u1", Name: "Ann Other", Email: "ann@example.com", Role: auth.RoleCrew}, PasswordHash: hash},
			{User: auth.User{ID: "u2", Name: "Ada Admin", Email: "ada@example.com", Role: auth.RoleOwner}, PasswordHash: hash},
		}}}
	e.h = NewHandler(Deps{Config: cfg, Views: views, DB: fakeDB{dbErr}, Content: data, Accounts: e.accounts, AdminStore: fakeAdmin{}, Cache: c, Log: logger,
		Secret: testSecret, Mail: e.mail, Store: storage.Dir{Root: t.TempDir(), BaseURL: "https://www.example.test/uploads"},
		Now: func() time.Time { return e.now }})
	return e
}

// signedIn adds a valid session cookie for user id.
func signedIn(id string) func(*http.Request) {
	return func(r *http.Request) {
		w := httptest.NewRecorder()
		_ = (&auth.Sessions{Secret: testSecret}).Start(w, &auth.User{ID: id})
		r.AddCookie(w.Result().Cookies()[0])
	}
}

func get(h http.Handler, path string, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for _, m := range mod {
		m(r)
	}
	h.ServeHTTP(rec, r)
	return rec
}

// post sends a same-origin form post (as a browser on the site would).
func post(h http.Handler, path string, form url.Values, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, m := range mod {
		m(r)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

func withCookie(c *http.Cookie) func(*http.Request) { return func(r *http.Request) { r.AddCookie(c) } }

func TestRoutes(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	for _, tc := range []struct {
		path string
		code int
		want []string
	}{
		{"/blog/", 200, []string{"<title>Blog - Quickwasters</title>", `<link rel="canonical" href="https://www.example.test/blog/">`, `href="/sofa-disposal-tips/"`, "Sofa &lt;disposal&gt; tips", `href="/category/furniture/"`,
			`<meta name="description" content="Tips and guides on rubbish removal, recycling and clearing homes and businesses in London, from Quick Wasters.">`,
			`<meta name="robots" content="max-image-preview:large">`, `<body class="archive blog">`, `"@type":"CollectionPage"`, `"@type":"BreadcrumbList"`, "<h1>Blog</h1>"}},
		{"/category/furniture/", 200, []string{"<title>Furniture - Quickwasters</title>", `<link rel="canonical" href="https://www.example.test/category/furniture/">`,
			`<meta name="description" content="Furniture removal.">`, `<body class="archive category">`, "<h1>Furniture</h1>", `<span aria-current="page">Furniture</span>`}},
		{"/category/empty/", 200, []string{"<title>Empty - Quickwasters</title>", `<meta name="robots" content="noindex">`,
			`<meta name="description" content="Empty: articles and tips from the Quick Wasters blog.">`, "No posts yet."}},
		{"/sofa-disposal-tips/", 200, []string{"<title>Sofa Disposal Tips - Quickwasters</title>", `<meta property="og:type" content="article">`, `content="2026-05-06T14:03:42Z"`, "1 min read", `<link rel="canonical" href="https://www.example.test/sofa-disposal-tips/">`,
			`"@type":"BlogPosting"`, `<meta name="robots" content="max-image-preview:large">`, `<body class="single single-post">`, "6 May 2026",
			"Recent Posts", `<a class="wp-block-latest-posts__post-title" href="/no-seo/">`, `<!--# include virtual="/parts/blog-quote.html" -->`, `<!--# include virtual="/parts/blog-sidebar.html" -->`}},
		{"/hidden-post/", 200, []string{`<meta name="robots" content="noindex">`}},
		{"/no-seo/", 200, []string{"<title>A post without SEO fields - Quickwasters</title>", `<meta name="description" content="Its summary.">`,
			`<meta property="og:image" content="https://www.example.test/wp-content/uploads/2016/09/a.jpg">`}},
		{"/healthz", 200, []string{`"status":"ok"`}},
		{"/no-such-page/", 404, []string{"Page not found", `<meta name="robots" content="noindex">`, `<body class="page">`}},
		{"/category/unknown/", 404, nil},
		{"/blog/page/9/", 404, nil},
		{"/blog/page/x/", 404, nil},
		{"/a/b/", 404, nil},
	} {
		rec := get(e.h, tc.path)
		body := rec.Body.String()
		if rec.Code != tc.code {
			t.Errorf("GET %s = %d, want %d", tc.path, rec.Code, tc.code)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(body, w) {
				t.Errorf("GET %s: body lacks %q", tc.path, w)
			}
		}
		// Every page carries the include lines nginx fills with the website's parts.
		if strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			for _, part := range []string{"head", "schema", "header", "footer"} {
				if strings.Count(body, `<!--# include virtual="/parts/`+part+`.html" -->`) != 1 {
					t.Errorf("GET %s: the %s include line isn't there once", tc.path, part)
				}
			}
			// The header's "Skip to main content" link goes to it.
			if strings.Count(body, `<main id="qw-main">`) != 1 {
				t.Errorf("GET %s: <main id=\"qw-main\"> isn't there once", tc.path)
			}
		}
	}
	if rec := get(e.h, "/blog/page/1/"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/blog/" {
		t.Errorf("page 1 = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(e.logs.String(), "path=/no-such-page/") || !strings.Contains(e.logs.String(), "status=404") {
		t.Fatalf("request log = %q", e.logs.String())
	}
}

func TestUserContentIsEscapedAndSanitised(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	body := get(e.h, "/sofa-disposal-tips/").Body.String()
	for _, bad := range []string{"javascript:", "<script>alert(1)</script>", "Sofa <disposal> tips", "</script><b>"} {
		if strings.Contains(body, bad) {
			t.Errorf("post page contains %q", bad)
		}
	}
}

// The blog's sitemap: the posts that may be indexed and the categories with
// posts, each dated to the second; /blog/ by its newest post.
func TestSitemap(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	rec := get(e.h, "/sitemap-blog.xml")
	body := rec.Body.String()
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/xml") {
		t.Errorf("content type %q", rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{
		"<loc>https://www.example.test/blog/</loc>\n    <lastmod>2026-05-06T14:03:42+00:00</lastmod>",
		"<loc>https://www.example.test/sofa-disposal-tips/</loc>\n    <lastmod>2026-05-06T14:03:42+00:00</lastmod>",
		"<loc>https://www.example.test/category/furniture/</loc>\n    <lastmod>2026-05-06T14:03:42+00:00</lastmod>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sitemap lacks %q", want)
		}
	}
	for _, not := range []string{"hidden-post", "/category/empty/", "<priority>", "<changefreq>"} {
		if strings.Contains(body, not) {
			t.Errorf("the sitemap has %q", not)
		}
	}
	if strings.Index(body, "/blog/</loc>") > strings.Index(body, "/sofa-disposal-tips/</loc>") {
		t.Error("/blog/ isn't listed first")
	}
}

// robots.txt lets crawlers read everything but the form handlers, and names
// the sitemap at the site's address.
func TestRobots(t *testing.T) {
	rec := get(newEnv(t, nil, nil, content()).h, "/robots.txt")
	want := "User-agent: *\nDisallow: /api/\n\nSitemap: https://www.example.test/sitemap.xml\n"
	if rec.Code != http.StatusOK || rec.Body.String() != want || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("= %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestPageCache(t *testing.T) {
	data := content()
	c := cache.New(100, 1<<20)
	e := newEnv(t, nil, c, data)
	if rec := get(e.h, "/sofa-disposal-tips/"); rec.Header().Get("X-Cache") != "MISS" || rec.Header().Get("ETag") == "" {
		t.Fatalf("first request: %v", rec.Header())
	}
	data.Blogs[0].Title = "Changed"
	if rec := get(e.h, "/sofa-disposal-tips/"); rec.Header().Get("X-Cache") != "HIT" || strings.Contains(rec.Body.String(), "Changed") {
		t.Fatal("second request not served from the cache")
	}
	if rec := get(e.h, "/sofa-disposal-tips/", signedIn("u2")); rec.Header().Get("X-Cache") != "" || !strings.Contains(rec.Body.String(), "Changed") {
		t.Fatal("signed-in staff got the cached page")
	}
	// A forged or stale session cookie is dropped: the visitor gets the cached page.
	forged := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cache.SessionCookie, Value: "x"}) }
	if rec := get(e.h, "/sofa-disposal-tips/", forged); rec.Header().Get("X-Cache") != "HIT" {
		t.Fatal("invalid session cookie bypassed the cache")
	}
	if rec := get(e.h, "/no-such-page/"); rec.Header().Get("X-Cache") == "HIT" {
		t.Fatal("a 404 was served from the cache")
	}
	if rec := get(e.h, "/admin/"); rec.Header().Get("X-Cache") != "" {
		t.Fatal("admin went through the page cache")
	}
	c.Purge()
	if rec := get(e.h, "/sofa-disposal-tips/"); !strings.Contains(rec.Body.String(), "Changed") {
		t.Fatal("Purge did not clear the cache")
	}
}

func TestDatabaseErrorIs500(t *testing.T) {
	data := content()
	data.Err = errors.New("connection reset")
	e := newEnv(t, nil, nil, data)
	rec := get(e.h, "/blog/")
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "Something went wrong") || !strings.Contains(e.logs.String(), "connection reset") {
		t.Fatalf("got %d, log %q", rec.Code, e.logs.String())
	}
}

func TestHealthzReportsDatabaseDown(t *testing.T) {
	e := newEnv(t, errors.New("connection refused"), nil, content())
	rec := get(e.h, "/healthz")
	if rec.Code != 503 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestAdminLogin(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	if rec := get(e.h, "/admin/blogs"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login?next=%2Fadmin%2Fblogs" {
		t.Fatalf("anonymous: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(e.h, "/admin/login"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `action="/admin/login"`) || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("login page: %d %v", rec.Code, rec.Header())
	}
	for _, form := range []url.Values{
		{"email": {"ada@example.com"}, "password": {"wrong"}},
		{"email": {"nobody@example.com"}, "password": {"x"}},
		{"email": {"ann@example.com"}, "password": {"correct horse"}}, // right password, no admin access
	} {
		if rec := post(e.h, "/admin/login", form); rec.Code != 401 || sessionCookie(rec) != nil || !strings.Contains(rec.Body.String(), "Wrong email address or password") {
			t.Fatalf("%v: %d", form, rec.Code)
		}
	}
	ok := post(e.h, "/admin/login", url.Values{"email": {"ADA@example.com"}, "password": {"correct horse"}, "next": {"/admin/blogs"}})
	c := sessionCookie(ok)
	if ok.Code != http.StatusSeeOther || ok.Header().Get("Location") != "/admin/blogs" || c == nil || !c.HttpOnly || !c.Secure {
		t.Fatalf("login: %d → %q, cookie %+v", ok.Code, ok.Header().Get("Location"), c)
	}
	if rec := get(e.h, "/admin", withCookie(c)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Ada Admin") || !strings.Contains(rec.Body.String(), `action="/admin/logout"`) {
		t.Fatalf("dashboard: %d", rec.Code)
	}
	if rec := get(e.h, "/admin/login", withCookie(c)); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("signed-in /admin/login = %d", rec.Code)
	}
	out := post(e.h, "/admin/logout", nil, withCookie(c))
	if out.Code != http.StatusSeeOther || !strings.Contains(out.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout: %d %q", out.Code, out.Header().Get("Set-Cookie"))
	}
	for _, next := range []string{"//evil.example", "https://evil.example/admin", "/blog/", "/admin/login"} {
		rec := post(e.h, "/admin/login", url.Values{"email": {"ada@example.com"}, "password": {"correct horse"}, "next": {next}})
		if loc := rec.Header().Get("Location"); loc != "/admin" {
			t.Errorf("next %q → %q", next, loc)
		}
	}
	// An account without admin access is sent to the sign-in page, which offers to sign out.
	if rec := get(e.h, "/admin", signedIn("u1")); rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("crew: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(e.h, "/admin/login", signedIn("u1")); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "has no access") {
		t.Fatalf("crew login page: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	var last *httptest.ResponseRecorder
	for i := 0; i < 11; i++ {
		last = post(e.h, "/admin/login", url.Values{"email": {"ada@example.com"}, "password": {"guess"}})
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt = %d", last.Code)
	}
}

func TestCrossSitePostsAreRejected(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	rec := post(e.h, "/admin/login", url.Values{"email": {"ada@example.com"}, "password": {"correct horse"}},
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if rec.Code != http.StatusForbidden || sessionCookie(rec) != nil {
		t.Fatalf("cross-site login = %d", rec.Code)
	}
	// A cross-site write is refused before it reaches the admin, even for an admin.
	r := httptest.NewRequest(http.MethodDelete, "/admin/blogs/b1", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	signedIn("u2")(r)
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site admin delete = %d", w.Code)
	}
}

// stamp signs a form's render time the way the contact handler checks it.
func stamp(at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, testSecret)
	m.Write([]byte("contact:" + ts))
	return ts + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func contactForm(stamp string) url.Values {
	return url.Values{"t": {stamp}, "firstName": {"Eve"}, "lastName": {"Visitor"}, "email": {"eve@example.com"},
		"subject": {"Sofa <question>"}, "message": {"Hello, can you collect a sofa next week?"}}
}

func TestContactForm(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	// Too fast: a bot.
	if rec := post(e.h, "/api/forms/contact", contactForm(s)); rec.Code != 422 || len(e.mail.msgs) != 0 {
		t.Fatalf("instant post: %d, %d mails", rec.Code, len(e.mail.msgs))
	}
	e.now = e.now.Add(10 * time.Second)
	// Honeypot: looks sent, sends nothing.
	trap := contactForm(s)
	trap.Set("website", "http://spam.example")
	if rec := post(e.h, "/api/forms/contact", trap); !strings.Contains(rec.Body.String(), "Your message has been sent") || len(e.mail.msgs) != 0 {
		t.Fatal("honeypot post sent mail")
	}
	// Validation errors come back in the HTMX block.
	bad := contactForm(s)
	bad.Set("message", "short")
	rec := post(e.h, "/api/forms/contact", bad, func(r *http.Request) { r.Header.Set("HX-Request", "true") })
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Message must be at least 10 characters") || strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("validation block: %d %s", rec.Code, rec.Body.String())
	}
	// Success: notification to the office, receipt to the visitor, input escaped.
	rec = post(e.h, "/api/forms/contact", contactForm(s))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your message has been sent") || len(e.mail.msgs) != 2 {
		t.Fatalf("send: %d, %d mails", rec.Code, len(e.mail.msgs))
	}
	n := e.mail.msgs[0]
	if n.To[0] != "office@example.test" || n.ReplyTo != "eve@example.com" || strings.Contains(n.HTML, "<question>") || e.mail.msgs[1].To[0] != "eve@example.com" {
		t.Fatalf("notification %+v", n)
	}
	// Rate limit: 5 per 10 minutes per IP.
	for i := 0; i < 5; i++ {
		rec = post(e.h, "/api/forms/contact", contactForm(s))
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6th message = %d", rec.Code)
	}
}
