package blogimport

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"quickwasters-cms/richtext"
)

// siteHost is the live site, with or without www. Its addresses in the posts
// become root-relative paths, so they work on any host and never over http.
var siteHost = regexp.MustCompile(`(?i)^(www\.)?quickwasters\.co\.uk$`)

// QuoteBox starts the box 20 posts carried at their end from May 2026, with a
// price and a review count. The import drops it: the blog pages show one quote
// box under every post instead.
const QuoteBox = "Need rubbish removed in London?"

// placementClass is a class WordPress places images and captions with. The
// import keeps only these; the HTML clean-up removes a class list with any
// other class in it.
var placementClass = regexp.MustCompile(`^(align(left|right|center|none)|wp-caption|wp-caption-text)$`)

// Changes counts what Rewrite did to a post.
type Changes struct {
	QuoteBoxes int // quote boxes removed
	Scripts    int // scripts removed (WordPress schema pasted into the text)
	Images     int // image addresses made root-relative
	Redirected int // links changed to the address their old one redirects to
	Removed    int // links to an address that is gone, removed with their text kept
	Relative   int // other links to the site made root-relative
	Brand      int // the brand spelled "Quick Wasters" (SpellBrand), in the text, titles and SEO fields
	Dashes     int // long dashes written as " - " (Dashes), in the text, titles and SEO fields
	NotInMap   []string
}

// Add adds o's counts to c.
func (c *Changes) Add(o Changes) {
	c.QuoteBoxes += o.QuoteBoxes
	c.Scripts += o.Scripts
	c.Images += o.Images
	c.Redirected += o.Redirected
	c.Removed += o.Removed
	c.Relative += o.Relative
	c.Brand += o.Brand
	c.Dashes += o.Dashes
	c.NotInMap = append(c.NotInMap, o.NotInMap...)
}

// Rewrite changes a post's text for the new site and cleans it as the
// editor's save does (richtext). pageURL is the post's live address, which
// relative links are read from. It returns an error if the visible text
// changed beyond the quote box, the brand's spelling and the long dashes:
// everything else it
// does keeps the words.
func Rewrite(content, pageURL string, m Addresses) (string, Changes, error) {
	var ch Changes
	base, err := url.Parse(pageURL)
	if err != nil {
		return "", ch, fmt.Errorf("the post's address: %w", err)
	}
	root, err := parse(content)
	if err != nil {
		return "", ch, err
	}
	ch.QuoteBoxes = dropQuoteBoxes(root)
	ch.Brand = spellBrandIn(root)
	ch.Dashes = dashesIn(root)
	want := text(root) // the text the post should still have (text skips scripts)

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type != html.ElementNode {
				c = next
				continue
			}
			switch c.DataAtom {
			case atom.Script:
				n.RemoveChild(c)
				ch.Scripts++
				c = next
				continue
			case atom.Img:
				if p, ok := sitePath(attr(c, "src"), base); ok {
					setAttr(c, "src", p)
					ch.Images++
				}
			case atom.A:
				if link(c, base, m, &ch) {
					// Keep the link's contents in its place, and go on from
					// the first of them, so they are walked too.
					first := c.FirstChild
					for g := c.FirstChild; g != nil; {
						gn := g.NextSibling
						c.RemoveChild(g)
						n.InsertBefore(g, c)
						g = gn
					}
					n.RemoveChild(c)
					if first != nil {
						next = first
					}
					c = next
					continue
				}
			}
			keepPlacementClasses(c)
			walk(c)
			c = next
		}
	}
	walk(root)

	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return "", ch, err
		}
	}
	out := string(richtext.Sanitize(b.String()))

	// The check: the cleaned text says what the post said, less the quote box.
	got, err := parse(out)
	if err != nil {
		return "", ch, err
	}
	if g := text(got); g != want {
		return "", ch, fmt.Errorf("the text changed: %q became %q", clip(want, g), clip(g, want))
	}
	return out, ch, nil
}

// parse reads an HTML fragment into a body element.
func parse(s string) (*html.Node, error) {
	root := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(s), root)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	return root, nil
}

// dropQuoteBoxes removes the quote boxes under n and counts them.
func dropQuoteBoxes(n *html.Node) int {
	count := 0
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && c.DataAtom == atom.Aside && strings.HasPrefix(text(c), QuoteBox) {
			n.RemoveChild(c)
			count++
		} else {
			count += dropQuoteBoxes(c)
		}
		c = next
	}
	return count
}

// link changes one link and reports whether to remove it, keeping its text.
// Links are followed by the address map; addresses it doesn't list stay as
// they are, root-relative, and are reported.
func link(a *html.Node, base *url.URL, m Addresses, ch *Changes) (unwrap bool) {
	href := attr(a, "href")
	if href == "" || strings.HasPrefix(href, "#") {
		return false
	}
	u, err := base.Parse(strings.TrimSpace(href))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !siteHost.MatchString(u.Hostname()) {
		return false
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	key := path
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	frag := ""
	if u.Fragment != "" {
		frag = "#" + u.EscapedFragment()
	}
	addr, ok := m.Lookup(key)
	switch {
	case !ok:
		if !strings.HasPrefix(path, "/wp-content/") {
			ch.NotInMap = append(ch.NotInMap, key)
		}
		setAttr(a, "href", key+frag)
		ch.Relative++
	case addr.Action == "404" || addr.Action == "410":
		ch.Removed++
		return true
	case addr.New != key:
		setAttr(a, "href", addr.New+frag)
		ch.Redirected++
	default:
		setAttr(a, "href", key+frag)
		ch.Relative++
	}
	return false
}

// sitePath returns a live-site address as a root-relative path.
func sitePath(s string, base *url.URL) (string, bool) {
	if s == "" {
		return "", false
	}
	u, err := base.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !siteHost.MatchString(u.Hostname()) {
		return "", false
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p, true
}

func keepPlacementClasses(n *html.Node) {
	for i, a := range n.Attr {
		if a.Key != "class" {
			continue
		}
		var keep []string
		for _, c := range strings.Fields(a.Val) {
			if placementClass.MatchString(c) {
				keep = append(keep, c)
			}
		}
		if len(keep) == 0 {
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
		} else {
			n.Attr[i].Val = strings.Join(keep, " ")
		}
		return
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

// text is a node's visible text, with runs of white space as one space.
// Block elements and line breaks separate words; inline ones (a link, bold
// text) don't, so removing a link leaves the text as it was.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style):
			return
		}
		block := n.Type == html.ElementNode && !inline[n.DataAtom]
		if block {
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			b.WriteByte(' ')
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// inline are the elements that don't separate words.
var inline = map[atom.Atom]bool{
	atom.A: true, atom.Abbr: true, atom.B: true, atom.Cite: true, atom.Code: true, atom.Del: true, atom.Em: true,
	atom.I: true, atom.Ins: true, atom.Mark: true, atom.Q: true, atom.S: true, atom.Small: true, atom.Span: true,
	atom.Strike: true, atom.Strong: true, atom.Sub: true, atom.Sup: true, atom.U: true, atom.Font: true,
}

// clip shows where two texts part, for the error message.
func clip(s, other string) string {
	i := 0
	for i < len(s) && i < len(other) && s[i] == other[i] {
		i++
	}
	from := max(0, i-40)
	return "…" + s[from:min(len(s), i+60)] + "…"
}
