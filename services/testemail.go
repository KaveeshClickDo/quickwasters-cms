package services

import (
	"context"
	"fmt"
	"html/template"
	"strings"

	"quickwasters-cms/mail"
)

// SendTest emails a test from the admin's Settings to the addresses the forms' emails go to, so the owner sees they
// arrive: by names who asked.
func (s *Enquiries) SendTest(ctx context.Context, to []string, by string) error {
	if len(to) == 0 || s.From == "" {
		return fmt.Errorf("email is not set up on this server")
	}
	var b strings.Builder
	if err := testEmail.Execute(&b, struct{ By, To string }{by, strings.Join(to, ", ")}); err != nil {
		return err
	}
	return s.Mail.Send(ctx, mail.Message{From: s.From, To: to, Subject: "A test email from the Quick Wasters website", HTML: b.String()})
}

var testEmail = template.Must(template.New("test").Parse(`<!DOCTYPE html><html><head><meta charset="utf-8">` + emailStyle + `</head><body><div class="container"><div class="content">
<p>This is a test from the website's admin, sent by {{.By}} from Settings.</p>
<p>Quote requests, contact messages and data requests from the website's forms come to {{.To}}.</p>
</div></div></body></html>`))
