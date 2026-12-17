package repository

import (
	"slices"
	"strings"
	"testing"
)

func TestSearchPatterns(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"Recycling", []string{"%recycling%"}},
		{"garden  WASTE garden", []string{"%garden%", "%waste%"}},
		{`50% off_cut a\b`, []string{`%50\%%`, `%off\_cut%`, `%a\\b%`}},
		{"a b c d e f g h i j", []string{"%a%", "%b%", "%c%", "%d%", "%e%", "%f%", "%g%", "%h%"}},
	} {
		if got := SearchPatterns(c.in); !slices.Equal(got, c.want) {
			t.Errorf("SearchPatterns(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	long := strings.Repeat("x", SearchQueryMax+50)
	if got := SearchPatterns(long); len(got) != 1 || len(got[0]) != SearchQueryMax+2 {
		t.Errorf("a long search isn't cut to %d characters", SearchQueryMax)
	}
}
