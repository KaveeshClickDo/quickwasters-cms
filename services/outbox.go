package services

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"quickwasters-cms/mail"
)

// RetryDelays are the waits before each further try of a form's email that
// couldn't be sent: the first try is as the form is sent, the second a minute
// later, and the last about 22 hours after the first.
var RetryDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour}

// MaxTries is how many times a form's email is tried in all.
var MaxTries = len(RetryDelays) + 1

// RetryDelay is the wait after the tries'th failed try (1 after the first).
func RetryDelay(tries int) time.Duration {
	switch {
	case tries < 1:
		return RetryDelays[0]
	case tries > len(RetryDelays):
		return RetryDelays[len(RetryDelays)-1]
	}
	return RetryDelays[tries-1]
}

// OutboxEmail is a form's email waiting to be tried again.
type OutboxEmail struct {
	ID, Kind, To, ReplyTo, Subject, HTML string
	Tries                                int // the tries so far
}

// OutboxStore is the outbox (repository.Outbox, adapted by the server).
type OutboxStore interface {
	DueEmails(ctx context.Context, limit int) ([]OutboxEmail, error)
	EmailSent(ctx context.Context, id string) error
	EmailNotSent(ctx context.Context, id, reason string, next time.Time, giveUp bool) error
	EmailSkipped(ctx context.Context, id string) error
}

// Outbox tries again the forms' emails that couldn't be sent, from the
// database's outbox, every Every, until each goes or has had MaxTries.
type Outbox struct {
	Store OutboxStore
	Mail  mail.Sender
	From  string // the sender's address, as for the first try
	Log   *slog.Logger
	Now   func() time.Time // nil: time.Now
	Every time.Duration    // 0: 30 seconds
}

func (o *Outbox) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Run sends what is due now and after each Every, until ctx ends.
func (o *Outbox) Run(ctx context.Context) {
	every := o.Every
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		o.SendDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SendDue tries every email that is due, and says how many went.
func (o *Outbox) SendDue(ctx context.Context) int {
	if o.From == "" {
		return 0 // emails aren't set up: they wait, and the server's start-up says so
	}
	due, err := o.Store.DueEmails(ctx, 20)
	if err != nil {
		o.log(slog.LevelError, "outbox: the emails due couldn't be read", "err", err)
		return 0
	}
	sent := 0
	for _, m := range due {
		if ctx.Err() != nil {
			return sent // taken for ten minutes: the next start tries them
		}
		if mail.IsOff(o.Mail) {
			o.note(o.Store.EmailSkipped(ctx, m.ID), m)
			continue
		}
		err := o.Mail.Send(ctx, mail.Message{From: o.From, To: strings.Split(m.To, ", "), ReplyTo: m.ReplyTo, Subject: m.Subject, HTML: m.HTML})
		tries := m.Tries + 1
		if err == nil {
			sent++
			o.log(slog.LevelInfo, "outbox: email sent on a later try", "email", m.ID, "kind", m.Kind, "tries", tries)
			o.note(o.Store.EmailSent(ctx, m.ID), m)
			continue
		}
		giveUp := tries >= MaxTries
		o.note(o.Store.EmailNotSent(ctx, m.ID, err.Error(), o.now().Add(RetryDelay(tries)), giveUp), m)
		if giveUp {
			o.log(slog.LevelError, "outbox: email not sent, and its tries have run out", "email", m.ID, "kind", m.Kind, "tries", tries, "err", err)
		} else {
			o.log(slog.LevelWarn, "outbox: email not sent, to be tried again", "email", m.ID, "kind", m.Kind, "tries", tries, "err", err)
		}
	}
	return sent
}

// note logs an outcome that couldn't be kept: the email is taken for ten
// minutes, so it's tried again then.
func (o *Outbox) note(err error, m OutboxEmail) {
	if err != nil {
		o.log(slog.LevelError, "outbox: an email's try couldn't be noted", "email", m.ID, "err", err)
	}
}

func (o *Outbox) log(level slog.Level, msg string, args ...any) {
	if o.Log != nil {
		o.Log.Log(context.Background(), level, msg, args...)
	}
}
