// Package services holds the business logic that writes: enquiries' emails
// and image uploads. Transactional email bodies live here (the one place Go
// writes HTML), built with html/template so visitor input is always escaped.
package services

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"strings"
	"time"

	"quickwasters-cms/mail"
)

// Field is one answer of an enquiry as its emails show it: the question as
// the form asks it, and the answer (which may run over several lines).
type Field struct {
	Label, Value string
}

// Enquiry is a kept enquiry, for its emails.
type Enquiry struct {
	Number  int64  // the reference: "1042"
	Form    string // what was sent, in words: "Quote request"
	Name    string
	Email   string
	Fields  []Field // every answer, in the form's order
	Borough string  // the postcode's borough, when found; only the office's email shows it
	Files   int     // photos and videos kept with it
	Page    string  // the page it was sent from
	When    time.Time
}

// Enquiries sends the emails about an enquiry: every answer to the office (it
// must go) and a confirmation to the visitor (best effort).
type Enquiries struct {
	Mail mail.Sender
	To   string // the office's address when Office gives none (the server's CONTACT_TO_EMAIL)
	// Office gives where the forms' emails go, as the owner set it in the admin; nil or none: To.
	Office func(ctx context.Context) []string
	From   string
	TZ     *time.Location
	Log    *slog.Logger
	Emails EmailLog         // keeps each email for the enquiry's history; nil keeps none
	Now    func() time.Time // nil: time.Now
}

// office is where the office's emails go: the addresses set in the admin, or To.
func (s *Enquiries) office(ctx context.Context) []string {
	if s.Office != nil {
		if a := s.Office(ctx); len(a) > 0 {
			return a
		}
	}
	if s.To == "" {
		return nil
	}
	return []string{s.To}
}

// replyTo is the address a customer's reply goes to: the office's first.
func (s *Enquiries) replyTo(ctx context.Context) string {
	if a := s.office(ctx); len(a) > 0 {
		return a[0]
	}
	return ""
}

func (s *Enquiries) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SentEmail is an email about an enquiry as it was sent, for the enquiry's
// history. Status is "sent", "pending" (a form's email that couldn't be sent,
// tried again at NextAttempt by the Outbox; Error says why), "failed" (Error
// says why) or "skipped" (emails are switched off on this server).
type SentEmail struct {
	Number                     int64
	Kind                       string // office, confirmation, price or reply
	To, ReplyTo, Subject, HTML string
	Text                       string // the body as text
	Status, Error              string
	SentBy                     string // the staff member's ID; "" for the emails a form sends
	NextAttempt                time.Time
}

// EmailLog keeps the emails about enquiries (the database's outbox).
type EmailLog interface {
	LogEnquiryEmail(ctx context.Context, e SentEmail) error
}

// send sends one email about an enquiry and keeps it for the enquiry's
// history, whether it went or not. A form's email (sentBy "") that couldn't
// be sent is kept as pending, for the Outbox to try again, as nobody is
// waiting on it; one a person sends is told at once. Keeping it is best
// effort: the email matters more than its copy.
func (s *Enquiries) send(ctx context.Context, number int64, kind, sentBy string, m mail.Message) error {
	err := s.Mail.Send(ctx, m)
	if s.Emails == nil {
		return err
	}
	rec := SentEmail{Number: number, Kind: kind, To: strings.Join(m.To, ", "), ReplyTo: m.ReplyTo, Subject: m.Subject,
		HTML: m.HTML, Text: PlainText(m.HTML), Status: "sent", SentBy: sentBy}
	switch {
	case err != nil && sentBy == "":
		rec.Status, rec.Error, rec.NextAttempt = "pending", err.Error(), s.now().Add(RetryDelay(1))
	case err != nil:
		rec.Status, rec.Error = "failed", err.Error()
	case mail.IsOff(s.Mail):
		rec.Status = "skipped"
	}
	// Kept even when the request that sent it has just ended.
	if lerr := s.Emails.LogEnquiryEmail(context.WithoutCancel(ctx), rec); lerr != nil && s.Log != nil {
		s.Log.Warn("enquiry email not kept for its history", "enquiry", number, "kind", kind, "err", lerr)
	}
	return err
}

// Notify sends both emails, each on its own: one that can't be sent is tried
// again later (see send). The enquiry is kept already, so a failure here loses
// nothing: the error says only that the office wasn't told yet.
func (s *Enquiries) Notify(ctx context.Context, e Enquiry) error {
	inbox := s.office(ctx)
	if len(inbox) == 0 || s.From == "" {
		return fmt.Errorf("enquiry email is not configured")
	}
	if s.TZ != nil {
		e.When = e.When.In(s.TZ)
	}
	office, err := EnquiryOfficeHTML(e)
	if err != nil {
		return err
	}
	officeErr := s.send(ctx, e.Number, "office", "", mail.Message{
		From: s.From, To: inbox, ReplyTo: e.Email,
		Subject: fmt.Sprintf("%s %d from %s", e.Form, e.Number, e.Name), HTML: office,
	})
	receipt, err := EnquiryConfirmationHTML(e)
	if err == nil {
		err = s.send(ctx, e.Number, "confirmation", "", mail.Message{
			From: s.From, To: []string{e.Email}, ReplyTo: inbox[0],
			Subject: fmt.Sprintf("We've received your %s (%d)", strings.ToLower(e.Form), e.Number), HTML: receipt,
		})
	}
	if err != nil && s.Log != nil {
		s.Log.Warn("enquiry confirmation not sent", "enquiry", e.Number, "err", err)
	}
	if officeErr != nil {
		return fmt.Errorf("enquiry %d to the office: %w", e.Number, officeErr)
	}
	return nil
}

const emailStyle = `<style>body{font-family:Arial,sans-serif;line-height:1.6;color:#333}.container{max-width:600px;margin:0 auto;padding:20px}.content{padding:20px;background-color:#f9f9f9}.field{margin-bottom:15px}.label{font-weight:bold;color:#555}.value{margin-top:5px;padding:10px;background-color:#fff;border-left:4px solid #555}.footer{padding:20px;color:#666;font-size:14px}</style>`

const emailFields = `{{ range .Fields }}<div class="field"><div class="label">{{ .Label }}:</div><div class="value">{{ range $i, $l := lines .Value }}{{ if $i }}<br>{{ end }}{{ $l }}{{ end }}</div></div>
{{ end }}`

var emailFuncs = template.FuncMap{"lines": func(s string) []string { return strings.Split(s, "\n") }}

var enquiryOffice = template.Must(template.New("o").Funcs(emailFuncs).Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>{{ .E.Form }} {{ .E.Number }}</title>
` + emailStyle + `
</head><body><div class="container">
<h1>{{ .E.Form }} {{ .E.Number }}</h1>
<div class="content">
{{ template "fields" .E }}{{ with .E.Borough }}<div class="field"><div class="label">Borough:</div><div class="value">{{ . }}</div></div>{{ end }}{{ with .E.Files }}<div class="field"><div class="label">Photos and videos:</div><div class="value">{{ . }} kept with the enquiry in the CMS</div></div>{{ end }}
</div>
<div class="footer"><p>Sent from {{ .E.Page }} on the Quick Wasters website on {{ .When }}. Reply to this email to answer the customer.</p></div>
</div></body></html>{{ define "fields" }}` + emailFields + `{{ end }}`))

var enquiryConfirmation = template.Must(template.New("c").Funcs(emailFuncs).Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Thank you for contacting Quick Wasters</title>
` + emailStyle + `
</head><body><div class="container">
<h1>Thank you for contacting Quick Wasters</h1>
<div class="content">
<p>Dear {{ .E.Name }},</p>
<p>We have received your {{ .Lower }} and will get back to you as soon as we can. Your reference is {{ .E.Number }}.</p>
<p>This is what you sent us on {{ .When }}:</p>
{{ template "fields" .E }}{{ with .E.Files }}<div class="field"><div class="label">Photos and videos:</div><div class="value">{{ . }}</div></div>{{ end }}
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>{{ define "fields" }}` + emailFields + `{{ end }}`))

func enquiryData(e Enquiry) map[string]any {
	return map[string]any{"E": e, "Lower": strings.ToLower(e.Form), "When": e.When.Format("2 January 2006 at 15:04")}
}

// EnquiryOfficeHTML is the email to the office, with every answer.
func EnquiryOfficeHTML(e Enquiry) (string, error) {
	var b bytes.Buffer
	err := enquiryOffice.Execute(&b, enquiryData(e))
	return b.String(), err
}

// EnquiryConfirmationHTML is the confirmation sent to the visitor; e.When is
// in the site's time zone.
func EnquiryConfirmationHTML(e Enquiry) (string, error) {
	var b bytes.Buffer
	err := enquiryConfirmation.Execute(&b, enquiryData(e))
	return b.String(), err
}
