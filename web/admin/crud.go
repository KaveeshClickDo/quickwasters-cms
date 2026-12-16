package admin

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// resource is the modal create/edit/delete flow shared by the simple admin
// pages (blog categories). M is the record, D the form DTO: decoded from the
// posted fields (json tag names) and validated with its `binding` tags.
type resource[M any, D any] struct {
	base string // URL prefix, e.g. "/admin/blog-categories"
	noun string // "Blog category" (toasts: "Blog category created")

	load     func(r *http.Request, id string) (M, error)
	defaults func(r *http.Request) url.Values
	values   func(m M) url.Values
	// modal renders the whole modal; form only the <form> (re-rendered with errors).
	modal func(r *http.Request, f views.Form) (templ.Component, error)
	form  func(r *http.Request, f views.Form) (templ.Component, error)
	// check adds rules beyond the binding tags.
	check func(r *http.Request, dto *D, errs views.FieldErrors)
	// save creates (id "") or updates.
	save    func(r *http.Request, id string, dto *D) error
	remove  func(r *http.Request, id string) error
	confirm func(m M) (title, description string)
}

func (res *resource[M, D]) register(a *Admin, t *routeTable, access auth.Access) {
	t.handle("GET "+res.base+"/new", access, func(w http.ResponseWriter, r *http.Request) { res.openNew(a, w, r) })
	t.handle("POST "+res.base, access, func(w http.ResponseWriter, r *http.Request) { res.submit(a, w, r, "") })
	t.handle("GET "+res.base+"/{id}/edit", access, func(w http.ResponseWriter, r *http.Request) { res.openEdit(a, w, r) })
	t.handle("PATCH "+res.base+"/{id}", access, func(w http.ResponseWriter, r *http.Request) { res.submit(a, w, r, r.PathValue("id")) })
	t.handle("GET "+res.base+"/{id}/delete", access, func(w http.ResponseWriter, r *http.Request) { res.openDelete(a, w, r) })
	t.handle("DELETE "+res.base+"/{id}", access, func(w http.ResponseWriter, r *http.Request) { res.doDelete(a, w, r) })
}

func (res *resource[M, D]) url(id string) string { return res.base + "/" + url.PathEscape(id) }

func (a *Admin) showModal(w http.ResponseWriter, r *http.Request, c templ.Component, err error) {
	if err != nil {
		a.serviceError(w, "open this form", err)
		return
	}
	a.render(w, r, http.StatusOK, c)
}

func (res *resource[M, D]) openNew(a *Admin, w http.ResponseWriter, r *http.Request) {
	values := url.Values{}
	if res.defaults != nil {
		values = res.defaults(r)
	}
	c, err := res.modal(r, views.Form{Action: res.base, Method: "post", Values: values})
	a.showModal(w, r, c, err)
}

func (res *resource[M, D]) openEdit(a *Admin, w http.ResponseWriter, r *http.Request) {
	m, err := res.load(r, r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal(res.noun))
		return
	} else if err != nil {
		a.serviceError(w, "open this record", err)
		return
	}
	c, err := res.modal(r, views.Form{Action: res.url(r.PathValue("id")), Method: "patch", Values: res.values(m)})
	a.showModal(w, r, c, err)
}

func (res *resource[M, D]) openDelete(a *Admin, w http.ResponseWriter, r *http.Request) {
	m, err := res.load(r, r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal(res.noun))
		return
	} else if err != nil {
		a.serviceError(w, "open this record", err)
		return
	}
	title, desc := res.confirm(m)
	a.render(w, r, http.StatusOK, views.ConfirmDelete(title, desc, res.url(r.PathValue("id"))))
}

func (res *resource[M, D]) doDelete(a *Admin, w http.ResponseWriter, r *http.Request) {
	if err := res.remove(r, r.PathValue("id")); err != nil {
		a.serviceError(w, "delete this "+lower(res.noun), err)
		return
	}
	a.changed()
	saved(w, res.noun+" deleted")
}

func (res *resource[M, D]) submit(a *Admin, w http.ResponseWriter, r *http.Request, id string) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20) // rich text answers can be long
	if err := r.ParseForm(); err != nil {
		toast(w, "error", "The form could not be read. Please try again.")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	values := r.PostForm
	trimAll(values)
	form := views.Form{Action: res.base, Method: "post", Values: values}
	if id != "" {
		form.Action, form.Method = res.url(id), "patch"
	}
	var dto D
	errs := validateForm(&dto, decodeForm(values, &dto))
	if res.check != nil {
		res.check(r, &dto, errs)
	}
	if errs.Any() {
		form.Errors, form.Error = errs, errs.Get(formErrorKey)
		res.renderForm(a, w, r, form)
		return
	}
	if err := res.save(r, id, &dto); err != nil {
		if duplicateField(err, errs) {
			form.Errors = errs
			res.renderForm(a, w, r, form)
			return
		}
		a.serviceError(w, "save this "+lower(res.noun), err)
		return
	}
	a.changed()
	if id == "" {
		saved(w, res.noun+" created")
	} else {
		saved(w, res.noun+" updated")
	}
}

// renderForm re-renders the <form> with errors (htmx swaps the 422).
func (res *resource[M, D]) renderForm(a *Admin, w http.ResponseWriter, r *http.Request, form views.Form) {
	c, err := res.form(r, form)
	if err != nil {
		a.serviceError(w, "show this form", err)
		return
	}
	a.render(w, r, http.StatusUnprocessableEntity, c)
}

func lower(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'A' && r[0] <= 'Z' {
		r[0] += 'a' - 'A'
	}
	return string(r)
}

// formErrorKey holds a form-level message (shown above the fields).
const formErrorKey = "_form"
