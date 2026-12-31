package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/repository"
)

type fakeBar struct {
	bar repository.Availability
	err error
}

func (f fakeBar) Availability(context.Context) (repository.Availability, error) { return f.bar, f.err }

// The availability bar's part: the line, its words escaped, until its end; then nothing, as with no bar or no
// setting; and a fault answered as one, so nginx shows nothing in its place.
func TestAvailabilityPart(t *testing.T) {
	now := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Hour), now.Add(-time.Minute)
	for _, c := range []struct {
		what   string
		bar    AvailabilitySettings
		status int
		body   string
	}{
		{"showing", fakeBar{bar: repository.Availability{Text: "Next slot: today 2pm to 4pm <b>&</b>", Until: &later}}, 200,
			`<div class="qw-availability"><p class="qw-availability-text">Next slot: today 2pm to 4pm &lt;b&gt;&amp;&lt;/b&gt;</p></div>` + "\n"},
		{"ended", fakeBar{bar: repository.Availability{Text: "Next slot: today 2pm to 4pm", Until: &earlier}}, 200, ""},
		{"none", fakeBar{}, 200, ""},
		{"no setting", nil, 200, ""},
		{"a fault", fakeBar{err: errors.New("down")}, 500, ""},
	} {
		h := &Handlers{Availability: c.bar, Now: func() time.Time { return now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		w := httptest.NewRecorder()
		h.AvailabilityPart(w, httptest.NewRequest("GET", "/parts/availability.html", nil))
		if w.Code != c.status || w.Body.String() != c.body {
			t.Errorf("%s: %d %q", c.what, w.Code, w.Body.String())
		}
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", c.what, w.Header())
		}
	}
}
