package views

import (
	"time"

	"quickwasters-cms/repository"
)

// AvailabilityData is the availability bar's page.
type AvailabilityData struct {
	Bar      repository.Availability
	Now      time.Time
	Form     Form   // the words and the end, as typed when they hold an error
	Min, Max string // the end field's range, as datetime-local values in London time
}

// Showing reports whether the bar shows now.
func (d AvailabilityData) Showing() bool { return d.Bar.ShowsAt(d.Now) }

// Ended reports whether the last bar's time has passed.
func (d AvailabilityData) Ended() bool { return d.Bar.Until != nil && !d.Showing() }

// AvailabilityEnd says when the bar stops showing, from now, in London time: "16:00 today", "09:30 tomorrow" or
// "18:00 on Sat 2 Jan".
func AvailabilityEnd(until, now time.Time) string {
	u, n := until.In(London), now.In(London)
	sameDay := func(a, b time.Time) bool {
		ay, am, ad := a.Date()
		by, bm, bd := b.Date()
		return ay == by && am == bm && ad == bd
	}
	clock := u.Format("15:04")
	switch {
	case sameDay(u, n):
		return clock + " today"
	case sameDay(u, n.AddDate(0, 0, 1)):
		return clock + " tomorrow"
	}
	return clock + " on " + u.Format("Mon 2 Jan")
}

// EndChoice is the end chosen for the bar: as sent when the form is drawn again, a time chosen when the bar that's up
// fills the form, and two hours otherwise.
func (d AvailabilityData) EndChoice() string {
	switch {
	case d.Form.Value("ends") != "":
		return d.Form.Value("ends")
	case d.Form.Value("until") != "":
		return "other"
	}
	return "2h"
}

// SixOffered reports whether Until 6pm today is still to come in London.
func (d AvailabilityData) SixOffered() bool { return d.Now.In(London).Hour() < 18 }
