//go:build pg

package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// A form's email that couldn't be sent waits as pending until its time, is taken by one sender at a time, and goes
// on being tried until it's sent or its tries run out; the sending log lists every email with what became of it; and
// Try again brings a form's email that wasn't sent forward, but not one a person sent.
func TestOutbox(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	before, err := r.AdminUnsentEmails(ctx)
	if err != nil {
		t.Fatal(err)
	}
	number, err := r.CreateEnquiry(ctx, EnquiryInput{Kind: KindQuote, Name: "Sam", Email: "sam@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	past, later := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	for _, e := range []EnquiryEmailIn{
		{Number: number, Kind: "office", To: "office@example.test", ReplyTo: "sam@example.com", Subject: "Quote request from Sam", HTML: "<p>Sam</p>", Status: EmailPending, Error: "down", NextAttempt: past},
		{Number: number, Kind: "confirmation", To: "sam@example.com", Subject: "We've received it", HTML: "<p>1</p>", Status: EmailPending, Error: "down", NextAttempt: later},
		{Number: number, Kind: "price", To: "sam@example.com", Subject: "Your quote", HTML: "<p>£90</p>", Status: EmailFailed, Error: "said no"},
	} {
		if err := r.LogEnquiryEmail(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	id := func(kind string) string {
		var s string
		if err := tx.QueryRow(ctx, "select o.id from email_outbox o join enquiries e on e.id = o.enquiry_id where e.number = $1 and o.kind = $2", number, kind).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	office, confirmation, price := id("office"), id("confirmation"), id("price")
	state := func(id string) string {
		var status, last string
		var tries int
		var sent bool
		if err := tx.QueryRow(ctx, "select status, attempts, last_error, sent_at is not null from email_outbox where id = $1", id).Scan(&status, &tries, &last, &sent); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s %d %q %v", status, tries, last, sent)
	}
	ours := func() []OutboxEmail {
		due, err := r.DueEmails(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		var out []OutboxEmail
		for _, m := range due {
			if m.ID == office || m.ID == confirmation || m.ID == price {
				out = append(out, m)
			}
		}
		return out
	}

	// Only the office's is due, once: taken, it waits ten minutes.
	due := ours()
	if len(due) != 1 || due[0].ID != office || due[0].Tries != 1 || due[0].To != "office@example.test" || due[0].ReplyTo != "sam@example.com" || due[0].HTML != "<p>Sam</p>" {
		t.Fatalf("due: %+v", due)
	}
	if again := ours(); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	if got, err := r.AdminUnsentEmails(ctx); err != nil || got.Waiting != before.Waiting+2 || got.Failed != before.Failed {
		t.Errorf("unsent: %+v (before %+v), %v", got, before, err)
	}

	// A failed try: pending again; the last one: failed for good.
	if err := r.EmailNotSent(ctx, office, "still down", past, false); err != nil {
		t.Fatal(err)
	}
	if got := state(office); got != `pending 2 "still down" false` {
		t.Errorf("after a failed try: %s", got)
	}
	if due := ours(); len(due) != 1 || due[0].Tries != 2 {
		t.Fatalf("due again: %+v", due)
	}
	if err := r.EmailNotSent(ctx, office, "gone", past, true); err != nil {
		t.Fatal(err)
	}
	if got := state(office); got != `failed 3 "gone" false` {
		t.Errorf("tries run out: %s", got)
	}
	if got, err := r.AdminUnsentEmails(ctx); err != nil || got.Waiting != before.Waiting+1 || got.Failed != before.Failed+1 {
		t.Errorf("unsent: %+v (before %+v), %v", got, before, err)
	}

	// Try again: due at once, and sent.
	if kind, err := r.AdminRetryEmail(ctx, number, office); err != nil || kind != "office" {
		t.Fatalf("retry: %q %v", kind, err)
	}
	if due := ours(); len(due) != 1 || due[0].ID != office {
		t.Fatalf("due after Try again: %+v", due)
	}
	if err := r.EmailSent(ctx, office); err != nil {
		t.Fatal(err)
	}
	if got := state(office); got != `sent 4 "" true` {
		t.Errorf("sent: %s", got)
	}
	for _, c := range []struct {
		what   string
		number int64
		id     string
	}{
		{"a sent one", number, office},
		{"one a person sent", number, price},
		{"another enquiry's", number + 1, confirmation},
		{"no such email", number, "not-an-id"},
	} {
		if _, err := r.AdminRetryEmail(ctx, c.number, c.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Try again on %s: %v", c.what, err)
		}
	}

	// Emails switched off while it waited.
	if err := r.EmailSkipped(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if got := state(confirmation); got != `skipped 1 "down" false` {
		t.Errorf("switched off: %s", got)
	}

	// The sending log, newest first, by status and by kind.
	page, err := r.AdminEmails(ctx, EmailFilter{Kind: "price"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range page.Rows {
		if m.ID == price {
			found = m.Number == number && m.Status == EmailFailed && m.Error == "said no" && m.Subject == "Your quote" && !m.FromForm()
		} else if m.Kind != "price" {
			t.Errorf("a %s email under prices", m.Kind)
		}
	}
	if !found || page.Total < 1 {
		t.Errorf("prices: %+v", page)
	}
	if page, err := r.AdminEmails(ctx, EmailFilter{Status: EmailSkipped, Kind: "confirmation"}); err != nil || page.Total < 1 || page.Rows[0].Status != EmailSkipped {
		t.Errorf("skipped confirmations: %+v %v", page, err)
	}
}
