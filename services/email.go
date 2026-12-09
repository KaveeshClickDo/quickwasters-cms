// Package services holds the business logic that writes: contact messages
// and image uploads. Transactional email bodies live here (the one place Go
// writes HTML), built with html/template so visitor input is always escaped.
package services

import (
	"bytes"
	"html/template"
	"strings"
	"time"
)

// ContactMessage is a validated contact form.
type ContactMessage struct {
	FirstName, LastName, Email, Phone, Subject, Message string
}

const emailStyle = `<style>body{font-family:Arial,sans-serif;line-height:1.6;color:#333}.container{max-width:600px;margin:0 auto;padding:20px}.content{padding:20px;background-color:#f9f9f9}.field{margin-bottom:15px}.label{font-weight:bold;color:#555}.value{margin-top:5px;padding:10px;background-color:#fff;border-left:4px solid #555}.footer{padding:20px;color:#666;font-size:14px}</style>`

var contactNotification = template.Must(template.New("n").Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>New contact form message</title>
` + emailStyle + `
</head><body><div class="container">
<h1>New contact form message</h1>
<div class="content">
<div class="field"><div class="label">Name:</div><div class="value">{{ .M.FirstName }} {{ .M.LastName }}</div></div>
<div class="field"><div class="label">Email:</div><div class="value">{{ .M.Email }}</div></div>
{{ with .M.Phone }}<div class="field"><div class="label">Phone:</div><div class="value">{{ . }}</div></div>{{ end }}
<div class="field"><div class="label">Subject:</div><div class="value">{{ .M.Subject }}</div></div>
<div class="field"><div class="label">Message:</div><div class="value">{{ range $i, $l := .Lines }}{{ if $i }}<br>{{ end }}{{ $l }}{{ end }}</div></div>
</div>
<div class="footer"><p>Sent from the contact form on the Quick Wasters website. Reply to this email to answer the customer.</p></div>
</div></body></html>`))

var contactConfirmation = template.Must(template.New("c").Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Thank you for contacting Quick Wasters</title>
` + emailStyle + `
</head><body><div class="container">
<h1>Thank you for contacting Quick Wasters</h1>
<div class="content">
<p>Dear {{ .M.FirstName }},</p>
<p>We have received your message and will get back to you as soon as we can.</p>
<div class="field"><div class="label">Subject:</div><div class="value">{{ .M.Subject }}</div></div>
<div class="field"><div class="label">Sent:</div><div class="value">{{ .When }}</div></div>
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>`))

// ContactNotificationHTML is the email to the office.
func ContactNotificationHTML(m ContactMessage) (string, error) {
	var b bytes.Buffer
	err := contactNotification.Execute(&b, map[string]any{"M": m, "Lines": strings.Split(m.Message, "\n")})
	return b.String(), err
}

// ContactConfirmationHTML is the receipt sent to the visitor; now is in the site's time zone.
func ContactConfirmationHTML(m ContactMessage, now time.Time) (string, error) {
	var b bytes.Buffer
	err := contactConfirmation.Execute(&b, map[string]any{"M": m, "When": now.Format("2 January 2006 at 15:04")})
	return b.String(), err
}
