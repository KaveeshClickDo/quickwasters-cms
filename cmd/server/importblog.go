package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"quickwasters-cms/blogimport"
	"quickwasters-cms/config"
	"quickwasters-cms/db"
)

// ImportBlog is `quickwasters-cms import-blog -links <map.csv> [-dry-run]
// <export.json>`: it moves the WordPress blog into the CMS (package
// blogimport). With -dry-run it rewrites every post and reports, without
// touching the database.
func ImportBlog(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("import-blog", flag.ContinueOnError)
	links := fs.String("links", "", "the address map: a CSV file with old_address, action and new_address columns")
	dry := fs.Bool("dry-run", false, "rewrite the posts and report, without writing to the database")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *links == "" || fs.NArg() != 1 {
		return errors.New("usage: quickwasters-cms import-blog -links <map.csv> [-dry-run] <export.json>")
	}
	e, err := readFile(fs.Arg(0), blogimport.ReadExport)
	if err != nil {
		return err
	}
	m, err := readFile(*links, blogimport.ReadAddresses)
	if err != nil {
		return err
	}
	var s blogimport.Summary
	if *dry {
		_, s, err = blogimport.Prepare(e, m)
	} else {
		cfg, cerr := config.Load()
		if cerr != nil {
			return fmt.Errorf("configuration: %w", cerr)
		}
		pool, cerr := db.Connect(ctx, cfg.DatabaseURL)
		if cerr != nil {
			return cerr
		}
		defer pool.Close()
		s, err = blogimport.Import(ctx, pool, e, m)
	}
	if err != nil {
		return err
	}
	report(os.Stdout, s, *dry)
	return nil
}

func readFile[T any](name string, read func(io.Reader) (T, error)) (T, error) {
	f, err := os.Open(name)
	if err != nil {
		var zero T
		return zero, err
	}
	defer f.Close()
	return read(f)
}

func report(w io.Writer, s blogimport.Summary, dry bool) {
	if dry {
		fmt.Fprintf(w, "dry run: %d posts rewritten, nothing written (%d not for import)\n", s.Posts, s.Skipped)
	} else {
		fmt.Fprintf(w, "posts: %d added, %d updated (%d not for import)\n", s.PostsAdded, s.PostsUpdated, s.Skipped)
		fmt.Fprintf(w, "categories: %d added, %d updated\n", s.CategoriesAdded, s.CategoriesUp)
	}
	c := s.Changes
	fmt.Fprintf(w, "in the text: %d quote boxes and %d scripts removed, %d image addresses made root-relative\n", c.QuoteBoxes, c.Scripts, c.Images)
	fmt.Fprintf(w, "links: %d sent to their new address, %d removed (gone; text kept), %d made root-relative\n", c.Redirected, c.Removed, c.Relative)
	fmt.Fprintf(w, "the brand spelled %q: %d times in the text, titles and SEO fields\n", blogimport.Brand, c.Brand)
	fmt.Fprintf(w, "long dashes written as \" - \": %d in the text, titles and SEO fields\n", c.Dashes)
	if len(s.NotInMap) > 0 {
		fmt.Fprintf(w, "links to addresses the map doesn't list (kept): %d\n", len(s.NotInMap))
		for _, a := range s.NotInMapSorted() {
			fmt.Fprintf(w, "  %3d  %s\n", s.NotInMap[a], a)
		}
	}
}
