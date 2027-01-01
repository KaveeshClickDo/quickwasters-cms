//go:build pg

// Repository tests on a real PostgreSQL, brought up to date with the
// migrations first. Each test runs in one transaction that is rolled back at
// the end: it empties the tables it reads, adds rows of its own and leaves
// nothing behind. Run with:
//
//	TEST_DATABASE_URL=postgres://USER:PASSWORD@127.0.0.1:5432/DBNAME?sslmode=disable go test -tags=pg ./repository/...
package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"quickwasters-cms/auth"
	"quickwasters-cms/db"
)

// testRepo returns a repository on a transaction that is rolled back when the
// test ends, with the blog tables emptied inside it.
func testRepo(t *testing.T) (*Postgres, pgx.Tx) {
	t.Helper()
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
	for _, table := range []string{"blog_post_categories", "blog_posts", "blog_categories"} {
		if _, err := tx.Exec(ctx, "delete from "+table); err != nil {
			t.Fatal(err)
		}
	}
	return NewPostgres(tx), tx
}

func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// missing is a well-formed ID that matches nothing.
const missing = "00000000-0000-4000-8000-000000000000"

var day = time.Date(2026, 5, 6, 9, 30, 0, 0, time.UTC)

func addCategory(t *testing.T, p *Postgres, name, slug string) string {
	t.Helper()
	id, err := p.AdminSaveBlogCategory(context.Background(), "", CategoryInput{Name: name, Slug: slug, Description: name + " removal."})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// addPost adds a published post dated at. now() is the same all through a
// transaction, so the dates are set afterwards.
func addPost(t *testing.T, p *Postgres, tx pgx.Tx, slug, categoryID string, at time.Time) string {
	t.Helper()
	ctx := context.Background()
	id, err := p.AdminSaveBlog(ctx, "", BlogInput{Title: "Post " + slug, Slug: slug, CategoryID: categoryID, Summary: "About " + slug + ".", Content: "<p>Text.</p>"})
	if err != nil {
		t.Fatal(err)
	}
	// A new post is a draft: published, with its date.
	if _, err := tx.Exec(ctx, "update blog_posts set status = 'published', published_at = $2, created_at = $2, updated_at = $2, content_updated_at = $2 where id = $1", id, at); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBlogPages(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	furniture := addCategory(t, p, "Furniture", "furniture")
	garden := addCategory(t, p, "Garden", "garden")
	addCategory(t, p, "Empty", "empty")
	addPost(t, p, tx, "old-sofa", furniture, day)
	addPost(t, p, tx, "old-bed", furniture, day.AddDate(0, 0, 1))
	newest := addPost(t, p, tx, "garden-waste", garden, day.AddDate(0, 0, 2))
	// Never on the public pages: a draft, and a post dated next week.
	draft := addPost(t, p, tx, "draft-post", furniture, day.AddDate(0, 0, 3))
	exec(t, tx, "update blog_posts set status = 'draft', published_at = null where id = $1", draft)
	addPost(t, p, tx, "next-week", furniture, time.Now().AddDate(0, 0, 7))

	page1, total, err := p.ListBlogs(ctx, nil, 2, 0)
	if err != nil || total != 3 || len(page1) != 2 || page1[0].ID != newest || page1[1].Slug != "old-bed" {
		t.Fatalf("ListBlogs page 1: %+v, %d, %v", page1, total, err)
	}
	if c := page1[0]; c.CategoryName != "Garden" || c.CategorySlug != "garden" || c.Summary != "About garden-waste." || !c.PublishedAt.Equal(day.AddDate(0, 0, 2)) {
		t.Fatalf("card: %+v", c)
	}
	page2, _, err := p.ListBlogs(ctx, nil, 2, 2)
	if err != nil || len(page2) != 1 || page2[0].Slug != "old-sofa" {
		t.Fatalf("ListBlogs page 2: %+v, %v", page2, err)
	}
	inFurniture, n, err := p.ListBlogs(ctx, &furniture, 6, 0)
	if err != nil || n != 2 || len(inFurniture) != 2 || inFurniture[0].Slug != "old-bed" {
		t.Fatalf("one category: %+v, %d, %v", inFurniture, n, err)
	}
	// A post with a second category is listed there too, under its main one.
	exec(t, tx, "insert into blog_post_categories (post_id, category_id) values ($1, $2)", newest, furniture)
	inFurniture, n, err = p.ListBlogs(ctx, &furniture, 6, 0)
	if err != nil || n != 3 || len(inFurniture) != 3 || inFurniture[0].ID != newest || inFurniture[0].CategoryName != "Garden" {
		t.Fatalf("second category: %+v, %d, %v", inFurniture, n, err)
	}
	latest, err := p.LatestBlogs(ctx, 1)
	if err != nil || len(latest) != 1 || latest[0].ID != newest {
		t.Fatalf("LatestBlogs: %+v, %v", latest, err)
	}

	// The search: every word, in the title, summary or text (not its tags), of
	// published posts only, newest first; the words' own wildcards are plain.
	for _, c := range []struct {
		query string
		total int
		first string
	}{
		{"garden", 1, "garden-waste"},
		{"POST  old", 2, "old-bed"},
		{"text.", 3, "garden-waste"},
		{"about old-sofa.", 1, "old-sofa"},
		{"<p>", 0, ""},
		{"%", 0, ""},
		{"draft-post", 0, ""},
		{"next-week", 0, ""},
		{"   ", 0, ""},
	} {
		found, total, err := p.SearchBlogs(ctx, c.query, 10, 0)
		if err != nil || total != c.total || len(found) != c.total || (c.total > 0 && found[0].Slug != c.first) {
			t.Fatalf("SearchBlogs(%q): %+v, %d, %v", c.query, found, total, err)
		}
	}
	if found, total, err := p.SearchBlogs(ctx, "text", 1, 1); err != nil || total != 3 || len(found) != 1 || found[0].Slug != "old-bed" {
		t.Fatalf("SearchBlogs page 2: %+v, %d, %v", found, total, err)
	}

	// Only categories with a published post: not Empty, nor one whose only post is a draft.
	draftsOnly := addCategory(t, p, "Drafts only", "drafts-only")
	exec(t, tx, "update blog_posts set category_id = $2 where id = $1", draft, draftsOnly)
	cats, err := p.BlogCategories(ctx)
	// Most posts first, with how many (garden-waste counts in Furniture too).
	if err != nil || len(cats) != 2 || cats[0].Slug != "furniture" || cats[0].Description != "Furniture removal." || cats[0].PostCount != 3 ||
		cats[1].Slug != "garden" || cats[1].PostCount != 1 {
		t.Fatalf("BlogCategories: %+v, %v", cats, err)
	}
	exec(t, tx, "update blog_categories set seo_title = 'Garden waste tips', meta_description = 'Garden posts.' where id = $1", garden)
	if c, err := p.BlogCategoryBySlug(ctx, "garden"); err != nil || c.ID != garden || c.SEOTitle != "Garden waste tips" || c.MetaDescription != "Garden posts." {
		t.Fatalf("BlogCategoryBySlug: %+v, %v", c, err)
	}
	if _, err := p.BlogCategoryBySlug(ctx, "no-such-category"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown category: %v", err)
	}

	post, err := p.BlogBySlug(ctx, "old-bed")
	if err != nil || post.Content != "<p>Text.</p>" || post.CategoryID != furniture || post.Title != "Post old-bed" || post.SEOTitle != "" || post.StructuredData != nil {
		t.Fatalf("BlogBySlug: %+v, %v", post, err)
	}
	for _, slug := range []string{"no-such-post", "draft-post", "next-week"} {
		if _, err := p.BlogBySlug(ctx, slug); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", slug, err)
		}
	}

	// "Hide from Google": still a page, but marked and not in the sitemap.
	exec(t, tx, "update blog_posts set noindex = true where slug = 'old-sofa'")
	if hidden, err := p.BlogBySlug(ctx, "old-sofa"); err != nil || !hidden.Noindex {
		t.Fatalf("hidden post: %+v, %v", hidden, err)
	}
	s, err := p.Sitemap(ctx)
	if err != nil || len(s.Blogs) != 2 || s.Blogs[0].URL != "garden-waste" || !s.Blogs[0].LastMod.Equal(day.AddDate(0, 0, 2)) {
		t.Fatalf("Sitemap: %+v, %v", s, err)
	}
	// Categories with a published post, the hidden one too, each dated by its
	// newest post (garden-waste is in Furniture as well): not Empty, nor
	// Drafts only.
	if c := s.BlogCategories; len(c) != 2 || c[0].URL != "furniture" || !c[0].LastMod.Equal(day.AddDate(0, 0, 2)) ||
		c[1].URL != "garden" || !c[1].LastMod.Equal(day.AddDate(0, 0, 2)) {
		t.Fatalf("Sitemap categories: %+v", c)
	}
}

func TestAdminWrites(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	furniture := addCategory(t, p, "Furniture", "furniture")

	// Clashes come back as the field to fix, and the transaction stays usable.
	if _, err := p.AdminSaveBlogCategory(ctx, "", CategoryInput{Name: "Furniture", Slug: "sofas"}); !errors.Is(err, ErrDuplicate{"name"}) {
		t.Fatalf("same name: %v", err)
	}
	if _, err := p.AdminSaveBlogCategory(ctx, "", CategoryInput{Name: "Sofas", Slug: "furniture"}); !errors.Is(err, ErrDuplicate{"slug"}) {
		t.Fatalf("same slug: %v", err)
	}
	if _, err := p.AdminSaveBlogCategory(ctx, furniture, CategoryInput{Name: "Furniture", Slug: "furniture", Description: "  "}); err != nil {
		t.Fatalf("saving a category under its own slug: %v", err)
	}
	if c, err := p.AdminBlogCategory(ctx, furniture); err != nil || c.Description != "" {
		t.Fatalf("blank description not cleared: %+v, %v", c, err)
	}
	// Malformed IDs (from an address or a form) and unknown ones are not found,
	// and leave the transaction usable.
	for _, id := range []string{"no-such-id", missing} {
		if _, err := p.AdminSaveBlogCategory(ctx, id, CategoryInput{Name: "X", Slug: "x"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("saving category %q: %v", id, err)
		}
		if _, err := p.AdminBlogCategory(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("category %q: %v", id, err)
		}
		if err := p.AdminDeleteBlogCategory(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleting category %q: %v", id, err)
		}
		if _, err := p.AdminBlog(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("post %q: %v", id, err)
		}
		if _, _, err := p.AdminDeleteBlog(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleting post %q: %v", id, err)
		}
	}
	if _, err := p.AdminSaveBlog(ctx, "", BlogInput{Title: "T", Slug: "t", CategoryID: "x", Summary: "S", Content: "C"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("malformed category on a post: %v", err)
	}

	id := addPost(t, p, tx, "old-sofa", furniture, day)
	if _, err := p.AdminSaveBlog(ctx, "", BlogInput{Title: "Again", Slug: "old-sofa", CategoryID: furniture, Summary: "S", Content: "<p>C</p>"}); !errors.Is(err, ErrDuplicate{"slug"}) {
		t.Fatalf("same post slug: %v", err)
	}
	// A category used only as a post's second category is in use too.
	beds := addCategory(t, p, "Beds", "beds")
	exec(t, tx, "insert into blog_post_categories (post_id, category_id) values ($1, $2)", id, beds)
	if err := p.AdminDeleteBlogCategory(ctx, beds); !errors.Is(err, ErrInUse) {
		t.Fatalf("deleting a second category: %v", err)
	}
	if cats, err := p.AdminBlogCategories(ctx); err != nil || len(cats) != 2 || cats[0].Name != "Beds" || cats[0].Uses != 1 || cats[1].Uses != 1 {
		t.Fatalf("AdminBlogCategories: %+v, %v", cats, err)
	}
	if _, err := p.AdminSaveBlog(ctx, id, BlogInput{Title: "Old sofas", Slug: "old-sofas", CategoryID: furniture, Summary: "S", Content: "<p>C</p>"}); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminDeleteBlogCategory(ctx, furniture); !errors.Is(err, ErrInUse) {
		t.Fatalf("deleting a category with posts: %v", err)
	}

	if old, err := p.AdminSetBlogImage(ctx, id, "https://cdn.example/1.jpg", "An old sofa"); err != nil || old != "" {
		t.Fatalf("first image: %q, %v", old, err)
	}
	if old, err := p.AdminSetBlogImage(ctx, id, "https://cdn.example/2.jpg", "Two old sofas"); err != nil || old != "https://cdn.example/1.jpg" {
		t.Fatalf("second image returns the old one: %q, %v", old, err)
	}
	if err := p.AdminSetBlogImageAlt(ctx, id, "Two old sofas on a van"); err != nil {
		t.Fatalf("AdminSetBlogImageAlt: %v", err)
	}
	if err := p.AdminSetBlogImageAlt(ctx, "00000000-0000-4000-8000-000000000000", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AdminSetBlogImageAlt on no post: %v", err)
	}
	seo := SEOInput{Title: "Old sofas - Quickwasters", Description: "Where old sofas go.", Canonical: "https://www.example.test/old-sofas/",
		StructuredData: json.RawMessage(`{"@type": "BlogPosting"}`)}
	if err := p.AdminSaveBlogSEO(ctx, id, seo); err != nil {
		t.Fatal(err)
	}
	b, err := p.AdminBlog(ctx, id)
	if err != nil || b.Slug != "old-sofas" || b.ImageURL != "https://cdn.example/2.jpg" || b.ImageAlt != "Two old sofas on a van" || b.SEO.Title != seo.Title || b.SEO.Canonical != seo.Canonical || string(b.SEO.StructuredData) != `{"@type": "BlogPosting"}` {
		t.Fatalf("AdminBlog: %+v, %v", b, err)
	}
	rows, err := p.AdminBlogs(ctx)
	if err != nil || len(rows) != 1 || !rows[0].HasSEO || rows[0].Category != "Furniture" {
		t.Fatalf("AdminBlogs: %+v, %v", rows, err)
	}
	if err := p.AdminSaveBlogSEO(ctx, id, SEOInput{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := p.AdminBlog(ctx, id); b.SEO.Title != "" || b.SEO.StructuredData != nil {
		t.Fatalf("SEO not cleared: %+v", b.SEO)
	}
	counts, err := p.AdminCounts(ctx)
	if err != nil || counts.Drafts+counts.Scheduled+counts.Published != 1 {
		t.Fatalf("AdminCounts: %+v, %v", counts, err)
	}

	// A picture uploaded for the post's text, and one that belongs to no post.
	if err := p.AdminAddMedia(ctx, MediaInput{Key: "public/images/blogs/" + id + "/old-sofa-a1b2c3.jpg", ContentType: "image/jpeg",
		Bytes: 1000, Width: 800, Height: 600, Alt: "An old sofa", PostID: id, UploadedBy: "not-a-staff-id"}); err != nil {
		t.Fatalf("AdminAddMedia: %v", err)
	}
	if err := p.AdminAddMedia(ctx, MediaInput{Key: "public/images/other.jpg", ContentType: "image/jpeg", Bytes: 1, Width: 1, Height: 1}); err != nil {
		t.Fatalf("AdminAddMedia without a post: %v", err)
	}
	if err := p.AdminAddMedia(ctx, MediaInput{Key: "public/images/x.jpg", PostID: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AdminAddMedia with a malformed post: %v", err)
	}

	// Deleting the post takes its second-category link and its pictures' rows with it.
	if img, pics, err := p.AdminDeleteBlog(ctx, id); err != nil || img != "https://cdn.example/2.jpg" || len(pics) != 1 || pics[0] != "public/images/blogs/"+id+"/old-sofa-a1b2c3.jpg" {
		t.Fatalf("AdminDeleteBlog: %q, %v, %v", img, pics, err)
	}
	var left int
	if err := tx.QueryRow(ctx, "select count(*) from media where storage_key = 'public/images/other.jpg'").Scan(&left); err != nil || left != 1 {
		t.Fatalf("another picture went too: %d, %v", left, err)
	}
	if _, _, err := p.AdminDeleteBlog(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting twice: %v", err)
	}
	for _, c := range []string{furniture, beds} {
		if err := p.AdminDeleteBlogCategory(ctx, c); err != nil {
			t.Fatalf("deleting an unused category: %v", err)
		}
	}
}

func TestAccounts(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	const email = "Repo.Test.Admin@Example.com"

	id, created, err := p.MakeAdmin(ctx, "Ada Admin", email, "$2a$10$first", false)
	if err != nil || !created || !validID(id) {
		t.Fatalf("MakeAdmin (new): %q, %v, %v", id, created, err)
	}
	acct, err := p.AccountByEmail(ctx, "  repo.test.admin@example.COM ")
	if err != nil || acct.ID != id || acct.Email != email || acct.Role != auth.RoleOwner || acct.Name != "Ada Admin" || acct.PasswordHash != "$2a$10$first" {
		t.Fatalf("AccountByEmail: %+v, %v", acct, err)
	}
	// The database refuses a second account with the same email in other letter case.
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sp.Exec(ctx, "insert into users (email, role) values ($1, 'crew')", "repo.test.admin@example.com")
	_ = sp.Rollback(ctx)
	if pg := (*pgconn.PgError)(nil); !errors.As(err, &pg) || pg.Code != "23505" || pg.ConstraintName != "users_email_key" {
		t.Fatalf("same email twice: %v", err)
	}
	// A disabled account can't sign in, and its session ends.
	exec(t, tx, "update users set disabled_at = now(), failed_logins = 5 where id = $1", acct.ID)
	if _, err := p.AccountByEmail(ctx, email); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled account signs in: %v", err)
	}
	if _, err := p.UserByID(ctx, acct.ID); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("disabled account keeps its session: %v", err)
	}
	if same, created, err := p.MakeAdmin(ctx, "", "repo.test.admin@example.com", "$2a$10$second", true); err != nil || created || same != id {
		t.Fatalf("MakeAdmin (existing): %q, %v, %v", same, created, err)
	}
	// create-admin also enables the account again.
	if again, err := p.AccountByEmail(ctx, email); err != nil || again.ID != acct.ID || again.PasswordHash != "$2a$10$second" {
		t.Fatalf("password not replaced or still disabled: %+v, %v", again, err)
	}
	if u, err := p.UserByID(ctx, acct.ID); err != nil || u.Email != email || u.Role != auth.RoleOwner {
		t.Fatalf("UserByID: %+v, %v", u, err)
	}
	for _, id := range []string{"no-such-user", missing} {
		if _, err := p.UserByID(ctx, id); !errors.Is(err, auth.ErrNoUser) {
			t.Fatalf("unknown id %q: %v", id, err)
		}
	}
	if _, err := p.AccountByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown email: %v", err)
	}
}

// Staff accounts: an invite's account and link, links that work once and only while they last, the last owner, and
// a disabled account's sessions and links ending.
func TestStaff(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	owner, _, err := p.MakeAdmin(ctx, "Owen Owner", "repo.test.staff.owner@example.com", "$2a$10$x", false)
	if err != nil {
		t.Fatal(err)
	}
	// Every other owner disabled, in this test's transaction only: Owen is the last one.
	exec(t, tx, "update users set disabled_at = now() where role = 'owner' and id <> $1 and disabled_at is null", owner)

	invite := auth.Hash("invite-token")
	id, err := p.AdminInviteStaff(ctx, StaffInput{Name: "Ivy Invited", Email: "Repo.Test.Staff.Ivy@example.com", Role: auth.RoleOffice}, invite, now.Add(7*24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AdminInviteStaff(ctx, StaffInput{Name: "Ivy Again", Email: "repo.test.staff.ivy@EXAMPLE.com", Role: auth.RoleCrew}, auth.Hash("x"), now.Add(time.Hour), now); !errors.As(err, &ErrDuplicate{}) {
		t.Fatalf("the same email again: %v", err)
	}
	m, err := p.AdminStaffMember(ctx, id)
	if err != nil || m.Name != "Ivy Invited" || m.Role != auth.RoleOffice || m.HasPassword || m.Disabled || m.LastLogin != nil || m.InviteEnds == nil || !m.InviteEnds.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("invited %+v %v", m, err)
	}
	if _, err := p.AdminStaffMember(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}

	// A link works only for its purpose, while it lasts, and once.
	if u, ends, err := p.LinkAccount(ctx, invite, LinkInvite, now); err != nil || u.ID != id || !ends.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("the invite: %+v %v %v", u, ends, err)
	}
	for _, tc := range []struct {
		hash    []byte
		purpose string
		at      time.Time
	}{{invite, LinkReset, now}, {invite, LinkInvite, now.Add(8 * 24 * time.Hour)}, {auth.Hash("unknown"), LinkInvite, now}} {
		if _, _, err := p.LinkAccount(ctx, tc.hash, tc.purpose, tc.at); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s at %v: %v", tc.purpose, tc.at, err)
		}
	}
	// A new link replaces the unused one.
	second := auth.Hash("second-token")
	if err := p.AdminNewLink(ctx, id, LinkInvite, second, now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.LinkAccount(ctx, invite, LinkInvite, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the replaced link still works: %v", err)
	}
	exec(t, tx, "insert into sessions (id_hash, user_id, expires_at) values ($1, $2, $3)", auth.Hash("ivy-old"), id, now.Add(time.Hour))
	u, err := p.UseLink(ctx, second, LinkInvite, "$2a$10$ivy", now)
	if err != nil || u.ID != id || u.Email != "Repo.Test.Staff.Ivy@example.com" {
		t.Fatalf("using the link: %+v %v", u, err)
	}
	if _, err := p.UseLink(ctx, second, LinkInvite, "$2a$10$again", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a link used twice: %v", err)
	}
	if acct, err := p.AccountByEmail(ctx, "repo.test.staff.ivy@example.com"); err != nil || acct.PasswordHash != "$2a$10$ivy" {
		t.Fatalf("the password: %+v %v", acct, err)
	}
	if _, err := p.SessionByHash(ctx, auth.Hash("ivy-old"), now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("setting a password from a link keeps old sessions: %v", err)
	}
	if m, _ := p.AdminStaffMember(ctx, id); !m.HasPassword || m.InviteEnds != nil {
		t.Fatalf("after the invite: %+v", m)
	}

	// The password alone isn't the last sign-in; the second step is.
	if err := p.CreateSession(ctx, auth.NewSession{IDHash: auth.Hash("ivy-new"), UserID: id, ExpiresAt: now.Add(time.Hour), IP: "203.0.113.9", UserAgent: "Firefox"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := p.AdminStaffMember(ctx, id); m.LastLogin != nil {
		t.Fatal("a last sign-in with the password alone")
	}
	passSecondStep(t, p, id, auth.Hash("ivy-new"), now)
	if m, _ := p.AdminStaffMember(ctx, id); m.LastLogin == nil {
		t.Fatal("no last sign-in")
	}
	if devices, err := p.AdminDevices(ctx, id, now); err != nil || len(devices) != 1 || devices[0].IP != "203.0.113.9" || devices[0].UserAgent != "Firefox" || !bytes.Equal(devices[0].IDHash, auth.Hash("ivy-new")) {
		t.Fatalf("devices %+v %v", devices, err)
	}

	// The last enabled owner keeps the role and can't be disabled; with a second owner, either can.
	if err := p.AdminUpdateStaff(ctx, owner, StaffInput{Name: "Owen", Role: auth.RoleOffice}); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("the last owner's role: %v", err)
	}
	if err := p.AdminDisableStaff(ctx, owner); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("disabling the last owner: %v", err)
	}
	if err := p.AdminUpdateStaff(ctx, owner, StaffInput{Name: "Owen", Role: auth.RoleOwner}); err != nil {
		t.Fatalf("renaming the last owner: %v", err)
	}
	if err := p.AdminUpdateStaff(ctx, id, StaffInput{Name: "Ivy Owner", Role: auth.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminUpdateStaff(ctx, owner, StaffInput{Name: "Owen", Role: auth.RoleWriter}); err != nil {
		t.Fatalf("an owner, with another one: %v", err)
	}

	// Disabled: signed out, links ended; enabled again: unlocked.
	if err := p.AdminNewLink(ctx, id, LinkReset, auth.Hash("reset"), now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	exec(t, tx, "update users set role = 'owner' where id = $1", owner)
	if err := p.AdminDisableStaff(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SessionByHash(ctx, auth.Hash("ivy-new"), now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("a disabled account's session: %v", err)
	}
	if _, _, err := p.LinkAccount(ctx, auth.Hash("reset"), LinkReset, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a disabled account's link: %v", err)
	}
	if err := p.AdminDisableStaff(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled twice: %v", err)
	}
	exec(t, tx, "update users set failed_logins = 5, locked_until = now() + interval '15 minutes' where id = $1", id)
	if err := p.AdminEnableStaff(ctx, id); err != nil {
		t.Fatal(err)
	}
	var failed int
	var locked *time.Time
	if err := tx.QueryRow(ctx, "select failed_logins, locked_until from users where id = $1", id).Scan(&failed, &locked); err != nil || failed != 0 || locked != nil {
		t.Fatalf("enabled but still locked: %d %v %v", failed, locked, err)
	}
	if err := p.AdminEnableStaff(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("enabled twice: %v", err)
	}

	// Own account: a name, a password that signs out all but one device.
	if err := p.AdminSetName(ctx, id, "Ivy"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		exec(t, tx, "insert into sessions (id_hash, user_id, expires_at) values ($1, $2, $3)", auth.Hash("ivy-"+k), id, now.Add(time.Hour))
	}
	if err := p.AdminSetPassword(ctx, id, "$2a$10$new", auth.Hash("ivy-a")); err != nil {
		t.Fatal(err)
	}
	if h, err := p.AdminPasswordHash(ctx, id); err != nil || h != "$2a$10$new" {
		t.Fatalf("password %q %v", h, err)
	}
	if _, err := p.SessionByHash(ctx, auth.Hash("ivy-a"), now); err != nil {
		t.Fatalf("the device kept: %v", err)
	}
	if _, err := p.SessionByHash(ctx, auth.Hash("ivy-b"), now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("the other device: %v", err)
	}
}

// Wrong passwords: the fifth in a row locks the account and starts the count again; signing in forgets them; the
// owner can unlock.
func TestLockOut(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	id, _, err := p.MakeAdmin(ctx, "Lou Locked", "repo.test.lock@example.com", "$2a$10$x", false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	until := now.Add(15 * time.Minute)
	failed := func() int {
		var n int
		if err := tx.QueryRow(ctx, "select failed_logins from users where id = $1", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := 1; i <= 4; i++ {
		if got, err := p.RecordFailedLogin(ctx, id, 5, until); err != nil || got != nil || failed() != i {
			t.Fatalf("wrong password %d: %v %v, %d counted", i, got, err, failed())
		}
	}
	if got, err := p.RecordFailedLogin(ctx, id, 5, until); err != nil || got == nil || !got.Equal(until) || failed() != 0 {
		t.Fatalf("the fifth: %v %v, %d counted", got, err, failed())
	}
	acct, err := p.AccountByEmail(ctx, "repo.test.lock@example.com")
	if err != nil || !acct.Locked(now) || acct.Locked(until.Add(time.Second)) {
		t.Fatalf("locked: %+v %v", acct, err)
	}
	if _, err := p.RecordFailedLogin(ctx, "nope", 5, until); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown account: %v", err)
	}
	if err := p.AdminUnlockStaff(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminUnlockStaff(ctx, id, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlocked twice: %v", err)
	}
	if acct, _ := p.AccountByEmail(ctx, "repo.test.lock@example.com"); acct.Locked(now) {
		t.Fatal("still locked")
	}
	for range 3 {
		if _, err := p.RecordFailedLogin(ctx, id, 5, until); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.CreateSession(ctx, auth.NewSession{IDHash: auth.Hash("lou"), UserID: id, ExpiresAt: now.Add(time.Hour)}); err != nil || failed() != 3 {
		t.Fatalf("the password alone forgot the wrong tries (%d): %v", failed(), err)
	}
	passSecondStep(t, p, id, auth.Hash("lou"), now)
	if failed() != 0 {
		t.Fatalf("signing in kept %d wrong tries", failed())
	}
}

// passSecondStep completes a sign-in as a first code from the app does: two-step login turned on.
func passSecondStep(t *testing.T, p *Postgres, userID string, sessionHash []byte, now time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := p.AdminSetPendingSecret(ctx, userID, "v1:sealed"); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminEnableTwoStep(ctx, userID, auth.TOTPStep(now), nil, sessionHash, now); err != nil {
		t.Fatal(err)
	}
}

// Two-step login's store: a pending secret until it's on; turned on once; a code's step and a recovery code each
// once, each completing the session's sign-in; new recovery codes replace the old; a reset (the owner's, or
// create-admin's) clears it all and signs the account out.
func TestTwoStepStore(t *testing.T) {
	ctx := context.Background()
	p, _ := testRepo(t)
	id, _, err := p.MakeAdmin(ctx, "Tess Two", "repo.test.twostep@example.com", "$2a$10$x", false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	step := auth.TOTPStep(now)
	mfa := func(h []byte) *time.Time {
		t.Helper()
		s, err := p.SessionByHash(ctx, h, now)
		if err != nil {
			t.Fatal(err)
		}
		return s.MFAAt
	}
	session := func(name string) []byte {
		t.Helper()
		h := auth.Hash(name)
		if err := p.CreateSession(ctx, auth.NewSession{IDHash: h, UserID: id, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		return h
	}

	if ts, err := p.AdminTwoStep(ctx, id); err != nil || ts.Secret != "" || ts.EnabledAt != nil || ts.RecoveryLeft != 0 {
		t.Fatalf("before: %+v %v", ts, err)
	}
	if err := p.AdminSetPendingSecret(ctx, id, "v1:first"); err != nil {
		t.Fatal(err)
	}
	if err := p.AdminSetPendingSecret(ctx, id, "v1:second"); err != nil {
		t.Fatal("a pending secret can be replaced:", err)
	}
	one := session("tess-one")
	if mfa(one) != nil {
		t.Fatal("past the second step with the password alone")
	}
	codes := [][]byte{auth.RecoveryHash("AAAAA-11111"), auth.RecoveryHash("BBBBB-22222")}
	if err := p.AdminEnableTwoStep(ctx, id, step, codes, one, now); err != nil {
		t.Fatal(err)
	}
	if mfa(one) == nil {
		t.Fatal("turning it on didn't complete the sign-in")
	}
	if err := p.AdminEnableTwoStep(ctx, id, step, nil, one, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("turned on twice: %v", err)
	}
	if err := p.AdminSetPendingSecret(ctx, id, "v1:third"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("its secret replaced while on: %v", err)
	}
	ts, err := p.AdminTwoStep(ctx, id)
	if err != nil || ts.Secret != "v1:second" || ts.EnabledAt == nil || ts.LastStep != step || ts.RecoveryLeft != 2 {
		t.Fatalf("on: %+v %v", ts, err)
	}

	// A step once; a later one after it.
	two := session("tess-two")
	if ok, err := p.AdminPassWithCode(ctx, id, step, two, now); err != nil || ok || mfa(two) != nil {
		t.Fatalf("the setup's step again: %v %v", ok, err)
	}
	if ok, err := p.AdminPassWithCode(ctx, id, step+1, two, now); err != nil || !ok || mfa(two) == nil {
		t.Fatalf("the next step: %v %v", ok, err)
	}
	// A recovery code once.
	three := session("tess-three")
	if ok, err := p.AdminPassWithRecoveryCode(ctx, id, auth.RecoveryHash("aaaaa 11111"), three, now); err != nil || !ok || mfa(three) == nil {
		t.Fatalf("a recovery code: %v %v", ok, err)
	}
	four := session("tess-four")
	if ok, err := p.AdminPassWithRecoveryCode(ctx, id, auth.RecoveryHash("AAAAA-11111"), four, now); err != nil || ok || mfa(four) != nil {
		t.Fatalf("a recovery code twice: %v %v", ok, err)
	}
	if ts, _ := p.AdminTwoStep(ctx, id); ts.RecoveryLeft != 1 {
		t.Fatalf("%d codes left", ts.RecoveryLeft)
	}
	if err := p.AdminNewRecoveryCodes(ctx, id, [][]byte{auth.RecoveryHash("CCCCC-33333")}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := p.AdminPassWithRecoveryCode(ctx, id, auth.RecoveryHash("BBBBB-22222"), four, now); ok {
		t.Fatal("an old recovery code still works")
	}

	// The reset: everything goes, and every session.
	if err := p.AdminResetTwoStep(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ts, _ := p.AdminTwoStep(ctx, id); ts.Secret != "" || ts.EnabledAt != nil || ts.LastStep != 0 || ts.RecoveryLeft != 0 {
		t.Fatalf("after the reset: %+v", ts)
	}
	if _, err := p.SessionByHash(ctx, one, now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("still signed in after the reset: %v", err)
	}
	// create-admin resets it too, when asked.
	passSecondStep(t, p, id, session("tess-five"), now)
	if _, _, err := p.MakeAdmin(ctx, "", "repo.test.twostep@example.com", "$2a$10$y", false); err != nil {
		t.Fatal(err)
	}
	if ts, _ := p.AdminTwoStep(ctx, id); ts.EnabledAt == nil {
		t.Fatal("the development owner's two-step login was reset")
	}
	if _, _, err := p.MakeAdmin(ctx, "", "repo.test.twostep@example.com", "$2a$10$z", true); err != nil {
		t.Fatal(err)
	}
	if ts, _ := p.AdminTwoStep(ctx, id); ts.EnabledAt != nil {
		t.Fatal("create-admin didn't reset two-step login")
	}
}

// The change log: each change with who made it and from where, newest first, by person and by kind, a page at a
// time, with the person's name while their account is there.
func TestAuditLog(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	ann, _, err := p.MakeAdmin(ctx, "Ann Audit", "repo.test.audit.ann@example.com", "$2a$10$x", false)
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := p.MakeAdmin(ctx, "", "repo.test.audit.bob@example.com", "$2a$10$x", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []AuditEntry{
		{UserID: ann, Action: "session.start", SubjectType: "user", SubjectID: ann, Summary: "Signed in", IP: "203.0.113.7"},
		{UserID: ann, Action: "enquiry.status", SubjectType: "enquiry", SubjectID: "42", Summary: "Moved enquiry 42 to Booked", IP: "2001:db8::1"},
		{UserID: bob, Action: "post.create", SubjectType: "post", SubjectID: "p1", Summary: "Created the post", IP: "not an address"},
		{Action: "user.create", SubjectType: "user", SubjectID: bob, Summary: "Created the owner account, from the command line"},
		// An ID that isn't an account's is kept as no one, not refused.
		{UserID: "u1", Action: "post.delete", SubjectType: "post", SubjectID: "p1", Summary: "repo.test.audit: no account"},
	} {
		if err := p.AdminRecordAudit(ctx, e); err != nil {
			t.Fatalf("%s: %v", e.Action, err)
		}
	}
	log := func(f AuditFilter) AuditPage {
		t.Helper()
		page, err := p.AdminAuditLog(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	// One transaction's rows have the same time, so the newest is the last added.
	got := log(AuditFilter{UserID: ann})
	if got.Total != 2 || len(got.Rows) != 2 || got.Rows[0].Action != "enquiry.status" || got.Rows[1].Action != "session.start" {
		t.Fatalf("Ann's changes: %+v", got)
	}
	if r := got.Rows[0]; r.UserID != ann || r.UserName != "Ann Audit" || r.UserEmail != "repo.test.audit.ann@example.com" ||
		r.SubjectType != "enquiry" || r.SubjectID != "42" || r.Summary != "Moved enquiry 42 to Booked" || r.IP != "2001:db8::1" || r.Kind() != "enquiry" {
		t.Fatalf("a change: %+v", r)
	}
	if r := got.Rows[1]; r.IP != "203.0.113.7" || r.At.IsZero() {
		t.Fatalf("a sign-in: %+v", r)
	}
	if got := log(AuditFilter{UserID: ann, Kind: "session"}); got.Total != 1 || got.Rows[0].Summary != "Signed in" {
		t.Fatalf("Ann's sign-ins: %+v", got)
	}
	if got := log(AuditFilter{UserID: bob}); got.Total != 1 || got.Rows[0].UserName != "" || got.Rows[0].UserEmail != "repo.test.audit.bob@example.com" || got.Rows[0].IP != "" {
		t.Fatalf("Bob's changes (no name, an address that didn't parse): %+v", got)
	}
	if got := log(AuditFilter{UserID: "not-an-id"}); got.Total != 0 || got.Rows == nil {
		t.Fatalf("not an account: %+v", got)
	}
	found := func(rows []AuditRow, summary string) *AuditRow {
		for i := range rows {
			if rows[i].Summary == summary {
				return &rows[i]
			}
		}
		return nil
	}
	if r := found(log(AuditFilter{Kind: "user"}).Rows, "Created the owner account, from the command line"); r == nil || r.UserID != "" || r.SubjectID != bob {
		t.Fatalf("a change no one signed in made: %+v", r)
	}
	if r := found(log(AuditFilter{Kind: "post"}).Rows, "repo.test.audit: no account"); r == nil || r.UserID != "" {
		t.Fatalf("a change by an ID that isn't an account's: %+v", r)
	}

	// A page holds AuditPageSize changes.
	for i := range AuditPageSize + 5 {
		if err := p.AdminRecordAudit(ctx, AuditEntry{UserID: ann, Action: "post.update", Summary: "Saved " + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := log(AuditFilter{UserID: ann}), log(AuditFilter{UserID: ann, Page: 2})
	if first.Total != AuditPageSize+7 || len(first.Rows) != AuditPageSize || len(second.Rows) != 7 ||
		first.Rows[0].Summary != "Saved "+strconv.Itoa(AuditPageSize+4) || second.Rows[6].Summary != "Signed in" {
		t.Fatalf("pages: %d, %d and %d rows", first.Total, len(first.Rows), len(second.Rows))
	}

	// The staff, disabled ones too, by name or by email when there's none.
	exec(t, tx, "update users set disabled_at = now() where id = $1", bob)
	staff, err := p.AdminStaff(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]int{}
	for i, s := range staff {
		at[s.ID] = i
	}
	if a, b := staff[at[ann]], staff[at[bob]]; a.Label() != "Ann Audit" || a.Disabled || b.Label() != "repo.test.audit.bob@example.com" || !b.Disabled || at[ann] > at[bob] {
		t.Fatalf("staff: %+v", staff)
	}

	// A removed account's changes stay, without a name.
	exec(t, tx, "delete from users where id = $1", ann)
	if r := found(log(AuditFilter{Kind: "enquiry"}).Rows, "Moved enquiry 42 to Booked"); r == nil || r.UserID != "" || r.UserName != "" {
		t.Fatalf("a removed account's change: %+v", r)
	}
}

// Sessions: stored by the key's hash, found while they last and the account isn't disabled, and deleted one by
// one, all but one, or once expired.
func TestSessions(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	if _, _, err := p.MakeAdmin(ctx, "Sam Session", "repo.test.sessions@example.com", "$2a$10$x", false); err != nil {
		t.Fatal(err)
	}
	acct, err := p.AccountByEmail(ctx, "repo.test.sessions@example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	a, b, c := auth.Hash("key-a"), auth.Hash("key-b"), auth.Hash("key-c")
	for _, n := range []auth.NewSession{
		{IDHash: a, UserID: acct.ID, ExpiresAt: now.Add(time.Hour), IP: "203.0.113.9", UserAgent: "Test browser"},
		{IDHash: b, UserID: acct.ID, ExpiresAt: now.Add(time.Hour), IP: "2001:db8::1"},
		{IDHash: c, UserID: acct.ID, ExpiresAt: now.Add(time.Hour), IP: "not an address"},
	} {
		if err := p.CreateSession(ctx, n); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
	}
	s, err := p.SessionByHash(ctx, a, now)
	if err != nil || s.User.ID != acct.ID || s.User.Role != auth.RoleOwner || s.User.Name != "Sam Session" || !bytes.Equal(s.IDHash, a) || s.MFAAt != nil {
		t.Fatalf("SessionByHash: %+v, %v", s, err)
	}
	var ips []string
	rows, err := tx.Query(ctx, "select coalesce(host(ip), '') from sessions where user_id = $1 order by id_hash", acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			t.Fatal(err)
		}
		ips = append(ips, ip)
	}
	if len(ips) != 3 || !contains(ips, "203.0.113.9") || !contains(ips, "2001:db8::1") || !contains(ips, "") {
		t.Fatalf("addresses stored: %q", ips)
	}
	later := now.Add(2 * time.Minute)
	if err := p.TouchSession(ctx, a, later); err != nil {
		t.Fatal(err)
	}
	if s, err := p.SessionByHash(ctx, a, later); err != nil || !s.LastSeen.Equal(later) {
		t.Fatalf("last seen after a touch: %+v, %v", s, err)
	}
	if _, err := p.SessionByHash(ctx, a, now.Add(time.Hour)); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("expired: %v", err)
	}
	if _, err := p.SessionByHash(ctx, auth.Hash("unknown"), now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("unknown key: %v", err)
	}
	exec(t, tx, "update users set disabled_at = now() where id = $1", acct.ID)
	if _, err := p.SessionByHash(ctx, a, now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("disabled account: %v", err)
	}
	exec(t, tx, "update users set disabled_at = null where id = $1", acct.ID)

	// Signing out everywhere else keeps only this device's session; signing out deletes it.
	if err := p.DeleteUserSessions(ctx, acct.ID, a); err != nil {
		t.Fatal(err)
	}
	for h, want := range map[string]bool{"a": true, "b": false, "c": false} {
		_, err := p.SessionByHash(ctx, auth.Hash("key-"+h), now)
		if (err == nil) != want {
			t.Errorf("session %s after signing out the others: %v", h, err)
		}
	}
	if err := p.DeleteSession(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SessionByHash(ctx, a, now); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("after signing out: %v", err)
	}
	if err := p.DeleteUserSessions(ctx, "not-an-id", nil); err != nil {
		t.Fatalf("an ID that isn't one: %v", err)
	}

	// Expired sessions go; the others stay.
	if err := p.CreateSession(ctx, auth.NewSession{IDHash: a, UserID: acct.ID, ExpiresAt: now.Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	if err := p.CreateSession(ctx, auth.NewSession{IDHash: b, UserID: acct.ID, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if n, err := p.DeleteExpiredSessions(ctx, now); err != nil || n < 1 {
		t.Fatalf("DeleteExpiredSessions: %d, %v", n, err)
	}
	var left int
	if err := tx.QueryRow(ctx, "select count(*) from sessions where user_id = $1", acct.ID).Scan(&left); err != nil || left != 1 {
		t.Fatalf("%d sessions left, want 1 (%v)", left, err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// An old address finds its switched-on rule, written exactly so or in another
// case, and each find counts as a hit.
func TestRedirects(t *testing.T) {
	p, tx := testRepo(t)
	ctx := context.Background()
	exec(t, tx, "delete from redirects")
	exec(t, tx, `insert into redirects (from_path, to_url, status, enabled, created_at, updated_at) values
		('/?p=12', '/old-sofas/', 301, true, now(), now()),
		('/Commercial_Waste.php', '/commercial-waste-collection/', 301, true, now(), '2020-01-02T03:04:05Z'),
		('/Office.php', '/office-clearance/', 301, true, '2020-01-01', now()),
		('/office.php', '/', 302, true, now(), now()),
		('/off/', '/elsewhere/', 301, false, now(), now()),
		('/removed/', '', 410, true, now(), now())`)

	for from, want := range map[string]Redirect{
		"/?p=12":                {To: "/old-sofas/", Status: 301},
		"/Commercial_Waste.php": {To: "/commercial-waste-collection/", Status: 301},
		"/COMMERCIAL_WASTE.PHP": {To: "/commercial-waste-collection/", Status: 301}, // any case
		"/office.php":           {To: "/", Status: 302},                             // as written wins
		"/Office.php":           {To: "/office-clearance/", Status: 301},
		"/OFFICE.PHP":           {To: "/office-clearance/", Status: 301}, // then the oldest
		"/removed/":             {Status: 410},
	} {
		got, err := p.Redirect(ctx, from)
		if err != nil || *got != want {
			t.Errorf("Redirect(%q) = %+v, %v; want %+v", from, got, err, want)
		}
	}
	for _, from := range []string{"/off/", "/?p=1", "/old-sofas/"} {
		if _, err := p.Redirect(ctx, from); !errors.Is(err, ErrNotFound) {
			t.Errorf("Redirect(%q): %v, want ErrNotFound", from, err)
		}
	}

	// A hit isn't an edit: updated_at still says when the rule was changed.
	var hits int
	var last *time.Time
	var updated time.Time
	if err := tx.QueryRow(ctx, "select hits, last_hit_at, updated_at from redirects where from_path = '/Commercial_Waste.php'").Scan(&hits, &last, &updated); err != nil {
		t.Fatal(err)
	}
	if hits != 2 || last == nil || !updated.Equal(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("hits %d, last hit %v, updated %v; want 2, a time, and 2020-01-02 03:04:05 UTC", hits, last, updated)
	}
	if err := tx.QueryRow(ctx, "select hits from redirects where from_path = '/off/'").Scan(&hits); err != nil || hits != 0 {
		t.Errorf("a switched-off rule counted %d hits (%v)", hits, err)
	}
}

// An enquiry is kept with its answers in the form's order and its files; a
// file that can't be kept takes the enquiry with it.
func TestCreateEnquiry(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	in := EnquiryInput{
		Kind: KindQuote, Name: "Sam Smith", Email: "sam@example.com", Phone: "07554 002511", Postcode: "N12 9PY", Borough: "Barnet",
		Address: "1 High Road", Message: "A sofa.", SourcePage: "/quote-price/",
		Answers: []Answer{{Q: "Where is your waste located?", A: "Front garden"}, {Q: "Parking facility", A: "Driveway"}},
		Files:   []EnquiryFile{{StorageKey: "enquiries/2026/12/a.jpg", ContentType: "image/jpeg", Bytes: 1234}},
	}
	first, err := r.CreateEnquiry(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	var kind, name, postcode, borough, page, answers string
	if err := tx.QueryRow(ctx, `select kind, name, postcode, borough, source_page, answers::text from enquiries where number = $1`, first).
		Scan(&kind, &name, &postcode, &borough, &page, &answers); err != nil {
		t.Fatal(err)
	}
	if kind != "quote" || name != "Sam Smith" || postcode != "N12 9PY" || borough != "Barnet" || page != "/quote-price/" ||
		answers != `[{"a": "Front garden", "q": "Where is your waste located?"}, {"a": "Driveway", "q": "Parking facility"}]` {
		t.Fatalf("kept %s %s %s %s %s %s", kind, name, postcode, borough, page, answers)
	}
	var files int
	if err := tx.QueryRow(ctx, `select count(*) from enquiry_files f join enquiries e on e.id = f.enquiry_id where e.number = $1`, first).Scan(&files); err != nil || files != 1 {
		t.Fatalf("files %d %v", files, err)
	}
	// No answers: an empty list, and the next number.
	second, err := r.CreateEnquiry(ctx, EnquiryInput{Kind: KindContact, Name: "Eve", Email: "eve@example.com"})
	if err != nil || second <= first {
		t.Fatalf("second = %d, %v", second, err)
	}
	// A form that filled the spam trap: kept as spam, with its reason; the others are new, with none.
	spam, err := r.CreateEnquiry(ctx, EnquiryInput{Kind: KindContact, Name: "Bot", Status: StatusSpam, SpamReason: "The trap was filled in."})
	if err != nil {
		t.Fatal(err)
	}
	for number, want := range map[int64][2]string{first: {"new", ""}, second: {"new", ""}, spam: {"spam", "The trap was filled in."}} {
		var status, reason string
		if err := tx.QueryRow(ctx, `select status, spam_reason from enquiries where number = $1`, number).Scan(&status, &reason); err != nil || [2]string{status, reason} != want {
			t.Errorf("enquiry %d kept as %q, %q (%v), want %q", number, status, reason, err, want)
		}
	}
	// A form's enquiry starts new or spam, and only spam has a reason.
	for _, bad := range []EnquiryInput{
		{Kind: KindContact, Status: StatusBooked},
		{Kind: KindContact, Status: StatusSpam},
		{Kind: KindContact, SpamReason: "why?"},
	} {
		if _, err := r.CreateEnquiry(ctx, bad); err == nil {
			t.Errorf("kept %+v", bad)
		}
	}
	// The same storage key again: the file can't be kept, so neither is the enquiry.
	var before int
	_ = tx.QueryRow(ctx, `select count(*) from enquiries`).Scan(&before)
	if _, err := r.CreateEnquiry(ctx, in); err == nil {
		t.Fatal("a repeated storage key was kept")
	}
	var after int
	_ = tx.QueryRow(ctx, `select count(*) from enquiries`).Scan(&after)
	if after != before {
		t.Fatalf("enquiries %d → %d: the failed one was kept", before, after)
	}
}

// The emails about an enquiry are kept for its history and listed oldest
// first, with the name of who sent each; an enquiry that isn't there keeps
// none.
func TestEnquiryEmails(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	number, err := r.CreateEnquiry(ctx, EnquiryInput{Kind: KindQuote, Name: "Sam", Email: "sam@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var staff string
	if err := tx.QueryRow(ctx, "insert into users (email, name, role) values ($1, 'Olive Office', 'office') returning id", fmt.Sprintf("olive.%d@example.com", time.Now().UnixNano())).Scan(&staff); err != nil {
		t.Fatal(err)
	}
	for _, e := range []EnquiryEmailIn{
		{Number: number, Kind: "office", To: "office@example.test", ReplyTo: "sam@example.com", Subject: "Quote request 1 from Sam", Text: "Full name:\nSam", HTML: "<p>Sam</p>", Status: EmailSent},
		{Number: number, Kind: "price", To: "sam@example.com", Subject: "Your quote", Text: "Our price:\n£90", HTML: "<p>£90</p>", Status: EmailSent, SentBy: staff},
		{Number: number, Kind: "reply", To: "sam@example.com", Subject: "Re: your quote", Text: "Tuesday?", Status: EmailFailed, Error: "the email service said no", SentBy: staff},
		{Number: number, Kind: "price", To: "sam@example.com", Subject: "Your quote", Text: "Our price:\n£80", Status: EmailSkipped, SentBy: "not-a-staff-id"},
		{Number: number + 1000, Kind: "office", To: "office@example.test", Subject: "none", Status: EmailSent}, // no such enquiry
	} {
		if err := r.LogEnquiryEmail(ctx, e); err != nil {
			t.Fatalf("LogEnquiryEmail %s: %v", e.Kind, err)
		}
		// Kept in one transaction, the emails would share a time: each is made older as the next comes, as
		// separate sends are.
		if _, err := tx.Exec(ctx, "update email_outbox o set created_at = o.created_at - interval '1 second' from enquiries q where q.id = o.enquiry_id and q.number = $1", number); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.LogEnquiryEmail(ctx, EnquiryEmailIn{Number: number, Kind: "office", Status: "bounced"}); err == nil {
		t.Error("an email kept as bounced: only sent, pending, failed or skipped")
	}
	got, err := r.AdminEnquiryEmails(ctx, number)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range got {
		lines = append(lines, strings.Join([]string{e.Kind, e.To, e.Subject, e.Text, e.Status, e.Error, e.SentBy}, " | "))
	}
	want := []string{
		"office | office@example.test | Quote request 1 from Sam | Full name:\nSam | sent |  | ",
		"price | sam@example.com | Your quote | Our price:\n£90 | sent |  | Olive Office",
		"reply | sam@example.com | Re: your quote | Tuesday? | failed | the email service said no | Olive Office",
		"price | sam@example.com | Your quote | Our price:\n£80 | skipped |  | ",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	var sentAt, notSentAt, attempts int
	if err := tx.QueryRow(ctx, `select count(o.sent_at) filter (where o.status = 'sent'), count(o.sent_at) filter (where o.status <> 'sent'),
		sum(o.attempts) from email_outbox o join enquiries e on e.id = o.enquiry_id where e.number = $1`, number).Scan(&sentAt, &notSentAt, &attempts); err != nil || sentAt != 2 || notSentAt != 0 || attempts != 3 {
		t.Fatalf("sent_at on %d sent, %d not sent; %d attempts (skipped has none): %v", sentAt, notSentAt, attempts, err)
	}
	if none, err := r.AdminEnquiryEmails(ctx, number+1000); err != nil || len(none) != 0 {
		t.Fatalf("an enquiry that isn't there: %v, %v", none, err)
	}
}

// A new post is a draft: kept from the site, but there to preview. Published,
// it's on the site with today's date; back to draft, it's off and keeps its
// date, which publishing again keeps.
func TestBlogDrafts(t *testing.T) {
	ctx := context.Background()
	p, _ := testRepo(t)
	cat := addCategory(t, p, "Furniture", "furniture")
	id, err := p.AdminSaveBlog(ctx, "", BlogInput{Title: "A draft", Slug: "a-draft", CategoryID: cat, Summary: "S", Content: "<p>Text.</p>"})
	if err != nil {
		t.Fatal(err)
	}
	onSite := func() bool {
		t.Helper()
		_, err := p.BlogBySlug(ctx, "a-draft")
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		listed, _, lerr := p.ListBlogs(ctx, nil, 10, 0)
		if lerr != nil {
			t.Fatal(lerr)
		}
		if (err == nil) != (len(listed) == 1) {
			t.Fatalf("its page and the list disagree: %v, %d listed", err, len(listed))
		}
		return err == nil
	}
	b, err := p.AdminBlog(ctx, id)
	if err != nil || b.Status != StatusDraft || b.PublishedAt != nil || onSite() {
		t.Fatalf("a new post: %+v, %v, on the site %t", b, err, onSite())
	}
	if rows, _ := p.AdminBlogs(ctx); len(rows) != 1 || rows[0].Status != StatusDraft || rows[0].PublishedAt != nil {
		t.Fatalf("the list: %+v", rows)
	}
	pre, err := p.AdminBlogPreview(ctx, id)
	if err != nil || pre.Title != "A draft" || pre.CategoryName != "Furniture" || pre.PublishedAt.IsZero() {
		t.Fatalf("the draft's preview: %+v, %v", pre, err)
	}

	now := time.Now().Truncate(time.Second)
	if err := p.AdminPublishBlog(ctx, id, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	b, _ = p.AdminBlog(ctx, id)
	if b.Status != StatusPublished || b.Scheduled || b.PublishedAt == nil || !b.PublishedAt.Equal(now.Add(-time.Minute)) || !onSite() {
		t.Fatalf("published a minute ago: %+v, on the site %t", b, onSite())
	}
	date := *b.PublishedAt

	if err := p.AdminUnpublishBlog(ctx, id); err != nil {
		t.Fatal(err)
	}
	b, _ = p.AdminBlog(ctx, id)
	if b.Status != StatusDraft || b.PublishedAt == nil || !b.PublishedAt.Equal(date) || onSite() {
		t.Fatalf("back to draft: %+v, on the site %t", b, onSite())
	}

	// Scheduled: published, with a date to come. Off the site and the sitemap
	// until then.
	later := now.Add(time.Hour)
	if err := p.AdminPublishBlog(ctx, id, later); err != nil {
		t.Fatal(err)
	}
	b, _ = p.AdminBlog(ctx, id)
	rows, _ := p.AdminBlogs(ctx)
	if b.Status != StatusPublished || !b.Scheduled || !b.PublishedAt.Equal(later) || onSite() || len(rows) != 1 || !rows[0].Scheduled {
		t.Fatalf("scheduled: %+v, on the site %t, listed %+v", b, onSite(), rows)
	}
	if sm, err := p.Sitemap(ctx); err != nil || len(sm.Blogs) != 0 {
		t.Fatalf("a scheduled post is in the sitemap: %+v, %v", sm, err)
	}
	for _, c := range []struct {
		after, upTo time.Time
		want        bool
	}{
		{now, later.Add(-time.Second), false},
		{now, later, true},
		{later.Add(-time.Second), later.Add(time.Minute), true},
		{later, later.Add(time.Minute), false},
	} {
		slugs, err := p.BlogsGoneOut(ctx, c.after, c.upTo)
		if err != nil || (len(slugs) == 1 && slugs[0].Slug == "a-draft" && fmt.Sprint(slugs[0].Categories) == "[furniture]") != c.want || len(slugs) > 1 {
			t.Errorf("gone out after %v, up to %v: %v, %v; want it %t", c.after.Sub(now), c.upTo.Sub(now), slugs, err, c.want)
		}
	}
	if err := p.AdminUnpublishBlog(ctx, id); err != nil {
		t.Fatal(err)
	}
	if slugs, err := p.BlogsGoneOut(ctx, now, later); err != nil || len(slugs) != 0 {
		t.Fatalf("a draft dated in the window went out: %v, %v", slugs, err)
	}
	// Published with a date just gone (Publish's box works to the minute): on
	// the site from that save, so it didn't go out by itself.
	if err := p.AdminPublishBlog(ctx, id, now.Add(-30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if slugs, err := p.BlogsGoneOut(ctx, now.Add(-time.Minute), now); err != nil || len(slugs) != 0 {
		t.Fatalf("a post published with a date just gone went out by itself: %v, %v", slugs, err)
	}

	for _, missing := range []string{"00000000-0000-4000-8000-000000000000", "nope"} {
		if err := p.AdminPublishBlog(ctx, missing, time.Now()); !errors.Is(err, ErrNotFound) {
			t.Errorf("publish %q: %v", missing, err)
		}
		if err := p.AdminUnpublishBlog(ctx, missing); !errors.Is(err, ErrNotFound) {
			t.Errorf("unpublish %q: %v", missing, err)
		}
		if _, err := p.AdminBlogPreview(ctx, missing); !errors.Is(err, ErrNotFound) {
			t.Errorf("preview %q: %v", missing, err)
		}
	}
}
