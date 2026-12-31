package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quickwasters-cms/repository"
)

// GallerySource reads the gallery page's jobs: the published ones (repository.Postgres).
type GallerySource interface {
	GalleryJobs(ctx context.Context, limit, offset int) ([]repository.GalleryItem, int, time.Time, error)
}

// galleryPerPage is how many jobs a page of the gallery shows.
const galleryPerPage = 12

const (
	galleryTitle       = "Before and After Gallery"
	galleryHeading     = "Before and after"
	galleryIntro       = "Jobs our crews have done across London: how each place looked when we arrived, and how we left it."
	galleryDescription = "Before and after photos of rubbish removal and clearance jobs by Quick Wasters crews across London."
)

// GalleryPage is the view model of pages/gallery.html.
type GalleryPage struct {
	Heading, Intro string
	Jobs           []GalleryJob
	Pager          Pager
}

// GalleryJob is a job as the gallery page shows it: its after photo, and its before photo when it has one.
type GalleryJob struct {
	Title, Area string
	After       GalleryPicture
	Before      *GalleryPicture // nil: none
}

// Caption is a job's words: "Garden clearance in Camden", or the title alone.
func (j GalleryJob) Caption() string {
	if j.Area == "" {
		return j.Title
	}
	return j.Title + " in " + j.Area
}

// GalleryPicture is one photo as the page shows it: its WebP copies, the size of the one it starts with, its words for
// screen readers and search engines, and the width it's shown at.
type GalleryPicture struct {
	Src, Srcset, Sizes, Alt string
	Width, Height           int
}

// galleryPicture is a stored photo's copies, 640, 1080 and 1920 pixels wide, as the uploader made them: a copy is no
// wider than the photo, so the srcset names each by the width it really has and stops at the photo's own.
func (h *Handlers) galleryPicture(p repository.GalleryPhoto, alt string, paired bool) GalleryPicture {
	url := h.Images.Prefix + p.Key
	var set []string
	for _, w := range VariantWidths {
		if p.Width <= w {
			set = append(set, url+".w"+strconv.Itoa(w)+".webp "+strconv.Itoa(p.Width)+"w")
			break
		}
		set = append(set, url+".w"+strconv.Itoa(w)+".webp "+strconv.Itoa(w)+"w")
	}
	width, height := p.Width, p.Height
	if width > 1080 {
		width, height = 1080, max(1, p.Height*1080/p.Width)
	}
	// Three jobs a row on wide screens, two from 700 pixels, one on phones; a pair of photos shares its job's width.
	sizes := "(min-width: 1100px) 360px, (min-width: 700px) 45vw, 92vw"
	if paired {
		sizes = "(min-width: 1100px) 180px, (min-width: 700px) 23vw, 46vw"
	}
	return GalleryPicture{Src: url + ".w1080.webp", Srcset: strings.Join(set, ", "), Sizes: sizes, Alt: alt, Width: width, Height: height}
}

// Gallery serves GET /gallery/ and /gallery/page/{n}/: the published jobs, newest first, with their before and after
// photos. While there are none it's a 404, so no empty page is offered to search engines; the footer links to it
// once there are.
func (h *Handlers) Gallery(w http.ResponseWriter, r *http.Request) {
	if h.GalleryJobs == nil {
		h.NotFound(w, r)
		return
	}
	page, ok := h.listPage(w, r, "/gallery/")
	if !ok {
		return
	}
	jobs, total, _, err := h.GalleryJobs.GalleryJobs(r.Context(), galleryPerPage, (page-1)*galleryPerPage)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	pages := (total + galleryPerPage - 1) / galleryPerPage
	if total == 0 || page > pages || len(jobs) == 0 {
		h.NotFound(w, r)
		return
	}
	view := GalleryPage{Heading: galleryHeading, Intro: galleryIntro, Pager: NewPager(page, pages, "/gallery/")}
	for _, j := range jobs {
		g := GalleryJob{Title: j.Title, Area: j.Area}
		g.After = h.galleryPicture(j.After, "After: "+g.Caption(), j.Before != nil)
		if j.Before != nil {
			b := h.galleryPicture(*j.Before, "Before: "+g.Caption(), true)
			g.Before = &b
		}
		view.Jobs = append(view.Jobs, g)
	}

	site := h.Config.SiteURL
	path := pageURL("/gallery/", page)
	own := site + path
	crumbs := []Crumb{{Name: "Gallery", Href: "/gallery/"}}
	if page > 1 {
		crumbs = append(crumbs, Crumb{Name: "Page " + strconv.Itoa(page), Href: path})
	}
	m := DefaultMeta(own)
	m.Simple(listTitle(galleryTitle, page), galleryDescription, own)
	first := view.Jobs[0].After
	m.OG.Images = []OGImage{{URL: first.Src, Width: first.Width, Height: first.Height, Alt: first.Alt}}
	m.Twitter.Card, m.Twitter.Image = "summary_large_image", first.Src
	m.JSONLD = []any{Graph(
		map[string]any{
			"@type": "CollectionPage", "@id": own + "#collectionpage", "url": own, "name": strings.TrimSuffix(m.Title, " - "+SiteName),
			"description": galleryDescription, "isPartOf": ref(WebSiteID), "breadcrumb": ref(own + "#breadcrumb"), "inLanguage": Lang,
		},
		BreadcrumbJSONLD(site, own, crumbs),
	)}
	h.render(w, r, http.StatusOK, "gallery.html", PageData{Meta: m, Crumbs: crumbs, BodyClass: "qw-blog qw-gallery", Page: view})
}
