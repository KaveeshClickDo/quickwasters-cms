package repository

import (
	"context"
	"time"

	"quickwasters-cms/db/sqlc"
)

// The admin's redirects screen (db/queries/redirects.sql): the rules for the old site's addresses, with their hits.

// RedirectGone is the status of a rule for an address that's gone for good: no target.
const RedirectGone = 410

// AdminRedirect is one rule.
type AdminRedirect struct {
	ID, From, To, Note string
	Status             int // 301, 302 or RedirectGone
	Enabled            bool
	Hits               int64
	LastHit            *time.Time
	UpdatedAt          time.Time
}

// RedirectPageSize is how many rules a page of the screen shows.
const RedirectPageSize = 50

// RedirectFilter is the screen's search, state ("on", "gone", "off" or "" for every rule) and page.
type RedirectFilter struct {
	Q, State string
	Page     int // from 1
}

// RedirectPage is one page of the rules, the most used first, and how many match.
type RedirectPage struct {
	Rows  []AdminRedirect
	Total int
}

func (p *Postgres) AdminRedirects(ctx context.Context, f RedirectFilter) (RedirectPage, error) {
	q, state := optionalText(f.Q), optionalText(f.State)
	total, err := p.q.AdminCountRedirects(ctx, sqlc.AdminCountRedirectsParams{Q: q, State: state})
	if err != nil {
		return RedirectPage{}, dbErr(err)
	}
	page := max(f.Page, 1)
	rs, err := p.q.AdminListRedirects(ctx, sqlc.AdminListRedirectsParams{Q: q, State: state, Lim: RedirectPageSize, Off: int32(page-1) * RedirectPageSize})
	if err != nil {
		return RedirectPage{}, dbErr(err)
	}
	out := RedirectPage{Rows: make([]AdminRedirect, 0, len(rs)), Total: int(total)}
	for _, r := range rs {
		out.Rows = append(out.Rows, AdminRedirect{ID: r.ID, From: r.FromPath, To: r.ToUrl, Note: r.Note, Status: int(r.Status), Enabled: r.Enabled,
			Hits: r.Hits, LastHit: r.LastHitAt, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

func (p *Postgres) AdminRedirect(ctx context.Context, id string) (AdminRedirect, error) {
	if !validID(id) {
		return AdminRedirect{}, ErrNotFound
	}
	r, err := p.q.AdminGetRedirect(ctx, id)
	if err != nil {
		return AdminRedirect{}, dbErr(err)
	}
	return AdminRedirect{ID: r.ID, From: r.FromPath, To: r.ToUrl, Note: r.Note, Status: int(r.Status), Enabled: r.Enabled,
		Hits: r.Hits, LastHit: r.LastHitAt, UpdatedAt: r.UpdatedAt}, nil
}

// RedirectInput is a rule as the screen saves it.
type RedirectInput struct {
	From, To, Note string
	Status         int
	Enabled        bool
}

// AdminSaveRedirect creates a rule (id "") or changes one, which keeps its hits, and returns its ID. ErrDuplicate:
// another rule starts at the same address.
func (p *Postgres) AdminSaveRedirect(ctx context.Context, id string, in RedirectInput) (string, error) {
	if id != "" && !validID(id) {
		return "", ErrNotFound
	}
	saved := id
	// In a savepoint: a refused rule leaves a surrounding transaction usable.
	err := p.atomic(ctx, func(x *Postgres) error {
		if id == "" {
			var err error
			saved, err = x.q.AdminCreateRedirect(ctx, sqlc.AdminCreateRedirectParams{FromPath: in.From, ToUrl: in.To, Status: int16(in.Status),
				Enabled: in.Enabled, Note: in.Note})
			return dbErr(err)
		}
		n, err := x.q.AdminUpdateRedirect(ctx, sqlc.AdminUpdateRedirectParams{ID: id, FromPath: in.From, ToUrl: in.To, Status: int16(in.Status),
			Enabled: in.Enabled, Note: in.Note})
		return rows(n, err)
	})
	if err != nil {
		return "", err
	}
	return saved, nil
}

func (p *Postgres) AdminDeleteRedirect(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	n, err := p.q.AdminDeleteRedirect(ctx, id)
	if err != nil {
		return dbErr(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RedirectClash is what a rule's addresses are to the other rules.
type RedirectClash struct {
	SameStart       string // another rule's start, as it's written, when one starts at the same address in any case
	TargetStartsOne bool   // the target is where another rule starts: two hops
	StartIsATarget  bool   // another rule leads to the start: two hops the other way
}

// AdminRedirectClash checks a rule's addresses against the other rules; except is the rule itself, or "".
func (p *Postgres) AdminRedirectClash(ctx context.Context, from, to, except string) (RedirectClash, error) {
	r, err := p.q.AdminRedirectClash(ctx, sqlc.AdminRedirectClashParams{FromPath: from, ToUrl: to, Except: except})
	if err != nil {
		return RedirectClash{}, dbErr(err)
	}
	return RedirectClash{SameStart: r.SameStart, TargetStartsOne: r.TargetStartsOne, StartIsATarget: r.StartIsATarget}, nil
}

// AdminPostOrCategoryAt reports whether a blog post or a category lives at a path.
func (p *Postgres) AdminPostOrCategoryAt(ctx context.Context, path string) (bool, error) {
	ok, err := p.q.AdminPostOrCategoryAt(ctx, path)
	return ok, dbErr(err)
}
