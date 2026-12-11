package redirectimport

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Beginner starts a transaction: a pool, or a transaction (which starts a
// savepoint).
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Summary is what an import did.
type Summary struct {
	Added, Updated, Unchanged int
}

// Import writes the redirects as 301s, in one transaction. A redirect already
// in the table is brought back to the list's address and note, and keeps
// whether it is switched on and its hits. Rows the list doesn't have are left
// as they are.
func Import(ctx context.Context, db Beginner, list []Redirect) (Summary, error) {
	var s Summary
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, r := range list {
			var added bool
			err := tx.QueryRow(ctx, `insert into redirects (from_path, to_url, status, note) values ($1, $2, 301, $3)
				on conflict (from_path) do update set to_url = excluded.to_url, status = excluded.status,
					note = excluded.note, updated_at = now()
				where (redirects.to_url, redirects.status, redirects.note)
					is distinct from (excluded.to_url, excluded.status, excluded.note)
				returning (xmax = 0)`, r.From, r.To, r.Note).Scan(&added)
			switch {
			case errors.Is(err, pgx.ErrNoRows): // already as the list has it
				s.Unchanged++
			case err != nil:
				return fmt.Errorf("%s: %w", r.From, err)
			case added:
				s.Added++
			default:
				s.Updated++
			}
		}
		return nil
	})
	if err != nil {
		return Summary{}, err
	}
	return s, nil
}
