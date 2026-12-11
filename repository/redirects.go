package repository

import "context"

// Redirect is where an old address goes now: To, with Status 301 or 302, or
// nowhere, with 410 (gone for good).
type Redirect struct {
	To     string
	Status int
}

// Redirect finds the switched-on rule for an old address and counts the hit.
// The address is a path, with the query for a WordPress ID (/?p=12). A rule
// written exactly so wins over one that differs only in case. ErrNotFound when
// there is none.
func (p *Postgres) Redirect(ctx context.Context, from string) (*Redirect, error) {
	r, err := p.q.HitRedirect(ctx, from)
	if err != nil {
		return nil, notFound(err)
	}
	return &Redirect{To: r.ToUrl, Status: int(r.Status)}, nil
}
