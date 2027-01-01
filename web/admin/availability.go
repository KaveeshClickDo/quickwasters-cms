package admin

import (
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The availability bar, for the office and the owner: a line at the top of every page of the website, such as
// "Next slot: today 2pm to 4pm", shown until the time they choose. The website's header part includes it from the
// CMS (web.AvailabilityPart), so it goes by itself on time.
func (a *Admin) availabilityRoutes(t *routeTable) {
	t.handle("GET /admin/availability", auth.Inbox, a.availabilityPage)
	t.handle("POST /admin/availability", auth.Inbox, a.saveAvailability)
	t.handle("POST /admin/availability/remove", auth.Inbox, a.removeAvailability)
}

const (
	// maxAvailabilityText is the longest the bar's words may be: one line on a phone, or two.
	maxAvailabilityText = 90
	// maxAvailabilityAhead is how far ahead the bar may end, so a mistyped date can't leave it up for months.
	maxAvailabilityAhead = 7 * 24 * time.Hour
	// availabilityTimeLayout is a datetime-local field's value, read in London time.
	availabilityTimeLayout = "2006-01-02T15:04"
)

func (a *Admin) availabilityPage(w http.ResponseWriter, r *http.Request) {
	a.drawAvailability(w, r, http.StatusOK, views.Form{})
}

// drawAvailability shows the bar as it is and the form to put it up, as typed when f holds an error.
func (a *Admin) drawAvailability(w http.ResponseWriter, r *http.Request, status int, f views.Form) {
	bar, err := a.Store.Availability(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	now := a.now()
	if f.Values == nil {
		f.Values = url.Values{}
		if bar.ShowsAt(now) {
			f.Values.Set("text", bar.Text)
			f.Values.Set("until", bar.Until.In(views.London).Format(availabilityTimeLayout))
		}
	}
	a.pageStatus(w, r, status, "Availability bar", views.AvailabilityPage(views.AvailabilityData{Bar: bar, Now: now, Form: f,
		Min: now.In(views.London).Format(availabilityTimeLayout), Max: now.Add(maxAvailabilityAhead).In(views.London).Format(availabilityTimeLayout)}))
}

// readAvailability checks the form: the words, on one line, and when the bar ends: in two hours, at 6pm today (if
// that's still to come), at noon tomorrow, or at a time chosen, still to come and within a week. London time.
func readAvailability(r *http.Request, now time.Time) (repository.Availability, views.FieldErrors) {
	errs := views.FieldErrors{}
	text := strings.Join(strings.Fields(r.PostFormValue("text")), " ")
	switch {
	case text == "":
		errs["text"] = "Write what the bar says."
	case utf8.RuneCountInString(text) > maxAvailabilityText:
		errs["text"] = "Keep it to 90 characters."
	}
	var until *time.Time
	london := now.In(views.London)
	switch raw := strings.TrimSpace(r.PostFormValue("until")); r.PostFormValue("ends") {
	case "2h": // two hours from now, on the next 5 minutes
		t := now.Add(2 * time.Hour)
		if on := t.Truncate(5 * time.Minute); on.Before(t) {
			t = on.Add(5 * time.Minute)
		}
		until = &t
	case "6pm":
		if t := time.Date(london.Year(), london.Month(), london.Day(), 18, 0, 0, 0, views.London); t.After(now) {
			until = &t
		} else {
			errs["ends"] = "It's past 6pm: choose another end."
		}
	case "noon":
		next := london.AddDate(0, 0, 1)
		t := time.Date(next.Year(), next.Month(), next.Day(), 12, 0, 0, 0, views.London)
		until = &t
	default: // a time chosen, or a form that sends the time alone
		until = readAvailabilityEnd(raw, now, errs)
	}
	return repository.Availability{Text: text, Until: until}, errs
}

// readAvailabilityEnd reads a chosen end, in London time: still to come, and within the week. A problem goes in errs.
func readAvailabilityEnd(raw string, now time.Time, errs views.FieldErrors) *time.Time {
	var until *time.Time
	switch {
	case raw == "":
		errs["until"] = "Choose when it stops showing."
	default:
		t, err := time.ParseInLocation(availabilityTimeLayout, raw, views.London)
		switch {
		case err != nil:
			errs["until"] = "Choose a date and a time."
		case !t.After(now):
			errs["until"] = "Choose a time still to come."
		case t.Sub(now) > maxAvailabilityAhead:
			errs["until"] = "Choose a time in the next 7 days."
		default:
			until = &t
		}
	}
	return until
}

func (a *Admin) saveAvailability(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	bar, errs := readAvailability(r, a.now())
	if errs.Any() {
		a.drawAvailability(w, r, http.StatusUnprocessableEntity, views.Form{Values: r.PostForm, Errors: errs, Error: "Please fix the highlighted fields."})
		return
	}
	if err := a.Store.AdminSetAvailability(r.Context(), bar, staffID(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	when := views.AvailabilityEnd(*bar.Until, a.now())
	a.record(r, "setting.availability", "availability", "bar", "Put the availability bar up until "+when+": "+quoted(bar.Text))
	a.flash(w, "success", "The bar shows on every page until "+when+".")
	a.redirect(w, r, "/admin/availability")
}

func (a *Admin) removeAvailability(w http.ResponseWriter, r *http.Request) {
	if !readSmallForm(w, r) {
		return
	}
	bar, err := a.Store.Availability(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if bar.Text != "" || bar.Until != nil {
		if err := a.Store.AdminSetAvailability(r.Context(), repository.Availability{}, staffID(r)); err != nil {
			a.fail(w, r, err)
			return
		}
		if bar.ShowsAt(a.now()) {
			a.record(r, "setting.availability", "availability", "bar", "Took the availability bar down")
		}
	}
	a.flash(w, "success", "The bar is down.")
	a.redirect(w, r, "/admin/availability")
}
