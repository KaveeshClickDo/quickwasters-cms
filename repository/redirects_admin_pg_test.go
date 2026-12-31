//go:build pg

package repository

import (
	"context"
	"errors"
	"testing"
)

// The redirects screen's rules: listed the most used first, searched by address or note, filtered by state; a rule
// changed keeps its hits; and a clash with the other rules is found in any case, both ways round.
func TestAdminRedirects(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	if _, err := tx.Exec(ctx, "delete from redirects"); err != nil {
		t.Fatal(err)
	}
	save := func(in RedirectInput) string {
		id, err := r.AdminSaveRedirect(ctx, "", in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := save(RedirectInput{From: "/Old_Page.php", To: "/new-page/", Status: 301, Enabled: true, Note: "the old site"})
	b := save(RedirectInput{From: "/gone/", Status: RedirectGone, Enabled: true})
	c := save(RedirectInput{From: "/?page_id=12", To: "/about-us/", Status: 301})
	if _, err := tx.Exec(ctx, "update redirects set hits = 9, last_hit_at = now() where id = $1", c); err != nil {
		t.Fatal(err)
	}
	ids := func(f RedirectFilter) []string {
		p, err := r.AdminRedirects(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range p.Rows {
			out = append(out, m.ID)
		}
		if p.Total != len(out) {
			t.Errorf("%+v: total %d for %d rows", f, p.Total, len(out))
		}
		return out
	}
	if got := ids(RedirectFilter{}); len(got) != 3 || got[0] != c || got[1] != b || got[2] != a {
		t.Errorf("the most used first, then by address: %v (want %s %s %s)", got, c, b, a)
	}
	for f, want := range map[RedirectFilter]string{{Q: "NEW-page"}: a, {Q: "old site"}: a, {State: "on"}: a, {State: "gone"}: b, {State: "off"}: c} {
		if got := ids(f); len(got) != 1 || got[0] != want {
			t.Errorf("%+v: %v", f, got)
		}
	}
	if m, err := r.AdminRedirect(ctx, a); err != nil || m.From != "/Old_Page.php" || m.To != "/new-page/" || m.Status != 301 || !m.Enabled || m.Note != "the old site" || m.LastHit != nil {
		t.Errorf("get: %+v %v", m, err)
	}
	if _, err := r.AdminSaveRedirect(ctx, c, RedirectInput{From: "/?page_id=12", To: "/about/", Status: 302, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if m, _ := r.AdminRedirect(ctx, c); m.Hits != 9 || m.LastHit == nil || m.To != "/about/" || m.Status != 302 || !m.Enabled {
		t.Errorf("changed: %+v", m)
	}

	for _, k := range []struct {
		what, from, to, except string
		want                   RedirectClash
	}{
		{"the same start, in another case", "/old_page.PHP", "/x/", "", RedirectClash{SameStart: "/Old_Page.php"}},
		{"its own start, when it's changed", "/old_page.PHP", "/x/", a, RedirectClash{}},
		{"a target where a rule starts", "/newer/", "/GONE/", "", RedirectClash{TargetStartsOne: true}},
		{"a start another rule leads to", "/new-page/", "/x/", "", RedirectClash{StartIsATarget: true}},
		{"nothing in the way", "/fresh/", "/new-page/", "", RedirectClash{}},
	} {
		if got, err := r.AdminRedirectClash(ctx, k.from, k.to, k.except); err != nil || got != k.want {
			t.Errorf("%s: %+v %v", k.what, got, err)
		}
	}
	var dup ErrDuplicate
	if _, err := r.AdminSaveRedirect(ctx, "", RedirectInput{From: "/gone/", Status: RedirectGone, Enabled: true}); !errors.As(err, &dup) {
		t.Errorf("the same start twice: %v", err)
	}
	if err := r.AdminDeleteRedirect(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := r.AdminDeleteRedirect(ctx, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if _, err := r.AdminRedirect(ctx, "not-an-id"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such rule: %v", err)
	}

	if _, err := tx.Exec(ctx, "insert into blog_categories (name, slug) values ('Tips for the check', 'tips-for-the-check')"); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"/category/tips-for-the-check/": true, "/category/Tips-For-The-Check/": true, "/category/none-here/": false} {
		if got, err := r.AdminPostOrCategoryAt(ctx, path); err != nil || got != want {
			t.Errorf("%s: %v %v", path, got, err)
		}
	}
}
