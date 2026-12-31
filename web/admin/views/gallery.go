package views

import (
	"net/url"
	"strconv"

	"quickwasters-cms/repository"
)

// GalleryStatuses are the gallery's filter, for the office and the owner.
var GalleryStatuses = []StatusOption{
	{repository.GalleryDraft, "Waiting to be checked", ToneWarning},
	{repository.GalleryPublished, "On the website", ToneSuccess},
}

// LondonBoroughs are offered for an item's area: the 32 boroughs and the City of London. Any other area may be typed.
var LondonBoroughs = []string{
	"Barking and Dagenham", "Barnet", "Bexley", "Brent", "Bromley", "Camden", "City of London", "Croydon", "Ealing",
	"Enfield", "Greenwich", "Hackney", "Hammersmith and Fulham", "Haringey", "Harrow", "Havering", "Hillingdon",
	"Hounslow", "Islington", "Kensington and Chelsea", "Kingston upon Thames", "Lambeth", "Lewisham", "Merton", "Newham",
	"Redbridge", "Richmond upon Thames", "Southwark", "Sutton", "Tower Hamlets", "Waltham Forest", "Wandsworth",
	"Westminster",
}

// GalleryPhotoURLs are a photo's addresses: its copies 640 and 1080 pixels wide, and the photo as kept.
type GalleryPhotoURLs struct{ Small, Large, Original string }

// GalleryCard is an item with its photos' addresses.
type GalleryCard struct {
	repository.GalleryItem
	After  GalleryPhotoURLs
	Before *GalleryPhotoURLs // nil: none
}

// Size is a photo's width and height as shown at width pixels wide: never wider than it is.
func Size(p repository.GalleryPhoto, width int) (string, string) {
	w, h := p.Width, p.Height
	if w > width && w > 0 {
		w, h = width, max(1, h*width/w)
	}
	return strconv.Itoa(w), strconv.Itoa(h)
}

// Where is an item's area and when it was uploaded, and by whom: "Camden · 2 Jan 2030 · Carl Crew".
func (c GalleryCard) Where() string {
	s := Day(c.CreatedAt)
	if c.Area != "" {
		s = c.Area + " · " + s
	}
	if c.Uploader != "" {
		s += " · " + c.Uploader
	}
	return s
}

// GalleryStatusBadge says whether an item waits to be checked or is on the website.
func GalleryStatusBadge(status string) (Tone, string) {
	for _, o := range GalleryStatuses {
		if o.Value == status {
			return o.Tone, o.Label
		}
	}
	return ToneNeutral, status
}

// GalleryData is the gallery's list.
type GalleryData struct {
	ListData
	Status      string
	Page, Pages int
	Cards       []GalleryCard
	CanCheck    bool // the office or the owner: every item, with the filter; the crew see their own
	CanUpload   bool // this server keeps uploads
}

// Intro is the line under the heading, by what the person may do.
func (d GalleryData) Intro() string {
	if d.CanCheck {
		return "Photos of jobs, uploaded from a phone. Each waits until you check it and publish it on the website's gallery."
	}
	return "The photos of jobs you uploaded. The office checks each one before it goes on the website."
}

// PageURL is this filter's page n.
func (d GalleryData) PageURL(n int) string {
	v := url.Values{}
	if d.Status != "" {
		v.Set("status", d.Status)
	}
	if n > 1 {
		v.Set("page", strconv.Itoa(n))
	}
	if len(v) == 0 {
		return "/admin/gallery"
	}
	return "/admin/gallery?" + v.Encode()
}

// GalleryNewData is the upload page.
type GalleryNewData struct {
	Form      Form
	CanUpload bool
}

// GalleryItemData is an item's page.
type GalleryItemData struct {
	Card      GalleryCard
	Form      Form // its words, as typed when they hold an error
	CanChange bool // change its words and delete it
	CanCheck  bool // publish it
}
