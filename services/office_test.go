package services

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The forms' emails go to the addresses set in the admin, and the customer's copy and the inbox's emails reply to
// the first; with none set, to the server's address. A test email goes to the addresses given, by names who asked.
func TestOfficeAddresses(t *testing.T) {
	ctx := context.Background()
	m := &priceMail{}
	office := []string{"a@example.test", "b@example.test"}
	s := &Enquiries{Mail: m, To: "server@example.test", From: "website@example.test", Office: func(context.Context) []string { return office }}
	if err := s.Notify(ctx, Enquiry{Number: 9, Form: "Quote request", Name: "Eve", Email: "eve@example.com"}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(m.got[0].To) != "[a@example.test b@example.test]" || m.got[1].ReplyTo != "a@example.test" {
		t.Errorf("office %v, the copy replies to %q", m.got[0].To, m.got[1].ReplyTo)
	}
	if err := s.SendPrice(ctx, PriceEmail{Number: 9, Name: "Eve", Email: "eve@example.com", Pence: 100, Message: "x"}); err != nil || m.got[2].ReplyTo != "a@example.test" {
		t.Errorf("a price replies to %q: %v", m.got[2].ReplyTo, err)
	}
	office = nil
	if err := s.Notify(ctx, Enquiry{Number: 10, Form: "Quote request", Name: "Eve", Email: "eve@example.com"}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(m.got[3].To) != "[server@example.test]" {
		t.Errorf("none set: %v", m.got[3].To)
	}

	if err := s.SendTest(ctx, []string{"a@example.test"}, "Ada"); err != nil {
		t.Fatal(err)
	}
	if last := m.got[len(m.got)-1]; fmt.Sprint(last.To) != "[a@example.test]" || last.From != "website@example.test" ||
		!strings.Contains(last.Subject, "test") || !strings.Contains(last.HTML, "sent by Ada") || !strings.Contains(last.HTML, "come to a@example.test") {
		t.Errorf("test email: %+v", last)
	}
	if err := (&Enquiries{Mail: m}).SendTest(ctx, []string{"a@example.test"}, "Ada"); err == nil {
		t.Error("a test sent with no sender's address")
	}
}
