package repository

import (
	"context"
	"strings"
	"time"

	"quickwasters-cms/db/sqlc"
)

// The outbox's further tries and the sending log (db/queries/emails.sql). Every
// email about an enquiry is kept as it was sent; a form's email that couldn't
// be sent is pending, and the server's sender (services.Outbox) tries it again
// until it goes or its tries run out.

// OutboxEmail is a pending email taken for a try.
type OutboxEmail struct {
	ID, Kind, To, ReplyTo, Subject, HTML string
	Tries                                int // the tries so far
}

// Outbox is what the server's sender needs.
type Outbox interface {
	// DueEmails takes up to limit pending emails whose time has come, oldest
	// first, for ten minutes, so a second sender leaves them alone.
	DueEmails(ctx context.Context, limit int) ([]OutboxEmail, error)
	EmailSent(ctx context.Context, id string) error
	// EmailNotSent notes a failed try: tried again at next, or, with giveUp,
	// not sent for good.
	EmailNotSent(ctx context.Context, id, reason string, next time.Time, giveUp bool) error
	// EmailSkipped notes that emails were switched off while it waited.
	EmailSkipped(ctx context.Context, id string) error
}

var _ Outbox = (*Postgres)(nil)

func (p *Postgres) DueEmails(ctx context.Context, limit int) ([]OutboxEmail, error) {
	rs, err := p.q.ClaimDueEmails(ctx, int32(limit))
	if err != nil {
		return nil, dbErr(err)
	}
	out := make([]OutboxEmail, 0, len(rs))
	for _, r := range rs {
		out = append(out, OutboxEmail{ID: r.ID, Kind: r.Kind, To: r.ToAddr, ReplyTo: r.ReplyTo, Subject: r.Subject, HTML: r.BodyHtml,
			Tries: int(r.Attempts)})
	}
	return out, nil
}

func (p *Postgres) EmailSent(ctx context.Context, id string) error {
	return dbErr(p.q.MarkEmailSent(ctx, id))
}

func (p *Postgres) EmailNotSent(ctx context.Context, id, reason string, next time.Time, giveUp bool) error {
	status := EmailPending
	if giveUp {
		status = EmailFailed
	}
	return dbErr(p.q.MarkEmailNotSent(ctx, sqlc.MarkEmailNotSentParams{ID: id, Status: status, LastError: reason, NextAttemptAt: next}))
}

func (p *Postgres) EmailSkipped(ctx context.Context, id string) error {
	return dbErr(p.q.MarkEmailSkipped(ctx, id))
}

// EmailPageSize is how many emails a page of the sending log shows.
const EmailPageSize = 50

// EmailFilter is the sending log's filter and page.
type EmailFilter struct {
	Status, Kind string // "" for every one
	Query        string // a part of the address an email went to; "" for every one
	Page         int    // from 1
}

// EmailRow is one email in the sending log.
type EmailRow struct {
	ID, Kind, To, Subject string
	Status, Error         string
	SentBy                string // the staff member's name; "" for the emails a form sends, or former staff
	Number                int64  // the enquiry it's about
	EnquiryKind           string // that enquiry's form
	Tries                 int
	NextAttempt, At       time.Time
}

// FromForm reports whether a form sent it (see EnquiryEmail.FromForm).
func (m EmailRow) FromForm() bool { return m.Kind == "office" || m.Kind == "confirmation" }

// EmailPage is one page of the sending log, and how many emails match.
type EmailPage struct {
	Rows  []EmailRow
	Total int
}

// AdminEmails is one page of the sending log, newest first.
func (p *Postgres) AdminEmails(ctx context.Context, f EmailFilter) (EmailPage, error) {
	status, kind := optionalText(f.Status), optionalText(f.Kind)
	var pattern *string
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + likeEscape(q) + "%"
		pattern = &like
	}
	total, err := p.q.AdminCountEmails(ctx, sqlc.AdminCountEmailsParams{Status: status, Kind: kind, Pattern: pattern})
	if err != nil {
		return EmailPage{}, dbErr(err)
	}
	page := max(f.Page, 1)
	rs, err := p.q.AdminListEmails(ctx, sqlc.AdminListEmailsParams{Status: status, Kind: kind, Pattern: pattern, Lim: EmailPageSize,
		Off: int32(page-1) * EmailPageSize})
	if err != nil {
		return EmailPage{}, dbErr(err)
	}
	out := EmailPage{Rows: make([]EmailRow, 0, len(rs)), Total: int(total)}
	for _, r := range rs {
		row := EmailRow{ID: r.ID, Kind: r.Kind, To: r.ToAddr, Subject: r.Subject, Status: r.Status, Error: r.LastError,
			SentBy: r.SentBy, Tries: int(r.Attempts), NextAttempt: r.NextAttemptAt, At: r.CreatedAt, EnquiryKind: r.EnquiryKind}
		if r.Number != nil {
			row.Number = *r.Number
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// UnsentEmails counts the forms' emails waiting to be tried again, and those
// that couldn't be sent at all in the last week.
type UnsentEmails struct{ Waiting, Failed int }

func (p *Postgres) AdminUnsentEmails(ctx context.Context) (UnsentEmails, error) {
	r, err := p.q.AdminUnsentEmails(ctx)
	if err != nil {
		return UnsentEmails{}, dbErr(err)
	}
	return UnsentEmails{Waiting: int(r.Waiting), Failed: int(r.Failed)}, nil
}

// AdminRetryEmail has a form's email that wasn't sent tried again at the
// sender's next round, and says which it was ("office" or "confirmation").
// ErrNotFound: no such email of that enquiry, or one sent, switched off, or
// sent by a person.
func (p *Postgres) AdminRetryEmail(ctx context.Context, number int64, id string) (string, error) {
	if number <= 0 || !validID(id) {
		return "", ErrNotFound
	}
	kind, err := p.q.AdminRetryEmail(ctx, sqlc.AdminRetryEmailParams{ID: id, Number: &number})
	return kind, dbErr(err)
}
