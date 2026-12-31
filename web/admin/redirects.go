package admin

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The redirects screen, for the owner: the rules that send the old site's addresses on, the most used first, with
// their hits and last hit (the public side counts them, web/redirects.go). A rule takes one hop: it may not start
// where a page, post or category of the site is, at another rule's start in any case, or where another rule leads,
// and its target may not be another rule's start, as the import keeps them.

type redirectDTO struct {
	From    string `json:"from" binding:"required,max=500"`
	To      string `json:"to" binding:"max=1000"`
	Status  int    `json:"status" binding:"oneof=301 302 410"`
	Enabled bool   `json:"enabled"`
	Note    string `json:"note" binding:"max=300"`
}

func (a *Admin) redirectRoutes(t *routeTable) {
	t.handle("GET /admin/redirects", auth.OwnerOnly, a.redirectsPage)
	a.redirectResource().register(a, t, auth.OwnerOnly)
}

func (a *Admin) redirectsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := repository.RedirectFilter{Q: strings.TrimSpace(q.Get("q")), State: knownOption(q.Get("state"), views.RedirectStates)}
	var err error
	if f.Page, err = strconv.Atoi(q.Get("page")); err != nil || f.Page < 1 {
		f.Page = 1
	}
	res, err := a.Store.AdminRedirects(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	count := strconv.Itoa(res.Total) + " rules"
	if res.Total == 1 {
		count = "1 rule"
	}
	a.page(w, r, "Redirects", views.RedirectsPage(views.RedirectsData{
		ListData: views.ListData{Path: r.URL.RequestURI(), Query: f.Q, Count: count, Total: res.Total},
		State:    f.State, Page: f.Page, Pages: (res.Total + repository.RedirectPageSize - 1) / repository.RedirectPageSize, Rows: res.Rows,
	}))
}

func (a *Admin) redirectResource() *resource[repository.AdminRedirect, redirectDTO] {
	s := a.Store
	return &resource[repository.AdminRedirect, redirectDTO]{
		base: "/admin/redirects", noun: "Redirect",
		load: func(r *http.Request, id string) (repository.AdminRedirect, error) {
			return s.AdminRedirect(r.Context(), id)
		},
		defaults: func(*http.Request) url.Values {
			return url.Values{"status": {"301"}, "enabled": {"true"}}
		},
		values: func(m repository.AdminRedirect) url.Values {
			return url.Values{"from": {m.From}, "to": {m.To}, "status": {strconv.Itoa(m.Status)}, "enabled": {strconv.FormatBool(m.Enabled)}, "note": {m.Note}}
		},
		modal: func(_ *http.Request, f views.Form) (templ.Component, error) { return views.RedirectModal(f), nil },
		form:  func(_ *http.Request, f views.Form) (templ.Component, error) { return views.RedirectForm(f), nil },
		check: a.checkRedirect,
		save: func(r *http.Request, id string, d *redirectDTO) error {
			saved, err := s.AdminSaveRedirect(r.Context(), id, repository.RedirectInput{From: d.From, To: d.To, Note: d.Note, Status: d.Status, Enabled: d.Enabled})
			if err != nil {
				return err
			}
			if id == "" {
				a.record(r, "redirect.create", "redirect", saved, "Added the redirect "+views.RedirectName(d.From, d.To, d.Status))
			} else {
				a.record(r, "redirect.update", "redirect", id, "Changed the redirect "+views.RedirectName(d.From, d.To, d.Status)+ternaryStr(d.Enabled, "", ", switched off"))
			}
			return nil
		},
		remove: func(r *http.Request, id string) error {
			m, err := s.AdminRedirect(r.Context(), id)
			if err != nil {
				return err
			}
			if err := s.AdminDeleteRedirect(r.Context(), id); err != nil {
				return err
			}
			a.record(r, "redirect.delete", "redirect", id, "Deleted the redirect "+views.RedirectName(m.From, m.To, m.Status))
			return nil
		},
		confirm: func(m repository.AdminRedirect) (string, string) {
			return "Delete the redirect from " + m.From + "?", "The address answers 404 afterwards, as any address the site doesn't know."
		},
	}
}

func ternaryStr(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

// siteOwn are the addresses the site answers itself: a rule may not start at one.
var siteOwn = []string{"/admin", "/api/", "/assets/", "/uploads/", "/parts/", "/errors/", "/gallery/", "/wp-admin", "/wp-login"}

// siteOwnExact are single addresses the site answers itself.
var siteOwnExact = []string{"/", "/blog/", "/healthz", "/robots.txt", "/llms.txt", "/sitemap.xml", "/sitemap-blog.xml", "/sitemap-pages.xml", "/feed/"}

// checkRedirect cleans a rule's addresses and refuses one that isn't a single hop to somewhere.
func (a *Admin) checkRedirect(r *http.Request, d *redirectDTO, errs views.FieldErrors) {
	d.From, d.To, d.Note = a.onSite(strings.TrimSpace(d.From)), a.onSite(strings.TrimSpace(d.To)), strings.TrimSpace(d.Note)
	path, _, _ := strings.Cut(d.From, "?")
	switch {
	case !strings.HasPrefix(d.From, "/") || strings.HasPrefix(d.From, "//"):
		errs["from"] = "Start with a slash: the address on this site, such as /old-page/."
	case strings.ContainsAny(d.From, " \t\r\n#") || strings.Contains(d.From, ".."):
		errs["from"] = "An address has no spaces, # or .. in it."
	case isSiteOwn(path):
		errs["from"] = "The site answers this address itself."
	}
	if d.Status == repository.RedirectGone {
		d.To = ""
	} else {
		switch {
		case d.To == "":
			errs["to"] = "Write where it goes: an address on this site, such as /new-page/, or a full address."
		case strings.HasPrefix(d.To, "//") || !(strings.HasPrefix(d.To, "/") || strings.HasPrefix(d.To, "https://") || strings.HasPrefix(d.To, "http://")):
			errs["to"] = "An address on this site starts with a slash; one on another site with https://."
		case strings.ContainsAny(d.To, " \t\r\n"):
			errs["to"] = "An address has no spaces in it."
		case strings.EqualFold(d.From, d.To):
			errs["to"] = "It can't lead to itself."
		}
	}
	if len(errs) > 0 {
		return
	}
	if !strings.Contains(d.From, "?") {
		taken, err := a.Store.AdminPostOrCategoryAt(r.Context(), path)
		if err != nil {
			errs[formErrorKey] = "The rule couldn't be checked. Try again."
			return
		}
		if taken || a.websiteHas(path) {
			errs["from"] = "A page, post or category lives at this address, so a rule there would never be used."
			return
		}
	}
	c, err := a.Store.AdminRedirectClash(r.Context(), d.From, d.To, r.PathValue("id"))
	if err != nil {
		errs[formErrorKey] = "The rule couldn't be checked. Try again."
		return
	}
	switch {
	case c.SameStart != "":
		errs["from"] = "Another rule starts here already: " + c.SameStart + "."
	case c.StartIsATarget:
		errs["from"] = "Another rule leads here, so this would make two hops. Point that one to the new address first."
	case c.TargetStartsOne:
		errs["to"] = "Another rule starts at this address: point to where that one leads, so it's one hop."
	}
}

func isSiteOwn(path string) bool {
	for _, p := range siteOwnExact {
		if strings.EqualFold(path, p) {
			return true
		}
	}
	for _, p := range siteOwn {
		if strings.HasPrefix(strings.ToLower(path), p) {
			return true
		}
	}
	return false
}

// onSite turns the site's own full address into its path, as rules hold them: https://www.example.test/x/ is /x/.
func (a *Admin) onSite(addr string) string {
	for _, prefix := range []string{"https://www.quickwasters.co.uk", "http://www.quickwasters.co.uk", "https://quickwasters.co.uk", "http://quickwasters.co.uk"} {
		if rest, ok := strings.CutPrefix(addr, prefix); ok && (rest == "" || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "?")) {
			if rest == "" || strings.HasPrefix(rest, "?") {
				rest = "/" + rest
			}
			return rest
		}
	}
	return addr
}

// websiteHas reports whether the website has a page or file at path: nginx sends it and never asks the CMS.
func (a *Admin) websiteHas(path string) bool {
	if a.SiteDir == "" {
		return false
	}
	rel := filepath.FromSlash(strings.Trim(path, "/"))
	if rel == "" || strings.Contains(rel, "..") {
		return false
	}
	_, err := os.Stat(filepath.Join(a.SiteDir, rel))
	return err == nil
}
