package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/mail"
)

// fakeOutbox is an outbox in memory: what's due is handed out once.
type fakeOutbox struct {
	due     []OutboxEmail
	taken   int
	sent    []string
	skipped []string
	notSent []notSentTry
}

type notSentTry struct {
	id, reason string
	next       time.Time
	giveUp     bool
}

func (f *fakeOutbox) DueEmails(_ context.Context, _ int) ([]OutboxEmail, error) {
	f.taken++
	out := f.due
	f.due = nil
	return out, nil
}

func (f *fakeOutbox) EmailSent(_ context.Context, id string) error {
	f.sent = append(f.sent, id)
	return nil
}

func (f *fakeOutbox) EmailNotSent(_ context.Context, id, reason string, next time.Time, giveUp bool) error {
	f.notSent = append(f.notSent, notSentTry{id, reason, next, giveUp})
	return nil
}

func (f *fakeOutbox) EmailSkipped(_ context.Context, id string) error {
	f.skipped = append(f.skipped, id)
	return nil
}

// The forms' emails that couldn't be sent are tried again, each try later than the one before, until they go or
// have had MaxTries; with emails switched off they're skipped, and with no sender's address they wait.
func TestOutboxTriesAgain(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := &fakeOutbox{due: []OutboxEmail{
		{ID: "a", Kind: "office", To: "office@example.test", Subject: "Quote request 7 from Eve", HTML: "<p>Eve</p>", Tries: 1},
		{ID: "b", Kind: "confirmation", To: "eve@example.com", Subject: "We've received your quote request (7)", HTML: "<p>7</p>", Tries: MaxTries - 1},
	}}
	m := &priceMail{err: errors.New("the email service is down")}
	o := &Outbox{Store: store, Mail: m, From: "website@example.test", Now: func() time.Time { return now }}
	if sent := o.SendDue(context.Background()); sent != 0 {
		t.Fatalf("%d sent while the service is down", sent)
	}
	want := []notSentTry{
		{"a", "the email service is down", now.Add(5 * time.Minute), false},
		{"b", "the email service is down", now.Add(12 * time.Hour), true},
	}
	if fmt.Sprint(store.notSent) != fmt.Sprint(want) {
		t.Errorf("not sent:\n%v\nwant\n%v", store.notSent, want)
	}

	// The service back: sent from the site, to every address, with the customer as the reply address.
	m.err = nil
	store.due = []OutboxEmail{{ID: "c", Kind: "office", To: "office@example.test, boss@example.test", ReplyTo: "eve@example.com",
		Subject: "Quote request 7 from Eve", HTML: "<p>Eve</p>", Tries: 3}}
	if sent := o.SendDue(context.Background()); sent != 1 || fmt.Sprint(store.sent) != "[c]" {
		t.Fatalf("sent %d: %v", sent, store.sent)
	}
	got := m.got[len(m.got)-1]
	if got.From != "website@example.test" || strings.Join(got.To, "|") != "office@example.test|boss@example.test" ||
		got.ReplyTo != "eve@example.com" || got.Subject != "Quote request 7 from Eve" || got.HTML != "<p>Eve</p>" {
		t.Errorf("sent as %+v", got)
	}

	// Emails switched off meanwhile (MAIL_OFF): skipped, not sent.
	off := &Outbox{Store: store, Mail: mail.Log{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, From: "website@example.test"}
	store.due = []OutboxEmail{{ID: "d", Kind: "office", To: "office@example.test", Tries: 1}}
	off.SendDue(context.Background())
	if fmt.Sprint(store.skipped) != "[d]" || len(m.got) != 1 {
		t.Errorf("emails off: skipped %v, %d sent", store.skipped, len(m.got))
	}

	// No sender's address on this server: nothing is taken.
	taken := store.taken
	(&Outbox{Store: store, Mail: m}).SendDue(context.Background())
	if store.taken != taken {
		t.Error("emails taken with no sender's address")
	}
}

// A form's email is tried 8 times over about 22 hours: a minute after the first try, then 5 and 15 minutes, 1, 3, 6
// and 12 hours.
func TestRetryDelays(t *testing.T) {
	var total time.Duration
	for i := 1; i < MaxTries; i++ {
		total += RetryDelay(i)
	}
	if MaxTries != 8 || RetryDelay(0) != time.Minute || RetryDelay(1) != time.Minute || RetryDelay(2) != 5*time.Minute ||
		RetryDelay(99) != 12*time.Hour || total != 22*time.Hour+21*time.Minute {
		t.Errorf("%d tries, %v in all", MaxTries, total)
	}
}
