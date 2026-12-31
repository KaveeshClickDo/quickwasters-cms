//go:build pg

package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/web/admin/views"
)

// The office and the owner put the availability bar up with an end within a week, see it, take it down, and each
// change goes in the change log; the page says when the last bar ended; a writer may not change it.
func TestAvailabilityPage(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, views.London)
	e.adm.Now = func() time.Time { return now }
	e.exec("update settings set availability_text = '', availability_until = null")
	logged := func(summary string) bool {
		var n int
		if err := e.tx.QueryRow(ctx, "select count(*) from audit_log where action = 'setting.availability' and summary = $1", summary).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	form := func(text, until string) url.Values { return url.Values{"text": {text}, "until": {until}} }

	expect(t, "the page", e.get("/admin/availability"), 200, "<h1", "Availability bar", "No bar is up.", "Put it up",
		`name="until" required min="2030-01-02T10:00" max="2030-01-09T10:00"`)
	for _, c := range []struct {
		what  string
		v     url.Values
		words []string
	}{
		{"nothing", form(" ", ""), []string{"Write what the bar says.", "Choose when it stops showing."}},
		{"too long", form(strings.Repeat("a", 91), "2030-01-02T16:00"), []string{"Keep it to 90 characters."}},
		{"not a time", form("Next slot: today", "tomorrow"), []string{"Choose a date and a time."}},
		{"gone already", form("Next slot: today", "2030-01-02T10:00"), []string{"Choose a time still to come."}},
		{"too far", form("Next slot: today", "2030-01-09T10:01"), []string{"Choose a time in the next 7 days."}},
	} {
		expect(t, c.what, e.do("POST", "/admin/availability", c.v), 422, c.words...)
	}
	if bar, err := e.store.Availability(ctx); err != nil || bar.Text != "" || bar.Until != nil {
		t.Fatalf("kept after a refusal: %+v %v", bar, err)
	}

	// The office puts it up; the words are put on one line.
	e.admin.Role = auth.RoleOffice
	w := e.do("POST", "/admin/availability", form("  Next slot:\n today 2pm   to 4pm ", "2030-01-02T16:00"))
	expect(t, "put up", w, 204)
	if f := flashOf(t, w); f.Message != "The bar shows on every page until 16:00 today." {
		t.Errorf("flash %+v", f)
	}
	bar, err := e.store.Availability(ctx)
	if err != nil || bar.Text != "Next slot: today 2pm to 4pm" || bar.Until == nil || !bar.Until.Equal(time.Date(2030, 1, 2, 16, 0, 0, 0, views.London)) {
		t.Fatalf("kept %+v %v", bar, err)
	}
	if !logged("Put the availability bar up until 16:00 today: \u201cNext slot: today 2pm to 4pm\u201d") {
		t.Error("not in the change log")
	}
	expect(t, "showing", e.get("/admin/availability"), 200, "Next slot: today 2pm to 4pm", "Showing until 16:00 today.", "Take it down now",
		"Change it", `value="2030-01-02T16:00"`)

	// After its end, the page says when it ended.
	now = time.Date(2030, 1, 2, 16, 1, 0, 0, views.London)
	expect(t, "ended", e.get("/admin/availability"), 200, "No bar: the last one ended at 2 Jan 2030, 16:00.", "Put it up")

	// Taken down before its end.
	now = time.Date(2030, 1, 2, 12, 0, 0, 0, views.London)
	w = e.do("POST", "/admin/availability/remove", url.Values{})
	expect(t, "taken down", w, 204)
	if f := flashOf(t, w); f.Message != "The bar is down." {
		t.Errorf("flash %+v", f)
	}
	if bar, err := e.store.Availability(ctx); err != nil || bar.Text != "" || bar.Until != nil {
		t.Errorf("still up: %+v %v", bar, err)
	}
	if !logged("Took the availability bar down") {
		t.Error("taking it down isn't in the change log")
	}

	e.admin.Role = auth.RoleWriter
	expect(t, "a writer", e.do("POST", "/admin/availability", form("Next slot: today", "2030-01-02T16:00")), 403)
}
