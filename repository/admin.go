package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"quickwasters-cms/db/sqlc"
	"quickwasters-cms/richtext"
)

// The admin's side of the database. Updates refresh updated_at (in SQL) and
// the service layer purges the page cache after each write.

// ErrDuplicate is a unique constraint or slug clash on Field.
type ErrDuplicate struct{ Field string }

func (e ErrDuplicate) Error() string { return "duplicate " + e.Field }

// ErrInUse: other content still uses it, so it can't be deleted.
var ErrInUse = errors.New("still in use")

// uniqueFields maps unique constraints to the form field they guard.
var uniqueFields = map[string]string{
	"blog_posts_slug_key": "slug", "blog_categories_name_key": "name", "blog_categories_slug_key": "slug",
	"users_email_key": "email", "redirects_from_path_key": "from",
}

// dbErr turns unique violations into ErrDuplicate and "no rows" into ErrNotFound.
func dbErr(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		if f, ok := uniqueFields[pg.ConstraintName]; ok {
			return ErrDuplicate{f}
		}
	}
	return notFound(err)
}

// inUse turns a delete that other rows still point at into ErrInUse.
func inUse(n int64, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" { // foreign_key_violation
		return ErrInUse
	}
	return rows(n, err)
}

// atomic runs fn in a transaction (a savepoint inside one).
func (p *Postgres) atomic(ctx context.Context, fn func(x *Postgres) error) error {
	return p.inTx(ctx, func(q *sqlc.Queries) error { return fn(&Postgres{q: q}) })
}

func rows(n int64, err error) error {
	if err != nil {
		return dbErr(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AdminCounts are the dashboard's numbers: the enquiries waiting at each step, and the blog's posts by status.
type AdminCounts struct {
	NewEnquiries, PricesWaiting, Booked int
	Drafts, Scheduled, Published        int // a published post dated to come is scheduled
}

func (p *Postgres) AdminCounts(ctx context.Context) (AdminCounts, error) {
	r, err := p.q.AdminCounts(ctx)
	return AdminCounts{
		NewEnquiries: int(r.NewEnquiries), PricesWaiting: int(r.PricesWaiting), Booked: int(r.Booked),
		Drafts: int(r.Drafts), Scheduled: int(r.Scheduled), Published: int(r.Published),
	}, err
}

// ---- Blog categories ---------------------------------------------------------

// AdminCategory is a blog category (Uses counts its posts).
type AdminCategory struct {
	ID, Name, Slug, Description string
	Uses                        int
	UpdatedAt                   time.Time
}

// CategoryInput is the category form.
type CategoryInput struct {
	Name, Slug, Description string
}

func (p *Postgres) AdminBlogCategories(ctx context.Context) ([]AdminCategory, error) {
	rs, err := p.q.AdminListBlogCategories(ctx)
	out := make([]AdminCategory, 0, len(rs))
	for _, r := range rs {
		out = append(out, AdminCategory{r.ID, r.Name, r.Slug, r.Description, int(r.BlogCount), r.UpdatedAt})
	}
	return out, err
}

func (p *Postgres) AdminBlogCategory(ctx context.Context, id string) (AdminCategory, error) {
	if !validID(id) {
		return AdminCategory{}, ErrNotFound
	}
	r, err := p.q.AdminGetBlogCategory(ctx, id)
	return AdminCategory{ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description}, dbErr(err)
}

// AdminSaveBlogCategory runs in a savepoint: a unique violation leaves the caller's transaction usable.
func (p *Postgres) AdminSaveBlogCategory(ctx context.Context, id string, in CategoryInput) (string, error) {
	if id != "" && !validID(id) {
		return "", ErrNotFound
	}
	var out string
	err := p.atomic(ctx, func(x *Postgres) error {
		var err error
		out, err = x.saveBlogCategory(ctx, id, in)
		return err
	})
	return out, err
}

func (p *Postgres) saveBlogCategory(ctx context.Context, id string, in CategoryInput) (string, error) {
	if taken, err := p.q.AdminBlogCategorySlugTaken(ctx, sqlc.AdminBlogCategorySlugTakenParams{Slug: in.Slug, ExcludeID: optionalID(id)}); err != nil {
		return "", err
	} else if taken {
		return "", ErrDuplicate{"slug"}
	}
	desc := strings.TrimSpace(in.Description)
	if id == "" {
		id, err := p.q.AdminCreateBlogCategory(ctx, sqlc.AdminCreateBlogCategoryParams{Name: in.Name, Slug: in.Slug, Description: desc})
		return id, dbErr(err)
	}
	return id, rows(p.q.AdminUpdateBlogCategory(ctx, sqlc.AdminUpdateBlogCategoryParams{ID: id, Name: in.Name, Slug: in.Slug, Description: desc}))
}

// AdminDeleteBlogCategory refuses while posts use the category, as their main
// category or another one (the foreign keys refuse too).
func (p *Postgres) AdminDeleteBlogCategory(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		n, err := q.AdminBlogCategoryUses(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrInUse
		}
		return inUse(q.AdminDeleteBlogCategory(ctx, id))
	})
}

// SEOInput is the SEO tab of a blog post.
type SEOInput struct {
	Title, Description, Canonical string
	StructuredData                json.RawMessage // nil: none
}

// ---- Blog posts --------------------------------------------------------------

// AdminBlogRow is a blog in the admin list.
type AdminBlogRow struct {
	ID, Title, Slug, ImageURL, Category string
	CategoryID                          string
	HasSEO                              bool
	CreatedAt, UpdatedAt                time.Time
	Status                              string     // StatusDraft or StatusPublished
	PublishedAt                         *time.Time // nil until it's first published
	Scheduled                           bool       // published, but its time hasn't come
}

// A post's status: a draft, which visitors can't see, or published. A
// published post whose date is to come is scheduled: visitors see it then.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// BlogInput is the blog details form (the image is set separately).
type BlogInput struct {
	Title, Slug, CategoryID, Summary, Content string
}

// AdminBlog is everything the blog editor shows.
type AdminBlog struct {
	ID string
	BlogInput
	ImageURL             string
	ImageAlt             string     // the cover's alt text
	Status               string     // StatusDraft or StatusPublished
	PublishedAt          *time.Time // nil until it's first published
	Scheduled            bool       // published, but its time hasn't come
	SEO                  SEOInput
	CreatedAt, UpdatedAt time.Time
}

func (p *Postgres) AdminBlogs(ctx context.Context) ([]AdminBlogRow, error) {
	rs, err := p.q.AdminListBlogs(ctx)
	out := make([]AdminBlogRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, AdminBlogRow{ID: r.ID, Title: r.Title, Slug: r.Slug, ImageURL: r.CoverImageUrl, Category: r.CategoryName, CategoryID: r.CategoryID, HasSEO: r.HasSeo,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Status: r.Status, PublishedAt: r.PublishedAt, Scheduled: r.Scheduled})
	}
	return out, err
}

func (p *Postgres) AdminBlog(ctx context.Context, id string) (*AdminBlog, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	r, err := p.q.AdminGetBlog(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	b := &AdminBlog{ID: r.ID, ImageURL: r.CoverImageUrl, ImageAlt: r.CoverImageAlt, Status: r.Status, PublishedAt: r.PublishedAt, Scheduled: r.Scheduled,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, BlogInput: BlogInput{Title: r.Title, Slug: r.Slug, CategoryID: r.CategoryID, Summary: r.Summary, Content: r.Content},
		SEO: SEOInput{Title: r.SeoTitle, Description: r.MetaDescription, Canonical: r.CanonicalUrl}}
	if len(r.StructuredData) > 0 && string(r.StructuredData) != "null" {
		b.SEO.StructuredData = r.StructuredData
	}
	return b, nil
}

// AdminSaveBlog runs in a savepoint: a unique violation leaves the caller's
// transaction usable. A category ID that isn't one is ErrNotFound, as if the
// category had just been deleted.
func (p *Postgres) AdminSaveBlog(ctx context.Context, id string, in BlogInput) (string, error) {
	if id != "" && !validID(id) || !validID(in.CategoryID) {
		return "", ErrNotFound
	}
	var out string
	err := p.atomic(ctx, func(x *Postgres) error {
		var err error
		out, err = x.saveBlog(ctx, id, in)
		return err
	})
	return out, err
}

func (p *Postgres) saveBlog(ctx context.Context, id string, in BlogInput) (string, error) {
	if taken, err := p.q.AdminBlogSlugTaken(ctx, sqlc.AdminBlogSlugTakenParams{Slug: in.Slug, ExcludeID: optionalID(id)}); err != nil {
		return "", err
	} else if taken {
		return "", ErrDuplicate{"slug"}
	}
	if id == "" {
		id, err := p.q.AdminCreateBlog(ctx, sqlc.AdminCreateBlogParams{Title: in.Title, Slug: in.Slug, CategoryID: in.CategoryID, Summary: in.Summary, Content: in.Content})
		return id, dbErr(err)
	}
	old, err := p.q.AdminGetBlogWords(ctx, id)
	if err != nil {
		return "", notFound(err)
	}
	changed := WordsChanged(old.Title, old.Summary, old.Content, in)
	return id, rows(p.q.AdminUpdateBlog(ctx, sqlc.AdminUpdateBlogParams{ID: id, Title: in.Title, Slug: in.Slug, CategoryID: in.CategoryID,
		Summary: in.Summary, Content: in.Content, ContentChanged: changed}))
}

// WordsChanged reports whether saving in changes what a reader gets from a
// post with title, summary and content, not only its markup: its
// last-changed date moves when it does.
func WordsChanged(title, summary, content string, in BlogInput) bool {
	return title != in.Title || summary != in.Summary || richtext.Fingerprint(content) != richtext.Fingerprint(in.Content)
}

// AdminBlogPages are the pages a post is on, for telling search engines
// they've changed.
func (p *Postgres) AdminBlogPages(ctx context.Context, id string) (*PostPages, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	r, err := p.q.AdminGetBlogPages(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	return &PostPages{Slug: r.Slug, Categories: r.CategorySlugs}, nil
}

// AdminSetBlogImage sets the cover image and its alt text, and returns the
// previous URL.
func (p *Postgres) AdminSetBlogImage(ctx context.Context, id, url, alt string) (string, error) {
	if !validID(id) {
		return "", ErrNotFound
	}
	old, err := p.q.AdminSetBlogImage(ctx, sqlc.AdminSetBlogImageParams{ID: id, ImageUrl: url, ImageAlt: alt})
	return old, dbErr(err)
}

// AdminSetBlogImageAlt changes the cover image's alt text.
func (p *Postgres) AdminSetBlogImageAlt(ctx context.Context, id, alt string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminSetBlogImageAlt(ctx, sqlc.AdminSetBlogImageAltParams{ID: id, ImageAlt: alt}))
}

func (p *Postgres) AdminSaveBlogSEO(ctx context.Context, id string, in SEOInput) error {
	if !validID(id) {
		return ErrNotFound
	}
	var data json.RawMessage
	if len(in.StructuredData) > 0 {
		data = in.StructuredData
	}
	return rows(p.q.AdminUpdateBlogSEO(ctx, sqlc.AdminUpdateBlogSEOParams{ID: id,
		SeoTitle: strings.TrimSpace(in.Title), MetaDescription: strings.TrimSpace(in.Description),
		CanonicalUrl: strings.TrimSpace(in.Canonical), StructuredData: data}))
}

// AdminPublishBlog publishes a post dated at: on the site at once when that
// time has passed, or scheduled to go out then. It also changes the date of a
// post that's published.
func (p *Postgres) AdminPublishBlog(ctx context.Context, id string, at time.Time) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminPublishBlog(ctx, sqlc.AdminPublishBlogParams{ID: id, PublishedAt: &at}))
}

// AdminUnpublishBlog takes a post off the site, back to a draft.
func (p *Postgres) AdminUnpublishBlog(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminUnpublishBlog(ctx, id))
}

// AdminBlogPreview is a post as its page shows it, whatever its status, for
// the admin's preview. A draft's date is the day it was made.
func (p *Postgres) AdminBlogPreview(ctx context.Context, id string) (*Blog, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	r, err := p.q.GetBlogForPreview(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	return &Blog{
		BlogCard: BlogCard{
			ID: r.ID, Slug: r.Slug, Title: r.Title, Summary: r.Summary, ImageURL: r.CoverImageUrl,
			CategoryName: r.CategoryName, CategorySlug: r.CategorySlug, PublishedAt: r.PublishedAt,
		},
		ImageAlt: r.CoverImageAlt, Content: r.Content, SEOTitle: r.SeoTitle, MetaDescription: r.MetaDescription,
		CanonicalURL: r.CanonicalUrl, Noindex: r.Noindex, StructuredData: r.StructuredData, CategoryID: r.CategoryID, ModifiedAt: r.ModifiedAt,
	}, nil
}

// AdminDeleteBlog deletes a blog and its pictures' rows, and returns its cover
// image's URL and its pictures' storage keys, for their files to go too.
func (p *Postgres) AdminDeleteBlog(ctx context.Context, id string) (cover string, pictures []string, err error) {
	if !validID(id) {
		return "", nil, ErrNotFound
	}
	err = p.inTx(ctx, func(q *sqlc.Queries) error {
		if pictures, err = q.AdminDeleteBlogMedia(ctx, &id); err != nil {
			return err
		}
		cover, err = q.AdminDeleteBlog(ctx, id)
		return err
	})
	if err != nil {
		return "", nil, dbErr(err)
	}
	return cover, pictures, nil
}

// MediaInput is a picture uploaded for a post's text.
type MediaInput struct {
	Key, ContentType, Alt string
	Bytes                 int64
	Width, Height         int
	PostID, UploadedBy    string // "" for none
}

// AdminAddMedia records a picture uploaded for a post.
func (p *Postgres) AdminAddMedia(ctx context.Context, m MediaInput) error {
	if m.PostID != "" && !validID(m.PostID) {
		return ErrNotFound
	}
	return dbErr(p.q.AdminAddMedia(ctx, sqlc.AdminAddMediaParams{StorageKey: m.Key, ContentType: m.ContentType, Bytes: m.Bytes,
		Width: int32(m.Width), Height: int32(m.Height), Alt: m.Alt, PostID: optionalID(m.PostID), UploadedBy: staffID(m.UploadedBy)}))
}

// ---- Staff accounts --------------------------------------------------------------

// MakeAdmin makes the account with this email an owner with the given bcrypt
// hash, enabled and unlocked, or creates it, and gives its ID. The
// create-admin command uses it (it's how the first owner gets in, and the
// way back in for an owner who has lost their phone: resetTwoStep turns
// two-step login off, to be set up again), and so does the development
// command for its owner login.
func (p *Postgres) MakeAdmin(ctx context.Context, name, email, hash string, resetTwoStep bool) (id string, created bool, err error) {
	err = p.inTx(ctx, func(q *sqlc.Queries) error {
		u, err := q.GetUserByEmail(ctx, email)
		if err == nil {
			id = u.ID
			if err := rows(q.AdminPromoteUser(ctx, sqlc.AdminPromoteUserParams{ID: u.ID, PasswordHash: hash})); err != nil || !resetTwoStep {
				return err
			}
			return clearTwoStep(ctx, q, u.ID)
		}
		if !errors.Is(notFound(err), ErrNotFound) {
			return err
		}
		created = true
		id, err = q.AdminCreateOwner(ctx, sqlc.AdminCreateOwnerParams{Name: strings.TrimSpace(name), Email: email, PasswordHash: hash})
		return err
	})
	return id, created, err
}
