package web

import (
	"context"
	"html"
	"net/http"

	"quickwasters-cms/repository"
)

// AvailabilitySettings reads the availability bar the office or the owner set (repository.Postgres).
type AvailabilitySettings interface {
	Availability(ctx context.Context) (repository.Availability, error)
}

// AvailabilityPart answers /parts/availability.html, the availability bar, which the website's header part
// includes on every page (nginx asks for it, as the include's subrequest; the address can't be opened from
// outside). While the bar has words and its time hasn't passed it is a line in the site's look; otherwise the
// answer is empty, so the bar goes by itself on time. nginx shows nothing either when this fails.
func (h *Handlers) AvailabilityPart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.Availability == nil {
		return
	}
	a, err := h.Availability.Availability(r.Context())
	if err != nil {
		h.Log.Error("availability bar not read", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if !a.ShowsAt(h.now()) {
		return
	}
	_, _ = w.Write([]byte(`<div class="qw-availability"><p class="qw-availability-text">` + html.EscapeString(a.Text) + "</p></div>\n"))
}
