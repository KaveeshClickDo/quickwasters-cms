//go:build pg

package admin

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/web/admin/views"
)

// fakeNotices keeps the addresses search engines were told of.
type fakeNotices struct{ told [][]string }

func (f *fakeNotices) Changed(paths ...string) { f.told = append(f.told, paths) }

// take is what was told since the last take: each notice's addresses, sorted,
// one notice a line.
func (f *fakeNotices) take() string {
	var lines []string
	for _, p := range f.told {
		s := slices.Clone(p)
		slices.Sort(s)
		lines = append(lines, strings.Join(slices.Compact(s), " "))
	}
	f.told = nil
	return strings.Join(lines, "\n")
}

// TestBlogIndexNow: search engines are told of a post's pages when what
// visitors see changes: it goes on the site or comes off, or its words,
// address, category, cover, or search title and description change. Not for
// drafts or scheduled posts, or a change readers don't see.
func TestBlogIndexNow(t *testing.T) {
	e := setup(t)
	now := time.Now().Add(-time.Minute).Truncate(time.Minute) // before the database's now()
	e.adm.Now = func() time.Time { return now }
	notices := &fakeNotices{}
	e.adm.IndexNow = notices
	for _, name := range []string{"Furniture", "Beds"} {
		expect(t, "category", e.do("POST", "/admin/blog-categories", url.Values{"name": {name}}), 204)
	}
	furniture, beds := e.category("Furniture").ID, e.category("Beds").ID
	create := func(title string, cat string) string {
		t.Helper()
		w := e.do("POST", "/admin/blogs", url.Values{"title": {title}, "category_id": {cat}, "summary": {"S"}, "content": {"<p>C</p>"}})
		expect(t, "create", w, 204)
		return "/admin/blogs/" + regexp.MustCompile(`/admin/blogs/([^?]+)`).FindStringSubmatch(w.Header().Get("HX-Redirect"))[1]
	}
	step := func(what string, w *httptest.ResponseRecorder, code int, want string) {
		t.Helper()
		expect(t, what, w, code)
		if got := notices.take(); got != want {
			t.Errorf("%s told search engines %q, want %q", what, got, want)
		}
	}
	details := func(slug, cat, content string) url.Values {
		return url.Values{"title": {"Old sofas"}, "slug": {slug}, "category_id": {cat}, "summary": {"S"}, "content": {content}}
	}
	publish := func(at time.Time) url.Values { return url.Values{"published_at": {views.DateTimeInput(at)}} }

	page := create("Old sofas", furniture)
	step("a draft's new words", e.do("POST", page+"/details", details("old-sofas", furniture, "<p>New</p>")), 200, "")
	step("scheduled", e.do("POST", page+"/publish", publish(now.Add(3*time.Hour))), 204, "")
	step("a scheduled post's new words", e.do("POST", page+"/details", details("old-sofas", furniture, "<p>Newer</p>")), 200, "")
	pages := "/blog/ /category/furniture/ /old-sofas/"
	step("published", e.do("POST", page+"/publish", publish(now)), 204, pages)

	// On the site: what readers get.
	step("saved with no change", e.do("POST", page+"/details", details("old-sofas", furniture, "<p>Newer</p>")), 200, "")
	step("new markup", e.do("POST", page+"/details", details("old-sofas", furniture, `<p class="ql-align-center"><span>Newer</span></p>`)), 200, "")
	step("new words", e.do("POST", page+"/details", details("old-sofas", furniture, "<p>Newest</p>")), 200, pages)
	step("a new category", e.do("POST", page+"/details", details("old-sofas", beds, "<p>Newest</p>")), 200, "/blog/ /category/beds/ /category/furniture/ /old-sofas/")
	step("a new address", e.do("POST", page+"/details", details("old-sofas-beds", beds, "<p>Newest</p>")), 200, "/blog/ /category/beds/ /old-sofas-beds/ /old-sofas/")
	pages = "/blog/ /category/beds/ /old-sofas-beds/"
	step("a search title and description", e.do("POST", page+"/seo", url.Values{"seo_title": {"Old sofas"}, "meta_description": {"Where they go."}}), 200, "/old-sofas-beds/")
	step("only a canonical address", e.do("POST", page+"/seo", url.Values{"seo_title": {"Old sofas"}, "meta_description": {"Where they go."},
		"canonical_url": {"https://www.example.com/old-sofas/"}}), 200, "")
	step("a new cover", e.upload(page+"/image", map[string]string{"alt": "Old sofas"}, "image"), 200, pages)
	step("the cover's alt text", e.upload(page+"/image", map[string]string{"alt": "Two old sofas"}, "none"), 200, "")
	step("an old date", e.do("POST", page+"/publish", publish(time.Date(2021, 3, 4, 10, 30, 0, 0, views.London))), 204, pages)
	step("the same date again", e.do("POST", page+"/publish", publish(time.Date(2021, 3, 4, 10, 30, 0, 0, views.London))), 204, "")

	// Off the site.
	step("a date to come", e.do("POST", page+"/publish", publish(now.Add(3*time.Hour))), 204, pages)
	step("back to draft before it goes out", e.do("POST", page+"/unpublish", nil), 204, "")
	step("published again", e.do("POST", page+"/publish", publish(now)), 204, pages)
	step("back to draft", e.do("POST", page+"/unpublish", nil), 204, pages)
	step("a draft deleted", e.do("DELETE", page, nil), 204, "")
	other := create("Beds", beds)
	step("published", e.do("POST", other+"/publish", publish(now)), 204, "/beds/ /blog/ /category/beds/")
	step("deleted", e.do("DELETE", other, nil), 204, "/beds/ /blog/ /category/beds/")

	// IndexNow off: nothing told, and nothing fails.
	e.adm.IndexNow = nil
	third := create("Chairs", furniture)
	expect(t, "published with IndexNow off", e.do("POST", third+"/publish", publish(now)), 204)
	expect(t, "deleted with IndexNow off", e.do("DELETE", third, nil), 204)
}
