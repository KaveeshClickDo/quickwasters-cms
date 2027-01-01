package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// fakeAdmin serves the dashboard and the sidebar's count, and keeps the
// change log; the admin package tests the rest.
type fakeAdmin struct {
	admin.Store
	mu      sync.Mutex
	changes []repository.AuditEntry
}

func (*fakeAdmin) AdminCounts(context.Context) (repository.AdminCounts, error) {
	return repository.AdminCounts{NewEnquiries: 1, Drafts: 1, Published: 2}, nil
}

func (*fakeAdmin) AdminCountNewEnquiries(context.Context) (int, error) { return 1, nil }

func (*fakeAdmin) AdminCountGalleryDrafts(context.Context) (int, error) { return 0, nil }

func (*fakeAdmin) AdminUnsentEmails(context.Context) (repository.UnsentEmails, error) {
	return repository.UnsentEmails{}, nil
}

func (*fakeAdmin) AdminMovePostAddress(context.Context, string, string, string) (string, error) {
	return "", nil
}

func (*fakeAdmin) AdminPricesWaiting(context.Context, int) ([]repository.AdminPriceWaiting, error) {
	return nil, nil
}

func (*fakeAdmin) AdminEnquiries(context.Context, repository.EnquiryFilter) (repository.AdminEnquiryPage, error) {
	return repository.AdminEnquiryPage{}, nil
}

// LinkAccount knows no link.
func (*fakeAdmin) LinkAccount(context.Context, []byte, string, time.Time) (auth.User, time.Time, error) {
	return auth.User{}, time.Time{}, repository.ErrNotFound
}

func (f *fakeAdmin) AdminRecordAudit(_ context.Context, e repository.AuditEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, e)
	return nil
}

// log is the change log so far, one change a line: the action, by whom, from where, and what it says.
func (f *fakeAdmin) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var lines []string
	for _, c := range f.changes {
		lines = append(lines, strings.Join([]string{c.Action, c.UserID, c.SubjectType, c.SubjectID, c.IP, c.Summary}, " "))
	}
	return strings.Join(lines, "\n")
}

var day = time.Date(2026, 5, 6, 14, 3, 42, 0, time.UTC)

func content() *fake.Content {
	return &fake.Content{
		Blogs: []repository.Blog{{
			BlogCard: repository.BlogCard{ID: "b1", Slug: "sofa-disposal-tips", Title: "Sofa <disposal> tips", Summary: "What to do with an old sofa.", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day},
			Content:  `<p>Words here</p><img src="javascript:alert(1)"><script>alert(1)</script>`,
			SEOTitle: "Sofa Disposal Tips - Quickwasters", MetaDescription: "How to get rid of a sofa.", CategoryID: "bc1", ModifiedAt: day,
			StructuredData: json.RawMessage(`{"@type":"BlogPosting","headline":"</script><b>x</b>"}`),
		}, {
			BlogCard: repository.BlogCard{ID: "b2", Slug: "no-seo", Title: "A post without SEO fields", Summary: "Its summary.", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day.Add(-time.Hour),
				ImageURL: "/wp-content/uploads/2016/09/a.jpg"}, // a cover moved from WordPress: a file on the site
			ImageAlt: "An old sofa & a chair", Content: "<p>Text</p>", CategoryID: "bc1", ModifiedAt: day,
		}, {
			BlogCard: repository.BlogCard{ID: "b3", Slug: "hidden-post", Title: "Hidden from Google", CategoryName: "Furniture", CategorySlug: "furniture", PublishedAt: day.Add(-2 * time.Hour)},
			Content:  "<p>Text</p>", CategoryID: "bc1", ModifiedAt: day, Noindex: true,
		}},
		BlogCats: []repository.BlogCategory{{ID: "bc1", Name: "Furniture", Slug: "furniture", Description: "Furniture removal."}, {ID: "bc2", Name: "Empty", Slug: "empty"}},
	}
}

// env is one test server with its fakes.
type env struct {
	h         http.Handler
	logs      *bytes.Buffer
	accounts  *fake.Accounts
	admin     *fakeAdmin
	enquiries *fake.Enquiries
	boroughs  *fakeBoroughs
	private   string // the folder customers' files are kept in
	uploads   string // the folder the admin's image uploads are kept in
	mail      *sentMail
	now       time.Time
}

type sentMail struct {
	mu   sync.Mutex
	msgs []mail.Message
	err  error // when set, every email fails
}

func (s *sentMail) Send(_ context.Context, m mail.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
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
	e := &env{logs: log, mail: &sentMail{}, now: time.Now(), admin: &fakeAdmin{}, enquiries: &fake.Enquiries{}, private: t.TempDir(), uploads: t.TempDir(),
		boroughs: &fakeBoroughs{known: map[string]string{"N12 9PY": "Barnet"}},
		accounts: &fake.Accounts{Users: []repository.Account{
			{User: auth.User{ID: "u1", Name: "Ann Other", Email: "ann@example.com", Role: auth.RoleCrew}, PasswordHash: hash},
			{User: auth.User{ID: "u2", Name: "Ada Admin", Email: "ada@example.com", Role: auth.RoleOwner}, PasswordHash: hash},
			{User: auth.User{ID: "u3", Name: "Olive Office", Email: "olive@example.com", Role: auth.RoleOffice}, PasswordHash: hash},
			{User: auth.User{ID: "u4", Name: "Wren Writer", Email: "wren@example.com", Role: auth.RoleWriter}, PasswordHash: hash},
		}}}
	e.h = NewHandler(Deps{Config: cfg, Views: views, DB: fakeDB{dbErr}, Content: data, Enquiries: e.enquiries, Accounts: e.accounts,
		AdminStore: e.admin, Cache: c, Log: logger, Secret: testSecret, Mail: e.mail,
		Store:   storage.Dir{Root: e.uploads, BaseURL: "https://www.example.test/uploads"},
		Private: storage.Private{Root: e.private}, Boroughs: e.boroughs, Now: func() time.Time { return e.now }})
	return e
}

// signedIn signs user id in, both steps, as the sign-in pages do, and adds the session's cookie to a request.
func (e *env) signedIn(id string) func(*http.Request) {
	w := httptest.NewRecorder()
	if err := (&auth.Sessions{Store: e.accounts}).Start(w, httptest.NewRequest(http.MethodPost, "/admin/login", nil), &auth.User{ID: id}); err != nil {
		panic(err)
	}
	c := w.Result().Cookies()[0]
	e.accounts.PassSecondStep(auth.Hash(c.Value), e.now)
	return func(r *http.Request) { r.AddCookie(c) }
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
		{"/blog/", 200, []string{"<title>Blog - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/blog/">`, `href="/sofa-disposal-tips/"`, "Sofa &lt;disposal&gt; tips", `href="/category/furniture/"`,
			`<meta name="description" content="Tips and guides on rubbish removal, recycling and clearing homes and businesses in London, from Quick Wasters.">`,
			`<meta name="robots" content="max-image-preview:large">`, `<body class="qw-blog">`, `"@type":"CollectionPage"`, `"@type":"BreadcrumbList"`, `id="qw-blog-title">Our Blog</h1>`}},
		{"/category/furniture/", 200, []string{"<title>Furniture - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/category/furniture/">`,
			`<meta name="description" content="Furniture removal.">`, `<body class="qw-blog">`, `id="qw-blog-title">Furniture</h1>`, `<span aria-current="page">Furniture</span>`}},
		{"/category/empty/", 200, []string{"<title>Empty - Quick Wasters</title>", `<meta name="robots" content="noindex">`,
			`<meta name="description" content="Empty: articles and tips from the Quick Wasters blog.">`, "No posts yet."}},
		{"/sofa-disposal-tips/", 200, []string{"<title>Sofa Disposal Tips - Quick Wasters</title>", `<meta property="og:type" content="article">`, `content="2026-05-06T14:03:42Z"`, "1 min read", `<link rel="canonical" href="https://www.example.test/sofa-disposal-tips/">`,
			`"@type":"BlogPosting"`, `<meta name="robots" content="max-image-preview:large">`, `<body class="qw-blog qw-blog-post">`, "6 May 2026",
			"Recent Posts", `<li><a href="/no-seo/">`, `<!--# include virtual="/parts/blog-quote.html" -->`, `<!--# include virtual="/parts/blog-sidebar.html" -->`}},
		{"/hidden-post/", 200, []string{`<meta name="robots" content="noindex">`}},
		{"/no-seo/", 200, []string{"<title>A post without SEO fields - Quick Wasters</title>", `<meta name="description" content="Its summary.">`,
			`<meta property="og:image" content="https://www.example.test/wp-content/uploads/2016/09/a.jpg">`,
			// The cover's alt text, on the post's page and in its share tags.
			`<figure class="qw-post-featured"><img src="/wp-content/uploads/2016/09/a.jpg" alt="An old sofa &amp; a chair"`,
			`<meta property="og:image:alt" content="An old sofa &amp; a chair">`}},
		{"/healthz", 200, []string{`"status":"ok"`}},
		{"/no-such-page/", 404, []string{"Page not found", `<meta name="robots" content="noindex">`, `<body class="qw-blog qw-simple">`}},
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

// The gallery page: a 404 and out of the sitemap while it has no jobs; then its jobs, newest first, 12 a page, with
// their photos' copies, words for each photo, the website's parts and the quote box, its share picture and its place
// in the sitemap; its addresses written without their final slash go to it, and its page 1 is /gallery/.
func TestGallery(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	for _, p := range []string{"/gallery/", "/gallery", "/gallery/page/2/"} {
		if rec := get(e.h, p); rec.Code != http.StatusNotFound {
			t.Errorf("no jobs: GET %s = %d, want 404", p, rec.Code)
		}
	}
	if strings.Contains(get(e.h, "/sitemap-blog.xml").Body.String(), "/gallery/") {
		t.Error("the sitemap names an empty gallery")
	}

	data := content()
	data.GalleryAt = day
	for i := 1; i <= 13; i++ {
		g := repository.GalleryItem{ID: fmt.Sprint(i), Title: fmt.Sprintf("Garden <clearance> %d", i), Area: "Camden", Status: repository.GalleryPublished,
			After: repository.GalleryPhoto{Key: fmt.Sprintf("public/images/gallery/after-%d.jpg", i), Width: 1600, Height: 1200}}
		if i == 1 {
			g.Before = &repository.GalleryPhoto{Key: "public/images/gallery/before-1.jpg", Width: 800, Height: 600}
		}
		data.Gallery = append(data.Gallery, g)
	}
	e = newEnv(t, nil, nil, data)
	rec := get(e.h, "/gallery/")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /gallery/ = %d", rec.Code)
	}
	up := "https://www.example.test/uploads/public/images/gallery/"
	for _, want := range []string{
		"<title>Before and After Gallery - Quick Wasters</title>", `<link rel="canonical" href="https://www.example.test/gallery/">`,
		`id="qw-gallery-title">Before and after</h1>`, `<body class="qw-blog qw-gallery">`, `"@type":"CollectionPage"`, `"@type":"BreadcrumbList"`,
		`<img src="` + up + `before-1.jpg.w1080.webp" srcset="` + up + `before-1.jpg.w640.webp 640w, ` + up + `before-1.jpg.w1080.webp 800w"`,
		`width="800" height="600" alt="Before: Garden &lt;clearance&gt; 1 in Camden"`,
		up + `after-1.jpg.w1920.webp 1600w"`, `width="1080" height="810" alt="After: Garden &lt;clearance&gt; 1 in Camden"`,
		`<meta property="og:image" content="` + up + `after-1.jpg.w1080.webp">`, "Garden &lt;clearance&gt; 12", `rel="next"`,
		`<!--# include virtual="/parts/blog-quote.html" -->`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /gallery/: body lacks %q", want)
		}
	}
	if strings.Contains(body, "Garden &lt;clearance&gt; 13<") {
		t.Error("page 1 shows a 13th job")
	}
	for _, part := range []string{"head", "schema", "header", "footer"} {
		if strings.Count(body, `<!--# include virtual="/parts/`+part+`.html" -->`) != 1 {
			t.Errorf("the %s include line isn't there once", part)
		}
	}
	if rec := get(e.h, "/gallery/page/2/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>Before and After Gallery - Page 2 - Quick Wasters</title>") ||
		!strings.Contains(rec.Body.String(), "Garden &lt;clearance&gt; 13") {
		t.Errorf("GET /gallery/page/2/ = %d", rec.Code)
	}
	for p, want := range map[string]int{"/gallery/page/3/": 404, "/gallery/page/x/": 404, "/gallery/page/1/": 301, "/gallery": 301, "/gallery/page/2": 301} {
		if rec := get(e.h, p); rec.Code != want {
			t.Errorf("GET %s = %d, want %d", p, rec.Code, want)
		}
	}
	if rec := get(e.h, "/gallery"); rec.Header().Get("Location") != "/gallery/" {
		t.Errorf("/gallery goes to %q", rec.Header().Get("Location"))
	}
	if !strings.Contains(get(e.h, "/sitemap-blog.xml").Body.String(), "<loc>https://www.example.test/gallery/</loc>\n    <lastmod>2026-05-06T14:03:42+00:00</lastmod>") {
		t.Error("the sitemap lacks the gallery")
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

// The availability bar answers at the address the website's header part includes, while it's up.
func TestAvailabilityBar(t *testing.T) {
	data := content()
	until := time.Now().Add(time.Hour)
	data.Bar = repository.Availability{Text: "Next slot: today 2pm to 4pm", Until: &until}
	rec := get(newEnv(t, nil, nil, data).h, "/parts/availability.html")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<p class="qw-availability-text">Next slot: today 2pm to 4pm</p>`) {
		t.Errorf("= %d %q", rec.Code, rec.Body.String())
	}
}

// The IndexNow key is served at the site's root, as IndexNow reads it, once
// it's set; no other .txt address is.
func TestIndexNowKeyFile(t *testing.T) {
	key := strings.Repeat("a1", 16) // made up, and built so the secret scan doesn't take it for a real one
	if rec := get(newEnv(t, nil, nil, content()).h, "/"+key+".txt"); rec.Code != http.StatusNotFound {
		t.Errorf("with no key: %d", rec.Code)
	}
	h := newEnv(t, nil, nil, content(), func(c *config.Config) { c.IndexNowKey = key }).h
	rec := get(h, "/"+key+".txt")
	if rec.Code != http.StatusOK || rec.Body.String() != key || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("the key file: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if rec := get(h, "/0000000000000000.txt"); rec.Code != http.StatusNotFound {
		t.Errorf("another key: %d", rec.Code)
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
	// The pages are the same for everyone: browsers send the staff's cookie only to /admin, and even sent here it
	// changes nothing.
	if rec := get(e.h, "/sofa-disposal-tips/", e.signedIn("u2")); rec.Header().Get("X-Cache") != "HIT" || rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("a sign-in cookie changed a public page")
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
	} {
		if rec := post(e.h, "/admin/login", form); rec.Code != 401 || sessionCookie(rec) != nil || !strings.Contains(rec.Body.String(), "Wrong email address or password") {
			t.Fatalf("%v: %d", form, rec.Code)
		}
	}
	ok := post(e.h, "/admin/login", url.Values{"email": {"ADA@example.com"}, "password": {"correct horse"}, "next": {"/admin/blogs"}})
	c := sessionCookie(ok)
	if ok.Code != http.StatusSeeOther || ok.Header().Get("Location") != "/admin/two-step?next=%2Fadmin%2Fblogs" || c == nil || !c.HttpOnly || !c.Secure || c.Path != "/admin" || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("login: %d → %q, cookie %+v", ok.Code, ok.Header().Get("Location"), c)
	}
	// The password alone opens only the second step.
	for _, p := range []string{"/admin", "/admin/blogs"} {
		if rec := get(e.h, p, withCookie(c)); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/two-step") {
			t.Fatalf("%s before the second step: %d %q", p, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := post(e.h, "/admin/blogs", url.Values{}, withCookie(c)); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/two-step" {
		t.Fatalf("a write before the second step: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	e.accounts.PassSecondStep(auth.Hash(c.Value), e.now)
	if rec := get(e.h, "/admin", withCookie(c)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Ada Admin") || !strings.Contains(rec.Body.String(), `action="/admin/logout"`) {
		t.Fatalf("dashboard: %d", rec.Code)
	}
	if rec := get(e.h, "/admin/login", withCookie(c)); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("signed-in /admin/login = %d", rec.Code)
	}
	out := post(e.h, "/admin/logout", nil, withCookie(c))
	if out.Code != http.StatusSeeOther || !strings.Contains(out.Header().Get("Set-Cookie"), "Max-Age=0") || e.accounts.Sessions() != 0 {
		t.Fatalf("logout: %d %q, %d sessions left", out.Code, out.Header().Get("Set-Cookie"), e.accounts.Sessions())
	}
	// Signing out is in the change log, with the address; the wrong passwords before aren't, and the sign-in is
	// recorded by its second step (the admin package's tests).
	if got, want := e.admin.log(), "session.end u2 user u2 192.0.2.1 Signed out"; got != want {
		t.Fatalf("change log:\n%s\nwant:\n%s", got, want)
	}
	// The session is gone, so a copy of the cookie kept from before is worth nothing.
	if rec := get(e.h, "/admin", withCookie(c)); rec.Header().Get("Location") != "/admin/login?next=%2Fadmin" || !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("old cookie after sign-out: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Disabling an account signs it out at once.
	ada := e.signedIn("u2")
	e.accounts.Disabled = map[string]bool{"u2": true}
	if rec := get(e.h, "/admin", ada); rec.Header().Get("Location") != "/admin/login?next=%2Fadmin" {
		t.Fatalf("disabled account: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	e.accounts.Disabled = nil
	for _, next := range []string{"//evil.example", "https://evil.example/admin", "/blog/", "/admin/login"} {
		rec := post(e.h, "/admin/login", url.Values{"email": {"ada@example.com"}, "password": {"correct horse"}, "next": {next}})
		if loc := rec.Header().Get("Location"); loc != "/admin/two-step" {
			t.Errorf("next %q → %q", next, loc)
		}
	}
	// Every role signs in; the crew too, who have the dashboard and the gallery.
	crew := post(e.h, "/admin/login", url.Values{"email": {"ann@example.com"}, "password": {"correct horse"}})
	if crew.Code != http.StatusSeeOther || crew.Header().Get("Location") != "/admin/two-step" || sessionCookie(crew) == nil {
		t.Fatalf("crew sign-in: %d %q", crew.Code, crew.Header().Get("Location"))
	}
	if rec := get(e.h, "/admin/login", withCookie(sessionCookie(crew))); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("signed-in crew on the sign-in page: %d", rec.Code)
	}
}

// Each role's dashboard and sidebar show only what it may use, and the other pages say there's no access.
func TestEachRoleSeesItsOwnPages(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	for _, tc := range []struct {
		id, role     string
		shows, hides []string
		refused      []string
	}{
		{"u2", "owner", []string{"New enquiries", "Prices waiting for an answer", "Latest enquiries", "Prices waiting longest", "Draft posts", "Photos to check", "Staff accounts", `href="/admin/enquiries"`, `href="/admin/blogs"`, `href="/admin/gallery"`}, nil, nil},
		{"u3", "office", []string{"New enquiries", "Booked jobs", "Latest enquiries", "Photos to check", `href="/admin/enquiries"`, `href="/admin/gallery"`}, []string{"Draft posts", "Staff accounts", `href="/admin/blogs"`}, []string{"/admin/blogs", "/admin/blog-categories", "/admin/enquiries/export"}},
		{"u4", "writer", []string{"Draft posts", "Published posts", `href="/admin/blogs"`}, []string{"New enquiries", "Latest enquiries", "Staff accounts", `href="/admin/enquiries"`, `href="/admin/gallery"`}, []string{"/admin/enquiries", "/admin/enquiries/12", "/admin/gallery"}},
		{"u1", "crew", []string{"Photos of your jobs", `href="/admin/gallery/new"`, `href="/admin/gallery"`}, []string{"New enquiries", "Draft posts", "Photos to check", `href="/admin/enquiries"`, `href="/admin/blogs"`}, []string{"/admin/enquiries", "/admin/blogs"}},
	} {
		as := e.signedIn(tc.id)
		rec := get(e.h, "/admin", as)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("%s: dashboard %d", tc.role, rec.Code)
		}
		for _, s := range tc.shows {
			if !strings.Contains(body, s) {
				t.Errorf("%s: the dashboard lacks %q", tc.role, s)
			}
		}
		for _, s := range tc.hides {
			if strings.Contains(body, s) {
				t.Errorf("%s: the dashboard shows %q", tc.role, s)
			}
		}
		for _, p := range tc.refused {
			if rec := get(e.h, p, as); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "open this page") {
				t.Errorf("%s: %s = %d", tc.role, p, rec.Code)
			}
		}
	}
}

// An emailed link's token is in its address, so the request log leaves it out, and no page is drawn there to send
// it on as a Referer.
func TestLinkTokensStayOutOfTheLog(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	// An unknown link goes to the page without the token, which says it has ended.
	rec := get(e.h, "/admin/invite/SECRETTOKEN0123456789ABCDEF")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/invite" ||
		rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("an unknown link: %d %v", rec.Code, rec.Header())
	}
	if rec := get(e.h, "/admin/invite"); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "This link has ended") {
		t.Fatalf("the page it goes to: %d", rec.Code)
	}
	if logs := e.logs.String(); strings.Contains(logs, "SECRETTOKEN") || !strings.Contains(logs, "path=/admin/invite/…") {
		t.Fatalf("log: %s", logs)
	}
}

// Five wrong passwords in a row lock an account for 15 minutes: then even the right one gets the same answer as a
// wrong one. The lock is in the change log, and it ends on its own. The sign-in page offers a reset.
func TestLockOut(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	if rec := get(e.h, "/admin/login"); !strings.Contains(rec.Body.String(), `href="/admin/forgot"`) {
		t.Error("no Forgot your password? on the sign-in page")
	}
	try := func(password string) *httptest.ResponseRecorder {
		return post(e.h, "/admin/login", url.Values{"email": {"wren@example.com"}, "password": {password}})
	}
	var wrong *httptest.ResponseRecorder
	for range 5 {
		wrong = try("wrong")
	}
	locked := try("correct horse")
	if locked.Code != 401 || sessionCookie(locked) != nil || locked.Body.String() != wrong.Body.String() {
		t.Fatalf("locked: %d, the answer the same as a wrong password's: %v", locked.Code, locked.Body.String() == wrong.Body.String())
	}
	if !strings.Contains(wrong.Body.String(), "After 5 wrong tries in a row, an account is locked for 15 minutes.") {
		t.Error("the answer doesn't mention the lock")
	}
	if log := e.admin.log(); !strings.Contains(log, "user.lock  user u4 192.0.2.1 Wren Writer's account was locked for 15 minutes after 5 wrong passwords or codes in a row") {
		t.Fatalf("change log:\n%s", log)
	}
	e.now = e.now.Add(16 * time.Minute)
	if ok := try("correct horse"); ok.Code != http.StatusSeeOther || sessionCookie(ok) == nil {
		t.Fatalf("after the lock: %d", ok.Code)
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
	e.signedIn("u2")(r)
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site admin delete = %d", w.Code)
	}
}

// Images uploaded in the admin and kept on this server are served at /uploads/ in production too, as the bucket
// would serve them; folders aren't listed.
func TestUploadsServed(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	if err := os.MkdirAll(filepath.Join(e.uploads, "blog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.uploads, "blog", "a.webp"), []byte("RIFF....WEBP"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := get(e.h, "/uploads/blog/a.webp")
	if rec.Code != 200 || rec.Body.String() != "RIFF....WEBP" || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || rec.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("an upload: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	for _, path := range []string{"/uploads/blog/", "/uploads/blog", "/uploads/missing.webp"} {
		if rec := get(e.h, path); rec.Code != 404 {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

// Emails go through Resend when there's a key; into the log in development, or with MAIL_OFF even when there's a
// key, which a production server warns about.
func TestMailSender(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cfg    config.Config
		resend bool
		warn   bool
	}{
		{"a key", config.Config{Env: "prod", Mail: config.MailConfig{ResendAPIKey: "re_x"}}, true, false},
		{"MAIL_OFF on a test site", config.Config{Env: "prod", Mail: config.MailConfig{ResendAPIKey: "re_x", Off: true}}, false, true},
		{"development", config.Config{Env: "dev"}, false, false},
	} {
		var logs bytes.Buffer
		s := mailSender(&tc.cfg, slog.New(slog.NewTextHandler(&logs, nil)))
		_, resend := s.(*mail.Resend)
		if _, logged := s.(mail.Log); resend != tc.resend || logged == tc.resend {
			t.Errorf("%s: sender %T", tc.name, s)
		}
		if warned := strings.Contains(logs.String(), "emails are off (MAIL_OFF)"); warned != tc.warn {
			t.Errorf("%s: warned %v, want %v", tc.name, warned, tc.warn)
		}
	}
}
