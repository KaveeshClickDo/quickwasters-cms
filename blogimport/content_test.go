package blogimport

import (
	"slices"
	"strings"
	"testing"
)

var testMap = Addresses{
	"/old/":                          {Action: "301", New: "/new/"},
	"/gone/":                         {Action: "404"},
	"/feed-gone/":                    {Action: "410"},
	"/stay/":                         {Action: "keep", New: "/stay/"},
	"/":                              {Action: "keep", New: "/"},
	"/how-to/www.quickwasters.co.uk": {Action: "fix", New: "/"},
	"/?page_id=159":                  {Action: "301", New: "/man-and-van-rubbish-removal/"},
}

func TestRewrite(t *testing.T) {
	const page = "https://www.quickwasters.co.uk/how-to/"
	for _, tc := range []struct {
		name, in      string
		want, notWant []string
		check         func(Changes) bool
	}{
		{"image made root-relative, placement kept, other classes dropped",
			`<p><img loading="lazy" class="wp-image-321 alignright size-full" src="http://www.quickwasters.co.uk/wp-content/uploads/a.jpg" alt="A bin" width="300" height="200"></p>`,
			[]string{`class="alignright"`, `src="/wp-content/uploads/a.jpg"`, `alt="A bin"`, `width="300"`},
			[]string{"http", "wp-image", "size-full", "loading"},
			func(c Changes) bool { return c.Images == 1 }},
		{"caption kept",
			`<figure class="wp-caption aligncenter" style="width: 310px"><img src="https://www.quickwasters.co.uk/b.jpg" alt="B"><figcaption class="wp-caption-text">A caption</figcaption></figure>`,
			[]string{`<figure class="wp-caption aligncenter">`, `<figcaption class="wp-caption-text">A caption</figcaption>`},
			[]string{"style"}, nil},
		{"image on another site left alone",
			`<p><img src="https://example.org/c.jpg" alt="C"></p>`, []string{`src="https://example.org/c.jpg"`}, nil,
			func(c Changes) bool { return c.Images == 0 }},
		{"quote box removed, wherever it is",
			`<p>Before.</p><aside style="border-left:4px solid #8bc34a"><p style="font-weight:700">Need rubbish removed in London?</p><p>From £60.</p><p><a href="https://www.quickwasters.co.uk/">Get a free quote</a></p></aside><div><aside><p>Need rubbish removed in London?</p></aside></div><p>After.</p>`,
			[]string{"<p>Before.</p>", "<p>After.</p>"}, []string{"Need rubbish", "£60", "quote"},
			func(c Changes) bool { return c.QuoteBoxes == 2 && c.Relative == 0 }},
		{"another aside keeps its text",
			`<aside><p>A tip worth keeping.</p></aside>`, []string{"<p>A tip worth keeping.</p>"}, []string{"aside"}, nil},
		{"pasted schema removed",
			`<p>Text.</p><script type="application/ld+json">{"@type":"FAQPage"}</script>`, []string{"<p>Text.</p>"}, []string{"script", "FAQPage"},
			func(c Changes) bool { return c.Scripts == 1 }},
		{"link to a redirected address goes to the new one, keeping its fragment",
			`<p><a href="https://www.quickwasters.co.uk/old/#prices" target="_blank" rel="noopener">old</a></p>`,
			[]string{`href="/new/#prices"`, `target="_blank"`, `rel="noopener"`}, []string{"quickwasters.co.uk"},
			func(c Changes) bool { return c.Redirected == 1 }},
		{"link to a gone address removed, its words kept",
			`<p>See <a href="http://quickwasters.co.uk/gone/"><strong>this</strong> page</a> and <a href="/feed-gone/">that</a>.</p>`,
			[]string{"<p>See <strong>this</strong> page and that.</p>"}, []string{"href"},
			func(c Changes) bool { return c.Removed == 2 }},
		{"a link inside a removed link is still followed",
			`<p><a href="/gone/">a <a href="/old/">b</a></a></p>`, []string{`href="/new/"`}, []string{"/gone/"}, nil},
		{"capital letters and a missing slash follow the map's rules",
			`<p><a href="https://www.quickwasters.co.uk/Stay">x</a></p>`, []string{`href="/stay/"`}, nil, nil},
		{"a relative link is read from the post's address",
			`<p><a href="www.quickwasters.co.uk">home</a></p>`, []string{`href="/"`}, nil,
			func(c Changes) bool { return c.Redirected == 1 }},
		{"a query address is looked up whole",
			`<p><a href="https://www.quickwasters.co.uk/?page_id=159">van</a></p>`, []string{`href="/man-and-van-rubbish-removal/"`}, nil, nil},
		{"kept address made root-relative",
			`<p><a href="https://www.quickwasters.co.uk/stay/">x</a></p>`, []string{`href="/stay/"`}, nil,
			func(c Changes) bool { return c.Relative == 1 && c.Redirected == 0 }},
		{"file links kept, unlisted addresses kept and reported",
			`<p><a href="https://www.quickwasters.co.uk/wp-content/uploads/d.jpg">d</a> <a href="https://www.quickwasters.co.uk/somewhere/">s</a></p>`,
			[]string{`href="/wp-content/uploads/d.jpg"`, `href="/somewhere/"`}, nil,
			func(c Changes) bool { return slices.Equal(c.NotInMap, []string{"/somewhere/"}) }},
		{"other sites, mail, phone and fragments left alone",
			`<p><a href="https://example.org/x" rel="nofollow">e</a> <a href="mailto:a@example.org">m</a> <a href="tel:+440000000000">t</a> <a href="#top">f</a></p>`,
			[]string{`href="https://example.org/x"`, `rel="nofollow"`, `href="mailto:a@example.org"`, `href="tel:+440000000000"`, `href="#top"`}, nil,
			func(c Changes) bool { return c.Redirected+c.Removed+c.Relative == 0 }},
		{"youtube frame kept",
			`<p><iframe title="A video" width="640" height="360" src="https://www.youtube.com/embed/abc_123?feature=oembed" frameborder="0" allowfullscreen></iframe></p>`,
			[]string{`src="https://www.youtube.com/embed/abc_123?feature=oembed"`}, nil, nil},
	} {
		got, ch, err := Rewrite(tc.in, page, testMap)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing %q", tc.name, got, w)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q still has %q", tc.name, got, w)
			}
		}
		if tc.check != nil && !tc.check(ch) {
			t.Errorf("%s: changes %+v", tc.name, ch)
		}
	}
}

// Text the HTML clean-up would drop stops the import, so nothing is lost
// without anyone knowing.
func TestRewriteRefusesToLoseText(t *testing.T) {
	_, _, err := Rewrite(`<p>Kept.</p><object data="x.swf">Words shown when the object can't be</object>`,
		"https://www.quickwasters.co.uk/p/", testMap)
	if err == nil || !strings.Contains(err.Error(), "the text changed") {
		t.Fatalf("got %v", err)
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		`<p>a <a href="/">b</a>. c</p>`:             "a b. c",
		`<p>a</p><p>b</p>`:                          "a b",
		`<p>a<br>b</p>`:                             "a b",
		`<p><strong>bo</strong>ld</p>`:              "bold",
		"<p>a&nbsp;&amp;\n b</p><script>x</script>": "a & b",
	} {
		root, err := parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := text(root); got != want {
			t.Errorf("text(%q) = %q, want %q", in, got, want)
		}
	}
}
