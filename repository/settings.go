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
	// AISearch and AITraining: whether robots.txt lets AI search engines and AI companies' training crawlers in.
	AISearch, AITraining bool
	UpdatedAt            time.Time
	UpdatedBy            string // the staff member's name; "" before any change, or for former staff
}

// AdminSettings reads the settings.
func (p *Postgres) AdminSettings(ctx context.Context) (Settings, error) {
	r, err := p.q.GetSettings(ctx)
	if err != nil {
		return Settings{}, dbErr(err)
	}
	return Settings{OfficeEmails: r.EnquiryTo, AISearch: r.AiSearchCrawlers, AITraining: r.AiTrainingCrawlers, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy}, nil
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

// AISwitches says whether robots.txt lets AI search engines and AI training crawlers in.
func (p *Postgres) AISwitches(ctx context.Context) (search, training bool, err error) {
	r, err := p.q.GetAISwitches(ctx)
	if err != nil {
		return true, true, dbErr(err)
	}
	return r.AiSearchCrawlers, r.AiTrainingCrawlers, nil
}

// AdminSetAISwitches keeps whether robots.txt lets AI search engines and AI training crawlers in, and who changed it.
func (p *Postgres) AdminSetAISwitches(ctx context.Context, search, training bool, by string) error {
	return dbErr(p.q.SetAISwitches(ctx, sqlc.SetAISwitchesParams{AiSearch: search, AiTraining: training, UpdatedBy: staffID(by)}))
}

// Availability is the availability bar at the top of every page, as the office or the owner set it: its words and
// when it stops showing.
type Availability struct {
	Text  string
	Until *time.Time // nil: no bar
}

// ShowsAt reports whether the bar shows at t: it has words, and its time hasn't passed.
func (a Availability) ShowsAt(t time.Time) bool {
	return a.Text != "" && a.Until != nil && t.Before(*a.Until)
}

// Availability reads the availability bar.
func (p *Postgres) Availability(ctx context.Context) (Availability, error) {
	r, err := p.q.GetAvailability(ctx)
	if err != nil {
		return Availability{}, dbErr(err)
	}
	return Availability{Text: r.AvailabilityText, Until: r.AvailabilityUntil}, nil
}

// AdminSetAvailability keeps the availability bar's words and end, and who changed them; no words and no end take it
// down.
func (p *Postgres) AdminSetAvailability(ctx context.Context, a Availability, by string) error {
	return dbErr(p.q.SetAvailability(ctx, sqlc.SetAvailabilityParams{Text: a.Text, Until: a.Until, UpdatedBy: staffID(by)}))
}
