package repository

import (
	"context"
	"encoding/json"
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

// EnquiryFilter is what the inbox shows.
type EnquiryFilter struct {
	Status string // one status; "" is every enquiry but spam
	Kind   string // one kind; "" is every kind
	Query  string // words to search for; "" is everything
	Page   int    // from 1
}

// AdminEnquiryRow is an enquiry in the inbox.
type AdminEnquiryRow struct {
	ID                                                           string
	Number                                                       int64
	Kind, Status, Name, Email, Phone, Postcode, Borough, Message string
	Answers                                                      []Answer
	Files                                                        int // photos and videos sent with it
	CreatedAt                                                    time.Time
}

// AdminEnquiryPage is one page of the inbox.
type AdminEnquiryPage struct {
	Rows  []AdminEnquiryRow
	Total int // the enquiries the filter matches, on every page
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
	CreatedAt, UpdatedAt                                time.Time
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
	status, kind := optionalText(f.Status), optionalText(f.Kind)
	total, err := p.q.AdminCountEnquiries(ctx, sqlc.AdminCountEnquiriesParams{
		Status: status, Kind: kind, Pattern: s.pattern, Number: s.number, Compact: s.compact, Digits: s.digits,
	})
	if err != nil {
		return AdminEnquiryPage{}, err
	}
	page := max(f.Page, 1)
	rows, err := p.q.AdminListEnquiries(ctx, sqlc.AdminListEnquiriesParams{
		Status: status, Kind: kind, Pattern: s.pattern, Number: s.number, Compact: s.compact, Digits: s.digits,
		Lim: InboxPageSize, Off: int32((page - 1) * InboxPageSize),
	})
	if err != nil {
		return AdminEnquiryPage{}, err
	}
	out := AdminEnquiryPage{Rows: make([]AdminEnquiryRow, 0, len(rows)), Total: int(total)}
	for _, r := range rows {
		answers, err := decodeAnswers(r.Answers)
		if err != nil {
			return AdminEnquiryPage{}, err
		}
		out.Rows = append(out.Rows, AdminEnquiryRow{
			ID: r.ID, Number: deref(r.Number), Kind: r.Kind, Status: r.Status, Name: r.Name, Email: r.Email,
			Phone: r.Phone, Postcode: r.Postcode, Borough: r.Borough, Message: r.Message, Answers: answers,
			Files: int(r.Files), CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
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
	return e, nil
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
