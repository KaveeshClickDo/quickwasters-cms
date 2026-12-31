package services

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strings"

	"quickwasters-cms/mail"
)

// ReplyEmail is a message the office writes to a customer from the enquiry's
// page: any reply, not only a price.
type ReplyEmail struct {
	Number  int64  // the enquiry's reference
	Name    string // the customer's name
	Email   string // where it goes
	Subject string
	Message string // the office's words, which may run over several paragraphs
	SentBy  string // the staff member who sends it, for the enquiry's history
}

// ReplySubject is a reply's subject, which the office may change.
func ReplySubject(number int64) string {
	return fmt.Sprintf("Your enquiry with Quick Wasters (reference %d)", number)
}

// SendReply emails the office's message to the customer from the site's
// address, with replies going to the office, and keeps it for the enquiry's
// history.
func (s *Enquiries) SendReply(ctx context.Context, p ReplyEmail) error {
	if s.From == "" {
		return fmt.Errorf("enquiry email is not configured")
	}
	if p.Email == "" {
		return fmt.Errorf("enquiry %d has no email address", p.Number)
	}
	html, err := ReplyHTML(p)
	if err != nil {
		return err
	}
	return s.send(ctx, p.Number, "reply", p.SentBy, mail.Message{
		From: s.From, To: []string{p.Email}, ReplyTo: s.replyTo(ctx),
		Subject: strings.TrimSpace(p.Subject), HTML: html,
	})
}

var replyEmail = template.Must(template.New("r").Funcs(emailFuncs).Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>{{ .P.Subject }}</title>
` + emailStyle + `
</head><body><div class="container">
<div class="content">
<p>Dear {{ .P.Name }},</p>
{{ range .Paragraphs }}<p>{{ range $i, $l := lines . }}{{ if $i }}<br>{{ end }}{{ $l }}{{ end }}</p>
{{ end }}<p>Your reference is {{ .P.Number }}.</p>
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>`))

// ReplyHTML is the reply email: the office's message, a paragraph for each
// blank-line break, then the reference.
func ReplyHTML(p ReplyEmail) (string, error) {
	p.Name = greetingName(p.Name)
	var b bytes.Buffer
	err := replyEmail.Execute(&b, map[string]any{"P": p, "Paragraphs": paragraphs(p.Message)})
	return b.String(), err
}
