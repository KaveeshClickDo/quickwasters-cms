// Package devdata is what a development database starts with: a made-up blog
// whose categories and posts show every state the blog pages handle (several
// pages, a second category, a draft, a post dated next week, one hidden from
// Google, SEO fields, an empty category). Only the development command
// (tools/dev) uses it, so none of it is in the CMS program.
//
// Nothing here is real: no customer, no client facts, no prices. Slugs start
// with "sample-", so they never meet the posts moved from WordPress.
package devdata

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ClusterName is the name compose.yaml gives the development PostgreSQL. No
// other database has it, so CheckDatabase tells the development database
// apart from a real one, whatever address it is reached at (a tunnel to a
// server also looks like 127.0.0.1).
const ClusterName = "quickwasters-dev"

// CheckDatabase returns an error unless pool is the development database from
// compose.yaml. The development command checks it before writing anything.
func CheckDatabase(ctx context.Context, pool *pgxpool.Pool) error {
	var name string
	if err := pool.QueryRow(ctx, "select current_setting('cluster_name')").Scan(&name); err != nil {
		return err
	}
	if name != ClusterName {
		return fmt.Errorf("not the development database from compose.yaml (its cluster_name is %q, not %q): nothing was changed", name, ClusterName)
	}
	return nil
}

// Seed adds the sample blog when the blog has no categories (so no posts
// either), and reports whether it did. Dates count back from now: the newest
// post is a day old.
func Seed(ctx context.Context, pool *pgxpool.Pool, now time.Time) (added bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "select exists (select 1 from blog_categories)").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		ids := map[string]string{} // category slug → id
		for _, c := range Categories {
			var id string
			err := tx.QueryRow(ctx, `insert into blog_categories (name, slug, description, seo_title, meta_description, created_at, updated_at)
				values ($1, $2, $3, $4, $5, $6, $6) returning id`,
				c.Name, c.Slug, c.Description, c.SEOTitle, c.MetaDescription, now.AddDate(0, 0, -90)).Scan(&id)
			if err != nil {
				return fmt.Errorf("category %s: %w", c.Slug, err)
			}
			ids[c.Slug] = id
		}
		for _, p := range Posts {
			// A draft has no date yet; a post dated in the future was written
			// recently; any other was written on its date.
			status, published, created := "draft", (*time.Time)(nil), now.Add(-2*time.Hour)
			if !p.Draft {
				date := now.AddDate(0, 0, -p.DaysAgo)
				status, published = "published", &date
				if p.DaysAgo > 0 {
					created = date
				}
			}
			var jsonLD json.RawMessage // NULL unless set
			if p.StructuredData != "" {
				jsonLD = json.RawMessage(p.StructuredData)
			}
			var id string
			err := tx.QueryRow(ctx, `insert into blog_posts (slug, title, summary, content, status, published_at, category_id,
					author_name, seo_title, meta_description, noindex, structured_data, created_at, updated_at, content_updated_at)
				values ($1, $2, $3, $4, $5, $6, $7, 'Sample Author', $8, $9, $10, $11, $12, $12, $12) returning id`,
				p.Slug, p.Title, p.Summary, p.Content, status, published, ids[p.Category],
				p.SEOTitle, p.MetaDescription, p.Noindex, jsonLD, created).Scan(&id)
			if err != nil {
				return fmt.Errorf("post %s: %w", p.Slug, err)
			}
			if p.AlsoIn != "" {
				if _, err := tx.Exec(ctx, "insert into blog_post_categories (post_id, category_id) values ($1, $2)", id, ids[p.AlsoIn]); err != nil {
					return fmt.Errorf("post %s: %w", p.Slug, err)
				}
			}
		}
		added = true
		return nil
	})
	return added, err
}

// Category is a sample blog category.
type Category struct {
	Name, Slug, Description, SEOTitle, MetaDescription string
}

// Post is a sample blog post.
type Post struct {
	Slug, Title, Summary string
	Content              string // HTML, as the editor saves it
	Category             string // the main category's slug
	AlsoIn               string // a second category's slug, or ""
	DaysAgo              int    // its date: this many days ago (negative: in the future, so hidden until then)
	Draft                bool
	Noindex              bool
	SEOTitle             string
	MetaDescription      string
	StructuredData       string // JSON-LD, as pasted in the editor
}

// Categories are the sample categories. The last one has no posts.
var Categories = []Category{
	{Name: "Tips (sample)", Slug: "sample-tips", Description: "A made-up category for development, with enough posts for a second page."},
	{Name: "Recycling (sample)", Slug: "sample-recycling", Description: "A made-up category for development, with its own SEO title and description.",
		SEOTitle: "Recycling posts (sample SEO title)", MetaDescription: "A made-up meta description for a category page, set in the admin."},
	{Name: "Moving home (sample)", Slug: "sample-moving-home", Description: "A made-up category for development."},
	{Name: "Empty (sample)", Slug: "sample-empty", Description: "A made-up category with no posts, to show the empty page."},
}

// Posts are the sample posts: 16 on the site, newest first (two pages of
// twelve), then a draft and one dated next week, which the site doesn't show.
var Posts = []Post{
	{Slug: "sample-loft-clear-out", Title: "Getting a loft ready for a clear-out", Category: "sample-tips", DaysAgo: 1,
		Summary: "A made-up post for development, with an everyday summary of about two lines.", Content: standard},
	{Slug: "sample-old-sofa", Title: "What to do with an old sofa", Category: "sample-recycling", AlsoIn: "sample-tips", DaysAgo: 4,
		Summary: "A short summary.", Content: short},
	{Slug: "sample-garage-weekend", Title: "Sorting out a garage in a weekend", Category: "sample-tips", DaysAgo: 8,
		Summary: "A long post, so the reading time shows several minutes. Its summary is longer too, so the card has more text to fit than most of the others do.", Content: long},
	{Slug: "sample-flat-between-tenants", Title: "Clearing a flat between tenants", Category: "sample-moving-home", DaysAgo: 12,
		Summary: "A made-up post for development.", Content: standard},
	{Slug: "sample-moving-day-checklist", Title: "A simple checklist for moving day", Category: "sample-moving-home", DaysAgo: 15,
		Summary: "This post has its own SEO title and meta description.", Content: standard,
		SEOTitle: "Moving day checklist (sample SEO title)", MetaDescription: "A made-up meta description, set in the post's SEO fields, which search engines may show under the title."},
	{Slug: "sample-garden-tidy-up", Title: "After a big garden tidy-up", Category: "sample-recycling", DaysAgo: 19,
		Content: short}, // no summary
	{Slug: "sample-small-kitchen", Title: "Making space in a small kitchen", Category: "sample-tips", DaysAgo: 23,
		Summary: "A made-up post for development.", Content: standard},
	{Slug: "sample-after-building-work", Title: "Clearing up after building work", Category: "sample-recycling", DaysAgo: 27, Noindex: true,
		Summary: "This post is hidden from Google: it has a noindex tag and isn't in the sitemap.", Content: standard},
	{Slug: "sample-smaller-home", Title: "Moving to a smaller home", Category: "sample-moving-home", DaysAgo: 31,
		Summary: "Another long post.", Content: long},
	{Slug: "sample-office-move", Title: "Planning an office move", Category: "sample-moving-home", DaysAgo: 36,
		Summary: "This post has JSON-LD pasted in its SEO fields.", Content: standard,
		StructuredData: `{"@context": "https://schema.org", "@type": "BlogPosting", "headline": "Planning an office move"}`},
	{Slug: "sample-old-mattress", Title: "What happens to an old mattress", Category: "sample-recycling", DaysAgo: 41,
		Summary: "A made-up post for development.", Content: short},
	{Slug: "sample-spring-clean", Title: "A spring clean, room by room", Category: "sample-tips", DaysAgo: 46,
		Summary: "A made-up post for development.", Content: standard},
	{Slug: "sample-shed-before-winter", Title: "Clearing a shed before winter", Category: "sample-tips", DaysAgo: 52,
		Summary: "A made-up post for development.", Content: short},
	{Slug: "sample-ready-to-sell", Title: "Getting a home ready to sell", Category: "sample-moving-home", DaysAgo: 58,
		Summary: "A made-up post for development.", Content: standard},
	{Slug: "sample-student-house", Title: "Clearing a student house at the end of term", Category: "sample-moving-home", DaysAgo: 65,
		Summary: "A made-up post for development.", Content: standard},
	{Slug: "sample-long-title", Title: "A sample post with a very long title, which runs onto two or three lines on a phone, to check how the cards and the heading wrap",
		Category: "sample-tips", DaysAgo: 72, Summary: "The oldest post: the last one on the third page.", Content: short},
	{Slug: "sample-draft", Title: "A draft that isn't on the site yet", Category: "sample-tips", Draft: true,
		Summary: "Drafts show in the admin only.", Content: standard},
	{Slug: "sample-next-week", Title: "A post dated next week", Category: "sample-recycling", DaysAgo: -7,
		Summary: "Published, but dated next week, so the site shows it from then.", Content: short},
}

const notice = `<p>This is made-up sample text for developing the site. It isn't real advice.</p>`

const short = notice + `
<p>A short post shows how the page looks with little to read. This second paragraph ends it.</p>`

const standard = notice + `
<p>It shows how a post looks with headings, lists, a link and a quote. Body text runs over a few lines, so the line length and the spacing can be checked on a phone and on a wide screen.</p>
<h2>A heading inside the post</h2>
<p>A link looks <a href="/blog/">like this</a>, and words can be <strong>bold</strong> or <em>in italics</em>.</p>
<ul>
<li>A list item</li>
<li>A second item, a little longer than the first, so that it wraps on a narrow screen</li>
<li>A third item</li>
</ul>
<h3>A smaller heading</h3>
<p>This paragraph shows the space between a heading and the text under it.</p>
<blockquote>A quote, set apart from the text around it.</blockquote>
<ol>
<li>A numbered step</li>
<li>The next step</li>
</ol>
<p>A closing paragraph.</p>`

// long is about 1,000 words: a five-minute read.
var long = standard + `
<table><thead><tr><th>A column</th><th>Another column</th></tr></thead><tbody>
<tr><td>A cell</td><td>Another cell</td></tr>
<tr><td>A second row</td><td>A longer cell, to see how a table wraps on a phone</td></tr>
</tbody></table>` + strings.Repeat(`
<h2>Another section</h2>
<p>More body text, here only to make the post long. It repeats so the page has several sections to scroll through, the way a real guide might.
Each section has a heading and two paragraphs of plain sentences, which is enough to check the spacing between them on every screen size.</p>
<p>A second paragraph in the section. The words carry no meaning: they fill the space that real writing will take, so the layout can be judged
before any of the real posts are moved across from the current site.</p>`, 9)
