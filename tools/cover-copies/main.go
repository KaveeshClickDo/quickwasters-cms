// Command cover-copies makes the smaller copies of the blog posts' covers that are files of the website (the
// covers moved from WordPress, under /wp-content/uploads/): <cover>.w640.webp and <cover>.w1080.webp next to each,
// with the CMS's own WebP encoder, named as the CMS names the variants of what it stores. The blog's cards and
// sidebar offer them (web.ImageVariants.CardSrcset), so a card loads a picture its size instead of the cover in full.
// Run it once on a PC whose database has the blog, then commit the copies in quickwasters-website:
//
//	go run ./tools/cover-copies -site ../quickwasters-website/site
//
// It reads DATABASE_URL (the development database by default), leaves copies already made as they are, and says
// what it made. A cover narrower than a copy's width gets a copy at its own width, as the CMS's variants do. A cover
// whose copies wouldn't all be smaller than it (a small JPEG already) gets none: the cards keep the cover.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"quickwasters-cms/db"
	"quickwasters-cms/db/sqlc"
	"quickwasters-cms/images"
)

// widths are the copies' widths: the cards are at most 515 pixels wide (a phone), twice that on a sharp screen.
var widths = []int{640, 1080}

func main() {
	site := flag.String("site", "../quickwasters-website/site", "the website's site/ folder")
	flag.Parse()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://qw:qw-dev@127.0.0.1:5432/qw?sslmode=disable"
	}
	if err := run(context.Background(), url, *site); err != nil {
		fmt.Fprintln(os.Stderr, "cover-copies:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, url, site string) error {
	pool, err := db.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	covers, err := sqlc.New(pool).CoverFiles(ctx)
	if err != nil {
		return err
	}
	made, kept, narrow, small := 0, 0, 0, 0
	for _, cover := range covers {
		file, ok := siteFile(site, cover)
		if !ok {
			return fmt.Errorf("%s: not a file of the website", cover)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && cfg.Width < widths[len(widths)-1] {
			narrow++
		}
		todo := []int{}
		for _, w := range widths {
			if _, err := os.Stat(images.Name(file, w)); err != nil {
				todo = append(todo, w)
			}
		}
		if len(todo) == 0 {
			kept++
			continue
		}
		vs, err := images.MakeWidths(bytes.NewReader(raw), todo)
		if err != nil {
			return fmt.Errorf("%s: %w", cover, err)
		}
		if slices.ContainsFunc(vs, func(v images.Variant) bool { return len(v.Data) >= len(raw) }) {
			small++
			continue
		}
		for _, v := range vs {
			if err := os.WriteFile(images.Name(file, v.Width), v.Data, 0o644); err != nil {
				return err
			}
			made++
		}
	}
	fmt.Printf("%d covers: %d copies made, %d covers had theirs already, %d smaller than their copies would be (none made), %d narrower than %d pixels\n",
		len(covers), made, kept, small, narrow, widths[len(widths)-1])
	return nil
}

// siteFile is the file of the website at the address, if the address names one inside site/.
func siteFile(site, addr string) (string, bool) {
	clean := path.Clean(addr)
	if !strings.HasPrefix(clean, "/") || clean != addr || strings.Contains(addr, "\\") {
		return "", false
	}
	f := filepath.Join(site, filepath.FromSlash(clean))
	st, err := os.Stat(f)
	return f, err == nil && st.Mode().IsRegular()
}
