package server

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"quickwasters-cms/config"
	"quickwasters-cms/db"
	"quickwasters-cms/redirectimport"
)

// ImportRedirects is `quickwasters-cms import-redirects -ids <ids.csv>
// [-dry-run] <map.csv>`: it moves the old site's redirects into the CMS
// (package redirectimport). With -dry-run it checks the list and reports,
// without touching the database.
func ImportRedirects(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("import-redirects", flag.ContinueOnError)
	idsFile := fs.String("ids", "", "WordPress's IDs: a CSV file with id, type and address columns")
	dry := fs.Bool("dry-run", false, "check the list and report, without writing to the database")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *idsFile == "" || fs.NArg() != 1 {
		return errors.New("usage: quickwasters-cms import-redirects -ids <ids.csv> [-dry-run] <map.csv>")
	}
	m, err := readFile(fs.Arg(0), redirectimport.ReadMap)
	if err != nil {
		return err
	}
	ids, err := readFile(*idsFile, redirectimport.ReadIDs)
	if err != nil {
		return err
	}
	list, byID, err := redirectimport.List(m, ids)
	if err != nil {
		return err
	}
	fmt.Printf("redirects: %d rules from the address map, %d addresses of %d WordPress IDs\n", len(list)-byID, byID, len(ids))
	if *dry {
		fmt.Println("dry run: each leads to an address that stays, in one hop; nothing written")
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	s, err := redirectimport.Import(ctx, pool, list)
	if err != nil {
		return err
	}
	fmt.Printf("written: %d added, %d updated, %d already so\n", s.Added, s.Updated, s.Unchanged)
	return nil
}
