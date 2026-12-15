package blogimport

import (
	"strings"
	"testing"
)

func TestDashes(t *testing.T) {
	for in, want := range map[string]string{
		"Hassle-free booking—get rid of it today!": "Hassle-free booking - get rid of it today!",
		"awkward to dispose of — especially here":  "awkward to dispose of - especially here",
		"No dash - nothing to do":                  "No dash - nothing to do",
	} {
		if got, _ := Dashes(in); got != want {
			t.Errorf("Dashes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewriteWritesHyphens(t *testing.T) {
	in := `<p>Fast — and clean.</p><p><img src="/wp-content/uploads/a.jpg" alt="Before—after"> <a href="/a/" title="Ours — the best">see</a></p>`
	out, ch, err := Rewrite(in, "https://www.quickwasters.co.uk/a-post/", Addresses{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Fast - and clean.", `alt="Before - after"`, `title="Ours - the best"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if strings.Contains(out, LongDash) || ch.Dashes != 3 {
		t.Errorf("Dashes = %d, want 3 (text, alt and title), and none left: %s", ch.Dashes, out)
	}
}
