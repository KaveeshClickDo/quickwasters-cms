package services

import (
	"strings"

	"golang.org/x/net/html"
)

// PlainText is an email's HTML as text, for an enquiry's history: its words,
// without what isn't read (its head and styles), with a line for each line
// and block, and a blank line between paragraphs, headings, lists and the
// emails' fields (label and value), as the email shows them.
func PlainText(src string) string {
	z := html.NewTokenizer(strings.NewReader(src))
	var t text
	hidden := 0
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.TrimSpace(string(t.b))
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			switch n := string(name); n {
			case "head", "style", "script", "title":
				if tt == html.StartTagToken {
					hidden++
				}
			case "br":
				t.lines(1, true)
			case "p", "h1", "h2", "h3", "h4", "ul", "ol", "table":
				t.lines(2, false)
			case "div", "li", "tr":
				lines := 1
				for more {
					var k, v []byte
					k, v, more = z.TagAttr()
					if string(k) == "class" && strings.Contains(" "+string(v)+" ", " field ") {
						lines = 2 // one of the emails' fields: a label and its value
					}
				}
				t.lines(lines, false)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch n := string(name); n {
			case "head", "style", "script", "title":
				if hidden > 0 {
					hidden--
				}
			case "p", "h1", "h2", "h3", "h4", "ul", "ol", "table":
				t.lines(2, false)
			case "div", "li", "tr":
				t.lines(1, false)
			}
		case html.TextToken:
			if hidden == 0 {
				t.words(string(z.Text()))
			}
		}
	}
}

// text is PlainText's output as it's written.
type text struct{ b []byte }

// words adds a piece of text, its runs of spaces as one space, as a browser
// shows them.
func (t *text) words(s string) {
	ws := strings.Fields(s)
	if s != "" && isSpace(s[0]) && len(t.b) > 0 && !isSpace(t.b[len(t.b)-1]) {
		t.b = append(t.b, ' ')
	}
	t.b = append(t.b, strings.Join(ws, " ")...)
	if len(ws) > 0 && isSpace(s[len(s)-1]) {
		t.b = append(t.b, ' ')
	}
}

// lines ends the text with n line breaks, counting those it ends with
// already (a forced one, a <br>, always adds one). None go at the start.
func (t *text) lines(n int, force bool) {
	for len(t.b) > 0 && (t.b[len(t.b)-1] == ' ' || t.b[len(t.b)-1] == '\t') {
		t.b = t.b[:len(t.b)-1]
	}
	if len(t.b) == 0 {
		return
	}
	have := 0
	for i := len(t.b) - 1; i >= 0 && t.b[i] == '\n'; i-- {
		have++
	}
	if force {
		t.b = append(t.b, '\n')
		return
	}
	for ; have < n; have++ {
		t.b = append(t.b, '\n')
	}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
