//go:build pg

package admin

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
)

// The crew upload a job's photos from the upload page and see their own; the office checks a draft and publishes
// it, after which the crew may no longer change it; the office changes its words and deletes it, files and all; each
// change goes in the change log; and a writer has no gallery.
func TestGalleryAdmin(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.exec("delete from gallery_items")
	logged := func(summary string) bool {
		var n int
		if err := e.tx.QueryRow(ctx, "select count(*) from audit_log where action like 'gallery.%' and summary = $1", summary).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	files := func() int { // the gallery's files kept, originals and copies
		n := 0
		_ = filepath.WalkDir(filepath.Join(e.uploads, "public", "images", "gallery"), func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}

	// The crew upload, and what's refused keeps nothing.
	e.admin.Role = auth.RoleCrew
	expect(t, "the upload page", e.get("/admin/gallery/new"), 200, "Upload a job&#39;s photos", `enctype="multipart/form-data"`, `name="after"`,
		`name="before"`, `<option value="Camden">`, "keep faces, house numbers and number plates out")
	expect(t, "no words", e.upload("/admin/gallery", map[string]string{"title": " "}, "after"), 422, "Say what the job was", "choose the photos again")
	expect(t, "no after photo", e.upload("/admin/gallery", map[string]string{"title": "Garden clearance"}, "before"), 422, "Choose the photo after the job.")
	expect(t, "not a photo", e.postFiles("/admin/gallery", url.Values{"title": {"Garden clearance"}}, map[string][]byte{"after": []byte("not a picture")}), 422,
		"only JPEG, PNG and WebP images are allowed")
	if n := files(); n != 0 {
		t.Fatalf("%d files kept by refused uploads", n)
	}
	w := e.upload("/admin/gallery", map[string]string{"title": "  Garden   clearance ", "area": "Camden"}, "after,before")
	expect(t, "uploaded", w, 204)
	if f := flashOf(t, w); f.Message != "Uploaded. The office checks the photos before they go on the website." {
		t.Errorf("flash %+v", f)
	}
	id := strings.TrimPrefix(w.Header().Get("HX-Redirect"), "/admin/gallery/")
	g, err := e.store.AdminGalleryItem(ctx, id)
	if err != nil || g.Title != "Garden clearance" || g.Area != "Camden" || g.UploadedBy != e.admin.ID || g.Published() || g.Before == nil ||
		!strings.HasPrefix(g.After.Key, "public/images/gallery/garden-clearance-camden-after-") || g.After.Width != 800 {
		t.Fatalf("kept %+v %v", g, err)
	}
	if n := files(); n != 8 { // two photos, each with its 640, 1080 and 1920 copies
		t.Errorf("%d files kept, want 8", n)
	}
	if !logged("Uploaded the photos of \u201cGarden clearance\u201d") {
		t.Error("the upload isn't in the change log")
	}
	expect(t, "the crew's view", e.get("/admin/gallery/"+id), 200, "Garden clearance", "Waiting for the office to check it.", `alt="Before: Garden clearance"`,
		`alt="After: Garden clearance"`, g.After.Key+".w1080.webp", "The words")
	if strings.Contains(e.get("/admin/gallery/"+id).Body.String(), "Publish on the gallery") {
		t.Error("the crew may publish")
	}

	// Someone else's upload: the crew don't see it.
	var cath string
	e.exec("insert into users (email, name, role) values ($1, 'Cath Crew', 'crew')", fmt.Sprintf("cath.%d@example.com", time.Now().UnixNano()))
	if err := e.tx.QueryRow(ctx, "select id from users where name = 'Cath Crew' order by created_at desc limit 1").Scan(&cath); err != nil {
		t.Fatal(err)
	}
	sofa, err := e.store.AdminAddGalleryItem(ctx, repository.GalleryInput{Title: "Sofa removal", UploadedBy: cath,
		After: repository.GalleryUpload{Key: "public/images/gallery/sofa.jpg", ContentType: "image/jpeg", Bytes: 10, Width: 10, Height: 10}})
	if err != nil {
		t.Fatal(err)
	}
	list := e.get("/admin/gallery")
	expect(t, "the crew's list", list, 200, "Garden clearance", "/admin/gallery/"+id)
	if strings.Contains(list.Body.String(), "Sofa removal") {
		t.Error("the crew see someone else's upload")
	}
	expect(t, "someone else's", e.get("/admin/gallery/"+sofa), 404)
	expect(t, "the crew publishing", e.do("POST", "/admin/gallery/"+id+"/publish", url.Values{}), 403)
	expect(t, "the crew changing their draft", e.do("POST", "/admin/gallery/"+id, url.Values{"title": {"Garden clearance"}, "area": {"Camden Town"}}), 204)

	// The office sees every upload, and publishes one.
	e.admin.Role = auth.RoleOffice
	expect(t, "the office's list", e.get("/admin/gallery?status=draft"), 200, "Garden clearance", "Sofa removal", "2 jobs", "Waiting to be checked")
	expect(t, "the office's view", e.get("/admin/gallery/"+id), 200, "Publish on the gallery", "Camden Town")
	purged := e.purges.n
	w = e.do("POST", "/admin/gallery/"+id+"/publish", url.Values{})
	expect(t, "published", w, 204)
	if f := flashOf(t, w); f.Message != "Published: it shows on the website's gallery." {
		t.Errorf("flash %+v", f)
	}
	if g, _ := e.store.AdminGalleryItem(ctx, id); !g.Published() {
		t.Error("not published")
	}
	if e.purges.n == purged || !logged("Put \u201cGarden clearance\u201d in the gallery") {
		t.Errorf("publishing: %d purges, logged %v", e.purges.n-purged, logged("Put \u201cGarden clearance\u201d in the gallery"))
	}
	expect(t, "on the website", e.get("/admin/gallery?status=published"), 200, "1 job", "Garden clearance")

	// Published, it's the office's: the crew see it, but may no longer change or delete it.
	e.admin.Role = auth.RoleCrew
	expect(t, "the crew's view of it published", e.get("/admin/gallery/"+id), 200, "It shows on the website's gallery, since")
	expect(t, "the crew changing it", e.do("POST", "/admin/gallery/"+id, url.Values{"title": {"Mine"}}), 403)
	expect(t, "the crew deleting it", e.do("GET", "/admin/gallery/"+id+"/delete", nil), 403)

	// The office changes its words and deletes it, files and all.
	e.admin.Role = auth.RoleOffice
	expect(t, "too long", e.do("POST", "/admin/gallery/"+id, url.Values{"title": {strings.Repeat("a", 81)}}), 422, "Keep it to 80 characters.")
	expect(t, "changed", e.do("POST", "/admin/gallery/"+id, url.Values{"title": {"Garden and shed clearance"}, "area": {"Camden"}}), 204)
	if !logged("Changed the words of \u201cGarden and shed clearance\u201d in the gallery") {
		t.Error("the change isn't in the change log")
	}
	expect(t, "the question", e.do("GET", "/admin/gallery/"+id+"/delete", nil), 200, "Delete \u201cGarden and shed clearance\u201d?",
		"It comes off the website&#39;s gallery, and its photos are deleted.")
	w = e.do("DELETE", "/admin/gallery/"+id, nil)
	expect(t, "deleted", w, 204)
	if w.Header().Get("HX-Redirect") != "/admin/gallery" {
		t.Errorf("after the delete: %q", w.Header().Get("HX-Redirect"))
	}
	if n := files(); n != 0 {
		t.Errorf("%d files left after the delete", n)
	}
	if !logged("Deleted \u201cGarden and shed clearance\u201d from the gallery") {
		t.Error("the delete isn't in the change log")
	}
	expect(t, "gone", e.get("/admin/gallery/"+id), 404)

	e.admin.Role = auth.RoleWriter
	expect(t, "a writer", e.get("/admin/gallery"), 403)
}

// postFiles sends a form with files of the given bytes, as HTMX does.
func (e *env) postFiles(path string, fields url.Values, files map[string][]byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, vs := range fields {
		for _, v := range vs {
			_ = mw.WriteField(k, v)
		}
	}
	for name, data := range files {
		fw, _ := mw.CreateFormFile(name, name+".jpg")
		_, _ = fw.Write(data)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

// The upload page: a photo tile for each photo, before and after, the after one needed; each tile is the file box.
func TestGalleryUploadTiles(t *testing.T) {
	e := setup(t)
	body := e.get("/admin/gallery/new").Body.String()
	before, after := strings.Index(body, `name="before"`), strings.Index(body, `name="after"`)
	if strings.Count(body, `data-photo-tile`) != 2 || before < 0 || after < before {
		t.Fatalf("the tiles: %d, before at %d, after at %d", strings.Count(body, `data-photo-tile`), before, after)
	}
	expect(t, "the tiles", e.get("/admin/gallery/new"), 200, `name="after" accept="image/jpeg,image/png,image/webp" required`,
		"Take or choose a photo, if you have one", "Take or choose a photo, needed", `data-photo-remove`)
}
