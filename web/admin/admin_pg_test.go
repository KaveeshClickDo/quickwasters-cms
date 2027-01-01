//go:build pg

// Every admin action against a real PostgreSQL, brought up to date with the
// migrations first, in one transaction that is rolled back. Run with:
//
//	TEST_DATABASE_URL=postgres://USER:PASSWORD@127.0.0.1:5432/DBNAME?sslmode=disable go test -tags=pg ./web/admin/
package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"quickwasters-cms/auth"
	"quickwasters-cms/db"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/storage"
	"quickwasters-cms/web/admin/views"
)

type purges struct{ n int }

// testPrivate is a private folder whose deletes can be made to fail.
type testPrivate struct {
	storage.Private
	failDelete bool
}

func (p *testPrivate) Delete(name string) error {
	if p.failDelete {
		return errors.New("the disk is read-only")
	}
	return p.Private.Delete(name)
}

// fakePrices keeps the prices the admin emails; err fails every send.
type fakePrices struct {
	sent    []services.PriceEmail
	replies []services.ReplyEmail
	err     error
}

func (f *fakePrices) SendReply(_ context.Context, p services.ReplyEmail) error {
	if f.err != nil {
		return f.err
	}
	f.replies = append(f.replies, p)
	return nil
}

func (f *fakePrices) SendPrice(_ context.Context, p services.PriceEmail) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, p)
	return nil
}

func (p *purges) Purge() { p.n++ }

// testBox seals two-step secrets under a key made for the test.
func testBox(t *testing.T) *auth.SecretBox {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// fakeStaffMail keeps the invites and resets the admin emails; err fails every send.
type fakeStaffMail struct {
	sent   []services.Invite
	resets []services.Reset
	err    error
}

func (f *fakeStaffMail) SendReset(_ context.Context, r services.Reset) error {
	if f.err != nil {
		return f.err
	}
	f.resets = append(f.resets, r)
	return nil
}

func (f *fakeStaffMail) ResetURL(token string) string {
	return "http://localhost:8080/admin/reset/" + token
}

func (f *fakeStaffMail) SendInvite(_ context.Context, inv services.Invite) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, inv)
	return nil
}

func (f *fakeStaffMail) InviteURL(token string) string {
	return "http://localhost:8080/admin/invite/" + token
}

type env struct {
	t       *testing.T
	h       http.Handler
	raw     http.Handler // the admin with no one signed in by the test: the emailed links' pages
	adm     *Admin
	mail    *fakeStaffMail
	tx      pgx.Tx
	admin   *auth.User // signed in, with a row in users
	prices  *fakePrices
	private *testPrivate
	store   *repository.Postgres
	purges  *purges
	uploads string
}

// setup serves the admin, signed in, on a transaction that is rolled back
// when the test ends, with the blog and enquiry tables emptied inside it.
func setup(t *testing.T) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	for _, table := range []string{"enquiries", "blog_post_categories", "blog_posts", "blog_categories"} {
		if _, err := tx.Exec(ctx, "delete from "+table); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	files := storage.Dir{Root: dir, BaseURL: "http://localhost/uploads"}
	site := t.TempDir() // the website's site/ folder, with one page
	if err := os.Mkdir(filepath.Join(site, "house-clearance"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, tx: tx, store: repository.NewPostgres(tx), purges: &purges{}, prices: &fakePrices{}, uploads: dir,
		private: &testPrivate{Private: storage.Private{Root: t.TempDir()}}, mail: &fakeStaffMail{}}
	a := &Admin{Store: e.store, Files: files, Cache: e.purges, SiteDir: site, Prices: e.prices, Private: e.private,
		Uploader:   &services.ImageUploader{Store: files, MaxFiles: 1, MaxBytes: 10 << 20},
		Sessions:   &auth.Sessions{Store: e.store},
		Accounts:   e.store,
		StaffMail:  e.mail,
		TwoStepBox: testBox(t)}
	e.adm = a
	// A staff row, so what the admin writes can name them. The address is
	// new each time, as other packages' tests may add an Ada at once.
	admin := &auth.User{Name: "Ada", Email: fmt.Sprintf("ada.%d@example.com", time.Now().UnixNano()), Role: auth.RoleOwner}
	if err := tx.QueryRow(ctx, "insert into users (email, name, role) values ($1, $2, 'owner') returning id", admin.Email, admin.Name).Scan(&admin.ID); err != nil {
		t.Fatal(err)
	}
	e.admin = admin
	inner := a.Handler()
	e.raw = inner
	e.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), admin)))
	})
	return e
}

func (e *env) do(method, path string, form url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	body := strings.NewReader("")
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

// upload posts an 800×600 PNG as each comma-separated file field.
func (e *env) upload(path string, fields map[string]string, file string) *httptest.ResponseRecorder {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var pic bytes.Buffer
	_ = png.Encode(&pic, img)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for _, name := range strings.Split(file, ",") {
		fw, _ := mw.CreateFormFile(name, "x.png")
		_, _ = fw.Write(pic.Bytes())
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func sameJSON(a []byte, b string) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal([]byte(b), &y)
	return reflect.DeepEqual(x, y)
}

func expect(t *testing.T, what string, w *httptest.ResponseRecorder, code int, contains ...string) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("%s: status %d, want %d; trigger %q; body %.400s", what, w.Code, code, w.Header().Get("HX-Trigger"), w.Body.String())
	}
	body := w.Body.String() + w.Header().Get("HX-Trigger") + w.Header().Get("HX-Redirect")
	for _, c := range contains {
		if !strings.Contains(body, c) {
			t.Fatalf("%s: response lacks %q: %.600s", what, c, body)
		}
	}
}

// category finds a blog category by name.
func (e *env) category(name string) repository.AdminCategory {
	e.t.Helper()
	cats, err := e.store.AdminBlogCategories(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name {
			return c
		}
	}
	e.t.Fatalf("no blog category %q in %+v", name, cats)
	return repository.AdminCategory{}
}

func TestEveryPageRenders(t *testing.T) {
	e := setup(t)
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Furniture"}}), 204, "Blog category created")
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Old sofas"}, "category_id": {e.category("Furniture").ID}, "summary": {"S"}, "content": {"<p>C</p>"}})
	expect(t, "post", w, 204)
	id := regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]

	pages := []string{"/admin", "/admin/", "/admin/blogs", "/admin/blogs/new", "/admin/blog-categories", "/admin/blog-categories/new",
		"/admin/blogs?q=sofa", "/admin/blog-categories/" + e.category("Furniture").ID + "/edit", "/admin/blogs/" + id + "/delete",
		"/admin/enquiries", "/admin/enquiries?status=spam&kind=quote&q=x&page=2"}
	for _, tab := range []string{"", "image", "seo"} {
		pages = append(pages, "/admin/blogs/"+id+"?tab="+tab)
	}
	for _, p := range pages {
		r := httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("GET %s = %d: %.300s", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"/admin/blogs/no-such-id", "/admin/blogs/00000000-0000-4000-8000-000000000000"} {
		if w := e.do("GET", p, nil); w.Code != 404 {
			t.Errorf("GET %s = %d", p, w.Code)
		}
	}
	// The edit pop-up says the record is gone (a 200, so the pop-up shows).
	expect(t, "unknown category", e.do("GET", "/admin/blog-categories/no-such-id/edit", nil), 200, "This record no longer exists")
}

func TestBlogCategories(t *testing.T) {
	e := setup(t)

	// The slug comes from the name; names and slugs are unique.
	expect(t, "create", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Garden Waste"}, "description": {"Leaves and branches."}}), 204, "Blog category created")
	c := e.category("Garden Waste")
	if c.Slug != "garden-waste" || c.Description != "Leaves and branches." {
		t.Fatalf("created %+v", c)
	}
	expect(t, "same name", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Garden Waste"}, "slug": {"other"}}), 422, "Already used")
	expect(t, "same slug", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Gardens"}, "slug": {"garden-waste"}}), 422, "Already used")
	expect(t, "bad slug", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Gardens"}, "slug": {"Not A Slug"}}), 422, "lower-case")

	expect(t, "edit form", e.do("GET", "/admin/blog-categories/"+c.ID+"/edit", nil), 200, "Garden Waste")
	expect(t, "edit", e.do("PATCH", "/admin/blog-categories/"+c.ID, url.Values{"name": {"Garden"}, "slug": {"garden"}}), 204, "Blog category updated")
	if c = e.category("Garden"); c.Slug != "garden" {
		t.Fatalf("edited %+v", c)
	}

	// A category with posts cannot be deleted: the schema would delete them too.
	expect(t, "post", e.do("POST", "/admin/blogs", url.Values{"title": {"Leaves"}, "category_id": {c.ID}, "summary": {"S"}, "content": {"<p>C</p>"}}), 204)
	expect(t, "in use", e.do("DELETE", "/admin/blog-categories/"+c.ID, nil), 409, "still in use")
	blogs, _ := e.store.AdminBlogs(context.Background())
	expect(t, "delete post", e.do("DELETE", "/admin/blogs/"+blogs[0].ID, nil), 204, "Post deleted")
	expect(t, "delete", e.do("DELETE", "/admin/blog-categories/"+c.ID, nil), 204, "Blog category deleted")
	expect(t, "gone", e.do("GET", "/admin/blog-categories/"+c.ID+"/edit", nil), 200, "no longer exists")
	if e.purges.n < 4 {
		t.Fatalf("page cache purged %d times", e.purges.n)
	}
}

func TestBlogLifecycle(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Furniture"}}), 204)
	cat := e.category("Furniture").ID

	expect(t, "empty", e.do("POST", "/admin/blogs", url.Values{"title": {"Old sofas"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p><br></p>"}}), 422, "Write the post")
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Old Sofas & Beds"}, "category_id": {cat}, "summary": {"Sum"},
		"content": {`<h2>Hi</h2><p>Body<img src=x onerror=alert(1)></p><script>x</script>`}})
	expect(t, "create", w, 204)
	id := regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	b, err := e.store.AdminBlog(ctx, id)
	if err != nil || b.Slug != "old-sofas-beds" || strings.Contains(b.Content, "script") || strings.Contains(b.Content, "onerror") {
		t.Fatalf("created %+v %v", b, err)
	}
	expect(t, "same slug", e.do("POST", "/admin/blogs", url.Values{"title": {"Old Sofas & Beds"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}}), 422, "Already used")
	// Addresses nginx or the CMS answer themselves: the post could never be opened.
	expect(t, "site address", e.do("POST", "/admin/blogs", url.Values{"title": {"Blog"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}}), 422, "The site uses this address itself")
	expect(t, "page address", e.do("POST", "/admin/blogs", url.Values{"title": {"House Clearance"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}}), 422, "A page of the website has this address")
	expect(t, "page address on edit", e.do("POST", "/admin/blogs/"+id+"/details", url.Values{"title": {"Old sofas"}, "slug": {"house-clearance"}, "category_id": {cat}, "summary": {"New"}, "content": {"<p>New</p>"}}), 422, "A page of the website has this address")
	expect(t, "details", e.do("POST", "/admin/blogs/"+id+"/details", url.Values{"title": {"Old sofas"}, "slug": {"old-sofas"}, "category_id": {cat}, "summary": {"New"}, "content": {"<p>New</p>"}}), 200, "Post saved")

	expect(t, "bad seo", e.do("POST", "/admin/blogs/"+id+"/seo", url.Values{"structured_data": {"{nope"}, "canonical_url": {"http://x"}}), 422, "Not valid JSON", "full https://")
	expect(t, "seo", e.do("POST", "/admin/blogs/"+id+"/seo", url.Values{"seo_title": {"Old sofas - Quickwasters"}, "meta_description": {"Where they go."},
		"structured_data": {`{"@type": "BlogPosting", "headline": "Old sofas"}`}}), 200, "SEO saved")
	b, _ = e.store.AdminBlog(ctx, id)
	if b.Slug != "old-sofas" || b.Summary != "New" || b.SEO.Title != "Old sofas - Quickwasters" || !sameJSON(b.SEO.StructuredData, `{"@type":"BlogPosting","headline":"Old sofas"}`) {
		t.Fatalf("after the tabs: %+v", b)
	}

	// A cover needs its alt text; the picture can't be left out the first time.
	expect(t, "cover without alt text", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": "  "}, "image"), 422, "Say what the picture shows.")
	expect(t, "alt text with no cover", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": "Sofas"}, "none"), 422, "Choose the picture to upload.")
	expect(t, "alt text too long", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": strings.Repeat("a", 301)}, "image"), 422, "Keep the alt text to 300 characters.")
	// A new cover image replaces the old one and its files; its file is named from its alt text.
	expect(t, "image", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": "Old sofas,  on a van"}, "image"), 200, "Cover image updated")
	first, _ := e.store.AdminBlog(ctx, id)
	if !regexp.MustCompile(`/public/images/blogs/`+id+`/old-sofas-on-a-van-[0-9a-f]{8}\.png$`).MatchString(first.ImageURL) || first.ImageAlt != "Old sofas, on a van" {
		t.Fatalf("cover: %q, alt %q", first.ImageURL, first.ImageAlt)
	}
	expect(t, "image again", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": "Old sofas"}, "image"), 200, "Cover image updated")
	// The alt text alone, keeping the picture.
	again, _ := e.store.AdminBlog(ctx, id)
	expect(t, "alt text alone", e.upload("/admin/blogs/"+id+"/image", map[string]string{"alt": "Two old sofas in our van"}, "none"), 200, "Alt text saved", `value="Two old sofas in our van"`)
	if b, _ := e.store.AdminBlog(ctx, id); b.ImageURL != again.ImageURL || b.ImageAlt != "Two old sofas in our van" {
		t.Fatalf("alt text alone: %q, %q", b.ImageURL, b.ImageAlt)
	}
	if files, _ := filepath.Glob(filepath.Join(e.uploads, "public/images/blogs", id, "*")); len(files) != 4 {
		t.Fatalf("replaced image not cleaned up: %v (first was %s)", files, first.ImageURL)
	}

	// Pictures for the post's text: kept with their alt text, named from it (or from the post's address), answered as
	// JSON for the editor.
	picture := func(name string, w *httptest.ResponseRecorder, wantName string) {
		t.Helper()
		var got struct {
			URL           string `json:"url"`
			Width, Height int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Width != 800 || got.Height != 600 ||
			!regexp.MustCompile(`^http://localhost/uploads/public/images/blogs/`+id+`/`+wantName+`-[0-9a-f]{8}\.png$`).MatchString(got.URL) {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	picture("picture", e.upload("/admin/blogs/"+id+"/pictures", map[string]string{"alt": "  An old sofa,  on the van "}, "image"), "an-old-sofa-on-the-van")
	picture("decorative picture", e.upload("/admin/blogs/"+id+"/pictures", map[string]string{"alt": ""}, "image"), "old-sofas")
	var alts []string
	rows, _ := e.tx.Query(ctx, "select alt from media where post_id = $1 order by created_at, alt desc", id)
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		alts = append(alts, a)
	}
	if strings.Join(alts, "|") != "An old sofa, on the van|" {
		t.Fatalf("pictures' rows: %q", alts)
	}
	expect(t, "alt text too long", e.upload("/admin/blogs/"+id+"/pictures", map[string]string{"alt": strings.Repeat("a", 301)}, "image"), 422, "Keep the alt text to 300 characters.")
	expect(t, "no picture", e.upload("/admin/blogs/"+id+"/pictures", map[string]string{"alt": "x"}, "other"), 422, "Choose one picture.")
	expect(t, "no such post", e.upload("/admin/blogs/00000000-0000-4000-8000-000000000000/pictures", map[string]string{"alt": "x"}, "image"), 404, "This post no longer exists.")
	if files, _ := filepath.Glob(filepath.Join(e.uploads, "public/images/blogs", id, "*")); len(files) != 12 {
		t.Fatalf("a cover and two pictures, each with 3 sizes: %v", files)
	}

	expect(t, "confirm", e.do("GET", "/admin/blogs/"+id+"/delete", nil), 200, "Delete Old sofas?", "/old-sofas/ will stop working")
	expect(t, "delete", e.do("DELETE", "/admin/blogs/"+id, nil), 204, "Post deleted")
	if _, err := e.store.AdminBlog(ctx, id); err == nil {
		t.Fatal("post still there")
	}
	if files, _ := filepath.Glob(filepath.Join(e.uploads, "public/images/blogs", id, "*")); len(files) != 0 {
		t.Fatalf("files left: %v", files)
	}
	if e.purges.n < 6 {
		t.Fatalf("page cache purged %d times", e.purges.n)
	}
}

// A new post is a draft. Publish puts it on the site, Back to draft takes it
// off after asking, and Preview draws it for staff whatever its status; each
// step is in the change log and empties the page cache.
func TestBlogPublishing(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// The admin's clock, a minute before the test's transaction began: the
	// database's now() is when it began.
	now := time.Now().Add(-time.Minute).Truncate(time.Minute)
	e.adm.Now = func() time.Time { return now }
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Furniture"}}), 204, "Blog category created")
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Old sofas"}, "category_id": {e.category("Furniture").ID}, "summary": {"S"}, "content": {"<p>C</p>"}})
	if f := flashOf(t, w); f.Message != "Draft saved. Add its pictures, cover and SEO fields, then publish it." {
		t.Errorf("toast %+v", f)
	}
	id := regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	page := "/admin/blogs/" + id
	expect(t, "a draft's page", e.get(page), 200, ">Draft<", `href="`+page+`/preview"`, `hx-get="`+page+`/publish"`, "Publish")
	expect(t, "the list", e.get("/admin/blogs"), 200, ">Draft<", `href="`+page+`/preview"`)
	logged := func(action string) string {
		t.Helper()
		var s string
		_ = e.tx.QueryRow(ctx, "select summary from audit_log where action = $1 and subject_id = $2 order by id desc limit 1", action, id).Scan(&s)
		return s
	}
	post := func() *repository.AdminBlog {
		t.Helper()
		b, err := e.store.AdminBlog(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	publish := func(at string) *httptest.ResponseRecorder {
		t.Helper()
		return e.do("POST", page+"/publish", url.Values{"published_at": {at}})
	}

	// The Publish box: now, in London time, unless changed. Dates it refuses.
	expect(t, "the Publish box", e.get(page+"/publish"), 200, "Publish the post", `type="datetime-local" name="published_at" value="`+views.DateTimeInput(now)+`"`, ">Publish<")
	for at, problem := range map[string]string{
		"":                 "Choose the date and time it goes out.",
		"soon":             "That isn&#39;t a date and time.",
		"1999-12-31T23:00": "Choose a date from 2000 on.",
		views.DateTimeInput(now.AddDate(3, 0, 0)): "Choose a date in the next two years.",
	} {
		expect(t, "publish at "+at, publish(at), 422, problem)
	}
	if b := post(); b.Status != repository.StatusDraft {
		t.Fatalf("a refused date published it: %+v", b)
	}

	purged := e.purges.n
	w = publish(views.DateTimeInput(now))
	expect(t, "publish", w, 204)
	if w.Header().Get("HX-Redirect") != page || flashOf(t, w).Message != "Published: the post is on the site at /old-sofas/, dated "+views.Day(now)+"." {
		t.Errorf("after publishing: %q, %+v", w.Header().Get("HX-Redirect"), flashOf(t, w))
	}
	if b := post(); b.Status != repository.StatusPublished || b.Scheduled || !b.PublishedAt.Equal(now) || logged("post.publish") != "Published the post “Old sofas”" || e.purges.n != purged+1 {
		t.Fatalf("published: %+v; log %q; purged %d", b, logged("post.publish"), e.purges.n-purged)
	}
	// Its date saved unchanged: nothing changes, nothing is recorded.
	purged = e.purges.n
	w = publish(views.DateTimeInput(now))
	if f := flashOf(t, w); w.Code != 204 || f.Message != "Nothing changed: the post keeps its date." || e.purges.n != purged {
		t.Errorf("the same date: %d, %+v, purged %d", w.Code, f, e.purges.n-purged)
	}
	if n := countLog(t, e, id, "post.date"); n != 0 {
		t.Errorf("the same date was recorded %d times", n)
	}
	expect(t, "a published post's page", e.get(page), 200, ">Published "+views.Day(now)+"<", `href="/old-sofas/"`, `hx-get="`+page+`/publish"`, "Change date", `hx-get="`+page+`/unpublish"`, "Back to draft")
	expect(t, "the Change date box", e.get(page+"/publish"), 200, "Change the date", `value="`+views.DateTimeInput(now)+`"`, ">Save date<")

	// A date to come schedules it: off the site until then.
	soon := now.Add(3 * time.Hour)
	w = publish(views.DateTimeInput(soon))
	expect(t, "schedule", w, 204)
	if f := flashOf(t, w); f.Message != "Scheduled: the post goes out on "+views.Day(soon)+" at "+views.Clock(soon)+", London time." {
		t.Errorf("toast %+v", f)
	}
	if b := post(); !b.Scheduled || !b.PublishedAt.Equal(soon) || logged("post.date") != "Changed the date of the post “Old sofas” to "+views.DateTime(soon) {
		t.Fatalf("scheduled: %+v; log %q", b, logged("post.date"))
	}
	expect(t, "a scheduled post's page", e.get(page), 200, ">Scheduled "+views.DateTime(soon)+"<", `href="`+page+`/preview"`, "Change date", "Back to draft")
	expect(t, "the list", e.get("/admin/blogs"), 200, ">Scheduled "+views.DateTime(soon)+"<", `href="`+page+`/preview"`)

	// Back to draft stops it going out; publishing again offers its date.
	expect(t, "asks first", e.get(page+"/unpublish"), 200, "Keep Old sofas as a draft?", "It won&#39;t go out on "+views.Day(soon)+" at "+views.Clock(soon)+", London time.")
	w = e.do("POST", page+"/unpublish", nil)
	expect(t, "back to draft", w, 204)
	if f := flashOf(t, w); f.Message != "Back to draft: the post won't go out." {
		t.Errorf("toast %+v", f)
	}
	if b := post(); b.Status != repository.StatusDraft || !b.PublishedAt.Equal(soon) || logged("post.unpublish") != "Stopped the post “Old sofas” going out on "+views.DateTime(soon) {
		t.Fatalf("back to draft: %+v; log %q", b, logged("post.unpublish"))
	}
	expect(t, "the Publish box, with its date", e.get(page+"/publish"), 200, "Publish the post", `value="`+views.DateTimeInput(soon)+`"`)
	expect(t, "schedule again", publish(views.DateTimeInput(soon)), 204)
	if logged("post.schedule") != "Scheduled the post “Old sofas” for "+views.DateTime(soon) {
		t.Fatalf("log %q", logged("post.schedule"))
	}

	// An old date puts it on the site with that date.
	old := time.Date(2021, 3, 4, 10, 30, 0, 0, views.London)
	w = publish("2021-03-04T10:30")
	if f := flashOf(t, w); w.Code != 204 || f.Message != "Published: the post is on the site at /old-sofas/, dated 4 Mar 2021." {
		t.Errorf("an old date: %d, %+v", w.Code, f)
	}
	if b := post(); b.Scheduled || !b.PublishedAt.Equal(old) || logged("post.date") != "Changed the date of the post “Old sofas” to 4 Mar 2021, 10:30" {
		t.Fatalf("an old date: %+v; log %q", b, logged("post.date"))
	}
	// A date with seconds, as the posts moved from WordPress have: the box
	// shows its minute, and saving that keeps the seconds.
	old = old.Add(42 * time.Second)
	if _, err := e.tx.Exec(ctx, "update blog_posts set published_at = $2 where id = $1", id, old); err != nil {
		t.Fatal(err)
	}
	expect(t, "the box, to the minute", e.get(page+"/publish"), 200, `value="2021-03-04T10:30"`)
	if w = publish("2021-03-04T10:30"); flashOf(t, w).Message != "Nothing changed: the post keeps its date." || !post().PublishedAt.Equal(old) {
		t.Errorf("an imported date saved: %+v, %v", flashOf(t, w), post().PublishedAt)
	}

	expect(t, "asks first", e.get(page+"/unpublish"), 200, "Take Old sofas off the site?", "/old-sofas/ will show", `hx-post="`+page+`/unpublish"`)
	purged = e.purges.n
	w = e.do("POST", page+"/unpublish", nil)
	expect(t, "back to draft", w, 204)
	if f := flashOf(t, w); f.Message != "Back to draft: the post is off the site." {
		t.Errorf("toast %+v", f)
	}
	if b := post(); b.Status != repository.StatusDraft || !b.PublishedAt.Equal(old) || logged("post.unpublish") != "Took the post “Old sofas” off the site" || e.purges.n != purged+1 {
		t.Fatalf("back to draft: %+v; log %q", b, logged("post.unpublish"))
	}
	expect(t, "a draft again", e.do("POST", page+"/unpublish", nil), 204)
	if e.purges.n != purged+1 {
		t.Error("a draft taken off the site again changed something")
	}

	// Preview: the post's page, drawn by the site with a note; none without the site's drawing.
	expect(t, "no preview", e.get(page+"/preview"), 404)
	var drawn *repository.Blog
	var note string
	e.adm.Preview = func(w http.ResponseWriter, _ *http.Request, b *repository.Blog, n string) {
		drawn, note = b, n
		w.WriteHeader(http.StatusOK)
	}
	expect(t, "preview", e.get(page+"/preview"), 200)
	if drawn == nil || drawn.Title != "Old sofas" || drawn.CategoryName != "Furniture" || note != "Preview of a draft: visitors can't see this post until it's published." {
		t.Fatalf("preview of %+v with %q", drawn, note)
	}
	expect(t, "schedule", publish(views.DateTimeInput(soon)), 204)
	expect(t, "preview", e.get(page+"/preview"), 200)
	if note != "Preview: this post goes out on "+views.Day(soon)+" at "+views.Clock(soon)+", London time. Visitors can't see it until then." {
		t.Errorf("a scheduled post's preview says %q", note)
	}
	expect(t, "publish", publish(views.DateTimeInput(now)), 204)
	expect(t, "preview", e.get(page+"/preview"), 200)
	if note != "Preview: this post is on the site, as shown here." {
		t.Errorf("a published post's preview says %q", note)
	}
	expect(t, "no such post", e.get("/admin/blogs/00000000-0000-4000-8000-000000000000/preview"), 404)
	expect(t, "publish no such post", e.do("POST", "/admin/blogs/00000000-0000-4000-8000-000000000000/publish", url.Values{"published_at": {views.DateTimeInput(now)}}), 404)
	expect(t, "the Publish box of no such post", e.get("/admin/blogs/00000000-0000-4000-8000-000000000000/publish"), 200, "This record no longer exists")
}

// countLog is how many changes of action the log has for subject.
func countLog(t *testing.T, e *env, subject, action string) int {
	t.Helper()
	var n int
	if err := e.tx.QueryRow(context.Background(), "select count(*) from audit_log where action = $1 and subject_id = $2", action, subject).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The sidebar: the blog's categories open from the posts page and mark Blog posts in the menu, and the foot links to
// Your account and the website.
func TestSidebarMenu(t *testing.T) {
	e := setup(t)
	expect(t, "the posts page", e.get("/admin/blogs"), 200, `href="/admin/blog-categories"`, "Categories", "New post",
		`href="/admin/blogs" class="active"`)
	categories := e.get("/admin/blog-categories")
	expect(t, "the categories page", categories, 200, `class="back-link" href="/admin/blogs"`, "All posts",
		`href="/admin/blogs" class="active"`, `<span class="eyebrow">Blog posts</span>`)
	if strings.Contains(categories.Body.String(), `<span>Blog categories</span>`) {
		t.Error("the categories have a link of their own in the menu")
	}
	account := e.get("/admin/account")
	expect(t, "Your account", account, 200, `class="sidebar-user active" href="/admin/account"`, "<span>Your account</span>",
		`href="/" target="_blank" rel="noopener" aria-label="View the website"`, `<span class="eyebrow">Account</span>`)
	if strings.Contains(account.Body.String(), `class="active" title="Your account"`) {
		t.Error("Your account has a link in the menu too")
	}
	expect(t, "Settings", e.get("/admin/settings"), 200, `<span class="eyebrow">Admin</span>`)
}

// The forms that edit something warn before the page is left with changes not saved (admin.js): the post's three tabs,
// Settings, the availability bar, the gallery's, the account name, an enquiry's note, and the price and reply boxes.
func TestEditingFormsWarnBeforeLeaving(t *testing.T) {
	e := setup(t)
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Furniture"}}), 204)
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Old sofas"}, "category_id": {e.category("Furniture").ID}, "summary": {"S"}, "content": {"<p>C</p>"}})
	post := "/admin/blogs/" + regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	quote := strconv.FormatInt(e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com"}), 10)
	for page, want := range map[string]int{
		"/admin/blogs/new": 1, post: 1, post + "?tab=image": 1, post + "?tab=seo": 1, "/admin/settings": 2, "/admin/availability": 1,
		"/admin/gallery/new": 1, "/admin/account": 1, "/admin/enquiries/" + quote: 1, "/admin/enquiries/" + quote + "/price": 1,
		"/admin/enquiries/" + quote + "/reply": 1,
	} {
		if n := strings.Count(e.get(page).Body.String(), "<form data-unsaved-warning "); n != want {
			t.Errorf("%s: %d forms warn before leaving, want %d", page, n, want)
		}
	}
}

// The posts list: 25 to a page, with filters by status (a draft, a post dated to come, one on the site), by category
// and by missing SEO fields, beside the search; each page keeps the filter.
func TestBlogListFiltersAndPages(t *testing.T) {
	e := setup(t)
	expect(t, "categories", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Zq Furniture"}}), 204)
	expect(t, "categories", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Zq Garden"}}), 204)
	furniture, garden := e.category("Zq Furniture").ID, e.category("Zq Garden").ID
	post := func(title string) string {
		w := e.do("POST", "/admin/blogs", url.Values{"title": {title}, "category_id": {furniture}, "summary": {"S"}, "content": {"<p>C</p>"}})
		return regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	}
	post("Zq draft post")
	soon := post("Zq scheduled post")
	live := post("Zq live post")
	expect(t, "schedule", e.do("POST", "/admin/blogs/"+soon+"/publish", url.Values{"published_at": {views.DateTimeInput(time.Now().Add(48 * time.Hour))}}), 204)
	expect(t, "publish", e.do("POST", "/admin/blogs/"+live+"/publish", url.Values{"published_at": {views.DateTimeInput(time.Now())}}), 204)
	e.exec("update blog_posts set seo_title = 'T', meta_description = 'D' where id = $1", live)

	for query, want := range map[string][]string{
		"q=zq":                             {"Zq draft post", "Zq scheduled post", "Zq live post"},
		"q=zq&status=draft":                {"Zq draft post"},
		"q=zq&status=scheduled":            {"Zq scheduled post"},
		"q=zq&status=published":            {"Zq live post"},
		"q=zq&seo=missing":                 {"Zq draft post", "Zq scheduled post"},
		"q=zq&category=" + furniture:       {"Zq draft post", "Zq scheduled post", "Zq live post"},
		"q=zq&category=" + garden:          {},
		"q=zq&status=nonsense&seo=nothing": {"Zq draft post", "Zq scheduled post", "Zq live post"},
	} {
		body := e.get("/admin/blogs?" + query).Body.String()
		for _, title := range []string{"Zq draft post", "Zq scheduled post", "Zq live post"} {
			if strings.Contains(body, ">"+title+"<") != slices.Contains(want, title) {
				t.Errorf("%s: %q shown %v", query, title, !slices.Contains(want, title))
			}
		}
		if len(want) == 0 && !strings.Contains(body, "No matches") {
			t.Errorf("%s: no empty state", query)
		}
	}

	// 27 more drafts: page 1 holds 25, page 2 the rest, and the pages keep the filter.
	e.exec("insert into blog_posts (title, slug, category_id) select 'Zq page ' || lpad(i::text, 2, '0'), 'zq-page-' || i, $1 from generate_series(1, 27) i", furniture)
	w := e.get("/admin/blogs?q=zq+page")
	expect(t, "page 1", w, 200, "27 posts", "Page 1 of 2", `href="/admin/blogs?page=2&amp;q=zq+page"`)
	if n := strings.Count(w.Body.String(), `class="thumb-cell"`); n != 25 {
		t.Errorf("page 1 holds %d posts", n)
	}
	w = e.get("/admin/blogs?q=zq+page&page=2")
	if n := strings.Count(w.Body.String(), `class="thumb-cell"`); n != 2 || !strings.Contains(w.Body.String(), "Page 2 of 2") {
		t.Errorf("page 2 holds %d posts", n)
	}
	expect(t, "a status keeps its pages", e.get("/admin/blogs?q=zq&status=draft"), 200, "28 posts", `href="/admin/blogs?page=2&amp;q=zq&amp;status=draft"`)
}

// A post's address changed while it's on the site: its old address sends visitors on to the new one, the rules that
// led to the old one lead to the new one, and a rule at the new address goes. A draft's change adds no rule.
func TestPostAddressChangeRedirects(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {"Zq Moves"}}), 204)
	cat := e.category("Zq Moves").ID
	w := e.do("POST", "/admin/blogs", url.Values{"title": {"Zq moving post"}, "slug": {"zq-old-address"}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}})
	id := regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	save := func(slug string) *httptest.ResponseRecorder {
		return e.do("POST", "/admin/blogs/"+id+"/details", url.Values{"title": {"Zq moving post"}, "slug": {slug}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}})
	}
	rule := func(from string) string {
		var to string
		if err := e.tx.QueryRow(ctx, "select to_url from redirects where from_path = $1", from).Scan(&to); err != nil {
			return ""
		}
		return to
	}

	// A draft: no rule.
	expect(t, "a draft's new address", save("zq-draft-address"), 200, "Post saved")
	if rule("/zq-old-address/") != "" {
		t.Error("a draft's old address got a rule")
	}
	save("zq-old-address")
	expect(t, "publish", e.do("POST", "/admin/blogs/"+id+"/publish", url.Values{"published_at": {views.DateTimeInput(time.Now())}}), 204)
	e.exec("insert into redirects (from_path, to_url) values ('/zq-older-link/', '/zq-old-address/'), ('/zq-new-address/', '/zq-elsewhere/')")

	w = save("zq-new-address")
	expect(t, "moved", w, 200)
	if !strings.Contains(w.Header().Get("HX-Trigger"), "Post saved. /zq-old-address/ now sends visitors to /zq-new-address/") {
		t.Errorf("the toast: %s", w.Header().Get("HX-Trigger"))
	}
	if rule("/zq-old-address/") != "/zq-new-address/" || rule("/zq-older-link/") != "/zq-new-address/" || rule("/zq-new-address/") != "" {
		t.Errorf("rules: old %q, older %q, new %q", rule("/zq-old-address/"), rule("/zq-older-link/"), rule("/zq-new-address/"))
	}
	var logged int
	if err := e.tx.QueryRow(ctx, "select count(*) from audit_log where action = 'redirect.create' and summary like '%from /zq-old-address/ to /zq-new-address/, as the post%'").Scan(&logged); err != nil || logged != 1 {
		t.Errorf("the change log holds %d such redirects (%v)", logged, err)
	}

	// Back to the old address: it's the post's again, and the one it left sends visitors on.
	save("zq-old-address")
	if rule("/zq-old-address/") != "" || rule("/zq-new-address/") != "/zq-old-address/" || rule("/zq-older-link/") != "/zq-old-address/" {
		t.Errorf("back: old %q, new %q, older %q", rule("/zq-old-address/"), rule("/zq-new-address/"), rule("/zq-older-link/"))
	}
}
