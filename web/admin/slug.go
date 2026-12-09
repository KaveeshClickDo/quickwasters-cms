package admin

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	slugRE    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	nonSlugRE = regexp.MustCompile(`[^a-z0-9]+`)
)

// slugify turns a title into a URL slug: "Sofa & Bed – 2 Items!" → "sofa-bed-2-items".
// Accents are folded ("Café" → "cafe").
func slugify(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue // combining accent
		}
		b.WriteRune(r)
	}
	out := strings.Trim(nonSlugRE.ReplaceAllString(b.String(), "-"), "-")
	if len(out) > 120 {
		out = strings.TrimRight(out[:120], "-")
	}
	return out
}

func validSlug(s string) bool { return slugRE.MatchString(s) }
