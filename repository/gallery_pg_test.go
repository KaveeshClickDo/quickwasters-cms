//go:build pg

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// The gallery keeps a job's photos as a draft with who uploaded them, lists them by status and by person, changes
// their words, publishes a draft once, counts the drafts, and deletes an item with its photos' records.
func TestGallery(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	if _, err := tx.Exec(ctx, "delete from gallery_items"); err != nil {
		t.Fatal(err)
	}
	person := func(name string) string {
		var id string
		if err := tx.QueryRow(ctx, "insert into users (email, name, role) values ($1, $2, 'crew') returning id",
			fmt.Sprintf("%d@example.com", time.Now().UnixNano()), name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	carl, cath := person("Carl Crew"), person("Cath Crew")
	photo := func(name string) GalleryUpload {
		return GalleryUpload{Key: "public/images/gallery/" + name + ".jpg", ContentType: "image/jpeg", Bytes: 1000, Width: 1600, Height: 1200}
	}
	before := photo("garden-before")
	garden, err := r.AdminAddGalleryItem(ctx, GalleryInput{Title: "Garden clearance", Area: "Camden", UploadedBy: carl, After: photo("garden-after"), Before: &before})
	if err != nil {
		t.Fatal(err)
	}
	sofa, err := r.AdminAddGalleryItem(ctx, GalleryInput{Title: "Sofa removal", UploadedBy: cath, After: photo("sofa-after")})
	if err != nil {
		t.Fatal(err)
	}

	g, err := r.AdminGalleryItem(ctx, garden)
	if err != nil || g.Title != "Garden clearance" || g.Area != "Camden" || g.Status != GalleryDraft || g.Published() || g.PublishedAt != nil ||
		g.UploadedBy != carl || g.Uploader != "Carl Crew" || g.After.Key != "public/images/gallery/garden-after.jpg" || g.After.Width != 1600 ||
		g.Before == nil || g.Before.Key != "public/images/gallery/garden-before.jpg" || g.Before.Height != 1200 {
		t.Fatalf("kept %+v %v", g, err)
	}
	if s, _ := r.AdminGalleryItem(ctx, sofa); s.Before != nil {
		t.Errorf("a before photo out of nowhere: %+v", s.Before)
	}
	ids := func(f GalleryFilter) []string {
		t.Helper()
		page, err := r.AdminGalleryItems(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, g := range page.Items {
			out = append(out, g.ID)
		}
		if page.Total != len(out) {
			t.Errorf("%+v: total %d for %d items", f, page.Total, len(out))
		}
		return out
	}
	if got := ids(GalleryFilter{}); len(got) != 2 || !slices.Contains(got, garden) || !slices.Contains(got, sofa) {
		t.Errorf("every item: %v", got)
	}
	if got := ids(GalleryFilter{UploadedBy: cath}); !slices.Equal(got, []string{sofa}) {
		t.Errorf("Cath's: %v", got)
	}
	if got := ids(GalleryFilter{UploadedBy: "not-an-id"}); len(got) != 0 {
		t.Errorf("a malformed person: %v", got)
	}
	if n, err := r.AdminCountGalleryDrafts(ctx); err != nil || n != 2 {
		t.Errorf("drafts: %d %v", n, err)
	}

	if err := r.AdminUpdateGalleryItem(ctx, garden, "Garden and shed clearance", ""); err != nil {
		t.Fatal(err)
	}
	if went, err := r.AdminPublishGalleryItem(ctx, garden); err != nil || !went {
		t.Fatalf("published: %v %v", went, err)
	}
	if went, err := r.AdminPublishGalleryItem(ctx, garden); err != nil || went {
		t.Errorf("published twice: %v %v", went, err)
	}
	if g, _ := r.AdminGalleryItem(ctx, garden); g.Title != "Garden and shed clearance" || g.Area != "" || !g.Published() || g.PublishedAt == nil {
		t.Errorf("changed and published: %+v", g)
	}
	if got := ids(GalleryFilter{Status: GalleryPublished}); !slices.Equal(got, []string{garden}) {
		t.Errorf("published: %v", got)
	}
	if got := ids(GalleryFilter{Status: GalleryDraft}); !slices.Equal(got, []string{sofa}) {
		t.Errorf("drafts: %v", got)
	}

	keys, err := r.AdminDeleteGalleryItem(ctx, garden)
	slices.Sort(keys)
	if err != nil || !slices.Equal(keys, []string{"public/images/gallery/garden-after.jpg", "public/images/gallery/garden-before.jpg"}) {
		t.Fatalf("deleted: %v %v", keys, err)
	}
	var media int
	if err := tx.QueryRow(ctx, "select count(*) from media where storage_key like 'public/images/gallery/garden-%'").Scan(&media); err != nil || media != 0 {
		t.Errorf("its photos' records stayed: %d %v", media, err)
	}
	if _, err := r.AdminGalleryItem(ctx, garden); !errors.Is(err, ErrNotFound) {
		t.Errorf("after the delete: %v", err)
	}
	if _, err := r.AdminDeleteGalleryItem(ctx, garden); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	for _, id := range []string{"not-an-id", "00000000-0000-4000-8000-000000000000"} {
		if err := r.AdminUpdateGalleryItem(ctx, id, "x", ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("update %s: %v", id, err)
		}
		if _, err := r.AdminGalleryItem(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("read %s: %v", id, err)
		}
	}
}

// The gallery page reads only the published jobs, newest first, a page at a time, with how many there are and when
// the latest of them changed; a limit of 0 reads only those two.
func TestGalleryJobs(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	if _, err := tx.Exec(ctx, "delete from gallery_items"); err != nil {
		t.Fatal(err)
	}
	if jobs, n, _, err := r.GalleryJobs(ctx, 12, 0); err != nil || n != 0 || len(jobs) != 0 {
		t.Fatalf("none: %v %d %v", jobs, n, err)
	}
	add := func(title string) string {
		id, err := r.AdminAddGalleryItem(ctx, GalleryInput{Title: title, After: GalleryUpload{Key: "public/images/gallery/" + title + ".jpg",
			ContentType: "image/jpeg", Bytes: 1, Width: 10, Height: 10}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	older, newer, draft := add("older"), add("newer"), add("draft")
	for _, id := range []string{older, newer} {
		if _, err := r.AdminPublishGalleryItem(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	// One transaction has one now(): the older job is made older.
	if _, err := tx.Exec(ctx, "update gallery_items set published_at = published_at - interval '1 hour' where id = $1", older); err != nil {
		t.Fatal(err)
	}
	jobs, n, changed, err := r.GalleryJobs(ctx, 1, 0)
	if err != nil || n != 2 || len(jobs) != 1 || jobs[0].ID != newer || !jobs[0].Published() || changed.IsZero() {
		t.Fatalf("page 1: %+v %d %v %v", jobs, n, changed, err)
	}
	if jobs, _, _, _ := r.GalleryJobs(ctx, 1, 1); len(jobs) != 1 || jobs[0].ID != older {
		t.Errorf("page 2: %+v", jobs)
	}
	if jobs, n, _, err := r.GalleryJobs(ctx, 0, 0); err != nil || n != 2 || len(jobs) != 0 {
		t.Errorf("the count alone: %v %d %v", jobs, n, err)
	}
	all, _, _, _ := r.GalleryJobs(ctx, 12, 0)
	for _, j := range all {
		if j.ID == draft {
			t.Error("a draft is on the page")
		}
	}
}
