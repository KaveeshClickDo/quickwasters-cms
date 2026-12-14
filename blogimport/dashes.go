package blogimport

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// LongDash is the "—" the site's text doesn't use. The website's clean-up
// writes a spaced hyphen for it in the old pages, and the import does the same
// in the posts.
const LongDash = "—"

var longDash = regexp.MustCompile(`\s*—\s*`)

// Dashes writes " - " for each long dash in s, and returns how many it changed.
func Dashes(s string) (string, int) {
	n := strings.Count(s, LongDash)
	if n == 0 {
		return s, 0
	}
	return longDash.ReplaceAllString(s, " - "), n
}

// dashesIn writes " - " for the long dashes in an HTML tree's text and in the
// alt and title attributes, and returns how many it changed.
func dashesIn(n *html.Node) int { return fixText(n, Dashes) }
