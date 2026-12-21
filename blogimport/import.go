package blogimport

import (
	"context"
	"fmt"
	"net/url"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Prepared is a post ready for the database: its text rewritten and its
// fields in the CMS's terms.
type Prepared struct {
	Post
	Content       string
	CoverURL      string // root-relative when the image is on the site
	Canonical     string // empty when it's the post's own address, which the CMS writes itself
	ShareImageURL string // empty when it's the cover image, which the CMS uses then
	Changes       Changes
}

// Summary is what an import did, or would do.
type Summary struct {
	Posts, Skipped                int
	PostsAdded, PostsUpdated      int
	CategoriesAdded, CategoriesUp int
	Changes                       Changes
	NotInMap                      map[string]int // addresses links go to that the map doesn't list, with their counts
}

// Prepare rewrites every post marked for import. It stops at the first post
// whose text doesn't survive the rewrite, before anything is written.
func Prepare(e *Export, m Addresses) ([]Prepared, Summary, error) {
	var out []Prepared
	s := Summary{NotInMap: map[string]int{}}
	for _, p := range e.Posts {
		if !p.Import {
			s.Skipped++
			continue
		}
		content, ch, err := Rewrite(p.ContentHTML, p.URL, m)
		if err != nil {
			return nil, s, fmt.Errorf("post %s: %w", p.Slug, err)
		}
		for _, f := range []*string{&p.Title, &p.SEO.Title, &p.SEO.Description} {
			var n, d int
			*f, n = SpellBrand(*f)
			*f, d = Dashes(*f)
			ch.Brand += n
			ch.Dashes += d
		}
		if p.CoverImage != nil {
			cover := *p.CoverImage
			var n, d int
			cover.Alt, n = SpellBrand(cover.Alt)
			cover.Alt, d = Dashes(cover.Alt)
			ch.Brand += n
			ch.Dashes += d
			p.CoverImage = &cover
		}
		pr := Prepared{Post: p, Content: content, Changes: ch}
		base, err := url.Parse(p.URL)
		if err != nil {
			return nil, s, fmt.Errorf("post %s: %w", p.Slug, err)
		}
		if p.CoverImage != nil {
			pr.CoverURL = p.CoverImage.URL
			if path, ok := sitePath(p.CoverImage.URL, base); ok {
				pr.CoverURL = path
			}
		}
		if p.SEO.CanonicalURL != p.URL {
			pr.Canonical = p.SEO.CanonicalURL
		}
		if p.SEO.OGImage != "" && (p.CoverImage == nil || p.SEO.OGImage != p.CoverImage.URL) {
			pr.ShareImageURL = p.SEO.OGImage
		}
		for _, a := range ch.NotInMap {
			s.NotInMap[a]++
		}
		ch.NotInMap = nil
		s.Changes.Add(ch)
		out = append(out, pr)
	}
	for _, c := range e.Categories {
		_, n, d := spellCategory(c)
		s.Changes.Brand += n
		s.Changes.Dashes += d
	}
	s.Posts = len(out)
	return out, s, nil
}

// spellCategory spells the brand and writes " - " for long dashes in a
// category's name, description and SEO fields, and returns how many of each it
// changed.
func spellCategory(c Category) (Category, int, int) {
	brand, dashes := 0, 0
	for _, f := range []*string{&c.Name, &c.Description, &c.SEO.Title, &c.SEO.Description} {
		var n, d int
		*f, n = SpellBrand(*f)
		*f, d = Dashes(*f)
		brand += n
		dashes += d
	}
	return c, brand, dashes
}

// Beginner starts a transaction: a pool, or a transaction (which starts a
// savepoint).
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Import writes the export's categories and the posts marked for import, in
// one transaction. A category or post whose address is already in the CMS is
// updated, so running it again with a newer export brings the posts up to
// date; nothing is deleted. The posts are published, dated as on the live
// site, and their last change is WordPress's modified date. The byline is
// left empty, for the blog pages to show the business.
func Import(ctx context.Context, db Beginner, e *Export, m Addresses) (Summary, error) {
	posts, s, err := Prepare(e, m)
	if err != nil {
		return s, err
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		ids := map[string]string{} // category slug → id
		for _, c := range e.Categories {
			c, _, _ = spellCategory(c)
			var id string
			var added bool
			err := tx.QueryRow(ctx, `insert into blog_categories (name, slug, description, seo_title, meta_description)
				values ($1, $2, $3, $4, $5)
				on conflict (slug) do update set name = excluded.name, description = excluded.description,
					seo_title = excluded.seo_title, meta_description = excluded.meta_description, updated_at = now()
				returning id, (xmax = 0)`,
				c.Name, c.Slug, c.Description, c.SEO.Title, c.SEO.Description).Scan(&id, &added)
			if err != nil {
				return fmt.Errorf("category %s: %w", c.Slug, err)
			}
			ids[c.Slug] = id
			if added {
				s.CategoriesAdded++
			} else {
				s.CategoriesUp++
			}
		}
		for _, p := range posts {
			var id string
			var added bool
			cover := Image{}
			if p.CoverImage != nil {
				cover = *p.CoverImage
			}
			err := tx.QueryRow(ctx, `insert into blog_posts (slug, title, summary, content, status, published_at, category_id,
					cover_image_url, cover_image_alt, seo_title, meta_description, canonical_url, noindex, share_image_url,
					created_at, updated_at, content_updated_at)
				values ($1, $2, $3, $4, 'published', $5, $6, $7, $8, $9, $10, $11, $12, $13, $5, $14, $14)
				on conflict (slug) do update set title = excluded.title, summary = excluded.summary, content = excluded.content,
					status = 'published', published_at = excluded.published_at, category_id = excluded.category_id,
					cover_image_url = excluded.cover_image_url, cover_image_alt = excluded.cover_image_alt,
					seo_title = excluded.seo_title, meta_description = excluded.meta_description,
					canonical_url = excluded.canonical_url, noindex = excluded.noindex,
					share_image_url = excluded.share_image_url, structured_data = null, updated_at = excluded.updated_at,
					content_updated_at = excluded.content_updated_at
				returning id, (xmax = 0)`,
				p.Slug, p.Title, p.SEO.Description, p.Content, p.PublishedAt, ids[p.MainCategory],
				p.CoverURL, cover.Alt, p.SEO.Title, p.SEO.Description, p.Canonical, p.SEO.Noindex, p.ShareImageURL,
				p.UpdatedAt).Scan(&id, &added)
			if err != nil {
				return fmt.Errorf("post %s: %w", p.Slug, err)
			}
			if added {
				s.PostsAdded++
			} else {
				s.PostsUpdated++
			}
			if _, err := tx.Exec(ctx, "delete from blog_post_categories where post_id = $1", id); err != nil {
				return fmt.Errorf("post %s: %w", p.Slug, err)
			}
			for _, c := range p.Categories {
				if c == p.MainCategory {
					continue
				}
				if _, err := tx.Exec(ctx, "insert into blog_post_categories (post_id, category_id) values ($1, $2)", id, ids[c]); err != nil {
					return fmt.Errorf("post %s: %w", p.Slug, err)
				}
			}
		}
		return nil
	})
	return s, err
}

// NotInMapSorted lists the addresses the map doesn't list, most linked first.
func (s Summary) NotInMapSorted() []string {
	out := make([]string, 0, len(s.NotInMap))
	for a := range s.NotInMap {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if s.NotInMap[out[i]] != s.NotInMap[out[j]] {
			return s.NotInMap[out[i]] > s.NotInMap[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}
