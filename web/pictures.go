package web

import (
	"html/template"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// PostPictures gives the pictures in a post's cleaned HTML what the page needs
// and the stored HTML doesn't keep: lazy loading, except for the first picture
// of a post without a cover (it may be the largest thing on the screen),
// decoding off the main thread, and, for pictures uploaded to the CMS, their
// WebP sizes with the width they're shown at. Everything else is printed as
// it came.
func (v ImageVariants) PostPictures(content template.HTML, hasCover bool) template.HTML {
	if !strings.Contains(string(content), "<img") {
		return content
	}
	z := html.NewTokenizer(strings.NewReader(string(content)))
	var b strings.Builder
	b.Grow(len(content) + 256)
	eager := !hasCover
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break // the end: the HTML is already cleaned, so no other error
		}
		raw := string(z.Raw())
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			b.WriteString(raw)
			continue
		}
		tok := z.Token()
		if tok.Data != "img" {
			b.WriteString(raw)
			continue
		}
		has := map[string]bool{}
		var src, class string
		width := 0
		for _, a := range tok.Attr {
			has[a.Key] = true
			switch a.Key {
			case "src":
				src = a.Val
			case "class":
				class = a.Val
			case "width":
				width, _ = strconv.Atoi(strings.TrimSuffix(a.Val, "px"))
			}
		}
		if !has["loading"] {
			if eager {
				eager = false
			} else {
				tok.Attr = append(tok.Attr, html.Attribute{Key: "loading", Val: "lazy"})
			}
		}
		if !has["decoding"] {
			tok.Attr = append(tok.Attr, html.Attribute{Key: "decoding", Val: "async"})
		}
		if set := v.Srcset(src); set != "" && !has["srcset"] {
			tok.Attr = append(tok.Attr, html.Attribute{Key: "srcset", Val: set}, html.Attribute{Key: "sizes", Val: pictureSizes(width, class)})
		}
		b.WriteString(tok.String())
	}
	return template.HTML(b.String()) // #nosec: the cleaned HTML, with attributes added as escaped values
}

// pictureSizes is a post picture's sizes: the whole column on phones, and on
// wider screens the width it's set to, at most the column's 800 pixels, or
// about a third of it when the picture sits beside the text.
func pictureSizes(width int, class string) string {
	shown := 800
	if width > 0 && width < shown {
		shown = width
	}
	for _, c := range strings.Fields(class) {
		if (c == "alignleft" || c == "alignright") && shown > 300 {
			shown = 300
		}
	}
	return "(max-width: 999px) 92vw, " + strconv.Itoa(shown) + "px"
}
