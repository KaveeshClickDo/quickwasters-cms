package repository

import (
	"context"
	"time"

	"quickwasters-cms/db/sqlc"
)

// Settings are what the owner changes in the admin's Settings.
type Settings struct {
	// OfficeEmails are where the forms' emails go; empty: the server's CONTACT_TO_EMAIL.
	OfficeEmails []string
	UpdatedAt    time.Time
	UpdatedBy    string // the staff member's name; "" before any change, or for former staff
}

// AdminSettings reads the settings.
func (p *Postgres) AdminSettings(ctx context.Context) (Settings, error) {
	r, err := p.q.GetSettings(ctx)
	if err != nil {
		return Settings{}, dbErr(err)
	}
	return Settings{OfficeEmails: r.EnquiryTo, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy}, nil
}

// OfficeEmails are where the forms' emails go: empty for the server's address.
func (p *Postgres) OfficeEmails(ctx context.Context) ([]string, error) {
	a, err := p.q.GetOfficeEmails(ctx)
	return a, dbErr(err)
}

// AdminSetOfficeEmails keeps where the forms' emails go (none: the server's address), and who changed it.
func (p *Postgres) AdminSetOfficeEmails(ctx context.Context, emails []string, by string) error {
	if emails == nil {
		emails = []string{}
	}
	return dbErr(p.q.SetOfficeEmails(ctx, sqlc.SetOfficeEmailsParams{Emails: emails, UpdatedBy: staffID(by)}))
}
