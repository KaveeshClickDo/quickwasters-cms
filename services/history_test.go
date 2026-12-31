package services

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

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

// A form's emails are each tried, and one that couldn't be sent is kept as
// pending, to be tried again a minute later: the customer's confirmation too
// when the office's email failed.
func TestFormEmailsWaitForAnotherTry(t *testing.T) {
	kept := &keptEmails{}
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	s := &Enquiries{Mail: &priceMail{err: errors.New("the email service is down")}, To: "office@example.test", From: "website@example.test",
		Emails: kept, Now: func() time.Time { return now }}
	err := s.Notify(context.Background(), Enquiry{Number: 8, Form: "Quote request", Name: "Eve", Email: "eve@example.com"})
	if err == nil || !strings.Contains(err.Error(), "the email service is down") {
		t.Errorf("Notify: %v", err)
	}
	if len(kept.got) != 2 {
		t.Fatalf("%d kept, want 2", len(kept.got))
	}
	for i, kind := range []string{"office", "confirmation"} {
		e := kept.got[i]
		if e.Kind != kind || e.Status != "pending" || e.Error != "the email service is down" || !e.NextAttempt.Equal(now.Add(time.Minute)) {
			t.Errorf("%s: %+v", kind, e)
		}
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

// A reply goes from the site's address with replies to the office, its words
// escaped, and is kept for the history with who sent it. A customer without a
// name is "Dear customer," in a reply and in a price.
func TestSendReply(t *testing.T) {
	kept := &keptEmails{}
	m := &priceMail{}
	s := &Enquiries{Mail: m, To: "office@example.test", From: "website@example.test", Emails: kept}
	p := ReplyEmail{Number: 9, Name: "", Email: "sam@example.test", Subject: " Re: your sofa ", Message: "Is <b>Tuesday</b> good?\n\nThanks.", SentBy: "staff-2"}
	if err := s.SendReply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	got := m.got[0]
	if got.From != "website@example.test" || got.To[0] != "sam@example.test" || got.ReplyTo != "office@example.test" || got.Subject != "Re: your sofa" {
		t.Errorf("addresses or subject: %+v", got)
	}
	for _, want := range []string{"<p>Dear customer,</p>", "<p>Is &lt;b&gt;Tuesday&lt;/b&gt; good?</p>", "<p>Thanks.</p>", "Your reference is 9."} {
		if !strings.Contains(got.HTML, want) {
			t.Errorf("the reply lacks %q:\n%s", want, got.HTML)
		}
	}
	if k := kept.got[0]; k.Kind != "reply" || k.SentBy != "staff-2" || k.Status != "sent" || !strings.HasPrefix(k.Text, "Dear customer,\n\nIs <b>Tuesday</b> good?") {
		t.Errorf("kept %+v", k)
	}
	if err := s.SendReply(context.Background(), ReplyEmail{Number: 9}); err == nil {
		t.Error("no email address must fail")
	}
	html, _ := PriceHTML(PriceEmail{Number: 9, Pence: 100, Message: "x"})
	if !strings.Contains(html, "<p>Dear customer,</p>") {
		t.Error("a price to a customer without a name")
	}
}
