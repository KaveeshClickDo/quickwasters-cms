package devdata

import (
	"strings"
	"testing"

	"quickwasters-cms/richtext"
)

// The sample blog holds together: known categories, sample- slugs, the states
// it promises, and HTML the editor keeps whole.
func TestSampleBlog(t *testing.T) {
	categories := map[string]int{} // slug → posts on the site
	for _, c := range Categories {
		if !strings.HasPrefix(c.Slug, "sample-") || !strings.HasSuffix(c.Name, "(sample)") {
			t.Errorf("category %q (%s): slugs start with sample- and names end with (sample)", c.Name, c.Slug)
		}
		categories[c.Slug] = 0
	}
	if len(categories) != len(Categories) {
		t.Error("two categories share a slug")
	}
	slugs := map[string]bool{}
	visible, drafts, future, noindex, second := 0, 0, 0, 0, 0
	for _, p := range Posts {
		if !strings.HasPrefix(p.Slug, "sample-") || slugs[p.Slug] {
			t.Errorf("post %s: slugs start with sample- and differ", p.Slug)
		}
		slugs[p.Slug] = true
		for _, c := range []string{p.Category, p.AlsoIn} {
			if _, ok := categories[c]; !ok && c != "" {
				t.Errorf("post %s: no category %q", p.Slug, c)
			}
		}
		if p.AlsoIn == p.Category {
			t.Errorf("post %s: its second category is its main one", p.Slug)
		}
		switch {
		case p.Draft:
			drafts++
		case p.DaysAgo <= 0:
			future++
		default:
			visible++
			categories[p.Category]++
			if p.AlsoIn != "" {
				categories[p.AlsoIn]++
				second++
			}
			if p.Noindex {
				noindex++
			}
		}
		if !strings.HasPrefix(p.Content, notice) {
			t.Errorf("post %s: content should start with the sample-text notice", p.Slug)
		}
		if got := string(richtext.Sanitize(p.Content)); strings.Count(got, "<") != strings.Count(p.Content, "<") {
			t.Errorf("post %s: the editor's cleaner drops some of its HTML", p.Slug)
		}
	}
	if visible <= 12 || drafts == 0 || future == 0 || noindex == 0 || second == 0 {
		t.Errorf("want over two pages of six, a draft, a future post, a noindex post and a second category; got %d, %d, %d, %d, %d",
			visible, drafts, future, noindex, second)
	}
	empty, paged := 0, 0
	for _, n := range categories {
		if n == 0 {
			empty++
		}
		if n > 6 {
			paged++
		}
	}
	if empty != 1 || paged == 0 {
		t.Errorf("want one empty category and one with a second page: %v", categories)
	}
}
