package server

import (
	"context"
	"errors"
	"fmt"
	"os"

	"quickwasters-cms/config"
	"quickwasters-cms/db"
)

// Migrate is `quickwasters-cms migrate`: it applies the database migrations
// the database doesn't have yet. `migrate status` lists them all instead.
func Migrate(ctx context.Context, args []string) error {
	status := len(args) == 1 && args[0] == "status"
	if len(args) > 0 && !status {
		return errors.New("usage: quickwasters-cms migrate [status]")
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
	if status {
		all, err := db.Migrations(ctx, pool)
		if err != nil {
			return err
		}
		for _, m := range all {
			state := "pending"
			if m.Applied() {
				state = "applied " + m.AppliedAt.UTC().Format("2006-01-02 15:04 UTC")
			}
			fmt.Printf("%-24s %s\n", m.Name, state)
		}
		return nil
	}
	applied, err := db.Migrate(ctx, pool)
	for _, v := range applied {
		fmt.Fprintf(os.Stderr, "applied migration %05d\n", v)
	}
	if err == nil && len(applied) == 0 {
		fmt.Fprintln(os.Stderr, "the database is up to date")
	}
	return err
}
