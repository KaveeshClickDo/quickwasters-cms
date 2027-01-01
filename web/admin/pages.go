package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

func (a *Admin) routes(t *routeTable) {
	t.handle("GET /admin", auth.AnyStaff, a.dashboard)
	t.handle("GET /admin/{$}", auth.AnyStaff, a.dashboard)
	t.handle("POST /admin/preferences/sidebar", auth.AnyStaff, a.sidebarPreference)

	c := a.blogCategoryResource()
	t.handle("GET "+c.kind.Base, auth.Blog, a.categoriesPage(c.kind, c.list))
	c.res.register(a, t, auth.Blog)

	a.blogRoutes(t)
	a.redirectRoutes(t)
	a.galleryRoutes(t)
	a.enquiryRoutes(t)
	a.emailRoutes(t)
	a.availabilityRoutes(t)
	a.staffRoutes(t)
	a.accountRoutes(t)
	a.changeLogRoutes(t)
	a.settingsRoutes(t)
	t.handle("/admin/", auth.AnyStaff, func(w http.ResponseWriter, r *http.Request) {
		a.page(w, r, "Not found", views.EmptyStateNotFound())
	})
}

func listData(r *http.Request, shown, total int, singular, plural string) views.ListData {
	count := strconv.Itoa(shown) + " " + plural
	if shown == 1 {
		count = "1 " + singular
	}
	return views.ListData{Path: r.URL.RequestURI(), Query: r.URL.Query().Get("q"), Count: count, Total: total}
}

// dashboard shows what the person's role may use: the inbox's numbers and newest enquiries, the blog's, and the
// number of staff accounts.
func (a *Admin) dashboard(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	d := views.DashboardData{Inbox: u.May(auth.Inbox), Blog: u.May(auth.Blog), Gallery: u.May(auth.GalleryCheck)}
	d.Upload = u.May(auth.Gallery) && !d.Gallery
	if d.Gallery {
		n, err := a.Store.AdminCountGalleryDrafts(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		d.GalleryDrafts = n
	}
	if d.Inbox || d.Blog {
		counts, err := a.Store.AdminCounts(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		d.Counts = counts
	}
	if d.Inbox {
		latest, err := a.Store.AdminEnquiries(r.Context(), repository.EnquiryFilter{Limit: 5})
		if err != nil {
			a.fail(w, r, err)
			return
		}
		d.Latest = latest.Rows
		if d.Prices, err = a.Store.AdminPricesWaiting(r.Context(), 5); err != nil {
			a.fail(w, r, err)
			return
		}
		if d.Emails, err = a.Store.AdminUnsentEmails(r.Context()); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	a.page(w, r, "Dashboard", views.Dashboard(d))
}

// fail shows a full-page error for a failed read.
func (a *Admin) fail(w http.ResponseWriter, r *http.Request, err error) {
	if a.Log != nil {
		a.Log.Error("admin page", "path", r.URL.Path, "err", err)
	}
	a.pageStatus(w, r, http.StatusInternalServerError, "Error", views.EmptyStateError())
}

// ---- Blog categories -------------------------------------------------------------

type categoryDTO struct {
	Name        string `json:"name" binding:"required,max=120"`
	Slug        string `json:"slug" binding:"max=120"`
	Description string `json:"description" binding:"max=1000"`
}

type categoryResource struct {
	kind views.CategoryKind
	list func(*http.Request) ([]repository.AdminCategory, error)
	res  *resource[repository.AdminCategory, categoryDTO]
}

func (a *Admin) blogCategoryResource() categoryResource {
	s := a.Store
	kind := views.CategoryKind{Base: "/admin/blog-categories", Eyebrow: "Blog posts", Title: "Blog categories", Description: "Each has a page at /category/<slug>/. A category with posts cannot be deleted.", Noun: "Blog category", UsesLabel: "Posts", Icon: "folder", Slug: true, Back: "/admin/blogs", BackLabel: "All posts"}
	return categoryResource{
		kind: kind,
		list: func(r *http.Request) ([]repository.AdminCategory, error) { return s.AdminBlogCategories(r.Context()) },
		res: &resource[repository.AdminCategory, categoryDTO]{
			base: kind.Base, noun: kind.Noun,
			load: func(r *http.Request, id string) (repository.AdminCategory, error) {
				return s.AdminBlogCategory(r.Context(), id)
			},
			values: func(c repository.AdminCategory) url.Values {
				return url.Values{"name": {c.Name}, "slug": {c.Slug}, "description": {c.Description}}
			},
			modal: func(_ *http.Request, f views.Form) (templ.Component, error) { return views.CategoryModal(kind, f), nil },
			form:  func(_ *http.Request, f views.Form) (templ.Component, error) { return views.CategoryForm(kind, f), nil },
			check: func(_ *http.Request, d *categoryDTO, errs views.FieldErrors) {
				if d.Slug == "" {
					d.Slug = slugify(d.Name)
				}
				if !validSlug(d.Slug) {
					errs["slug"] = "Use lower-case letters, numbers and dashes"
				}
			},
			save: func(r *http.Request, id string, d *categoryDTO) error {
				saved, err := s.AdminSaveBlogCategory(r.Context(), id, repository.CategoryInput{Name: d.Name, Slug: d.Slug, Description: d.Description})
				if err != nil {
					return err
				}
				if id == "" {
					a.record(r, "category.create", "category", saved, "Created the blog category "+quoted(d.Name))
				} else {
					a.record(r, "category.update", "category", id, "Saved the blog category "+quoted(d.Name))
				}
				return nil
			},
			remove: func(r *http.Request, id string) error {
				c, err := s.AdminBlogCategory(r.Context(), id)
				if err != nil {
					return err
				}
				if err := s.AdminDeleteBlogCategory(r.Context(), id); err != nil {
					return err
				}
				a.record(r, "category.delete", "category", id, "Deleted the blog category "+quoted(c.Name))
				return nil
			},
			confirm: func(c repository.AdminCategory) (string, string) {
				return "Delete " + c.Name + "?", "This cannot be undone."
			},
		},
	}
}

func (a *Admin) categoriesPage(kind views.CategoryKind, list func(*http.Request) ([]repository.AdminCategory, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		all, err := list(r)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		q := r.URL.Query().Get("q")
		var shown []repository.AdminCategory
		for _, c := range all {
			if matches(q, c.Name, c.Slug, c.Description) {
				shown = append(shown, c)
			}
		}
		a.page(w, r, kind.Title, views.CategoriesPage(views.CategoriesData{ListData: listData(r, len(shown), len(all), "category", "categories"), Kind: kind, Items: shown}))
	}
}

// richTextEmpty reports Quill's "empty" document ("<p><br></p>").
func richTextEmpty(html string) bool {
	return strings.TrimSpace(strings.ReplaceAll(stripTags(html), "&nbsp;", "")) == "" && !strings.Contains(html, "<img")
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
