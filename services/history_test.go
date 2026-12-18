package services

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"quickwasters-cms/mail"
)

type keptEmails struct{ got []SentEmail }

func (k *keptEmails) LogEnquiryEmail(_ context.Context, e SentEmail) error {
	k.got = append(k.got, e)
	return nil
}

// Every email about an enquiry is kept for its history, as it was sent: by
// whom, whether it went, and its words as text.
func TestEmailsKeptForTheHistory(t *testing.T) {
	kept := &keptEmails{}
	m := &priceMail{}
	s := &Enquiries{Mail: m, To: "office@example.test", From: "website@example.test", Emails: kept}
	e := Enquiry{Number: 7, Form: "Quote request", Name: "Eve", Email: "eve@example.com", Fields: []Field{{Label: "Full name", Value: "Eve"}}}
	if err := s.Notify(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if err := s.SendPrice(context.Background(), PriceEmail{Number: 7, Name: "Eve", Email: "eve@example.com", Pence: 9000, Message: "Thank you.", SentBy: "staff-1"}); err != nil {
		t.Fatal(err)
	}
	if len(kept.got) != 3 {
		t.Fatalf("%d kept, want 3", len(kept.got))
	}
	office, copy, price := kept.got[0], kept.got[1], kept.got[2]
	for _, c := range []struct {
		e                       SentEmail
		kind, to, sentBy, words string
	}{
		{office, "office", "office@example.test", "", "Full name:\nEve"},
		{copy, "confirmation", "eve@example.com", "", "Your reference is 7"},
		{price, "price", "eve@example.com", "staff-1", "Our price:\n£90"},
	} {
		if c.e.Number != 7 || c.e.Kind != c.kind || c.e.To != c.to || c.e.SentBy != c.sentBy || c.e.Status != "sent" || c.e.Error != "" {
			t.Errorf("%s: %+v", c.kind, c.e)
		}
		if !strings.Contains(c.e.Text, c.words) || strings.Contains(c.e.Text, "<") || strings.Contains(c.e.Text, "font-family") || c.e.HTML == "" {
			t.Errorf("%s's text lacks %q or holds HTML:\n%s", c.kind, c.words, c.e.Text)
		}
	}
	if price.Subject != "Your quote from Quick Wasters (reference 7)" || price.ReplyTo != "office@example.test" {
		t.Errorf("price: %+v", price)
	}

	// Not sent: kept with why.
	m.err = errors.New("the email service said no")
	_ = s.SendPrice(context.Background(), PriceEmail{Number: 7, Name: "Eve", Email: "eve@example.com", Pence: 100, Message: "x", SentBy: "staff-1"})
	if last := kept.got[len(kept.got)-1]; last.Status != "failed" || last.Error != "the email service said no" {
		t.Errorf("failed send: %+v", last)
	}

	// Emails switched off (MAIL_OFF): kept as skipped.
	off := &Enquiries{Mail: mail.Log{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, To: "office@example.test", From: "website@example.test", Emails: kept}
	if err := off.SendPrice(context.Background(), PriceEmail{Number: 7, Name: "Eve", Email: "eve@example.com", Pence: 100, Message: "x"}); err != nil {
		t.Fatal(err)
	}
	if last := kept.got[len(kept.got)-1]; last.Status != "skipped" || last.Error != "" {
		t.Errorf("emails off: %+v", last)
	}
}

func TestPlainText(t *testing.T) {
	in := `<!DOCTYPE html><html><head><title>T</title><style>body{color:red}</style></head><body><div class="container">` +
		`<h1>Your quote</h1><p>Dear <strong>Eve</strong> and  Tom,</p><p>Line one<br>line two &amp; three</p>` +
		`<div class="field"><div class="label">Our price:</div><div class="value"><strong>£90</strong></div></div>` +
		`<ul><li>One</li><li>Two</li></ul></div></body></html>`
	want := "Your quote\n\nDear Eve and Tom,\n\nLine one\nline two & three\n\nOur price:\n£90\n\nOne\nTwo"
	if got := PlainText(in); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
