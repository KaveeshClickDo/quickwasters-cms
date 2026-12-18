// Package richtext sanitises the Quill HTML stored in the database (blog
// posts) when it is saved and again when it is printed.
//
// Kept: headings, paragraphs, lists, emphasis, links, images, tables, block
// quotes, code, Quill's ql-* classes, WordPress's image placement classes (the
// posts moved from WordPress use them), YouTube/Vimeo embeds and text colours
// from the editor's palette. Removed: scripts, event handlers, every other
// inline style (including black and white text, which is what pasting from
// Google Docs leaves behind), javascript: URLs, forms and any other iframe.
// Links are left as authored (no nofollow on internal links): their rel may
// hold the link types nofollow, sponsored and ugc, and noopener and
// noreferrer; their target only a new tab.
package richtext

import (
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/microcosm-cc/bluemonday"
)

var (
	once   sync.Once
	policy *bluemonday.Policy
)

func build() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowStandardURLs()
	p.RequireNoFollowOnLinks(false) // AllowStandardURLs turns it on; internal links must stay followed
	p.AllowURLSchemes("http", "https", "mailto", "tel")
	p.AllowElements("h1", "h2", "h3", "h4", "h5", "h6", "p", "br", "hr", "div", "span",
		"strong", "b", "em", "i", "u", "s", "strike", "del", "ins", "mark", "small", "sub", "sup",
		"blockquote", "pre", "code", "ul", "ol", "li", "dl", "dt", "dd",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption", "figure", "figcaption")
	p.AllowAttrs("href", "title").OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("rel").Matching(regexp.MustCompile(`^\s*` + relWord + `(\s+` + relWord + `)*\s*$`)).OnElements("a")
	p.AllowAttrs("src", "alt", "title").OnElements("img")
	// Quill embeds pasted images as data: URIs (67 of 109 blogs today).
	// Only base64 PNG, JPEG, GIF and WebP images pass, checked by bluemonday.
	p.AllowDataURIImages()
	p.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^[0-9]{1,4}(%|px)?$`)).OnElements("img", "iframe")
	p.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[0-9]{1,2}$`)).OnElements("td", "th")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^` + className + `( ` + className + `)*$`)).Globally()
	p.AllowAttrs("data-list").Matching(regexp.MustCompile(`^(bullet|ordered|checked|unchecked)$`)).OnElements("li")
	p.AllowAttrs("spellcheck").Matching(regexp.MustCompile(`^(true|false)$`)).OnElements("pre")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^https://(www\.youtube(-nocookie)?\.com/embed/|player\.vimeo\.com/video/)[A-Za-z0-9_?=&.-]+$`)).OnElements("iframe")
	p.AllowAttrs("allowfullscreen", "frameborder", "allow", "title").OnElements("iframe")
	// Text colour, only as picked from the editor's palette (stored as hex
	// or, once a browser has serialised it, as rgb()).
	p.AllowStyles("color").Matching(paletteColour).Globally()
	return p
}

// relWord is one word a link's rel may hold: the link types the editor's link
// box offers (nofollow, sponsored, ugc) and the two that come with links
// opening in a new tab. A rel with any other word is removed whole.
const relWord = `(nofollow|sponsored|ugc|noopener|noreferrer)`

// className is one class the stored HTML may carry: Quill's, or one of those
// WordPress places images and captions with (left, right, centred, captioned).
// A class list with any other class is removed whole.
const className = `(ql-[a-z0-9-]+|align(left|right|center|none)|wp-caption|wp-caption-text)`

// Palette is Quill 1.3.7's colour picker (the admin's text colour button),
// without black and white: those come from pasted text, and the site's own
// text colour is the right one for them.
var Palette = []string{
	"#e60000", "#ff9900", "#ffff00", "#008a00", "#0066cc", "#9933ff",
	"#facccc", "#ffebcc", "#ffffcc", "#cce8cc", "#cce0f5", "#ebd6ff", "#bbbbbb",
	"#f06666", "#ffc266", "#ffff66", "#66b966", "#66a3e0", "#c285ff", "#888888",
	"#a10000", "#b26b00", "#b2b200", "#006100", "#0047b2", "#6b24b2", "#444444",
	"#5c0000", "#663d00", "#666600", "#003700", "#002966", "#3d1466",
}

var paletteColour = func() *regexp.Regexp {
	alts := make([]string, 0, 2*len(Palette))
	for _, hex := range Palette {
		n, _ := strconv.ParseUint(hex[1:], 16, 32)
		alts = append(alts, hex,
			fmt.Sprintf(`rgb\(\s*%d\s*,\s*%d\s*,\s*%d\s*\)`, n>>16, n>>8&0xff, n&0xff))
	}
	return regexp.MustCompile(`(?i)^(` + strings.Join(alts, "|") + `)$`)
}()

// Sanitize returns stored HTML that is safe to print.
func Sanitize(html string) template.HTML {
	once.Do(func() { policy = build() })
	return template.HTML(policy.Sanitize(html)) // #nosec: sanitised by the policy above
}
