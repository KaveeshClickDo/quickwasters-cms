package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"quickwasters-cms/mail"
)

type priceMail struct {
	got []mail.Message
	err error
}

func (s *priceMail) Send(_ context.Context, m mail.Message) error {
	if s.err != nil {
		return s.err
	}
	s.got = append(s.got, m)
	return nil
}

func TestPounds(t *testing.T) {
	for pence, want := range map[int64]string{
		12000: "£120", 12050: "£120.50", 12005: "£120.05", 120000: "£1,200", 1: "£0.01",
		123456789: "£1,234,567.89", 100000000: "£1,000,000", 0: "£0",
	} {
		if got := Pounds(pence); got != want {
			t.Errorf("Pounds(%d) = %q, want %q", pence, got, want)
		}
	}
}

func TestSendPrice(t *testing.T) {
	m := &priceMail{}
	s := &Enquiries{Mail: m, To: "office@example.test", From: "website@example.test"}
	p := PriceEmail{Number: 12, Name: "Jane <Smith>", Email: "jane@example.test", Pence: 12050,
		Message: "Thank you.\r\n\r\nLine one\nline <b>two</b>\n\n\n"}
	if err := s.SendPrice(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if len(m.got) != 1 {
		t.Fatalf("%d emails", len(m.got))
	}
	got := m.got[0]
	if got.From != "website@example.test" || len(got.To) != 1 || got.To[0] != "jane@example.test" || got.ReplyTo != "office@example.test" {
		t.Errorf("addresses: %+v", got)
	}
	if got.Subject != "Your quote from Quick Wasters (reference 12)" {
		t.Errorf("subject %q", got.Subject)
	}
	for _, want := range []string{"Dear Jane &lt;Smith&gt;,", "<p>Thank you.</p>", "<p>Line one<br>line &lt;b&gt;two&lt;/b&gt;</p>", "<strong>£120.50</strong>", "Your reference is 12."} {
		if !strings.Contains(got.HTML, want) {
			t.Errorf("the email lacks %q:\n%s", want, got.HTML)
		}
	}
	if strings.Contains(got.HTML, "<b>two</b>") || strings.Contains(got.HTML, "—") || strings.Count(got.HTML, "<p>") != 5 {
		t.Errorf("escaping, a long dash or empty paragraphs:\n%s", got.HTML)
	}

	m.err = errors.New("down")
	if err := s.SendPrice(context.Background(), p); err == nil {
		t.Error("a failed send must say so")
	}
	if err := (&Enquiries{Mail: m, To: "office@example.test"}).SendPrice(context.Background(), p); err == nil {
		t.Error("no sender address must fail")
	}
	if strings.Contains(DefaultPriceMessage, "—") || !strings.Contains(DefaultPriceMessage, "020 3538 0765") {
		t.Error("the default message")
	}
}
