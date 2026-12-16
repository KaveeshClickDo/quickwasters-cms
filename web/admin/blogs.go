package admin

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/richtext"
	"quickwasters-cms/web/admin/views"
)

func (a *Admin) blogRoutes(t *routeTable) {
	t.handle("GET /admin/blogs", auth.Blog, a.blogsPage)
	t.handle("GET /admin/blogs/new", auth.Blog, a.newBlog)
	t.handle("POST /admin/blogs", auth.Blog, a.createBlog)
	t.handle("GET /admin/blogs/{id}", auth.Blog, a.blogEditor)
	t.handle("POST /admin/blogs/{id}/details", auth.Blog, a.saveBlogDetails)
	t.handle("POST /admin/blogs/{id}/image", auth.Blog, a.uploadBlogImage)
	t.handle("POST /admin/blogs/{id}/seo", auth.Blog, a.saveBlogSEO)
	t.handle("GET /admin/blogs/{id}/delete", auth.Blog, a.confirmDeleteBlog)
	t.handle("DELETE /admin/blogs/{id}", auth.Blog, a.deleteBlog)
}

func (a *Admin) blogsPage(w http.ResponseWriter, r *http.Request) {
	all, err := a.Store.AdminBlogs(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	q := r.URL.Query().Get("q")
	var shown []repository.AdminBlogRow
	for _, b := range all {
		if matches(q, b.Title, b.Slug, b.Category) {
			shown = append(shown, b)
		}
	}
	a.page(w, r, "Blog posts", views.BlogsPage(views.BlogsData{ListData: listData(r, len(shown), len(all), "post", "posts"), Items: shown}))
}

func (a *Admin) blogCategoryOptions(r *http.Request) ([]views.Option, error) {
	cats, err := a.Store.AdminBlogCategories(r.Context())
	opts := make([]views.Option, 0, len(cats))
	for _, c := range cats {
		opts = append(opts, views.Option{Value: c.ID, Label: c.Name})
	}
	return opts, err
}

func blogValues(b *repository.AdminBlog) url.Values {
	return url.Values{"title": {b.Title}, "slug": {b.Slug}, "category_id": {b.CategoryID}, "summary": {b.Summary}, "content": {b.Content}}
}

func (a *Admin) newBlog(w http.ResponseWriter, r *http.Request) {
	cats, err := a.blogCategoryOptions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.page(w, r, "New post", views.BlogEditorPage(views.BlogEditor{Tab: "details", Categories: cats, Form: views.Form{Values: url.Values{}}}))
}

func (a *Admin) blogEditor(w http.ResponseWriter, r *http.Request) {
	b, err := a.Store.AdminBlog(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.pageStatus(w, r, http.StatusNotFound, "Not found", views.EmptyStateNotFound())
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	cats, err := a.blogCategoryOptions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tab := r.URL.Query().Get("tab")
	values := blogValues(b)
	switch tab {
	case "seo":
		values = seoValues(b.SEO)
	case "image":
	default:
		tab = "details"
	}
	a.page(w, r, b.Title, views.BlogEditorPage(views.BlogEditor{Blog: b, Tab: tab, Categories: cats, CanUpload: a.Uploader != nil, Form: views.Form{Values: values}}))
}

type blogDTO struct {
	Title      string `json:"title" binding:"required,max=300"`
	Slug       string `json:"slug" binding:"max=200"`
	CategoryID string `json:"category_id" binding:"required"`
	Summary    string `json:"summary" binding:"required,max=1000"`
	Content    string `json:"content"`
}

// siteAddresses are first address parts the site answers itself, the CMS or
// nginx: a post there could never be opened.
var siteAddresses = map[string]bool{"admin": true, "api": true, "blog": true, "category": true, "uploads": true, "parts": true, "errors": true}

func (a *Admin) checkBlog(d *blogDTO, errs views.FieldErrors) {
	if d.Slug == "" {
		d.Slug = slugify(d.Title)
	}
	switch {
	case !validSlug(d.Slug):
		errs["slug"] = "Use lower-case letters, numbers and dashes"
	case siteAddresses[d.Slug]:
		errs["slug"] = "The site uses this address itself"
	case a.websitePage(d.Slug):
		errs["slug"] = "A page of the website has this address"
	}
	if richTextEmpty(d.Content) {
		errs["content"] = "Write the post"
	}
}

// websitePage reports whether the website has a folder at /slug/: nginx sends
// its page and never asks the CMS for the post.
func (a *Admin) websitePage(slug string) bool {
	if a.SiteDir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(a.SiteDir, slug))
	return err == nil && st.IsDir()
}

func (d *blogDTO) input() repository.BlogInput {
	return repository.BlogInput{Title: d.Title, Slug: d.Slug, CategoryID: d.CategoryID, Summary: d.Summary, Content: string(richtext.Sanitize(d.Content))}
}

func (a *Admin) createBlog(w http.ResponseWriter, r *http.Request) {
	cats, err := a.blogCategoryOptions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var d blogDTO
	render := func(f views.Form) templ.Component { return views.BlogDetailsForm(nil, f, cats) }
	f, ok := decodeTab(a, w, r, &d, a.checkBlog, render)
	if !ok {
		return
	}
	id, err := a.Store.AdminSaveBlog(r.Context(), "", d.input())
	if a.tabSaveFailed(w, r, err, f, render) {
		return
	}
	a.record(r, "post.create", "post", id, "Created the post "+quoted(d.Title))
	a.changed()
	a.flash(w, "success", "Post created. Now add a cover image and the SEO fields.")
	a.redirect(w, r, "/admin/blogs/"+id+"?tab=image")
}

func (a *Admin) saveBlogDetails(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "save", err)
		return
	}
	cats, err := a.blogCategoryOptions(r)
	if err != nil {
		a.serviceError(w, "load categories", err)
		return
	}
	var d blogDTO
	render := func(f views.Form) templ.Component { return views.BlogDetailsForm(b, f, cats) }
	f, ok := decodeTab(a, w, r, &d, a.checkBlog, render)
	if !ok {
		return
	}
	_, err = a.Store.AdminSaveBlog(r.Context(), id, d.input())
	if a.tabSaveFailed(w, r, err, f, render) {
		return
	}
	summary := "Saved the post " + quoted(d.Title)
	if d.Title != b.Title {
		summary += ", renamed from " + quoted(b.Title)
	}
	a.record(r, "post.update", "post", id, summary)
	if b, err = a.Store.AdminBlog(r.Context(), id); err != nil {
		a.serviceError(w, "reload", err)
		return
	}
	a.tabSaved(w, r, "Post saved", views.BlogDetailsForm(b, views.Form{Values: blogValues(b)}, cats))
}

func (a *Admin) uploadBlogImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.Uploader == nil {
		toast(w, "error", "Image uploads are not configured on this server.")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminImage+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		toast(w, "error", "The image is too large (10 MB at most).")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["image"]
	if len(files) != 1 {
		toast(w, "error", "Choose one image to upload.")
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "save the image", err)
		return
	}
	urls, err := a.upload(r, "public/images/blogs/"+id, files)
	if err != nil {
		a.uploadError(w, err)
		return
	}
	old, err := a.Store.AdminSetBlogImage(r.Context(), id, urls[0])
	if err != nil {
		a.removeFiles(r.Context(), urls...)
		a.serviceError(w, "save the image", err)
		return
	}
	a.record(r, "post.image", "post", id, "Changed the cover image of "+quoted(b.Title))
	a.removeFiles(r.Context(), old)
	if b, err = a.Store.AdminBlog(r.Context(), id); err != nil {
		a.serviceError(w, "reload", err)
		return
	}
	a.tabSaved(w, r, "Cover image updated", views.BlogImageTab(views.BlogEditor{Blog: b, Tab: "image", CanUpload: true}))
}

func (a *Admin) saveBlogSEO(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "save the SEO settings", err)
		return
	}
	var d seoDTO
	render := func(f views.Form) templ.Component { return views.SEOForm("/admin/blogs/"+id+"/seo", f) }
	if _, ok := decodeTab(a, w, r, &d, checkSEO, render); !ok {
		return
	}
	if err := a.Store.AdminSaveBlogSEO(r.Context(), id, d.input()); err != nil {
		a.serviceError(w, "save the SEO settings", err)
		return
	}
	a.record(r, "post.seo", "post", id, "Saved the SEO fields of "+quoted(b.Title))
	if b, err = a.Store.AdminBlog(r.Context(), id); err != nil {
		a.serviceError(w, "reload", err)
		return
	}
	a.tabSaved(w, r, "SEO saved", views.SEOForm("/admin/blogs/"+id+"/seo", views.Form{Values: seoValues(b.SEO)}))
}

func (a *Admin) confirmDeleteBlog(w http.ResponseWriter, r *http.Request) {
	b, err := a.Store.AdminBlog(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Post"))
		return
	} else if err != nil {
		a.serviceError(w, "open this post", err)
		return
	}
	a.render(w, r, http.StatusOK, views.ConfirmDelete("Delete "+b.Title+"?", "/"+b.Slug+"/ will stop working and its cover image is deleted. This cannot be undone.", "/admin/blogs/"+b.ID))
}

func (a *Admin) deleteBlog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "delete this post", err)
		return
	}
	img, err := a.Store.AdminDeleteBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "delete this post", err)
		return
	}
	a.record(r, "post.delete", "post", id, "Deleted the post "+quoted(b.Title))
	a.removeFiles(r.Context(), img)
	a.changed()
	saved(w, "Post deleted")
}
