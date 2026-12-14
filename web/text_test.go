package web

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The site's text has no long dash "—" (the website writes a spaced hyphen for it): not in the page templates, the
// admin's screens or the emails the CMS sends.
func TestNoLongDashes(t *testing.T) {
	for _, dir := range []string{"templates", "admin/views", "../services"} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(p, "_templ.go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			switch filepath.Ext(p) {
			case ".html", ".templ", ".go", ".txt":
			default:
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if n := bytes.Count(b, []byte("—")); n > 0 {
				t.Errorf("%s: %d long dashes", filepath.ToSlash(p), n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
