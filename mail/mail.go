// Package mail sends transactional email through Resend's HTTP API. Message
// bodies are built by the caller (services) with html/template, so every
// value typed by a visitor is escaped.
package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// Message is one email.
type Message struct {
	From    string
	To      []string
	ReplyTo string
	Subject string
	HTML    string
}

// Sender sends a message.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Resend sends through https://api.resend.com.
type Resend struct {
	APIKey   string
	Endpoint string // default https://api.resend.com/emails
	Client   *http.Client
}

// Send posts the message; any non-2xx answer is an error.
func (r *Resend) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(map[string]any{
		"from": m.From, "to": m.To, "subject": m.Subject, "html": m.HTML, "reply_to": m.ReplyTo,
	})
	if err != nil {
		return err
	}
	endpoint := r.Endpoint
	if endpoint == "" {
		endpoint = "https://api.resend.com/emails"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend: status %d: %s", resp.StatusCode, bytes.TrimSpace(detail))
	}
	return nil
}

// Log "sends" by logging recipient and subject only (development, when no
// RESEND_API_KEY is set). Bodies are not logged: they hold visitors' messages.
type Log struct{ Logger *slog.Logger }

func (l Log) Send(_ context.Context, m Message) error {
	l.Logger.Info("email not sent (no RESEND_API_KEY)", "to", m.To, "subject", m.Subject)
	return nil
}

// Off reports that Log sends nothing, so what keeps a sent email can say so.
func (Log) Off() bool { return true }

// IsOff reports whether s only pretends to send (Log).
func IsOff(s Sender) bool {
	o, ok := s.(interface{ Off() bool })
	return ok && o.Off()
}
