package repository

import (
	"context"
	"time"

	"quickwasters-cms/db/sqlc"
)

// The gallery's statuses: a draft waits for the office or the owner to check it; a published item is on the
// gallery page.
const (
	GalleryDraft     = "draft"
	GalleryPublished = "published"
)

// GalleryPageSize is how many items the admin's gallery shows to a page.
const GalleryPageSize = 24

// GalleryPhoto is one of a job's photos: its name in the public store and its size.
type GalleryPhoto struct {
	Key           string
	Width, Height int
}

// GalleryItem is a job's photos: the after photo, and a before photo when there is one.
type GalleryItem struct {
	ID, Title, Area, Status string
	PublishedAt             *time.Time
	CreatedAt               time.Time
	UploadedBy, Uploader    string // the account's ID and name; "" once the account has gone
	After                   GalleryPhoto
	Before                  *GalleryPhoto // nil: none
}

// Published reports whether the item is on the gallery page.
func (g GalleryItem) Published() bool { return g.Status == GalleryPublished }

// GalleryFilter picks the admin's list: one status ("" for both), one person's uploads ("" for everyone's), a page.
type GalleryFilter struct {
	Status, UploadedBy string
	Page               int
}

// GalleryPage is one page of the admin's gallery, and how many items the filter has in all.
type GalleryPage struct {
	Items []GalleryItem
	Total int
}

// GalleryUpload is a photo the uploader kept, for a new item.
type GalleryUpload struct {
	Key, ContentType string
	Bytes            int64
	Width, Height    int
}

// GalleryInput is a new item: its words, who uploaded it, and its photos as kept.
type GalleryInput struct {
	Title, Area, UploadedBy string
	After                   GalleryUpload
	Before                  *GalleryUpload // nil: none
}

func galleryItem(id, title, area, status string, published *time.Time, created time.Time, by, uploader string,
	afterKey string, afterW, afterH int32, beforeKey string, beforeW, beforeH int32) GalleryItem {
	g := GalleryItem{ID: id, Title: title, Area: area, Status: status, PublishedAt: published, CreatedAt: created,
		UploadedBy: by, Uploader: uploader, After: GalleryPhoto{Key: afterKey, Width: int(afterW), Height: int(afterH)}}
	if beforeKey != "" {
		g.Before = &GalleryPhoto{Key: beforeKey, Width: int(beforeW), Height: int(beforeH)}
	}
	return g
}

// AdminGalleryItems is one page of the gallery's items, newest first.
func (p *Postgres) AdminGalleryItems(ctx context.Context, f GalleryFilter) (GalleryPage, error) {
	var status, by *string
	if f.Status != "" {
		status = &f.Status
	}
	if f.UploadedBy != "" {
		if !validID(f.UploadedBy) {
			return GalleryPage{Items: []GalleryItem{}}, nil
		}
		by = &f.UploadedBy
	}
	page := max(f.Page, 1)
	rs, err := p.q.AdminGalleryItems(ctx, sqlc.AdminGalleryItemsParams{Status: status, UploadedBy: by, Lim: GalleryPageSize,
		Off: int32((page - 1) * GalleryPageSize)})
	if err != nil {
		return GalleryPage{}, dbErr(err)
	}
	total, err := p.q.AdminCountGalleryItems(ctx, sqlc.AdminCountGalleryItemsParams{Status: status, UploadedBy: by})
	if err != nil {
		return GalleryPage{}, dbErr(err)
	}
	out := GalleryPage{Items: make([]GalleryItem, 0, len(rs)), Total: int(total)}
	for _, r := range rs {
		out.Items = append(out.Items, galleryItem(r.ID, r.Title, r.Area, r.Status, r.PublishedAt, r.CreatedAt, r.UploadedBy, r.Uploader,
			r.AfterKey, r.AfterWidth, r.AfterHeight, r.BeforeKey, r.BeforeWidth, r.BeforeHeight))
	}
	return out, nil
}

// AdminGalleryItem is one item; ErrNotFound when there is none.
func (p *Postgres) AdminGalleryItem(ctx context.Context, id string) (GalleryItem, error) {
	if !validID(id) {
		return GalleryItem{}, ErrNotFound
	}
	r, err := p.q.AdminGalleryItem(ctx, id)
	if err != nil {
		return GalleryItem{}, dbErr(err)
	}
	return galleryItem(r.ID, r.Title, r.Area, r.Status, r.PublishedAt, r.CreatedAt, r.UploadedBy, r.Uploader,
		r.AfterKey, r.AfterWidth, r.AfterHeight, r.BeforeKey, r.BeforeWidth, r.BeforeHeight), nil
}

// AdminAddGalleryItem keeps a new item, as a draft, with its photos, and returns its ID.
func (p *Postgres) AdminAddGalleryItem(ctx context.Context, in GalleryInput) (string, error) {
	var id string
	err := p.atomic(ctx, func(x *Postgres) error {
		photo := func(u GalleryUpload) (string, error) {
			mid, err := x.q.AdminAddGalleryPhoto(ctx, sqlc.AdminAddGalleryPhotoParams{StorageKey: u.Key, ContentType: u.ContentType,
				Bytes: u.Bytes, Width: int32(u.Width), Height: int32(u.Height), UploadedBy: staffID(in.UploadedBy)})
			return mid, dbErr(err)
		}
		after, err := photo(in.After)
		if err != nil {
			return err
		}
		var before *string
		if in.Before != nil {
			b, err := photo(*in.Before)
			if err != nil {
				return err
			}
			before = &b
		}
		id, err = x.q.AdminAddGalleryItem(ctx, sqlc.AdminAddGalleryItemParams{Title: in.Title, Area: in.Area, BeforeMediaID: before,
			AfterMediaID: after, UploadedBy: staffID(in.UploadedBy)})
		return dbErr(err)
	})
	return id, err
}

// AdminUpdateGalleryItem changes an item's words.
func (p *Postgres) AdminUpdateGalleryItem(ctx context.Context, id, title, area string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminUpdateGalleryItem(ctx, sqlc.AdminUpdateGalleryItemParams{ID: id, Title: title, Area: area}))
}

// AdminPublishGalleryItem puts a draft on the gallery page, and reports whether it went on (false: it was already).
func (p *Postgres) AdminPublishGalleryItem(ctx context.Context, id string) (bool, error) {
	if !validID(id) {
		return false, ErrNotFound
	}
	n, err := p.q.AdminPublishGalleryItem(ctx, id)
	return n == 1, dbErr(err)
}

// AdminDeleteGalleryItem deletes an item and its photos' records, and returns the photos' names in the store, for
// their files to be deleted next.
func (p *Postgres) AdminDeleteGalleryItem(ctx context.Context, id string) ([]string, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	var keys []string
	err := p.atomic(ctx, func(x *Postgres) error {
		r, err := x.q.AdminDeleteGalleryItem(ctx, id)
		if err != nil {
			return dbErr(err)
		}
		ids := []string{r.AfterMediaID}
		if r.BeforeMediaID != nil {
			ids = append(ids, *r.BeforeMediaID)
		}
		keys, err = x.q.AdminDeleteGalleryPhotos(ctx, ids)
		return dbErr(err)
	})
	return keys, err
}

// AdminCountGalleryDrafts is how many items wait to be checked.
func (p *Postgres) AdminCountGalleryDrafts(ctx context.Context) (int, error) {
	n, err := p.q.AdminCountGalleryDrafts(ctx)
	return int(n), dbErr(err)
}

// GalleryJobs is one page of the gallery page's jobs, the published ones, newest first; how many it has in all; and
// when the latest of them last changed, for the sitemap. A limit of 0 reads only the count and the time.
func (p *Postgres) GalleryJobs(ctx context.Context, limit, offset int) ([]GalleryItem, int, time.Time, error) {
	c, err := p.q.GalleryJobsCount(ctx)
	if err != nil {
		return nil, 0, time.Time{}, dbErr(err)
	}
	jobs := []GalleryItem{}
	if c.Total == 0 || limit <= 0 {
		return jobs, int(c.Total), c.Changed, nil
	}
	rs, err := p.q.GalleryJobs(ctx, sqlc.GalleryJobsParams{Lim: int32(limit), Off: int32(max(offset, 0))})
	if err != nil {
		return nil, 0, time.Time{}, dbErr(err)
	}
	for _, r := range rs {
		jobs = append(jobs, galleryItem(r.ID, r.Title, r.Area, GalleryPublished, r.PublishedAt, time.Time{}, "", "",
			r.AfterKey, r.AfterWidth, r.AfterHeight, r.BeforeKey, r.BeforeWidth, r.BeforeHeight))
	}
	return jobs, int(c.Total), c.Changed, nil
}
