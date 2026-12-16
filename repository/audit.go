package repository

import (
	"context"
	"net/netip"
	"strings"
	"time"

	"quickwasters-cms/db/sqlc"
)

// The change log (audit_log): who changed what in the admin. Never customer details: an enquiry is named by its
// number.

// AuditEntry is one change, as it's recorded.
type AuditEntry struct {
	UserID      string // who made it; empty when no one was signed in, as with the create-admin command
	Action      string // what was done, as kind.verb: "post.delete", "enquiry.status", "session.start"
	SubjectType string // what it was done to: "post", "category", "enquiry" or "user"
	SubjectID   string // which one: the post's or account's ID, or the enquiry's number
	Summary     string // what the log shows
	IP          string // where from; one that doesn't parse is left out
}

// Kind is the part of the action before the dot: "post" for "post.delete".
func (e AuditEntry) Kind() string {
	kind, _, _ := strings.Cut(e.Action, ".")
	return kind
}

// AuditRow is a recorded change, with the person's name and email while their account is there.
type AuditRow struct {
	ID int64
	At time.Time
	AuditEntry
	UserName, UserEmail string
}

// AuditFilter picks the changes a page of the log shows.
type AuditFilter struct {
	UserID string // one person's changes; empty: everyone's
	Kind   string // one kind of change (AuditEntry.Kind); empty: every kind
	Page   int    // from 1
}

// AuditPageSize is how many changes a page of the log shows.
const AuditPageSize = 50

// AuditPage is a page of the log and how many changes the filter matches.
type AuditPage struct {
	Rows  []AuditRow
	Total int
}

// AdminRecordAudit adds a change to the log.
func (p *Postgres) AdminRecordAudit(ctx context.Context, e AuditEntry) error {
	var user *string
	if validID(e.UserID) {
		user = &e.UserID
	}
	return p.q.CreateAuditEntry(ctx, sqlc.CreateAuditEntryParams{
		UserID: user, Action: e.Action, SubjectType: e.SubjectType, SubjectID: e.SubjectID, Summary: e.Summary, Ip: parseIP(e.IP),
	})
}

// AdminAuditLog is one page of the log, newest first. A person who isn't an account has no changes.
func (p *Postgres) AdminAuditLog(ctx context.Context, f AuditFilter) (AuditPage, error) {
	if f.UserID != "" && !validID(f.UserID) {
		return AuditPage{Rows: []AuditRow{}}, nil
	}
	user, kind := optionalText(f.UserID), optionalText(f.Kind)
	total, err := p.q.AdminCountAuditEntries(ctx, sqlc.AdminCountAuditEntriesParams{UserID: user, Kind: kind})
	if err != nil {
		return AuditPage{}, err
	}
	page := max(f.Page, 1)
	rows, err := p.q.AdminListAuditEntries(ctx, sqlc.AdminListAuditEntriesParams{
		UserID: user, Kind: kind, Lim: AuditPageSize, Off: int32(page-1) * AuditPageSize,
	})
	if err != nil {
		return AuditPage{}, err
	}
	out := AuditPage{Rows: make([]AuditRow, 0, len(rows)), Total: int(total)}
	for _, r := range rows {
		row := AuditRow{ID: r.ID, At: r.At, UserName: r.UserName, UserEmail: r.UserEmail, AuditEntry: AuditEntry{
			Action: r.Action, SubjectType: r.SubjectType, SubjectID: r.SubjectID, Summary: r.Summary,
		}}
		if r.UserID != nil {
			row.UserID = *r.UserID
		}
		if r.Ip != nil {
			row.IP = r.Ip.String()
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// parseIP is an address for an inet column, or nil when s isn't one.
func parseIP(s string) *netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return nil
	}
	return &a
}
