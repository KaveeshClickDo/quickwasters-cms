package admin

import (
	"errors"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"quickwasters-cms/auth"
	"quickwasters-cms/images"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// The gallery: before-and-after photos of jobs, uploaded from a phone. The crew upload them and see their own; each
// waits as a draft until the office or the owner checks it and publishes it on the gallery page. Taking an item off
// the site deletes it and its photos, so a photo taken down for what it shows isn't left at its address.
func (a *Admin) galleryRoutes(t *routeTable) {
	t.handle("GET /admin/gallery", auth.Gallery, a.galleryPage)
	t.handle("GET /admin/gallery/new", auth.Gallery, a.newGalleryItem)
	t.handle("POST /admin/gallery", auth.Gallery, a.addGalleryItem)
	t.handle("GET /admin/gallery/{id}", auth.Gallery, a.galleryItemPage)
	t.handle("POST /admin/gallery/{id}", auth.Gallery, a.saveGalleryItem)
	t.handle("POST /admin/gallery/{id}/publish", auth.GalleryCheck, a.publishGalleryItem)
	t.handle("GET /admin/gallery/{id}/delete", auth.Gallery, a.confirmDeleteGalleryItem)
	t.handle("DELETE /admin/gallery/{id}", auth.Gallery, a.deleteGalleryItem)
}

const (
	// maxGalleryPhoto is the largest photo: two of them fit in the 20 MB nginx lets through to the admin. A phone's
	// photo is usually 2 to 5 MB.
	maxGalleryPhoto = 8 << 20
	maxGalleryTitle = 80
	maxGalleryArea  = 60
)

// galleryMay is what the person may do with an item: see it, and change or delete it. The office and the owner may
// do both with every item; the crew see their own, and change or delete them until they're published.
func galleryMay(u *auth.User, g repository.GalleryItem) (see, change bool) {
	if u.May(auth.GalleryCheck) {
		return true, true
	}
	own := u != nil && g.UploadedBy != "" && g.UploadedBy == u.ID
	return own, own && !g.Published()
}

// galleryCard is an item with its photos' addresses.
func (a *Admin) galleryCard(g repository.GalleryItem) views.GalleryCard {
	urls := func(p repository.GalleryPhoto) views.GalleryPhotoURLs {
		if a.Files == nil {
			return views.GalleryPhotoURLs{}
		}
		return views.GalleryPhotoURLs{Small: a.Files.URL(images.Name(p.Key, 640)), Large: a.Files.URL(images.Name(p.Key, 1080)),
			Original: a.Files.URL(p.Key)}
	}
	c := views.GalleryCard{GalleryItem: g, After: urls(g.After)}
	if g.Before != nil {
		b := urls(*g.Before)
		c.Before = &b
	}
	return c
}

func (a *Admin) galleryPage(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	q := r.URL.Query()
	f := repository.GalleryFilter{Status: knownOption(q.Get("status"), views.GalleryStatuses)}
	if !u.May(auth.GalleryCheck) {
		f.Status, f.UploadedBy = "", u.ID
	}
	var err error
	if f.Page, err = strconv.Atoi(q.Get("page")); err != nil || f.Page < 1 {
		f.Page = 1
	}
	res, err := a.Store.AdminGalleryItems(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cards := make([]views.GalleryCard, 0, len(res.Items))
	for _, g := range res.Items {
		cards = append(cards, a.galleryCard(g))
	}
	count := strconv.Itoa(res.Total) + " jobs"
	if res.Total == 1 {
		count = "1 job"
	}
	a.page(w, r, "Gallery", views.GalleryPage(views.GalleryData{
		ListData: views.ListData{Path: r.URL.RequestURI(), Count: count, Total: res.Total},
		Status:   f.Status, Page: f.Page, Pages: (res.Total + repository.GalleryPageSize - 1) / repository.GalleryPageSize,
		Cards: cards, CanCheck: u.May(auth.GalleryCheck), CanUpload: a.Uploader != nil,
	}))
}

func (a *Admin) newGalleryItem(w http.ResponseWriter, r *http.Request) {
	a.page(w, r, "Upload a job's photos", views.GalleryNewPage(views.GalleryNewData{CanUpload: a.Uploader != nil}))
}

// galleryWords reads an item's title and area, each on one line, and what's wrong with them.
func galleryWords(r *http.Request, errs views.FieldErrors) (title, area string) {
	title = strings.Join(strings.Fields(r.FormValue("title")), " ")
	area = strings.Join(strings.Fields(r.FormValue("area")), " ")
	switch {
	case title == "":
		errs["title"] = "Say what the job was, such as Garden clearance."
	case utf8.RuneCountInString(title) > maxGalleryTitle:
		errs["title"] = "Keep it to 80 characters."
	}
	if utf8.RuneCountInString(area) > maxGalleryArea {
		errs["area"] = "Keep it to 60 characters."
	}
	return title, area
}

// addGalleryItem keeps a job's photos as a draft: the after photo, a before photo if there is one, and the words.
func (a *Admin) addGalleryItem(w http.ResponseWriter, r *http.Request) {
	again := func(status int, f views.Form) {
		f.Error = "Please fix the highlighted fields, and choose the photos again."
		a.pageStatus(w, r, status, "Upload a job's photos", views.GalleryNewPage(views.GalleryNewData{Form: f, CanUpload: a.Uploader != nil}))
	}
	if a.Uploader == nil {
		again(http.StatusServiceUnavailable, views.Form{Errors: views.FieldErrors{"after": "Photo uploads aren't set up on this server."}})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxGalleryPhoto+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		again(http.StatusRequestEntityTooLarge, views.Form{Errors: views.FieldErrors{"after": "The photos are too large: 8 MB each at most."}})
		return
	}
	defer r.MultipartForm.RemoveAll()
	errs := views.FieldErrors{}
	title, area := galleryWords(r, errs)
	after, before := r.MultipartForm.File["after"], r.MultipartForm.File["before"]
	switch {
	case len(after) == 0:
		errs["after"] = "Choose the photo after the job."
	case len(after) > 1:
		errs["after"] = "Choose one photo."
	}
	if len(before) > 1 {
		errs["before"] = "Choose one photo."
	}
	values := url.Values{"title": {title}, "area": {area}}
	if errs.Any() {
		again(http.StatusUnprocessableEntity, views.Form{Values: values, Errors: errs})
		return
	}
	u := *a.Uploader
	u.MaxFiles, u.MaxBytes = 1, maxGalleryPhoto
	name := strings.TrimSpace(title + " " + area)
	keep := func(field, which string, fh *multipart.FileHeader) (*services.Stored, bool) {
		st, err := u.UploadNamed(r.Context(), "public/images/gallery", name+" "+which, fh)
		var bad services.ErrUpload
		if errors.As(err, &bad) {
			again(http.StatusUnprocessableEntity, views.Form{Values: values, Errors: views.FieldErrors{field: bad.Msg}})
			return nil, false
		} else if err != nil {
			a.fail(w, r, err)
			return nil, false
		}
		return &st, true
	}
	afterSt, ok := keep("after", "after", after[0])
	if !ok {
		return
	}
	in := repository.GalleryInput{Title: title, Area: area, UploadedBy: staffID(r), After: galleryUpload(*afterSt)}
	var beforeSt *services.Stored
	if len(before) == 1 {
		if beforeSt, ok = keep("before", "before", before[0]); !ok {
			a.removeFiles(r.Context(), afterSt.URL)
			return
		}
		b := galleryUpload(*beforeSt)
		in.Before = &b
	}
	id, err := a.Store.AdminAddGalleryItem(r.Context(), in)
	if err != nil {
		a.removeFiles(r.Context(), afterSt.URL)
		if beforeSt != nil {
			a.removeFiles(r.Context(), beforeSt.URL)
		}
		a.fail(w, r, err)
		return
	}
	a.record(r, "gallery.upload", "gallery", id, "Uploaded the photos of "+quoted(title))
	a.flash(w, "success", "Uploaded. The office checks the photos before they go on the website.")
	a.redirect(w, r, "/admin/gallery/"+id)
}

func galleryUpload(st services.Stored) repository.GalleryUpload {
	return repository.GalleryUpload{Key: st.Name, ContentType: st.ContentType, Bytes: st.Bytes, Width: st.Width, Height: st.Height}
}

// galleryItem loads the item at the address for the person, or answers: not found when there's none, or it isn't
// theirs to see.
func (a *Admin) galleryItem(w http.ResponseWriter, r *http.Request) (repository.GalleryItem, bool, bool) {
	g, err := a.Store.AdminGalleryItem(r.Context(), r.PathValue("id"))
	see, change := galleryMay(auth.FromContext(r.Context()), g)
	switch {
	case errors.Is(err, repository.ErrNotFound) || (err == nil && !see):
		if isHTMX(r) {
			a.render(w, r, http.StatusOK, views.NotFoundModal("Photos"))
		} else {
			a.pageStatus(w, r, http.StatusNotFound, "Not found", views.EmptyStateNotFound())
		}
		return g, false, false
	case err != nil:
		a.fail(w, r, err)
		return g, false, false
	}
	return g, true, change
}

func (a *Admin) galleryItemPage(w http.ResponseWriter, r *http.Request) {
	g, ok, change := a.galleryItem(w, r)
	if !ok {
		return
	}
	a.drawGalleryItem(w, r, http.StatusOK, g, change, views.Form{Values: url.Values{"title": {g.Title}, "area": {g.Area}}})
}

func (a *Admin) drawGalleryItem(w http.ResponseWriter, r *http.Request, status int, g repository.GalleryItem, change bool, f views.Form) {
	a.pageStatus(w, r, status, g.Title, views.GalleryItemPage(views.GalleryItemData{Card: a.galleryCard(g), Form: f, CanChange: change,
		CanCheck: auth.FromContext(r.Context()).May(auth.GalleryCheck)}))
}

// saveGalleryItem changes an item's words.
func (a *Admin) saveGalleryItem(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	g, ok, change := a.galleryItem(w, r)
	if !ok {
		return
	}
	if !change {
		a.forbidden(w, r)
		return
	}
	errs := views.FieldErrors{}
	title, area := galleryWords(r, errs)
	if errs.Any() {
		a.drawGalleryItem(w, r, http.StatusUnprocessableEntity, g, change, views.Form{Values: url.Values{"title": {title}, "area": {area}},
			Errors: errs, Error: "Please fix the highlighted fields."})
		return
	}
	if title != g.Title || area != g.Area {
		if err := a.Store.AdminUpdateGalleryItem(r.Context(), g.ID, title, area); err != nil {
			a.fail(w, r, err)
			return
		}
		a.record(r, "gallery.update", "gallery", g.ID, "Changed the words of "+quoted(title)+" in the gallery")
		if g.Published() {
			a.changed()
			a.tellSearchEngines("/gallery/")
		}
	}
	a.flash(w, "success", "Saved.")
	a.redirect(w, r, "/admin/gallery/"+g.ID)
}

// publishGalleryItem puts a checked draft on the gallery page.
func (a *Admin) publishGalleryItem(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	g, ok, _ := a.galleryItem(w, r)
	if !ok {
		return
	}
	went, err := a.Store.AdminPublishGalleryItem(r.Context(), g.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if went {
		a.record(r, "gallery.publish", "gallery", g.ID, "Put "+quoted(g.Title)+" in the gallery")
		a.changed()
		a.tellSearchEngines("/gallery/")
	}
	a.flash(w, "success", "Published: it shows on the website's gallery.")
	a.redirect(w, r, "/admin/gallery/"+g.ID)
}

func (a *Admin) confirmDeleteGalleryItem(w http.ResponseWriter, r *http.Request) {
	g, ok, change := a.galleryItem(w, r)
	if !ok {
		return
	}
	if !change {
		a.forbidden(w, r)
		return
	}
	what := "Its photos are deleted. This cannot be undone."
	if g.Published() {
		what = "It comes off the website's gallery, and its photos are deleted. This cannot be undone."
	}
	a.render(w, r, http.StatusOK, views.ConfirmDelete("Delete "+quoted(g.Title)+"?", what, "/admin/gallery/"+g.ID))
}

// deleteGalleryItem deletes an item and its photos, files and all.
func (a *Admin) deleteGalleryItem(w http.ResponseWriter, r *http.Request) {
	g, ok, change := a.galleryItem(w, r)
	if !ok {
		return
	}
	if !change {
		a.forbidden(w, r)
		return
	}
	keys, err := a.Store.AdminDeleteGalleryItem(r.Context(), g.ID)
	if err != nil {
		a.serviceError(w, "delete these photos", err)
		return
	}
	a.record(r, "gallery.delete", "gallery", g.ID, "Deleted "+quoted(g.Title)+" from the gallery")
	if a.Files != nil {
		for _, key := range keys {
			a.removeFiles(r.Context(), a.Files.URL(key))
		}
	}
	if g.Published() {
		a.changed()
		a.tellSearchEngines("/gallery/")
	}
	a.flash(w, "success", "Deleted "+quoted(g.Title)+".")
	a.redirect(w, r, "/admin/gallery")
}
