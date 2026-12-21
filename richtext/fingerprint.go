package richtext

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// inline are the tags inside a line of text: one can start or end inside a
// word, so they don't separate words.
var inline = map[string]bool{
	"a": true, "b": true, "strong": true, "i": true, "em": true, "u": true, "s": true, "strike": true, "del": true,
	"ins": true, "mark": true, "small": true, "sub": true, "sup": true, "span": true, "code": true,
}

// Fingerprint is what a reader gets from a post's HTML: its words, with the
// spaces between them evened out, and in order among them, each picture's
// address and alt text, each link's address and each video's. Two versions
// with the same fingerprint differ only in how they're marked up, as when the
// editor rewrites a post moved from WordPress, so the post hasn't changed for
// its readers or for search engines.
func Fingerprint(s string) string {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, more := z.TagName()
			tag := string(name)
			attrs := map[string]string{}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				attrs[string(k)] = string(v)
			}
			switch {
			case tt == html.EndTagToken:
				if !inline[tag] {
					b.WriteByte(' ')
				}
			case tag == "img":
				b.WriteString(" [picture " + strconv.Quote(attrs["src"]) + " " + strconv.Quote(attrs["alt"]) + "] ")
			case tag == "a":
				b.WriteString("[link " + strconv.Quote(attrs["href"]) + "]")
			case tag == "iframe":
				b.WriteString(" [video " + strconv.Quote(attrs["src"]) + "] ")
			case !inline[tag]:
				b.WriteByte(' ')
			}
		}
	}
}
