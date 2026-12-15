package blogimport

import (
	"strings"
	"testing"
)

// The same rule as the website's clean-up: the name in words is spelled
// "Quick Wasters"; addresses, handles and file names keep the old spelling.
func TestSpellBrand(t *testing.T) {
	for in, want := range map[string]string{
		"House Clearance London - Quickwasters":                          "House Clearance London - Quick Wasters",
		"Expert Rubbish Removal in Harrow HA1 by Quickwasters. We Offer": "Expert Rubbish Removal in Harrow HA1 by Quick Wasters. We Offer",
		"Collection Services in London By Quick Wasters - Quickwasters":  "Collection Services in London By Quick Wasters",
		"Quickwasters":     "Quick Wasters",
		"@Quickwasters_uk": "@Quickwasters_uk",
		"https://www.facebook.com/pages/Quickwasters/293": "https://www.facebook.com/pages/Quickwasters/293",
		"London%20-%20Quickwasters":                       "London%20-%20Quickwasters",
		"Quickwasters.co.uk":                              "Quickwasters.co.uk",
		"Quick Wasters":                                   "Quick Wasters",
	} {
		if got, _ := SpellBrand(in); got != want {
			t.Errorf("SpellBrand(%q) = %q, want %q", in, got, want)
		}
	}
}

// In a post: its text and the alt and title people read, not its links.
func TestRewriteSpellsTheBrand(t *testing.T) {
	in := `<p>Call Quickwasters today.</p><p><img src="/wp-content/uploads/a.jpg" alt="Quickwasters van"> <a href="https://www.facebook.com/pages/Quickwasters/293" title="Quickwasters on Facebook">our page</a></p>`
	out, ch, err := Rewrite(in, "https://www.quickwasters.co.uk/a-post/", Addresses{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Call Quick Wasters today.", `alt="Quick Wasters van"`, `href="https://www.facebook.com/pages/Quickwasters/293"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if ch.Brand != 3 {
		t.Errorf("Brand = %d, want 3 (text, alt and title)", ch.Brand)
	}
}
