package blogimport

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Brand is how the business spells its name. The WordPress site wrote
// "Quickwasters" in many titles, descriptions and posts; the website's pages
// spell it "Quick Wasters" (its clean-up has the same rule), and so does the
// import.
const (
	Brand    = "Quick Wasters"
	oldBrand = "Quickwasters"
)

// SpellBrand spells the brand "Quick Wasters" in s, and returns how many it
// changed. Addresses, handles and file names that contain the old spelling
// keep it: "@Quickwasters_uk", "/pages/Quickwasters/", "%20Quickwasters",
// "Quickwasters.co.uk". A title that now names the brand twice, as "… By Quick
// Wasters - Quick Wasters", loses the ending.
func SpellBrand(s string) (string, int) {
	var b strings.Builder
	n := 0
	rest := s
	for {
		i := strings.Index(rest, oldBrand)
		if i < 0 {
			break
		}
		j := i + len(oldBrand)
		before, after := byte(' '), byte(' ')
		if i > 0 {
			before = rest[i-1]
		}
		if j < len(rest) {
			after = rest[j]
		}
		if wordByte(before) || strings.IndexByte("/@.%", before) >= 0 || wordByte(after) || after == '/' || strings.HasPrefix(rest[j:], ".co") {
			b.WriteString(rest[:j])
		} else {
			b.WriteString(rest[:i] + Brand)
			n++
		}
		rest = rest[j:]
	}
	b.WriteString(rest)
	out := b.String()
	if n > 0 && strings.Count(out, Brand) > 1 {
		for _, end := range []string{" - " + Brand, " | " + Brand, " ~ " + Brand} {
			if strings.HasSuffix(out, end) {
				out = strings.TrimSuffix(out, end)
				break
			}
		}
	}
	return out, n
}

func wordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// spellBrandIn spells the brand in an HTML tree's text, outside scripts and
// styles, and in the alt and title attributes people read, and returns how
// many it changed.
func spellBrandIn(n *html.Node) int { return fixText(n, SpellBrand) }

// fixText runs fix over an HTML tree's text, outside scripts and styles, and
// over the alt and title attributes people read, and returns how many changes
// it made.
func fixText(n *html.Node, fix func(string) (string, int)) int {
	count := 0
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				var k int
				c.Data, k = fix(c.Data)
				count += k
			case html.ElementNode:
				if c.DataAtom == atom.Script || c.DataAtom == atom.Style {
					continue
				}
				for i, a := range c.Attr {
					if a.Namespace == "" && (a.Key == "alt" || a.Key == "title") {
						var k int
						c.Attr[i].Val, k = fix(a.Val)
						count += k
					}
				}
				walk(c)
			}
		}
	}
	walk(n)
	return count
}
