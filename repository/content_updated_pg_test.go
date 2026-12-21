//go:build pg

package repository

import (
	"context"
	"testing"
	"time"
)

// TestBlogContentUpdated: a post's last-changed date, for the sitemap's lastmod
// and its page's dateModified, moves when what readers or search engines get
// changes, not on every save.
func TestBlogContentUpdated(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	cat := addCategory(t, p, "Furniture", "furniture")
	other := addCategory(t, p, "Beds", "beds")
	out := time.Date(2020, 6, 1, 9, 0, 0, 0, time.UTC) // when it went out
	id := addPost(t, p, tx, "sofas", cat, out)
	old := time.Date(2020, 1, 1, 9, 0, 0, 0, time.UTC) // when its content last changed, before each step
	var start time.Time                                // now(), all through this transaction
	if err := tx.QueryRow(ctx, "select now()").Scan(&start); err != nil {
		t.Fatal(err)
	}
	setOld := func() {
		t.Helper()
		if _, err := tx.Exec(ctx, "update blog_posts set content_updated_at = $2 where id = $1", id, old); err != nil {
			t.Fatal(err)
		}
	}
	// expect checks the last-changed date moved, or didn't, and that the
	// sitemap (the post and its category) and the page's dateModified give it,
	// or the day the post went out when that's later. Then it's set back.
	expect := func(what string, moved bool) {
		t.Helper()
		var changed time.Time
		if err := tx.QueryRow(ctx, "select content_updated_at from blog_posts where id = $1", id).Scan(&changed); err != nil {
			t.Fatal(err)
		}
		sm, err := p.Sitemap(ctx)
		if err != nil || len(sm.Blogs) != 1 || len(sm.BlogCategories) != 1 {
			t.Fatalf("%s: sitemap %+v, %v", what, sm, err)
		}
		b, err := p.BlogBySlug(ctx, "sofas")
		if err != nil {
			t.Fatal(err)
		}
		want := out
		if moved {
			want = start
		}
		switch {
		case moved && !changed.Equal(start):
			t.Errorf("%s: last changed %v, want now", what, changed)
		case !moved && !changed.Equal(old):
			t.Errorf("%s moved the last-changed date to %v", what, changed)
		case !sm.Blogs[0].LastMod.Equal(want) || !sm.BlogCategories[0].LastMod.Equal(want) || !b.ModifiedAt.Equal(want):
			t.Errorf("%s: sitemap %v, its category %v, the page's dateModified %v; want %v", what, sm.Blogs[0].LastMod, sm.BlogCategories[0].LastMod, b.ModifiedAt, want)
		}
		setOld()
	}
	setOld()
	expect("nothing", false)

	save := func(in BlogInput) {
		t.Helper()
		if _, err := p.AdminSaveBlog(ctx, id, in); err != nil {
			t.Fatal(err)
		}
	}
	words := BlogInput{Title: "Post sofas", Slug: "sofas", CategoryID: cat, Summary: "About sofas.", Content: "<p>Text.</p>"}
	save(words)
	expect("a save with no change", false)
	markup := words
	markup.Content, markup.CategoryID = `<p class="ql-align-center"><span>Text.</span></p>`, other
	save(markup)
	expect("new markup and category", false)
	changed := words
	changed.Content = "<p>Text, and more.</p>"
	save(changed)
	expect("new words", true)
	changed.Title = "Old sofas"
	save(changed)
	expect("a new title", true)
	changed.Summary = "All about old sofas."
	save(changed)
	expect("a new summary", true)

	if _, err := p.AdminSetBlogImage(ctx, id, "/uploads/sofa.webp", "A sofa"); err != nil {
		t.Fatal(err)
	}
	expect("a new cover", true)
	if err := p.AdminSetBlogImageAlt(ctx, id, "An old sofa"); err != nil {
		t.Fatal(err)
	}
	expect("the cover's alt text", false)
	if _, err := p.AdminSetBlogImage(ctx, id, "/uploads/sofa.webp", "A sofa again"); err != nil {
		t.Fatal(err)
	}
	expect("the same cover with new alt text", false)

	seo := SEOInput{Title: "Old sofas | Quick Wasters", Description: "How we take old sofas."}
	if err := p.AdminSaveBlogSEO(ctx, id, seo); err != nil {
		t.Fatal(err)
	}
	expect("a new search title and description", true)
	seo.Canonical = "https://example.com/sofas/"
	if err := p.AdminSaveBlogSEO(ctx, id, seo); err != nil {
		t.Fatal(err)
	}
	expect("a canonical address", false)
	seo.Description = "How we take old sofas away."
	if err := p.AdminSaveBlogSEO(ctx, id, seo); err != nil {
		t.Fatal(err)
	}
	expect("a new description", true)

	if err := p.AdminUnpublishBlog(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminPublishBlog(ctx, id, out); err != nil {
		t.Fatal(err)
	}
	expect("back to draft and published again", false)

	// A post that went out after its content last changed: that day.
	later := start.Add(-time.Hour)
	if err := p.AdminPublishBlog(ctx, id, later); err != nil {
		t.Fatal(err)
	}
	if sm, err := p.Sitemap(ctx); err != nil || !sm.Blogs[0].LastMod.Equal(later) {
		t.Errorf("published after its last change: sitemap %+v, %v; want %v", sm, err, later)
	}
}
