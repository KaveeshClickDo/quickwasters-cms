package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"quickwasters-cms/repository"
)

// Old addresses. nginx sends the CMS every address the website has no file
// for. One the CMS has no page for is sent on in one hop when it is an old
// address, before the 404 page:
//
//   - a rule from the redirects table, matched as written, then in any case;
//   - WordPress's addresses by ID (/?p=12, /?page_id=7, /?cat=3, /blog/?p=12),
//     which the table holds as rules;
//   - tags, authors and feeds, which are gone for good (410);
//   - a page's address written another way: without its final slash, in
//     capitals, or a post under /blog/, as WordPress answered them; the
//     gallery's pages too, while it has jobs.

// wordPressIDs are the query parameters WordPress answered by ID. Their rules
// are written with the one parameter, so other parameters (tracking) don't
// stop a match.
var wordPressIDs = []string{"p", "page_id", "cat"}

// ruleAddress is the address a rule for u is written as: the path, with the
// WordPress ID when the query has one.
func ruleAddress(u *url.URL) string {
	q := u.Query()
	for _, name := range wordPressIDs {
		if v := q.Get(name); v != "" {
			return u.Path + "?" + name + "=" + v
		}
	}
	return u.Path
}

// oldAddress answers an address the CMS has no page for: it sends an old
// address on, says it is gone, or draws the 404 page.
func (h *Handlers) oldAddress(w http.ResponseWriter, r *http.Request) {
	p, rule := r.URL.Path, ruleAddress(r.URL)
	if h.redirectRule(w, r, rule) || (rule != p && h.redirectRule(w, r, p)) {
		return
	}
	if gone(p) {
		h.Gone(w, r)
		return
	}
	to, err := h.pageFor(r.Context(), p)
	switch {
	case err != nil:
		h.fail(w, r, err)
	case to != "":
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
	case !strings.HasSuffix(p, "/") && !isFile(p) && h.redirectRule(w, r, p+"/"):
		// A rule's address written without its final slash.
	default:
		h.NotFound(w, r)
	}
}

// redirectRule answers from the redirects table when it has a switched-on rule
// for the address, and reports whether it answered.
func (h *Handlers) redirectRule(w http.ResponseWriter, r *http.Request, from string) bool {
	rd, err := h.Content.Redirect(r.Context(), from)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return false
	case err != nil:
		h.fail(w, r, err)
	case rd.Status == http.StatusGone:
		h.Gone(w, r)
	default:
		http.Redirect(w, r, rd.To, rd.Status)
	}
	return true
}

// gone reports WordPress's address types that are gone for good: tags,
// authors, and the feeds (/feed/, /comments/feed/, /post-name/feed/).
func gone(p string) bool {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	return segs[0] == "tag" || segs[0] == "author" || slices.Contains(segs, "feed")
}

// isFile reports an address whose last part names a file (/llms-full.txt):
// those never take a final slash.
func isFile(p string) bool { return strings.Contains(path.Base(p), ".") }

// pageFor returns the address of the page p is another way of writing, or ""
// when there is none: p with its final slash, in lower case, or a post's
// address without /blog/ in front.
func (h *Handlers) pageFor(ctx context.Context, p string) (string, error) {
	want := strings.ToLower(p)
	if !strings.HasSuffix(want, "/") {
		if isFile(want) {
			return "", nil
		}
		want += "/"
	}
	if rest, ok := strings.CutPrefix(want, "/blog/"); ok && strings.Count(rest, "/") == 1 && rest != "/" {
		want = "/" + rest
	}
	if want == p {
		return "", nil
	}
	ok, err := h.served(ctx, want)
	if !ok {
		return "", err
	}
	return want, nil
}

// served reports whether the site has a page at p, an address in lower case
// with its final slash: a page of the website, or a blog page of the CMS.
func (h *Handlers) served(ctx context.Context, p string) (bool, error) {
	if h.websitePage(p) {
		return true, nil
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	switch {
	case p == "/blog/":
		return true, nil
	case p == "/gallery/":
		return h.galleryHas(ctx, "1")
	case len(segs) == 3 && segs[0] == "gallery" && segs[1] == "page":
		return h.galleryHas(ctx, segs[2])
	case len(segs) == 1:
		return found(h.Content.BlogBySlug(ctx, segs[0]))
	case len(segs) == 2 && segs[0] == "category":
		return found(h.Content.BlogCategoryBySlug(ctx, segs[1]))
	case len(segs) == 3 && segs[0] == "blog" && segs[1] == "page":
		return h.listHas(ctx, nil, segs[2])
	case len(segs) == 4 && segs[0] == "category" && segs[2] == "page":
		cat, err := h.Content.BlogCategoryBySlug(ctx, segs[1])
		if ok, err := found(cat, err); !ok {
			return false, err
		}
		return h.listHas(ctx, &cat.ID, segs[3])
	}
	return false, nil
}

// found turns a lookup's not found into false.
func found[T any](_ T, err error) (bool, error) {
	if errors.Is(err, repository.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// galleryHas reports whether page n ("1", "2", …) of the gallery has jobs.
func (h *Handlers) galleryHas(ctx context.Context, n string) (bool, error) {
	page, err := strconv.Atoi(n)
	if err != nil || page < 1 || strconv.Itoa(page) != n || h.GalleryJobs == nil {
		return false, nil
	}
	_, total, _, err := h.GalleryJobs.GalleryJobs(ctx, 0, 0)
	return err == nil && total > (page-1)*galleryPerPage, err
}

// listHas reports whether page n ("2", "3", …) of a list has posts.
func (h *Handlers) listHas(ctx context.Context, catID *string, n string) (bool, error) {
	page, err := strconv.Atoi(n)
	if err != nil || page < 2 || strconv.Itoa(page) != n {
		return false, nil
	}
	_, total, err := h.Content.ListBlogs(ctx, catID, 1, 0)
	return err == nil && total > (page-1)*perPage(catID), err
}

// websitePage reports whether the website has a page file at p. nginx sends
// those itself, so the CMS is asked only for another way of writing one
// (/House-Clearance/).
func (h *Handlers) websitePage(p string) bool {
	if h.Config.SiteDir == "" || p == "/" || path.Clean(p)+"/" != p {
		return false
	}
	st, err := os.Stat(filepath.Join(h.Config.SiteDir, filepath.FromSlash(p), "index.html"))
	return err == nil && st.Mode().IsRegular()
}
