package services

import (
	"strings"
	"testing"
)

func TestNameBase(t *testing.T) {
	for in, want := range map[string]string{
		"An old sofa, on the van":             "an-old-sofa-on-the-van",
		"  Café crème -- 2 sofas! ":           "cafe-creme-2-sofas",
		"":                                    "picture",
		"!!! ???":                             "picture",
		"Ünïcödé":                             "unicode",
		strings.Repeat("rubbish removal ", 8): "rubbish-removal-rubbish-removal-rubbish-removal-rubbish",
	} {
		if got := NameBase(in); got != want {
			t.Errorf("NameBase(%q) = %q, want %q", in, got, want)
		}
		if got := NameBase(in); len(got) > 60 {
			t.Errorf("NameBase(%q) is %d characters", in, len(got))
		}
	}
}
