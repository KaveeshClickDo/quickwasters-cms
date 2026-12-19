package web

import (
	"html/template"
	"strings"
	"testing"
)

func TestPostPictures(t *testing.T) {
	v := ImageVariants{Enabled: true, Prefix: "https://www.example.test/uploads/"}
	content := template.HTML(`<p>Before &amp; after</p><p><img class="alignright" src="https://www.example.test/uploads/public/images/blogs/1/old-sofa-3f9c2a1b.jpg" alt="An old sofa" width="500" height="375"/></p>` +
		`<figure class="wp-caption aligncenter"><img src="/wp-content/uploads/2017/08/food.jpg" alt="Food" width="291" height="189"/><figcaption class="wp-caption-text">Food &amp; drink</figcaption></figure>` +
		`<p><img src="https://www.example.test/uploads/public/images/blogs/1/van-0a1b2c3d.png" alt="" width="1200" height="800"/></p>`)

	got := string(v.PostPictures(content, true))
	for _, want := range []string{
		`<p>Before &amp; after</p>`,
		`<figcaption class="wp-caption-text">Food &amp; drink</figcaption>`,
		// With a cover, every picture loads lazily.
		`src="/wp-content/uploads/2017/08/food.jpg" alt="Food" width="291" height="189" loading="lazy" decoding="async"/>`,
		// Uploaded pictures get their sizes: beside the text, about a third of the column; else at most the column.
		`old-sofa-3f9c2a1b.jpg.w640.webp 640w, https://www.example.test/uploads/public/images/blogs/1/old-sofa-3f9c2a1b.jpg.w1080.webp 1080w`,
		`sizes="(max-width: 999px) 92vw, 300px"`,
		`sizes="(max-width: 999px) 92vw, 800px"`,
		`alt=""`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if n := strings.Count(got, `loading="lazy"`); n != 3 {
		t.Errorf("%d lazy pictures, want 3", n)
	}
	if strings.Count(got, "srcset=") != 2 {
		t.Errorf("srcset only for the two uploaded pictures:\n%s", got)
	}

	// Without a cover, the first picture loads at once.
	got = string(v.PostPictures(content, false))
	if n := strings.Count(got, `loading="lazy"`); n != 2 || strings.Contains(got[:strings.Index(got, "</p><figure")], "lazy") {
		t.Errorf("without a cover: %d lazy, the first not:\n%s", n, got)
	}

	// Variants off (IMAGE_VARIANTS): no srcset; and a post without pictures is printed as it is.
	if got := string((ImageVariants{}).PostPictures(content, true)); strings.Contains(got, "srcset") {
		t.Errorf("srcset with variants off:\n%s", got)
	}
	plain := template.HTML(`<p>No pictures &amp; no change</p>`)
	if got := v.PostPictures(plain, true); got != plain {
		t.Errorf("changed: %s", got)
	}
}
