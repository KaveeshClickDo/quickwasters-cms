//go:build pg

package blogimport

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"quickwasters-cms/db"
)

// scratch is a new, migrated database, dropped when the test ends: the import
// commits, and the other database tests expect no rows of anyone else's.
func scratch(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	main, err := db.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(main.Close)
	name := fmt.Sprintf("qw_blogimport_test_%d", time.Now().UnixNano())
	if _, err := main.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create a scratch database (the test user needs CREATEDB): %v", err)
	}
	t.Cleanup(func() { _, _ = main.Exec(context.Background(), "drop database if exists "+name+" with (force)") })
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

const testExport = `{
 "categories": [
  {"slug": "recycling", "name": "Recycling", "description": "", "seo": {"title": "Recycling - Quickwasters", "description": ""}},
  {"slug": "waste-facts", "name": "Waste Facts", "description": "", "seo": {"title": "Waste Facts - Quickwasters", "description": ""}},
  {"slug": "winter-rubbish-clearance", "name": "Winter Rubbish Clearance", "description": "", "seo": {"title": "Winter Rubbish Clearance - Quickwasters", "noindex": true}}
 ],
 "posts": [
  {"wp_id": 319, "slug": "recycling-what-you-know", "url": "https://www.quickwasters.co.uk/recycling-what-you-know/", "import": true,
   "title": "Recycling What You Don’t Know…", "published_at": "2016-09-07T12:03:50Z", "content_updated_at": "2025-01-25T03:50:25Z",
   "main_category": "waste-facts", "categories": ["recycling", "waste-facts"],
   "cover_image": {"url": "https://www.quickwasters.co.uk/wp-content/uploads/2016/09/a.jpg", "alt": "Recycling bins"},
   "seo": {"title": "Recycling What You Don't Know… - Quickwasters", "description": "Surprising facts about recycling.",
     "canonical_url": "https://www.quickwasters.co.uk/recycling-what-you-know/", "robots": "max-image-preview:large",
     "og_image": "https://www.quickwasters.co.uk/wp-content/uploads/2016/09/a.jpg"},
   "content_html": "<p><img class=\"wp-image-321 alignright\" src=\"http://www.quickwasters.co.uk/wp-content/uploads/2016/09/a.jpg\" alt=\"Bins\"></p><p>Read <a href=\"https://www.quickwasters.co.uk/old/\">this</a>.</p><aside><p>Need rubbish removed in London?</p><p>From £60.</p></aside>"},
  {"wp_id": 5718, "slug": "importance-of-reduce-reuse-recycle", "url": "https://www.quickwasters.co.uk/importance-of-reduce-reuse-recycle/", "import": true,
   "title": "Importance Of Reduce, Reuse, Recycle", "published_at": "2024-08-05T09:37:47Z", "content_updated_at": "2025-01-25T03:49:38Z",
   "main_category": "recycling", "categories": ["recycling"], "cover_image": null,
   "seo": {"title": "Importance Of Reduce, Reuse, Recycle - Quickwasters", "description": "The effects of climate change.",
     "canonical_url": "https://www.quickwasters.co.uk/importance-of-reduce-reuse-recycle/"},
   "content_html": "<p>The effects and impacts of climate change.</p>"},
  {"wp_id": 131, "slug": "house-clearance", "url": "https://www.quickwasters.co.uk/house-clearance/", "import": false,
   "title": "House Clearance", "content_html": "<p>A page answers here.</p>"}
 ]
}`

func TestImport(t *testing.T) {
	pool := scratch(t)
	ctx := context.Background()
	e, err := ReadExport(strings.NewReader(testExport))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Import(ctx, pool, e, testMap)
	if err != nil {
		t.Fatal(err)
	}
	if s.PostsAdded != 2 || s.PostsUpdated != 0 || s.Skipped != 1 || s.CategoriesAdded != 3 || s.Changes.QuoteBoxes != 1 || s.Changes.Redirected != 1 {
		t.Fatalf("first run: %+v", s)
	}

	var (
		title, summary, content, status, category, cover, coverAlt, seoTitle, metaDesc, canonical, share, author string
		published, updated, changed                                                                              time.Time
		noindex                                                                                                  bool
	)
	err = pool.QueryRow(ctx, `select b.title, b.summary, b.content, b.status, c.slug, b.cover_image_url, b.cover_image_alt,
			b.seo_title, b.meta_description, b.canonical_url, b.share_image_url, b.author_name, b.published_at, b.updated_at, b.content_updated_at, b.noindex
		from blog_posts b join blog_categories c on c.id = b.category_id where b.slug = 'recycling-what-you-know'`).
		Scan(&title, &summary, &content, &status, &category, &cover, &coverAlt, &seoTitle, &metaDesc, &canonical, &share, &author, &published, &updated, &changed, &noindex)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, got, want string }{
		{"title", title, "Recycling What You Don’t Know…"},
		{"summary (the SEO description)", summary, "Surprising facts about recycling."},
		{"status", status, "published"},
		{"main category", category, "waste-facts"},
		{"cover", cover, "/wp-content/uploads/2016/09/a.jpg"},
		{"cover alt", coverAlt, "Recycling bins"},
		{"SEO title (the brand spelled the site's way)", seoTitle, "Recycling What You Don't Know… - Quick Wasters"},
		{"meta description", metaDesc, "Surprising facts about recycling."},
		{"canonical (its own address, which the CMS writes)", canonical, ""},
		{"share image (the cover, which the CMS uses)", share, ""},
		{"byline (the business, shown by the blog pages)", author, ""},
		{"content", content, `<p><img class="alignright" src="/wp-content/uploads/2016/09/a.jpg" alt="Bins"/></p><p>Read <a href="/new/">this</a>.</p>`},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
	if !published.Equal(time.Date(2016, 9, 7, 12, 3, 50, 0, time.UTC)) || !updated.Equal(time.Date(2025, 1, 25, 3, 50, 25, 0, time.UTC)) || !changed.Equal(updated) || noindex {
		t.Errorf("published %v, updated %v, content changed %v, noindex %v", published, updated, changed, noindex)
	}
	var also string
	if err := pool.QueryRow(ctx, `select string_agg(c.slug, ',') from blog_post_categories pc
		join blog_categories c on c.id = pc.category_id join blog_posts b on b.id = pc.post_id
		where b.slug = 'recycling-what-you-know'`).Scan(&also); err != nil || also != "recycling" {
		t.Errorf("further categories: %q (%v)", also, err)
	}

	// Again: the same rows, updated, and nothing twice.
	s, err = Import(ctx, pool, e, testMap)
	if err != nil {
		t.Fatal(err)
	}
	if s.PostsAdded != 0 || s.PostsUpdated != 2 || s.CategoriesAdded != 0 || s.CategoriesUp != 3 {
		t.Fatalf("second run: %+v", s)
	}
	var posts, cats, links int
	if err := pool.QueryRow(ctx, `select (select count(*) from blog_posts), (select count(*) from blog_categories),
		(select count(*) from blog_post_categories)`).Scan(&posts, &cats, &links); err != nil || posts != 2 || cats != 3 || links != 1 {
		t.Errorf("after two runs: %d posts, %d categories, %d further categories (%v)", posts, cats, links, err)
	}
}

// One bad post stops the import before anything is written.
func TestImportWritesNothingOnError(t *testing.T) {
	pool := scratch(t)
	ctx := context.Background()
	bad := strings.Replace(testExport, `<p>The effects and impacts of climate change.</p>`, `<p>The effects.</p><object>Lost words</object>`, 1)
	e, err := ReadExport(strings.NewReader(bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, pool, e, testMap); err == nil || !strings.Contains(err.Error(), "importance-of-reduce-reuse-recycle") {
		t.Fatalf("got %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "select (select count(*) from blog_posts) + (select count(*) from blog_categories)").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows written (%v)", n, err)
	}
}
