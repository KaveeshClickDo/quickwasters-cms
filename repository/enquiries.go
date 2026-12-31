package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"quickwasters-cms/db/sqlc"
)

// Enquiry kinds, as the enquiries table names them.
const (
	KindQuote       = "quote"
	KindContact     = "contact"
	KindDataRequest = "data_request"
)

// Answer is one answer from a form that has no column of its own: the
// question as the form asks it, and the answer.
type Answer struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// EnquiryFile is a photo or video sent with an enquiry, already kept privately
// under StorageKey.
type EnquiryFile struct {
	StorageKey  string
	ContentType string
	Bytes       int64
}

// EnquiryInput is a checked message from one of the website's forms.
type EnquiryInput struct {
	Kind                                           string // KindQuote, KindContact or KindDataRequest
	Status                                         string // StatusNew (also when ""), or StatusSpam with SpamReason
	SpamReason                                     string // why it's spam, for the office
	Name, Email, Phone, Postcode, Address, Message string
	Borough                                        string   // the postcode's borough, when it was found
	Answers                                        []Answer // every other answer, in the form's order
	SourcePage                                     string   // the page the form was sent from
	Files                                          []EnquiryFile
}

// Enquiries is the forms' side of the database.
type Enquiries interface {
	// CreateEnquiry keeps an enquiry and its files, and returns its number,
	// the reference people use ("enquiry 1042").
	CreateEnquiry(ctx context.Context, in EnquiryInput) (int64, error)
	// LogEnquiryEmail keeps an email about an enquiry, as it was sent, for the
	// enquiry's history.
	LogEnquiryEmail(ctx context.Context, e EnquiryEmailIn) error
}

var _ Enquiries = (*Postgres)(nil)

// Email statuses in an enquiry's history: sent; not sent yet, to be tried
// again (a form's email: the error says why the last try failed); not sent
// (the error says why); or not sent because emails are switched off on the
// server.
const (
	EmailSent    = "sent"
	EmailPending = "pending"
	EmailFailed  = "failed"
	EmailSkipped = "skipped"
)

// EnquiryEmailIn is an email about an enquiry, as it was sent.
type EnquiryEmailIn struct {
	Number int64
	// What it is: "office" (every answer, to the office), "confirmation" (the
	// customer's copy), "price" or "reply".
	Kind                 string
	To, ReplyTo, Subject string
	Text, HTML           string // the body as text (for the history) and as sent
	Status, Error        string // EmailSent, EmailPending or EmailFailed with Error, or EmailSkipped
	SentBy               string // the staff member who sent it; "" for the emails a form sends
	// NextAttempt is when an EmailPending one is tried again; zero: now.
	NextAttempt time.Time
}

// LogEnquiryEmail keeps an email about an enquiry. An enquiry that isn't
// there keeps nothing, and that's no error.
func (p *Postgres) LogEnquiryEmail(ctx context.Context, e EnquiryEmailIn) error {
	switch e.Status {
	case EmailSent, EmailPending, EmailFailed, EmailSkipped:
	default:
		return fmt.Errorf("repository: an email's status %q", e.Status)
	}
	var next *time.Time
	if e.Status == EmailPending && !e.NextAttempt.IsZero() {
		next = &e.NextAttempt
	}
	return dbErr(p.q.LogEnquiryEmail(ctx, sqlc.LogEnquiryEmailParams{Number: &e.Number, Kind: e.Kind, ToAddr: e.To, ReplyTo: e.ReplyTo,
		Subject: e.Subject, BodyText: e.Text, BodyHtml: e.HTML, Status: e.Status, NextAttemptAt: next, LastError: e.Error,
		SentBy: staffID(e.SentBy)}))
}

// CreateEnquiry keeps the enquiry and its files' rows in one transaction. A
// form's enquiry is new, or spam with its reason.
func (p *Postgres) CreateEnquiry(ctx context.Context, in EnquiryInput) (int64, error) {
	status := in.Status
	if status == "" {
		status = StatusNew
	}
	if status != StatusNew && status != StatusSpam {
		return 0, fmt.Errorf("repository: a form's enquiry can't start as %q", status)
	}
	if (status == StatusSpam) != (in.SpamReason != "") {
		return 0, errors.New("repository: spam needs its reason, and only spam has one")
	}
	answers := in.Answers
	if answers == nil {
		answers = []Answer{}
	}
	raw, err := json.Marshal(answers)
	if err != nil {
		return 0, err
	}
	var number int64
	err = p.inTx(ctx, func(q *sqlc.Queries) error {
		row, err := q.CreateEnquiry(ctx, sqlc.CreateEnquiryParams{
			Kind: in.Kind, Status: status, SpamReason: in.SpamReason,
			Name: in.Name, Email: in.Email, Phone: in.Phone, Postcode: in.Postcode, Borough: in.Borough,
			Address: in.Address, Message: in.Message, Answers: raw, SourcePage: in.SourcePage,
		})
		if err != nil {
			return err
		}
		if row.Number == nil {
			return errors.New("repository: the new enquiry has no number")
		}
		number = *row.Number
		for i, f := range in.Files {
			if err := q.AddEnquiryFile(ctx, sqlc.AddEnquiryFileParams{
				EnquiryID: row.ID, StorageKey: f.StorageKey, ContentType: f.ContentType, Bytes: f.Bytes, Position: int16(i),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return number, err
}
