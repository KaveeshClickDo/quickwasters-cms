package web

import (
	"strings"
	"testing"
	"time"
)

func TestPageTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Blog":                         "Blog - Quick Wasters",
		"Sofa Removal - Quick Wasters": "Sofa Removal - Quick Wasters",
		"Sofa Removal - Quickwasters":  "Sofa Removal - Quick Wasters", // the old spelling, as typed before
		"":                             SiteName,
		"- Quickwasters":               SiteName,
	} {
		if got := PageTitle(in); got != want {
			t.Errorf("PageTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOwnTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Old Sofas - Quickwasters":  "Old Sofas - Quick Wasters",
		"Old Sofas - Quick Wasters": "Old Sofas - Quick Wasters",
		"Old Sofas | Our Guide":     "Old Sofas | Our Guide", // typed in full: no ending added
	} {
		if got := OwnTitle(in); got != want {
			t.Errorf("OwnTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPager(t *testing.T) {
	render := func(p Pager) string {
		var parts []string
		for _, l := range p.Links {
			if l.Gap {
				parts = append(parts, "…")
			} else {
				parts = append(parts, l.URL)
			}
		}
		return strings.Join(parts, " ")
	}
	for _, tc := range []struct {
		current, total int
		want           string
	}{
		{1, 1, ""},
		{1, 3, "/blog/ /blog/page/2/ /blog/page/3/"},
		{10, 19, "/blog/ … /blog/page/8/ /blog/page/9/ /blog/page/10/ /blog/page/11/ /blog/page/12/ … /blog/page/19/"},
		{19, 19, "/blog/ … /blog/page/15/ /blog/page/16/ /blog/page/17/ /blog/page/18/ /blog/page/19/"},
	} {
		p := NewPager(tc.current, tc.total, "/blog/")
		if got := render(p); got != tc.want {
			t.Errorf("NewPager(%d, %d) = %q, want %q", tc.current, tc.total, got, tc.want)
		}
	}
	if p := NewPager(2, 3, "/blog/"); p.PrevURL != "/blog/" || p.NextURL != "/blog/page/3/" {
		t.Errorf("prev/next on page 2: %q %q", p.PrevURL, p.NextURL)
	}
}

func TestPostSlug(t *testing.T) {
	for p, want := range map[string]string{"/sofa-tips/": "sofa-tips", "/sofa-tips": "", "/a/b/": "", "/": "", "//": ""} {
		got, ok := postSlug(p)
		if got != want || ok != (want != "") {
			t.Errorf("postSlug(%q) = %q, %v", p, got, ok)
		}
	}
}

func TestHelpers(t *testing.T) {
	if got := readingTime("<p>" + strings.Repeat("word ", 221) + "</p>"); got != 2 {
		t.Errorf("readingTime = %d", got)
	}
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 31: "31st"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %q", n, got)
		}
	}
	for v, want := range map[float64]string{60: "£60", 1250.5: "£1,250.50", 1234567.891: "£1,234,567.89", 0.05: "£0.05", -5: "-£5"} {
		if got := money(v); got != want {
			t.Errorf("money(%v) = %q, want %q", v, got, want)
		}
	}
	if _, err := Include("/parts/../secret.html"); err == nil {
		t.Error("Include accepted an address outside /parts/")
	}
	if got, _ := Include("/parts/header.html"); got != `<!--# include virtual="/parts/header.html" -->` {
		t.Errorf("Include = %q", got)
	}
}

func TestImageVariants(t *testing.T) {
	v := ImageVariants{Enabled: true, Prefix: "https://storage.example/b/"}
	got := v.Srcset("https://storage.example/b/blog/x.jpg")
	want := "https://storage.example/b/blog/x.jpg.w640.webp 640w, https://storage.example/b/blog/x.jpg.w1080.webp 1080w, https://storage.example/b/blog/x.jpg.w1920.webp 1920w"
	if got != want {
		t.Errorf("Srcset = %q", got)
	}
	if v.Srcset("/wp-content/uploads/x.jpg") != "" || v.Srcset("https://other.example/x.jpg") != "" {
		t.Error("srcset for an image outside the storage")
	}
	v.Enabled = false
	if v.Srcset("https://storage.example/b/blog/x.jpg") != "" {
		t.Error("srcset while variants are off")
	}
}

// Every page template parses and draws its layout with an empty page.
func TestTemplates(t *testing.T) {
	v, err := NewViews("", Funcs(time.UTC, ImageVariants{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"blog-list.html", "blog-post.html", "not-found.html", "error.html", "form-result.html"} {
		if _, err := v.page(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
