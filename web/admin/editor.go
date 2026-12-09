package admin

import (
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// Helpers shared by the editor pages (tabs saved one at a time).

// maxAdminImage is the largest image an admin may upload.
const maxAdminImage = 10 << 20

// decodeTab reads and checks one tab's form. On a problem it has already
// answered (the tab again with its errors) and returns false.
func decodeTab[D any](a *Admin, w http.ResponseWriter, r *http.Request, dto *D, check func(*D, views.FieldErrors), render func(views.Form) templ.Component) (views.Form, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseForm(); err != nil {
		toast(w, "error", "The form could not be read. Please try again.")
		w.WriteHeader(http.StatusBadRequest)
		return views.Form{}, false
	}
	trimAll(r.PostForm)
	f := views.Form{Values: r.PostForm}
	errs := validateForm(dto, decodeForm(r.PostForm, dto))
	if check != nil {
		check(dto, errs)
	}
	if errs.Any() {
		f.Errors, f.Error = errs, "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, render(f))
		return f, false
	}
	return f, true
}

// tabSaveFailed answers a failed save: a duplicate value is shown on its
// field, anything else as a toast. It returns false when err is nil.
func (a *Admin) tabSaveFailed(w http.ResponseWriter, r *http.Request, err error, f views.Form, render func(views.Form) templ.Component) bool {
	if err == nil {
		return false
	}
	errs := views.FieldErrors{}
	if duplicateField(err, errs) {
		f.Errors = errs
		a.render(w, r, http.StatusUnprocessableEntity, render(f))
		return true
	}
	a.serviceError(w, "save", err)
	return true
}

// tabSaved re-renders the saved tab with a toast.
func (a *Admin) tabSaved(w http.ResponseWriter, r *http.Request, message string, c templ.Component) {
	a.changed()
	toast(w, "success", message)
	a.render(w, r, http.StatusOK, c)
}

// ---- SEO tab -----------------------------------------------------------------

func seoValues(s repository.SEOInput) url.Values {
	v := url.Values{"seo_title": {s.Title}, "meta_description": {s.Description}, "canonical_url": {s.Canonical}}
	if len(s.StructuredData) > 0 {
		var pretty strings.Builder
		var x any
		if json.Unmarshal(s.StructuredData, &x) == nil {
			b, _ := json.MarshalIndent(x, "", "  ")
			pretty.Write(b)
		} else {
			pretty.Write(s.StructuredData)
		}
		v.Set("structured_data", pretty.String())
	}
	return v
}

type seoDTO struct {
	Title          string `json:"seo_title" binding:"max=200"`
	Description    string `json:"meta_description" binding:"max=500"`
	Canonical      string `json:"canonical_url" binding:"max=500"`
	StructuredData string `json:"structured_data" binding:"max=50000"`
}

func checkSEO(d *seoDTO, errs views.FieldErrors) {
	if d.Canonical != "" {
		if u, err := url.Parse(d.Canonical); err != nil || u.Scheme != "https" || u.Host == "" {
			errs["canonical_url"] = "Enter a full https:// address"
		}
	}
	if d.StructuredData != "" {
		var x map[string]any
		if err := json.Unmarshal([]byte(d.StructuredData), &x); err != nil {
			errs["structured_data"] = "Not valid JSON: " + err.Error()
		}
	}
}

func (d *seoDTO) input() repository.SEOInput {
	in := repository.SEOInput{Title: d.Title, Description: d.Description, Canonical: d.Canonical}
	if d.StructuredData != "" {
		var x any
		_ = json.Unmarshal([]byte(d.StructuredData), &x)
		in.StructuredData, _ = json.Marshal(x) // compact, validated
	}
	return in
}

// ---- Uploads -------------------------------------------------------------------

func (a *Admin) upload(r *http.Request, prefix string, files []*multipart.FileHeader) ([]string, error) {
	u := *a.Uploader
	u.MaxFiles, u.MaxBytes = 1, maxAdminImage
	return u.Upload(r.Context(), prefix, files)
}

func (a *Admin) uploadError(w http.ResponseWriter, err error) {
	var bad services.ErrUpload
	if errors.As(err, &bad) {
		toast(w, "error", bad.Msg)
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	a.serviceError(w, "upload the photo", err)
}
