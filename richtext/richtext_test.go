package richtext

import (
	"strings"
	"testing"
)

func TestSanitize(t *testing.T) {
	for _, tc := range []struct {
		name, in      string
		want, notWant []string
	}{
		{"script removed", `<p>ok</p><script>alert(1)</script>`, []string{"<p>ok</p>"}, []string{"script", "alert"}},
		{"event handler removed", `<img src="https://storage.googleapis.com/b/x.jpg" onerror="alert(1)">`, []string{`src="https://storage.googleapis.com/b/x.jpg"`}, []string{"onerror"}},
		{"javascript url removed", `<a href="javascript:alert(1)">x</a>`, nil, []string{"javascript"}},
		{"inline style removed", `<p><span style="color: red">t</span></p>`, []string{"<span>t</span>"}, []string{"style"}},
		{"palette colour kept (rgb, as browsers store it)", `<p><strong style="color: rgb(0, 97, 0);">Day 1</strong></p>`,
			[]string{`<strong style="color: rgb(0, 97, 0)">Day 1</strong>`}, nil},
		{"palette colour kept (hex)", `<span style="color: #3D1466">t</span>`, []string{`style="color: #3D1466"`}, nil},
		{"pasted black and white removed", `<span style="background-color: transparent; color: rgb(0, 0, 0);">a</span><span style="color: #ffffff">b</span>`,
			[]string{"<span>a</span>", "<span>b</span>"}, []string{"style"}},
		{"colour outside the palette removed", `<span style="color: rgb(17, 85, 204)">a</span><span style="color: rgb(0, 97, 1)">b</span>`, nil, []string{"style"}},
		{"only the colour survives", `<span style="color: rgb(0, 138, 0); position: fixed; top: 0; background-color: rgb(230, 0, 0)">a</span>`,
			[]string{`style="color: rgb(0, 138, 0)"`}, []string{"position", "top", "background"}},
		{"no css tricks in the colour", `<span style="color: rgb(0, 138, 0) url(javascript:alert(1))">a</span><span style="color: expression(alert(1))">b</span>`,
			nil, []string{"style", "javascript", "expression"}},
		{"highlight removed", `<span style="background-color: rgb(255, 255, 0)">a</span>`, []string{"<span>a</span>"}, []string{"style"}},
		{"quill formatting kept", `<h3>Intro</h3><ol><li data-list="bullet" class="ql-indent-1"><strong>a</strong></li></ol>`,
			[]string{"<h3>Intro</h3>", `data-list="bullet"`, `class="ql-indent-1"`, "<strong>a</strong>"}, nil},
		{"internal link kept as authored", `<a href="https://www.quickwasters.co.uk/blog/" target="_blank" rel="noopener noreferrer">Blog</a>`,
			[]string{`href="https://www.quickwasters.co.uk/blog/"`, `target="_blank"`, `rel="noopener noreferrer"`}, []string{"nofollow"}},
		{"link types kept", `<a href="https://a.example/" rel="nofollow">a</a><a href="https://b.example/" rel="sponsored noopener" target="_blank">b</a><a href="/c/" rel="ugc">c</a>`,
			[]string{`rel="nofollow"`, `rel="sponsored noopener"`, `rel="ugc"`, `target="_blank"`}, nil},
		// One imported post has rel="nofollow " (with the space).
		{"link type with stray spaces kept", `<a href="https://a.example/" rel="nofollow ">a</a>`, []string{`rel="nofollow "`}, nil},
		{"rel with another word removed whole", `<a href="https://a.example/" rel="nofollow external">a</a><a href="/b/" rel="me">b</a>`,
			[]string{`href="https://a.example/"`, `href="/b/"`}, []string{"rel=", "external"}},
		{"target other than a new tab removed", `<a href="/a/" target="_top">a</a>`, []string{`href="/a/"`}, []string{"target"}},
		{"youtube embed kept", `<iframe class="ql-video" src="https://www.youtube.com/embed/abc123" allowfullscreen="true"></iframe>`, []string{"youtube.com/embed/abc123"}, nil},
		{"other iframe removed", `<iframe src="https://evil.example/x"></iframe>`, nil, []string{"evil"}},
		{"inline image kept", `<p><img src="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="></p>`, []string{`src="data:image/png;base64,iVBOR`}, nil},
		// (data:image/svg+xml is allowed: an SVG shown through <img> never runs script.)
		{"non-image data refused", `<img src="data:text/html;base64,PGI+eDwvYj4=">`, nil, []string{"data:"}},
		{"non-ql class removed", `<p class="fixed inset-0">x</p>`, []string{"<p>x</p>"}, []string{"inset"}},
		{"wordpress image placement kept", `<p><img class="alignright" src="/wp-content/uploads/a.jpg" alt="A"></p><figure class="wp-caption aligncenter"><img src="/b.jpg"><figcaption class="wp-caption-text">B</figcaption></figure>`,
			[]string{`class="alignright"`, `class="wp-caption aligncenter"`, `class="wp-caption-text"`}, nil},
		{"a class list with any other class removed whole", `<img class="wp-image-321 alignright" src="/a.jpg">`, nil, []string{"class"}},
	} {
		got := string(Sanitize(tc.in))
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing %q", tc.name, got, w)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q still contains %q", tc.name, got, w)
			}
		}
	}
}
