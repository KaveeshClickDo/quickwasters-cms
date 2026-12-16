package services

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strings"
	"time"

	"quickwasters-cms/mail"
)

// StaffMail emails staff the links that set their password.
type StaffMail struct {
	Mail    mail.Sender
	From    string // the address the emails come from
	SiteURL string // where the links point: the admin is at SiteURL + "/admin"
	TZ      *time.Location
}

// Invite is an invite email's details.
type Invite struct {
	To, Name  string
	Role      string // the role's name: "Office"
	Uses      string // what the role uses: "the dashboard and the enquiry inbox"
	InvitedBy string
	Token     string
	Ends      time.Time
}

// InviteURL is the address an invite's token opens.
func (s *StaffMail) InviteURL(token string) string {
	return strings.TrimRight(s.SiteURL, "/") + "/admin/invite/" + token
}

// InviteSubject is the invite email's subject.
const InviteSubject = "Your invite to the Quick Wasters admin"

// SendInvite emails a member of staff their invite link.
func (s *StaffMail) SendInvite(ctx context.Context, inv Invite) error {
	if s.From == "" {
		return fmt.Errorf("staff email is not configured")
	}
	html, err := InviteHTML(inv, s.InviteURL(inv.Token), s.TZ)
	if err != nil {
		return err
	}
	return s.Mail.Send(ctx, mail.Message{From: s.From, To: []string{inv.To}, Subject: InviteSubject, HTML: html})
}

var inviteEmail = template.Must(template.New("i").Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Your invite to the Quick Wasters admin</title>
` + emailStyle + `
</head><body><div class="container">
<h1>Your invite to the Quick Wasters admin</h1>
<div class="content">
<p>Dear {{ .I.Name }},</p>
<p>{{ .I.InvitedBy }} has invited you to the Quick Wasters admin, with the {{ .I.Role }} role: {{ .I.Uses }}.</p>
<p><a href="{{ .URL }}" style="display:inline-block;padding:12px 20px;background-color:#0b7b27;color:#ffffff;text-decoration:none;font-weight:bold;border-radius:6px">Set your password</a></p>
<p>Or copy this address into your browser:<br>{{ .URL }}</p>
<p>The link works once, until {{ .Ends }}. If it has ended, ask {{ .I.InvitedBy }} for a new invite.</p>
<p>If you didn't expect this email, you can ignore it.</p>
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>`))

// InviteHTML is the invite email: who invited the person, with which role, and the link to set their password.
func InviteHTML(inv Invite, link string, tz *time.Location) (string, error) {
	if tz == nil {
		tz = time.UTC
	}
	var b bytes.Buffer
	err := inviteEmail.Execute(&b, map[string]any{"I": inv, "URL": link, "Ends": inv.Ends.In(tz).Format("2 January 2006 at 15:04")})
	return b.String(), err
}

// Reset is a password reset email's details.
type Reset struct {
	To, Name string
	Token    string
	Ends     time.Time
}

// ResetURL is the address a reset's token opens.
func (s *StaffMail) ResetURL(token string) string {
	return strings.TrimRight(s.SiteURL, "/") + "/admin/reset/" + token
}

// ResetSubject is the reset email's subject.
const ResetSubject = "Choose a new password for the Quick Wasters admin"

// SendReset emails a member of staff a link to choose a new password.
func (s *StaffMail) SendReset(ctx context.Context, r Reset) error {
	if s.From == "" {
		return fmt.Errorf("staff email is not configured")
	}
	tz := s.TZ
	if tz == nil {
		tz = time.UTC
	}
	var b bytes.Buffer
	if err := resetEmail.Execute(&b, map[string]any{"R": r, "URL": s.ResetURL(r.Token), "Ends": r.Ends.In(tz).Format("2 January 2006 at 15:04")}); err != nil {
		return err
	}
	return s.Mail.Send(ctx, mail.Message{From: s.From, To: []string{r.To}, Subject: ResetSubject, HTML: b.String()})
}

var resetEmail = template.Must(template.New("r").Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Choose a new password</title>
` + emailStyle + `
</head><body><div class="container">
<h1>Choose a new password</h1>
<div class="content">
<p>Dear {{ .R.Name }},</p>
<p>Someone asked for a link to choose a new password for your Quick Wasters admin account. If it was you, use this link:</p>
<p><a href="{{ .URL }}" style="display:inline-block;padding:12px 20px;background-color:#0b7b27;color:#ffffff;text-decoration:none;font-weight:bold;border-radius:6px">Choose a new password</a></p>
<p>Or copy this address into your browser:<br>{{ .URL }}</p>
<p>The link works once, until {{ .Ends }}. Choosing a new password signs you out everywhere else.</p>
<p>If you didn't ask, you can ignore this email: your password stays as it is.</p>
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>`))
