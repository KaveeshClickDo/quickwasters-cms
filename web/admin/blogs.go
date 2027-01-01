package admin

import (
	"errors"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/richtext"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

func (a *Admin) blogRoutes(t *routeTable) {
	t.handle("GET /admin/blogs", auth.Blog, a.blogsPage)
	t.handle("GET /admin/blogs/new", auth.Blog, a.newBlog)
	t.handle("POST /admin/blogs", auth.Blog, a.createBlog)
	t.handle("GET /admin/blogs/{id}", auth.Blog, a.blogEditor)
	t.handle("POST /admin/blogs/{id}/details", auth.Blog, a.saveBlogDetails)
	t.handle("POST /admin/blogs/{id}/image", auth.Blog, a.uploadBlogImage)
	t.handle("POST /admin/blogs/{id}/pictures", auth.Blog, a.uploadBlogPicture)
	t.handle("POST /admin/blogs/{id}/seo", auth.Blog, a.saveBlogSEO)
	t.handle("GET /admin/blogs/{id}/publish", auth.Blog, a.publishBox)
	t.handle("POST /admin/blogs/{id}/publish", auth.Blog, a.publishBlog)
	t.handle("GET /admin/blogs/{id}/unpublish", auth.Blog, a.confirmUnpublishBlog)
	t.handle("POST /admin/blogs/{id}/unpublish", auth.Blog, a.unpublishBlog)
	t.handle("GET /admin/blogs/{id}/preview", auth.Blog, a.previewBlog)
	t.handle("GET /admin/blogs/{id}/delete", auth.Blog, a.confirmDeleteBlog)
	t.handle("DELETE /admin/blogs/{id}", auth.Blog, a.deleteBlog)
}

// blogPageSize is how many posts the list shows on a page.
const blogPageSize = 25

// blogFilter is what the posts list shows: a search, a status (draft, scheduled or published), a category, the posts
// missing their SEO fields, and a page.
type blogFilter struct {
	Query, Status, Category, SEO string
	Page                         int
}

// readBlogFilter reads the posts list's filter from its address. A status, category or SEO filter it doesn't know
// shows every post, as an odd address should.
func readBlogFilter(r *http.Request, cats []views.Option) blogFilter {
	q := r.URL.Query()
	f := blogFilter{Query: q.Get("q"), Status: knownOption(q.Get("status"), views.BlogStatusOptions), SEO: knownOption(q.Get("seo"), views.BlogSEOOptions)}
	if slices.ContainsFunc(cats, func(c views.Option) bool { return c.Value == q.Get("category") }) {
		f.Category = q.Get("category")
	}
	if f.Page, _ = strconv.Atoi(q.Get("page")); f.Page < 1 {
		f.Page = 1
	}
	return f
}

// shows reports whether the filter shows post b.
func (f blogFilter) shows(b repository.AdminBlogRow) bool {
	published := b.Status == repository.StatusPublished
	switch {
	case !matches(f.Query, b.Title, b.Slug, b.Category),
		f.Status == "draft" && published,
		f.Status == "scheduled" && (!published || !b.Scheduled),
		f.Status == "published" && (!published || b.Scheduled),
		f.Category != "" && b.CategoryID != f.Category,
		f.SEO == "missing" && b.HasSEO:
		return false
	}
	return true
}

func (a *Admin) blogsPage(w http.ResponseWriter, r *http.Request) {
	all, err := a.Store.AdminBlogs(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cats, err := a.blogCategoryOptions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f := readBlogFilter(r, cats)
	var shown []repository.AdminBlogRow
	for _, b := range all {
		if f.shows(b) {
			shown = append(shown, b)
		}
	}
	from := min((f.Page-1)*blogPageSize, len(shown))
	to := min(from+blogPageSize, len(shown))
	a.page(w, r, "Blog posts", views.BlogsPage(views.BlogsData{
		ListData: listData(r, len(shown), len(all), "post", "posts"), Items: shown[from:to],
		Status: f.Status, Category: f.Category, SEO: f.SEO, Categories: cats,
		Page: f.Page, Pages: (len(shown) + blogPageSize - 1) / blogPageSize,
	}))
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
		values = url.Values{"alt": {b.ImageAlt}}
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
var siteAddresses = map[string]bool{"admin": true, "api": true, "blog": true, "category": true, "gallery": true, "uploads": true, "parts": true, "errors": true}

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
	a.flash(w, "success", "Draft saved. Add its pictures, cover and SEO fields, then publish it.")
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
	in := d.input()
	var pages []string // the pages it was on, when it's on the site
	if onSite(b) {
		pages = a.postPages(r, id)
	}
	_, err = a.Store.AdminSaveBlog(r.Context(), id, in)
	if a.tabSaveFailed(w, r, err, f, render) {
		return
	}
	if onSite(b) && (repository.WordsChanged(b.Title, b.Summary, b.Content, in) || in.Slug != b.Slug || in.CategoryID != b.CategoryID) {
		a.tellSearchEngines(append(pages, a.postPages(r, id)...)...)
	}
	summary := "Saved the post " + quoted(d.Title)
	if d.Title != b.Title {
		summary += ", renamed from " + quoted(b.Title)
	}
	a.record(r, "post.update", "post", id, summary)
	saved := "Post saved"
	if onSite(b) && in.Slug != b.Slug {
		saved = a.movePostAddress(r, "/"+b.Slug+"/", "/"+in.Slug+"/", d.Title)
	}
	if b, err = a.Store.AdminBlog(r.Context(), id); err != nil {
		a.serviceError(w, "reload", err)
		return
	}
	a.tabSaved(w, r, saved, views.BlogDetailsForm(b, views.Form{Values: blogValues(b)}, cats))
}

// movePostAddress sends a published post's old address on to its new one, as its address has changed, so links to it
// and search engines' results still lead to it (AdminMovePostAddress), and says so. A failure leaves the save as it is.
func (a *Admin) movePostAddress(r *http.Request, from, to, title string) string {
	id, err := a.Store.AdminMovePostAddress(r.Context(), from, to, "The old address of the post "+quoted(title))
	if err != nil {
		a.log(slog.LevelWarn, "admin: a post's old address not sent on", "from", from, "to", to, "err", err)
		return "Post saved, but its old address " + from + " couldn't be sent on to the new one"
	}
	a.record(r, "redirect.create", "redirect", id, "Added the redirect "+views.RedirectName(from, to, http.StatusMovedPermanently)+", as the post's address changed")
	return "Post saved. " + from + " now sends visitors to " + to
}

// uploadBlogImage saves the cover tab: a new cover picture with its alt text,
// or a new alt text for the cover there is. The picture's file is named from
// its alt text.
func (a *Admin) uploadBlogImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminImage+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		toast(w, "error", "The image is too large (10 MB at most).")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	defer r.MultipartForm.RemoveAll()
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "save the image", err)
		return
	}
	// An empty file input still sends a part, with no name and no bytes.
	files := slices.DeleteFunc(r.MultipartForm.File["image"], func(f *multipart.FileHeader) bool { return f.Filename == "" && f.Size == 0 })
	alt := strings.Join(strings.Fields(r.FormValue("alt")), " ")
	f := views.Form{Values: url.Values{"alt": {alt}}, Errors: views.FieldErrors{}}
	switch {
	case alt == "":
		f.Errors["alt"] = "Say what the picture shows."
	case utf8.RuneCountInString(alt) > maxAltLength:
		f.Errors["alt"] = "Keep the alt text to 300 characters."
	}
	switch {
	case len(files) > 1:
		f.Errors["image"] = "Choose one image."
	case len(files) == 0 && b.ImageURL == "":
		f.Errors["image"] = "Choose the picture to upload."
	}
	if len(files) > 0 && a.Uploader == nil {
		toast(w, "error", "Image uploads are not configured on this server.")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if f.Errors.Any() {
		f.Error = "Please fix the highlighted fields."
		a.render(w, r, http.StatusUnprocessableEntity, views.BlogImageTab(views.BlogEditor{Blog: b, Tab: "image", CanUpload: a.Uploader != nil, Form: f}))
		return
	}
	message := "Cover image updated"
	if len(files) == 0 {
		if err := a.Store.AdminSetBlogImageAlt(r.Context(), id, alt); err != nil {
			a.serviceError(w, "save the alt text", err)
			return
		}
		a.record(r, "post.image", "post", id, "Changed the cover image's alt text of "+quoted(b.Title))
		message = "Alt text saved"
	} else {
		u := *a.Uploader
		u.MaxFiles, u.MaxBytes = 1, maxAdminImage
		st, err := u.UploadNamed(r.Context(), "public/images/blogs/"+id, alt, files[0])
		if err != nil {
			a.uploadError(w, err)
			return
		}
		old, err := a.Store.AdminSetBlogImage(r.Context(), id, st.URL, alt)
		if err != nil {
			a.removeFiles(r.Context(), st.URL)
			a.serviceError(w, "save the image", err)
			return
		}
		a.record(r, "post.image", "post", id, "Changed the cover image of "+quoted(b.Title))
		a.removeFiles(r.Context(), old)
		if onSite(b) {
			a.tellSearchEngines(a.postPages(r, id)...)
		}
	}
	if b, err = a.Store.AdminBlog(r.Context(), id); err != nil {
		a.serviceError(w, "reload", err)
		return
	}
	a.tabSaved(w, r, message, views.BlogImageTab(views.BlogEditor{Blog: b, Tab: "image", CanUpload: a.Uploader != nil, Form: views.Form{Values: url.Values{"alt": {b.ImageAlt}}}}))
}

// maxAltLength is the longest alt text a picture may have.
const maxAltLength = 300

// uploadBlogPicture keeps a picture for a post's text, sent by the editor's
// picture box with its alt text, and answers with its address and size as
// JSON. The file is named from the alt text (or the post's address), and
// deleting the post deletes it.
func (a *Admin) uploadBlogPicture(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.Uploader == nil {
		jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Picture uploads are not configured on this server."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminImage+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		jsonReply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "The picture is too large (10 MB at most)."})
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["image"]
	if len(files) != 1 {
		jsonReply(w, http.StatusUnprocessableEntity, map[string]string{"error": "Choose one picture."})
		return
	}
	alt := strings.Join(strings.Fields(r.FormValue("alt")), " ")
	if utf8.RuneCountInString(alt) > maxAltLength {
		jsonReply(w, http.StatusUnprocessableEntity, map[string]string{"error": "Keep the alt text to 300 characters."})
		return
	}
	b, err := a.Store.AdminBlog(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		jsonReply(w, http.StatusNotFound, map[string]string{"error": "This post no longer exists."})
		return
	} else if err != nil {
		a.jsonFail(w, "load the post", err)
		return
	}
	base := alt
	if base == "" {
		base = b.Slug
	}
	u := *a.Uploader
	u.MaxFiles, u.MaxBytes = 1, maxAdminImage
	st, err := u.UploadNamed(r.Context(), "public/images/blogs/"+id, base, files[0])
	var bad services.ErrUpload
	if errors.As(err, &bad) {
		jsonReply(w, http.StatusUnprocessableEntity, map[string]string{"error": bad.Msg})
		return
	} else if err != nil {
		a.jsonFail(w, "keep the picture", err)
		return
	}
	if err := a.Store.AdminAddMedia(r.Context(), repository.MediaInput{Key: st.Name, ContentType: st.ContentType, Bytes: st.Bytes,
		Width: st.Width, Height: st.Height, Alt: alt, PostID: id, UploadedBy: staffID(r)}); err != nil {
		a.removeFiles(r.Context(), st.URL)
		a.jsonFail(w, "keep the picture", err)
		return
	}
	a.record(r, "post.picture", "post", id, "Added a picture to "+quoted(b.Title))
	jsonReply(w, http.StatusOK, map[string]any{"url": st.URL, "width": st.Width, "height": st.Height})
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
	seo := d.input()
	if err := a.Store.AdminSaveBlogSEO(r.Context(), id, seo); err != nil {
		a.serviceError(w, "save the SEO settings", err)
		return
	}
	a.record(r, "post.seo", "post", id, "Saved the SEO fields of "+quoted(b.Title))
	if onSite(b) && (strings.TrimSpace(seo.Title) != b.SEO.Title || strings.TrimSpace(seo.Description) != b.SEO.Description) {
		a.tellSearchEngines("/" + b.Slug + "/")
	}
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
	a.render(w, r, http.StatusOK, views.ConfirmDelete("Delete "+b.Title+"?", "/"+b.Slug+"/ will stop working, and its cover image and the pictures uploaded for it are deleted. This cannot be undone.", "/admin/blogs/"+b.ID))
}

func (a *Admin) deleteBlog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "delete this post", err)
		return
	}
	var pages []string // the pages it was on, when it's on the site
	if onSite(b) {
		pages = a.postPages(r, id)
	}
	img, pictures, err := a.Store.AdminDeleteBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "delete this post", err)
		return
	}
	a.record(r, "post.delete", "post", id, "Deleted the post "+quoted(b.Title))
	a.tellSearchEngines(pages...)
	a.removeFiles(r.Context(), img)
	if a.Files != nil {
		for _, key := range pictures {
			a.removeFiles(r.Context(), a.Files.URL(key))
		}
	}
	a.changed()
	saved(w, "Post deleted")
}

// publishFormFor is a post's Publish box: the date and time it goes out.
func publishFormFor(b *repository.AdminBlog) views.Form {
	return views.Form{Action: "/admin/blogs/" + b.ID + "/publish", Method: "post"}
}

// publishBox asks when a post goes out: at its date if it has one (a post
// back to a draft keeps it), or now. Once it's published, the same box
// changes its date.
func (a *Admin) publishBox(w http.ResponseWriter, r *http.Request) {
	b, err := a.Store.AdminBlog(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Post"))
		return
	} else if err != nil {
		a.serviceError(w, "open this post", err)
		return
	}
	at := a.now()
	if b.PublishedAt != nil {
		at = *b.PublishedAt
	}
	f := publishFormFor(b)
	f.Values = url.Values{"published_at": {views.DateTimeInput(at)}}
	a.render(w, r, http.StatusOK, views.BlogPublishModal(b, f))
}

// publishBlog publishes a post at the date and time chosen: on the site at
// once when that has passed, or scheduled to go out then. For a post that's
// published or scheduled, it changes the date.
func (a *Admin) publishBlog(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "publish this post", err)
		return
	}
	trimAll(r.PostForm)
	f := publishFormFor(b)
	f.Values, f.Errors = r.PostForm, views.FieldErrors{}
	now := a.now()
	at, problem := publishTime(f.Value("published_at"), now)
	if problem != "" {
		f.Errors["published_at"] = problem
		a.render(w, r, http.StatusUnprocessableEntity, views.BlogPublishForm(b, f))
		return
	}
	// The box works to the minute: the post's own date, in that minute, is
	// kept as it is (the dates of the posts moved from WordPress have
	// seconds). A published post saved with its date is left alone.
	if b.PublishedAt != nil && b.PublishedAt.Truncate(time.Minute).Equal(at) {
		at = *b.PublishedAt
		if b.Status == repository.StatusPublished {
			a.flash(w, "success", "Nothing changed: the post keeps its date.")
			a.redirect(w, r, "/admin/blogs/"+id)
			return
		}
	}
	if err := a.Store.AdminPublishBlog(r.Context(), id, at); err != nil {
		a.serviceError(w, "publish this post", err)
		return
	}
	scheduled := at.After(now)
	if onSite(b) || !scheduled { // on the site before or after
		a.tellSearchEngines(a.postPages(r, id)...)
	}
	switch {
	case b.Status == repository.StatusPublished:
		a.record(r, "post.date", "post", id, "Changed the date of the post "+quoted(b.Title)+" to "+views.DateTime(at))
	case scheduled:
		a.record(r, "post.schedule", "post", id, "Scheduled the post "+quoted(b.Title)+" for "+views.DateTime(at))
	default:
		a.record(r, "post.publish", "post", id, "Published the post "+quoted(b.Title))
	}
	a.changed()
	if scheduled {
		a.flash(w, "success", "Scheduled: the post goes out on "+views.Day(at)+" at "+views.Clock(at)+", London time.")
	} else {
		a.flash(w, "success", "Published: the post is on the site at /"+b.Slug+"/, dated "+views.Day(at)+".")
	}
	a.redirect(w, r, "/admin/blogs/"+id)
}

// publishTime reads the Publish box's date and time, in London time: from
// 2000, for a post's old date, to two years ahead.
func publishTime(v string, now time.Time) (time.Time, string) {
	if v == "" {
		return time.Time{}, "Choose the date and time it goes out."
	}
	at, err := time.ParseInLocation("2006-01-02T15:04", v, views.London)
	if err != nil {
		at, err = time.ParseInLocation("2006-01-02T15:04:05", v, views.London)
	}
	switch {
	case err != nil:
		return time.Time{}, "That isn't a date and time."
	case at.Year() < 2000:
		return time.Time{}, "Choose a date from 2000 on."
	case at.After(now.AddDate(2, 0, 0)):
		return time.Time{}, "Choose a date in the next two years."
	}
	return at, ""
}

// confirmUnpublishBlog asks before a post goes back to a draft.
func (a *Admin) confirmUnpublishBlog(w http.ResponseWriter, r *http.Request) {
	b, err := a.Store.AdminBlog(r.Context(), r.PathValue("id"))
	if errors.Is(err, repository.ErrNotFound) {
		a.render(w, r, http.StatusOK, views.NotFoundModal("Post"))
		return
	} else if err != nil {
		a.serviceError(w, "open this post", err)
		return
	}
	title, text := "Take "+b.Title+" off the site?", "/"+b.Slug+"/ will show \"page not found\" until the post is published again. The post, its pictures and its date are kept."
	if b.Scheduled {
		title, text = "Keep "+b.Title+" as a draft?", "It won't go out on "+goesOut(b)+". The post, its pictures and its date are kept."
	}
	a.render(w, r, http.StatusOK, views.ConfirmAction(title, text, "/admin/blogs/"+b.ID+"/unpublish", "Back to draft", "Saving…"))
}

// unpublishBlog takes a post off the site, or stops a scheduled one going
// out: back to a draft.
func (a *Admin) unpublishBlog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err != nil {
		a.serviceError(w, "take this post off the site", err)
		return
	}
	if b.Status != repository.StatusPublished { // a draft already
		a.redirect(w, r, "/admin/blogs/"+id)
		return
	}
	if err := a.Store.AdminUnpublishBlog(r.Context(), id); err != nil {
		a.serviceError(w, "take this post off the site", err)
		return
	}
	if !b.Scheduled {
		a.tellSearchEngines(a.postPages(r, id)...)
	}
	if b.Scheduled {
		a.record(r, "post.unpublish", "post", id, "Stopped the post "+quoted(b.Title)+" going out on "+views.DateTime(*b.PublishedAt))
		a.flash(w, "success", "Back to draft: the post won't go out.")
	} else {
		a.record(r, "post.unpublish", "post", id, "Took the post "+quoted(b.Title)+" off the site")
		a.flash(w, "success", "Back to draft: the post is off the site.")
	}
	a.changed()
	a.redirect(w, r, "/admin/blogs/"+id)
}

// goesOut is when a scheduled post goes out: "24 Dec 2026 at 09:00, London
// time".
func goesOut(b *repository.AdminBlog) string {
	if b.PublishedAt == nil {
		return ""
	}
	return views.Day(*b.PublishedAt) + " at " + views.Clock(*b.PublishedAt) + ", London time"
}

// previewBlog shows a post as its page will look, with the site's header and
// footer, for signed-in staff only: a draft before it's published, too.
func (a *Admin) previewBlog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.Store.AdminBlog(r.Context(), id)
	if err == nil && a.Preview == nil {
		err = repository.ErrNotFound
	}
	var post *repository.Blog
	if err == nil {
		post, err = a.Store.AdminBlogPreview(r.Context(), id)
	}
	if errors.Is(err, repository.ErrNotFound) {
		a.pageStatus(w, r, http.StatusNotFound, "Not found", views.EmptyStateNotFound())
		return
	} else if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Preview(w, r, post, previewNote(b))
}

// previewNote is what the preview says at its top.
func previewNote(b *repository.AdminBlog) string {
	switch {
	case b.Scheduled:
		return "Preview: this post goes out on " + goesOut(b) + ". Visitors can't see it until then."
	case b.Status == repository.StatusPublished:
		return "Preview: this post is on the site, as shown here."
	}
	return "Preview of a draft: visitors can't see this post until it's published."
}

// onSite reports whether visitors see a post: published, and its time has
// come.
func onSite(b *repository.AdminBlog) bool {
	return b.Status == repository.StatusPublished && !b.Scheduled
}

// postPages are the addresses of a post's pages (its own, /blog/ and its
// categories'), to tell search engines of a change; none when IndexNow is
// off, or when they can't be read, which is only logged: the change is made.
func (a *Admin) postPages(r *http.Request, id string) []string {
	if a.IndexNow == nil {
		return nil
	}
	p, err := a.Store.AdminBlogPages(r.Context(), id)
	if err != nil {
		a.log(slog.LevelError, "admin: a post's pages, for IndexNow", "post", id, "err", err)
		return nil
	}
	return p.Paths()
}

// tellSearchEngines queues a notice of the pages that changed (IndexNow),
// when it's on. It never waits.
func (a *Admin) tellSearchEngines(paths ...string) {
	if a.IndexNow != nil && len(paths) > 0 {
		a.IndexNow.Changed(paths...)
	}
}
