package admin

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"quickwasters-cms/auth"
	"quickwasters-cms/images"
	"quickwasters-cms/repository"
	"quickwasters-cms/storage"
	"quickwasters-cms/web/admin/views"
)

// The photos and videos customers send with an enquiry, shown only to
// signed-in staff (every /admin route is), from the private folder; and
// deleting an enquiry, its files first.

// PrivateFiles keeps customers' photos and videos (storage.Private).
type PrivateFiles interface {
	Open(name string) (*os.File, error)
	Write(name string, data []byte) error
	Delete(name string) error
}

// log logs when the admin has a logger.
func (a *Admin) log(level slog.Level, msg string, args ...any) {
	if a.Log != nil {
		a.Log.Log(context.Background(), level, msg, args...)
	}
}

func (a *Admin) enquiryFileRoutes(t *routeTable) {
	t.handle("GET /admin/enquiries/{number}/files/{id}", auth.Inbox, a.enquiryFile)
	t.handle("GET /admin/enquiries/{number}/files/{id}/preview", auth.Inbox, a.enquiryFilePreview)
	t.handle("GET /admin/enquiries/{number}/delete", auth.OwnerOnly, a.confirmDeleteEnquiry)
	t.handle("DELETE /admin/enquiries/{number}", auth.OwnerOnly, a.deleteEnquiry)
}

// fileOf is the file the address names, sent with the enquiry it names, and
// its place among that enquiry's files. Otherwise it has answered.
func (a *Admin) fileOf(w http.ResponseWriter, r *http.Request) (*repository.AdminEnquiry, repository.AdminEnquiryFile, int, bool) {
	e, err := a.enquiry(r)
	if err == nil && a.Private != nil {
		for i, f := range e.Files {
			if f.ID == r.PathValue("id") {
				return e, f, i, true
			}
		}
	}
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		a.log(slog.LevelError, "admin: enquiry file", "path", r.URL.Path, "err", err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return nil, repository.AdminEnquiryFile{}, 0, false
	}
	http.NotFound(w, r)
	return nil, repository.AdminEnquiryFile{}, 0, false
}

// enquiryFile sends a file as the customer sent it: photos and videos to look
// at, anything else (and ?download=1) as a download.
func (a *Admin) enquiryFile(w http.ResponseWriter, r *http.Request) {
	e, f, i, ok := a.fileOf(w, r)
	if !ok {
		return
	}
	kind := views.FileKind(f.ContentType)
	contentType := f.ContentType
	if kind == "" {
		contentType = "application/octet-stream"
	}
	inline := r.URL.Query().Get("download") == "" && (kind == "photo" || kind == "video")
	a.serveFile(w, r, f.StorageKey, contentType, fileName(e, f, i), inline)
}

// enquiryFilePreview sends a photo's preview, making it the first time.
// Previews are made one at a time, as a phone photo takes a lot of memory to
// decode; one that can't be made sends the photo itself.
func (a *Admin) enquiryFilePreview(w http.ResponseWriter, r *http.Request) {
	e, f, i, ok := a.fileOf(w, r)
	if !ok {
		return
	}
	if views.FileKind(f.ContentType) != "photo" {
		http.NotFound(w, r)
		return
	}
	name := storage.PreviewOf(f.StorageKey)
	if !a.hasFile(name) {
		a.previewMu.Lock()
		made := a.hasFile(name) || a.makePreview(f.StorageKey, name)
		a.previewMu.Unlock()
		if !made {
			a.serveFile(w, r, f.StorageKey, f.ContentType, fileName(e, f, i), true)
			return
		}
	}
	a.serveFile(w, r, name, "image/webp", strings.TrimSuffix(fileName(e, f, i), path.Ext(f.StorageKey))+"-preview.webp", true)
}

func (a *Admin) hasFile(name string) bool {
	file, err := a.Private.Open(name)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

// makePreview writes the preview of the photo key as name, and reports
// whether it could.
func (a *Admin) makePreview(key, name string) bool {
	src, err := a.Private.Open(key)
	if err != nil {
		a.log(slog.LevelWarn, "admin: photo for a preview", "file", key, "err", err)
		return false
	}
	data, err := images.Preview(src, images.PreviewWidth)
	_ = src.Close()
	if err == nil {
		err = a.Private.Write(name, data)
	}
	if err != nil {
		a.log(slog.LevelWarn, "admin: preview not made", "file", key, "err", err)
		return false
	}
	return true
}

// serveFile sends a private file, with ranges for videos. Its own security
// policy keeps the browser from running anything in it, whatever it holds.
func (a *Admin) serveFile(w http.ResponseWriter, r *http.Request, name, contentType, filename string, inline bool) {
	file, err := a.Private.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var info os.FileInfo
	if err == nil {
		defer file.Close()
		info, err = file.Stat()
	}
	if err != nil {
		a.log(slog.LevelError, "admin: private file", "file", name, "err", err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename}))
	http.ServeContent(w, r, "", info.ModTime(), file)
}

// fileName is what a file is called when it's saved: "quote-request-12-1.jpg".
func fileName(e *repository.AdminEnquiry, f repository.AdminEnquiryFile, i int) string {
	return strings.ReplaceAll(strings.ToLower(views.KindLabel(e.Kind)), " ", "-") + "-" +
		strconv.FormatInt(e.Number, 10) + "-" + strconv.Itoa(i+1) + strings.ToLower(path.Ext(f.StorageKey))
}

func (a *Admin) confirmDeleteEnquiry(w http.ResponseWriter, r *http.Request) {
	e, err := a.enquiry(r)
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Enquiry"))
		return
	} else if err != nil {
		a.serviceError(w, "open this enquiry", err)
		return
	}
	what := "Its answers and notes are"
	if len(e.Files) > 0 {
		what = "Its answers, notes, photos and videos are"
	}
	a.render(w, r, http.StatusOK, views.ConfirmDelete("Delete "+strings.ToLower(views.EnquiryTitle(e.Kind, e.Number))+"?",
		what+" deleted for good. Use this for spam and tests; to keep a record, mark it Done or Spam instead.", views.EnquiryURL(e.Number)))
}

// deleteEnquiry deletes an enquiry: its files and their previews first, then
// its rows. A file that can't be deleted keeps the enquiry, so no customer's
// photo is left without a row that leads to it.
func (a *Admin) deleteEnquiry(w http.ResponseWriter, r *http.Request) {
	e, err := a.enquiry(r)
	if err != nil {
		a.serviceError(w, "delete this enquiry", err)
		return
	}
	if len(e.Files) > 0 && a.Private == nil {
		toast(w, "error", "The customer's files can't be reached on this server, so nothing was deleted.")
		w.WriteHeader(http.StatusConflict)
		return
	}
	for _, f := range e.Files {
		for _, name := range []string{storage.PreviewOf(f.StorageKey), f.StorageKey} {
			if err := a.Private.Delete(name); err != nil {
				a.log(slog.LevelError, "admin: enquiry file not deleted", "enquiry", e.Number, "file", name, "err", err)
				toast(w, "error", "A photo or video couldn't be deleted, so the enquiry is kept. Please try again.")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
	}
	if err := a.Store.AdminDeleteEnquiry(r.Context(), e.ID); err != nil {
		a.serviceError(w, "delete this enquiry", err)
		return
	}
	summary := "Deleted " + enquiryName(e.Number) + " (" + views.KindLabel(e.Kind) + ")"
	switch n := len(e.Files); n {
	case 0:
	case 1:
		summary += " and its file"
	default:
		summary += " and its " + strconv.Itoa(n) + " files"
	}
	a.record(r, "enquiry.delete", "enquiry", strconv.FormatInt(e.Number, 10), summary)
	a.flash(w, "success", views.EnquiryTitle(e.Kind, e.Number)+" deleted.")
	a.redirect(w, r, "/admin/enquiries")
}
