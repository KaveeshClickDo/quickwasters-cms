package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/mail"
)

type sentMail struct{ msgs []mail.Message }

func (s *sentMail) Send(_ context.Context, m mail.Message) error {
	s.msgs = append(s.msgs, m)
	return nil
}

func TestEnquiryEmails(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	e := Enquiry{
		Number: 1042, Form: "Quote request", Name: `<b>Eve</b>`, Email: "eve@example.com", Files: 2, Page: "/quote-price/", Borough: "Kensington & Chelsea",
		Fields: []Field{{Label: "Full name", Value: `<b>Eve</b>`}, {Label: "Additional notes", Value: "line one\n<img src=x onerror=alert(1)>"}},
		When:   time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC),
	}
	m := &sentMail{}
	s := &Enquiries{Mail: m, To: "office@example.test", From: "website@example.test", TZ: london}
	if err := s.Notify(context.Background(), e); err != nil || len(m.msgs) != 2 {
		t.Fatalf("notify: %v, %d mails", err, len(m.msgs))
	}
	office, copy := m.msgs[0], m.msgs[1]
	if office.Subject != "Quote request 1042 from <b>Eve</b>" || office.ReplyTo != "eve@example.com" || copy.Subject != "We've received your quote request (1042)" || copy.ReplyTo != "office@example.test" {
		t.Fatalf("subjects or replies: %+v / %+v", office, copy)
	}
	for _, html := range []string{office.HTML, copy.HTML} {
		for _, bad := range []string{"<b>Eve</b>", "<img src=x"} {
			if strings.Contains(html, bad) {
				t.Errorf("an email holds %q", bad)
			}
		}
		if !strings.Contains(html, "line one<br>&lt;img") || !strings.Contains(html, "30 November 2026 at 14:05") {
			t.Errorf("lines or date: %s", html)
		}
	}
	if !strings.Contains(office.HTML, "2 kept with the enquiry in the CMS") || !strings.Contains(copy.HTML, "Your reference is 1042") {
		t.Error("files or reference missing")
	}
	// The borough is for the office: the customer didn't send it.
	if !strings.Contains(office.HTML, `<div class="label">Borough:</div><div class="value">Kensington &amp; Chelsea</div>`) || strings.Contains(copy.HTML, "Borough") {
		t.Errorf("borough: office %t, copy %t", strings.Contains(office.HTML, "Borough"), strings.Contains(copy.HTML, "Borough"))
	}
	// Not set up: the office can't be told.
	if err := (&Enquiries{Mail: m}).Notify(context.Background(), e); err == nil {
		t.Error("no addresses: no error")
	}
}
