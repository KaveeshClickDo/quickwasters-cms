package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"quickwasters-cms/db/sqlc"
)

// The admin's side of the enquiries: the inbox and each enquiry's page.

// InboxPageSize is how many enquiries the inbox shows on a page.
const InboxPageSize = 50

// Statuses an enquiry moves through, as the enquiries table names them.
const (
	StatusNew       = "new"
	StatusPriceSent = "price_sent"
	StatusBooked    = "booked"
	StatusDone      = "done"
	StatusSpam      = "spam"
)

// Statuses are the statuses in the order an enquiry moves through them.
var Statuses = []string{StatusNew, StatusPriceSent, StatusBooked, StatusDone, StatusSpam}

var statusLabels = map[string]string{
	StatusNew: "New", StatusPriceSent: "Price emailed", StatusBooked: "Booked", StatusDone: "Done", StatusSpam: "Spam",
}

// StatusLabel is what the office calls a status.
func StatusLabel(status string) string {
	if l, ok := statusLabels[status]; ok {
		return l
	}
	return status
}

// EnquiryFilter is what the inbox shows.
type EnquiryFilter struct {
	Status  string // one status; "" is every enquiry but spam
	Kind    string // one kind; "" is every kind
	Borough string // one borough; "" is every borough
	Query   string // words to search for; "" is everything
	Page    int    // from 1
	All     bool   // every enquiry it matches, not one page (the CSV export)
	Limit   int    // enquiries on a page; 0 is InboxPageSize
}

// AdminEnquiryRow is an enquiry in the inbox.
type AdminEnquiryRow struct {
	ID                                                           string
	Number                                                       int64
	Kind, Status, Name, Email, Phone, Postcode, Borough, Message string
	Answers                                                      []Answer
	Files                                                        int // photos and videos sent with it
	Address, SourcePage                                          string
	PricePence                                                   *int32 // the price sent with "Email price"
	PriceSentAt                                                  *time.Time
	CreatedAt, UpdatedAt                                         time.Time
}

// AdminEnquiryPage is one page of the inbox.
type AdminEnquiryPage struct {
	Rows     []AdminEnquiryRow
	Total    int            // the enquiries the filter matches, on every page
	ByStatus map[string]int // how many of each status the filter matches but for its status, spam too (not for All)
}

// AdminEnquiryFile is a photo or video sent with an enquiry.
type AdminEnquiryFile struct {
	ID, StorageKey, ContentType string
	Bytes                       int64
	CreatedAt                   time.Time
}

// AdminEnquiry is everything an enquiry's page shows.
type AdminEnquiry struct {
	ID                                                  string
	Number                                              int64
	Kind, Status, Name, Email, Phone, Postcode, Address string
	Borough, Message, SourcePage, SpamReason            string
	Answers                                             []Answer // every other answer, in the form's order
	PricePence                                          *int32   // the price sent with "Email price"
	PriceSentAt                                         *time.Time
	Files                                               []AdminEnquiryFile
	Notes                                               []AdminEnquiryNote // oldest first
	CreatedAt, UpdatedAt                                time.Time
}

// AdminEnquiryNote is one of the office's notes on an enquiry.
type AdminEnquiryNote struct {
	ID        int64
	Body      string
	Author    string // the staff member's name or email; "" when the account has gone
	CreatedAt time.Time
}

// enquirySearch turns the inbox's search into the queries' parameters: a LIKE
// pattern for the customer's details, the message and the answers; the same
// with no spaces for the postcode; the last digits of a phone number; and a
// reference number. All are nil when there's nothing to search for.
type enquirySearch struct {
	pattern, compact, digits *string
	number                   *int64
}

func newEnquirySearch(query string) enquirySearch {
	q := strings.TrimSpace(query)
	if q == "" {
		return enquirySearch{}
	}
	pattern := "%" + likeEscape(q) + "%"
	compact := "%" + likeEscape(strings.ReplaceAll(q, " ", "")) + "%"
	s := enquirySearch{pattern: &pattern, compact: &compact}
	if n, err := strconv.ParseInt(strings.TrimPrefix(q, "#"), 10, 64); err == nil && n > 0 {
		s.number = &n
	}
	if d := phoneDigits(q); d != "" {
		like := "%" + d + "%"
		s.digits = &like
	}
	return s
}

// likeEscape makes s match itself in a LIKE pattern, whose escape character
// is a backslash.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// phoneDigits is the part of a phone number to look for in the last ten
// digits of the numbers customers gave: a UK number without its 0 or +44, as
// "07554 002511", "+44 7554 002511" and "7554002511" all end the same way. It
// is "" for a search that has letters in it or fewer than three digits.
func phoneDigits(q string) string {
	var b strings.Builder
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		case unicode.IsLetter(r):
			return ""
		}
	}
	d := b.String()
	switch compact := strings.Join(strings.Fields(q), ""); {
	case strings.HasPrefix(compact, "+44"):
		d = strings.TrimPrefix(d, "44")
	case strings.HasPrefix(compact, "0044"):
		d = strings.TrimPrefix(d, "0044")
	}
	d = strings.TrimPrefix(d, "0")
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	if len(d) < 3 {
		return ""
	}
	return d
}

// AdminEnquiries is one page of the inbox, newest first.
func (p *Postgres) AdminEnquiries(ctx context.Context, f EnquiryFilter) (AdminEnquiryPage, error) {
	s := newEnquirySearch(f.Query)
	status, kind, borough := optionalText(f.Status), optionalText(f.Kind), optionalText(f.Borough)
	total, err := p.q.AdminCountEnquiries(ctx, sqlc.AdminCountEnquiriesParams{
		Status: status, Kind: kind, Borough: borough, Pattern: s.pattern, Number: s.number, Compact: s.compact, Digits: s.digits,
	})
	if err != nil {
		return AdminEnquiryPage{}, err
	}
	page, limit := max(f.Page, 1), int32(InboxPageSize)
	if f.Limit > 0 {
		limit = int32(f.Limit)
	}
	params := sqlc.AdminListEnquiriesParams{
		Status: status, Kind: kind, Borough: borough, Pattern: s.pattern, Number: s.number, Compact: s.compact, Digits: s.digits,
		Lim: &limit, Off: int32(page-1) * limit,
	}
	if f.All {
		params.Lim, params.Off = nil, 0
	}
	rows, err := p.q.AdminListEnquiries(ctx, params)
	if err != nil {
		return AdminEnquiryPage{}, err
	}
	out := AdminEnquiryPage{Rows: make([]AdminEnquiryRow, 0, len(rows)), Total: int(total)}
	if !f.All {
		counts, err := p.q.AdminCountEnquiriesByStatus(ctx, sqlc.AdminCountEnquiriesByStatusParams{
			Kind: kind, Borough: borough, Pattern: s.pattern, Number: s.number, Compact: s.compact, Digits: s.digits,
		})
		if err != nil {
			return AdminEnquiryPage{}, err
		}
		out.ByStatus = make(map[string]int, len(counts))
		for _, c := range counts {
			out.ByStatus[c.Status] = int(c.N)
		}
	}
	for _, r := range rows {
		answers, err := decodeAnswers(r.Answers)
		if err != nil {
			return AdminEnquiryPage{}, err
		}
		out.Rows = append(out.Rows, AdminEnquiryRow{
			ID: r.ID, Number: deref(r.Number), Kind: r.Kind, Status: r.Status, Name: r.Name, Email: r.Email,
			Phone: r.Phone, Postcode: r.Postcode, Borough: r.Borough, Message: r.Message, Answers: answers,
			Files: int(r.Files), Address: r.Address, SourcePage: r.SourcePage, PricePence: r.PricePence,
			PriceSentAt: r.PriceSentAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

// AdminEnquiryBoroughs are the boroughs the enquiries have, A to Z, for the
// inbox's borough filter.
func (p *Postgres) AdminEnquiryBoroughs(ctx context.Context) ([]string, error) {
	return p.q.AdminListEnquiryBoroughs(ctx)
}

// AdminPriceWaiting is an enquiry whose price is waiting for the customer's answer.
type AdminPriceWaiting struct {
	Number      int64
	Kind, Name  string
	PricePence  *int32
	PriceSentAt *time.Time
}

// AdminPricesWaiting are the n enquiries whose price went longest ago without a booking, oldest first.
func (p *Postgres) AdminPricesWaiting(ctx context.Context, n int) ([]AdminPriceWaiting, error) {
	rows, err := p.q.AdminPricesWaiting(ctx, int32(n))
	if err != nil {
		return nil, err
	}
	out := make([]AdminPriceWaiting, 0, len(rows))
	for _, r := range rows {
		out = append(out, AdminPriceWaiting{Number: deref(r.Number), Kind: r.Kind, Name: r.Name, PricePence: r.PricePence, PriceSentAt: r.PriceSentAt})
	}
	return out, nil
}

// AdminCountNewEnquiries is how many enquiries are waiting for the office.
func (p *Postgres) AdminCountNewEnquiries(ctx context.Context) (int, error) {
	n, err := p.q.AdminCountNewEnquiries(ctx)
	return int(n), err
}

// AdminEnquiry is the enquiry with this number, with its files.
func (p *Postgres) AdminEnquiry(ctx context.Context, number int64) (*AdminEnquiry, error) {
	if number <= 0 {
		return nil, ErrNotFound
	}
	r, err := p.q.AdminGetEnquiry(ctx, &number)
	if err != nil {
		return nil, dbErr(err)
	}
	answers, err := decodeAnswers(r.Answers)
	if err != nil {
		return nil, err
	}
	files, err := p.q.AdminListEnquiryFiles(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	e := &AdminEnquiry{
		ID: r.ID, Number: deref(r.Number), Kind: r.Kind, Status: r.Status, Name: r.Name, Email: r.Email,
		Phone: r.Phone, Postcode: r.Postcode, Address: r.Address, Borough: r.Borough, Message: r.Message,
		SourcePage: r.SourcePage, SpamReason: r.SpamReason, Answers: answers, PricePence: r.PricePence,
		PriceSentAt: r.PriceSentAt, Files: make([]AdminEnquiryFile, 0, len(files)),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	for _, f := range files {
		e.Files = append(e.Files, AdminEnquiryFile{ID: f.ID, StorageKey: f.StorageKey, ContentType: f.ContentType, Bytes: f.Bytes, CreatedAt: f.CreatedAt})
	}
	if e.Notes, err = p.enquiryNotes(ctx, r.ID); err != nil {
		return nil, err
	}
	return e, nil
}

func (p *Postgres) enquiryNotes(ctx context.Context, enquiryID string) ([]AdminEnquiryNote, error) {
	rows, err := p.q.AdminListEnquiryNotes(ctx, enquiryID)
	out := make([]AdminEnquiryNote, 0, len(rows))
	for _, n := range rows {
		out = append(out, AdminEnquiryNote{ID: n.ID, Body: n.Body, Author: n.Author, CreatedAt: n.CreatedAt})
	}
	return out, err
}

// AdminSetEnquiryStatus moves an enquiry to status and notes the change, by
// the staff member userID, in one transaction. It reports false, and changes
// nothing, when the enquiry has that status already.
func (p *Postgres) AdminSetEnquiryStatus(ctx context.Context, number int64, status, userID string) (bool, error) {
	if number <= 0 {
		return false, ErrNotFound
	}
	if _, ok := statusLabels[status]; !ok {
		return false, fmt.Errorf("repository: no enquiry status %q", status)
	}
	changed := false
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		cur, err := q.AdminLockEnquiry(ctx, &number)
		if err != nil {
			return dbErr(err)
		}
		if cur.Status == status {
			return nil
		}
		if err := rows(q.AdminSetEnquiryStatus(ctx, sqlc.AdminSetEnquiryStatusParams{ID: cur.ID, Status: status})); err != nil {
			return err
		}
		changed = true
		return q.AdminAddEnquiryNote(ctx, sqlc.AdminAddEnquiryNoteParams{
			EnquiryID: cur.ID, UserID: staffID(userID),
			Body: "Status changed from " + StatusLabel(cur.Status) + " to " + StatusLabel(status) + ".",
		})
	})
	return changed, err
}

// AdminRecordPrice keeps the price the office emailed for an enquiry and
// when, and notes it, by the staff member userID, in one transaction: note,
// then " Status changed from New to Price emailed." when it moves. A price
// moves a new enquiry (or one marked as spam) to Price emailed; a booked or
// done one keeps its status, as the price is a change to agreed work. It
// returns the status the enquiry is left in.
func (p *Postgres) AdminRecordPrice(ctx context.Context, number int64, pence int32, userID, note string) (string, error) {
	if number <= 0 {
		return "", ErrNotFound
	}
	if pence <= 0 {
		return "", fmt.Errorf("repository: a price of %d pence", pence)
	}
	var status string
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		cur, err := q.AdminLockEnquiry(ctx, &number)
		if err != nil {
			return dbErr(err)
		}
		status = cur.Status
		switch cur.Status {
		case StatusNew, StatusSpam:
			status = StatusPriceSent
			note += " Status changed from " + StatusLabel(cur.Status) + " to " + StatusLabel(status) + "."
		}
		if err := rows(q.AdminRecordPrice(ctx, sqlc.AdminRecordPriceParams{ID: cur.ID, PricePence: &pence, Status: status})); err != nil {
			return err
		}
		return q.AdminAddEnquiryNote(ctx, sqlc.AdminAddEnquiryNoteParams{EnquiryID: cur.ID, UserID: staffID(userID), Body: note})
	})
	return status, err
}

// AdminAddEnquiryNote adds a note by the staff member userID to an enquiry.
// EnquiryEmail is one email in an enquiry's history.
type EnquiryEmail struct {
	ID                      string
	Kind, To, Subject, Text string
	Status, Error           string
	SentBy                  string // the staff member's name; "" for the emails a form sends, or former staff
	At                      time.Time
	Tries                   int       // how many times it was tried
	NextAttempt             time.Time // when an EmailPending one is tried again
}

// FromForm reports whether it's one of the emails a form sends (to the office
// and the customer's copy), which are tried again when they can't be sent.
func (m EnquiryEmail) FromForm() bool { return m.Kind == "office" || m.Kind == "confirmation" }

// AdminEnquiryEmails lists an enquiry's emails, oldest first.
func (p *Postgres) AdminEnquiryEmails(ctx context.Context, number int64) ([]EnquiryEmail, error) {
	rs, err := p.q.AdminListEnquiryEmails(ctx, &number)
	if err != nil {
		return nil, dbErr(err)
	}
	out := make([]EnquiryEmail, 0, len(rs))
	for _, r := range rs {
		out = append(out, EnquiryEmail{ID: r.ID, Kind: r.Kind, To: r.ToAddr, Subject: r.Subject, Text: r.BodyText, Status: r.Status,
			Error: r.LastError, SentBy: r.SentBy, At: r.CreatedAt, Tries: int(r.Attempts), NextAttempt: r.NextAttemptAt})
	}
	return out, nil
}

func (p *Postgres) AdminAddEnquiryNote(ctx context.Context, number int64, userID, body string) error {
	if number <= 0 {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		cur, err := q.AdminLockEnquiry(ctx, &number)
		if err != nil {
			return dbErr(err)
		}
		return q.AdminAddEnquiryNote(ctx, sqlc.AdminAddEnquiryNoteParams{EnquiryID: cur.ID, UserID: staffID(userID), Body: body})
	})
}

// AdminDeleteEnquiry deletes an enquiry by its ID, with its files' rows,
// notes and emails. Delete its files first: a failure
// then leaves rows that point at nothing, never customers' photos that no row
// points at.
func (p *Postgres) AdminDeleteEnquiry(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminDeleteEnquiry(ctx, id))
}

// staffID is a staff member's ID for a note, or nil when it isn't one (the
// note is then kept as by former staff).
func staffID(id string) *string {
	if !validID(id) {
		return nil
	}
	return &id
}

func decodeAnswers(raw json.RawMessage) ([]Answer, error) {
	answers := []Answer{}
	if len(raw) == 0 {
		return answers, nil
	}
	if err := json.Unmarshal(raw, &answers); err != nil {
		return nil, err
	}
	return answers, nil
}

// optionalText is nil for "".
func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}
