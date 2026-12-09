package services

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"quickwasters-cms/mail"
)

// Contact sends contact form messages: a notification to the office (it must
// succeed) and a receipt to the visitor (best effort).
type Contact struct {
	Mail mail.Sender
	To   string
	From string
	TZ   *time.Location
	Log  *slog.Logger
}

// Send delivers a validated message.
func (c *Contact) Send(ctx context.Context, m ContactMessage) error {
	if c.To == "" || c.From == "" {
		return fmt.Errorf("contact email is not configured")
	}
	body, err := ContactNotificationHTML(m)
	if err != nil {
		return err
	}
	if err := c.Mail.Send(ctx, mail.Message{
		From: c.From, To: []string{c.To}, ReplyTo: m.Email,
		Subject: "Contact form: " + m.Subject, HTML: body,
	}); err != nil {
		return fmt.Errorf("contact notification: %w", err)
	}
	now := time.Now()
	if c.TZ != nil {
		now = now.In(c.TZ)
	}
	receipt, err := ContactConfirmationHTML(m, now)
	if err == nil {
		err = c.Mail.Send(ctx, mail.Message{
			From: c.From, To: []string{m.Email}, ReplyTo: c.To,
			Subject: "Thank you for contacting Quick Wasters", HTML: receipt,
		})
	}
	if err != nil && c.Log != nil {
		c.Log.Warn("contact receipt not sent", "err", err)
	}
	return nil
}
