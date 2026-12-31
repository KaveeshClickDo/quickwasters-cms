package web

import (
	"os"
	"path/filepath"
	"testing"
)

// A card's picture: a stored picture's variants; a cover that is a file of the website, its two copies when both are
// there; nothing for anything else, an address that leaves site/ included.
func TestCardSrcset(t *testing.T) {
	site := t.TempDir()
	dir := filepath.Join(site, "wp-content", "uploads", "2016", "09")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.jpg.w640.webp", "a.jpg.w1080.webp", "b.jpg.w640.webp"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v := ImageVariants{Enabled: true, Prefix: "https://www.example.test/uploads/", SiteDir: site}
	stored := "https://www.example.test/uploads/public/images/blogs/x.jpg"
	for url, want := range map[string]string{
		"/wp-content/uploads/2016/09/a.jpg":       "/wp-content/uploads/2016/09/a.jpg.w640.webp 640w, /wp-content/uploads/2016/09/a.jpg.w1080.webp 1080w",
		stored:                                    stored + ".w640.webp 640w, " + stored + ".w1080.webp 1080w, " + stored + ".w1920.webp 1920w",
		"/wp-content/uploads/2016/09/b.jpg":       "", // one copy only
		"/wp-content/uploads/2016/09/c.jpg":       "",
		"/wp-content/uploads/2016/10/../09/a.jpg": "",
		"//elsewhere.example/2016/09/a.jpg":       "",
		"/wp-content/uploads/2016/09/a.jpg?x=1":   "",
		"https://elsewhere.example/a.jpg":         "",
	} {
		if got := v.CardSrcset(url); got != want {
			t.Errorf("CardSrcset(%q) = %q, want %q", url, got, want)
		}
	}
	if got := (ImageVariants{}).CardSrcset("/wp-content/uploads/2016/09/a.jpg"); got != "" {
		t.Errorf("with no site folder: %q", got)
	}
}
