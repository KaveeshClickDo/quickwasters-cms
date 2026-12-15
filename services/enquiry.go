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
	To   string
	From string
	TZ   *time.Location
	Log  *slog.Logger
}

// Notify sends both emails. The enquiry is kept already, so a failure here
// loses nothing: the error says only that the office wasn't told.
func (s *Enquiries) Notify(ctx context.Context, e Enquiry) error {
	if s.To == "" || s.From == "" {
		return fmt.Errorf("enquiry email is not configured")
	}
	if s.TZ != nil {
		e.When = e.When.In(s.TZ)
	}
	office, err := EnquiryOfficeHTML(e)
	if err != nil {
		return err
	}
	if err := s.Mail.Send(ctx, mail.Message{
		From: s.From, To: []string{s.To}, ReplyTo: e.Email,
		Subject: fmt.Sprintf("%s %d from %s", e.Form, e.Number, e.Name), HTML: office,
	}); err != nil {
		return fmt.Errorf("enquiry %d to the office: %w", e.Number, err)
	}
	receipt, err := EnquiryConfirmationHTML(e)
	if err == nil {
		err = s.Mail.Send(ctx, mail.Message{
			From: s.From, To: []string{e.Email}, ReplyTo: s.To,
			Subject: fmt.Sprintf("We've received your %s (%d)", strings.ToLower(e.Form), e.Number), HTML: receipt,
		})
	}
	if err != nil && s.Log != nil {
		s.Log.Warn("enquiry confirmation not sent", "enquiry", e.Number, "err", err)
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
