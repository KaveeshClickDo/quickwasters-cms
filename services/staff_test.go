package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/mail"
)

type keptMail struct{ msgs []mail.Message }

func (k *keptMail) Send(_ context.Context, m mail.Message) error {
	k.msgs = append(k.msgs, m)
	return nil
}

// The invite email names who invited the person and with which role, links to the invite once as a button and once
// as text, and says when the link ends, in London time; what staff typed is escaped.
func TestInviteEmail(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no time zone data")
	}
	sent := &keptMail{}
	s := &StaffMail{Mail: sent, From: "website@example.test", SiteURL: "https://www.example.test/", TZ: london}
	ends := time.Date(2026, 12, 23, 13, 43, 0, 0, time.UTC)
	err = s.SendInvite(context.Background(), Invite{To: "olive@example.test", Name: "Olive <b>Office</b>", Role: "Office",
		Uses: "the dashboard and the enquiry inbox", InvitedBy: "Ada", Token: "TOKEN123", Ends: ends})
	if err != nil || len(sent.msgs) != 1 {
		t.Fatalf("sent %d: %v", len(sent.msgs), err)
	}
	m := sent.msgs[0]
	if m.From != "website@example.test" || len(m.To) != 1 || m.To[0] != "olive@example.test" || m.Subject != InviteSubject {
		t.Fatalf("message %+v", m)
	}
	for _, want := range []string{
		"Dear Olive &lt;b&gt;Office&lt;/b&gt;,",
		"Ada has invited you to the Quick Wasters admin, with the Office role: the dashboard and the enquiry inbox.",
		`href="https://www.example.test/admin/invite/TOKEN123"`,
		"<br>https://www.example.test/admin/invite/TOKEN123</p>",
		"until 23 December 2026 at 13:43",
	} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("email lacks %q", want)
		}
	}
	if strings.Contains(m.HTML, "\u2014") {
		t.Error("a long dash in the email")
	}
	if err := (&StaffMail{Mail: sent}).SendInvite(context.Background(), Invite{To: "x@example.test"}); err == nil {
		t.Error("sent with no from address")
	}
}

// The reset email links to the reset, once as a button and once as text, says when the link ends and that ignoring
// it keeps the password.
func TestResetEmail(t *testing.T) {
	sent := &keptMail{}
	s := &StaffMail{Mail: sent, From: "website@example.test", SiteURL: "https://www.example.test"}
	err := s.SendReset(context.Background(), Reset{To: "ada@example.test", Name: "Ada", Token: "TOKEN456", Ends: time.Date(2026, 12, 16, 15, 4, 0, 0, time.UTC)})
	if err != nil || len(sent.msgs) != 1 || sent.msgs[0].Subject != ResetSubject || sent.msgs[0].To[0] != "ada@example.test" {
		t.Fatalf("sent %+v: %v", sent.msgs, err)
	}
	for _, want := range []string{"Dear Ada,", `href="https://www.example.test/admin/reset/TOKEN456"`, "<br>https://www.example.test/admin/reset/TOKEN456</p>",
		"until 16 December 2026 at 15:04", "your password stays as it is"} {
		if !strings.Contains(sent.msgs[0].HTML, want) {
			t.Errorf("email lacks %q", want)
		}
	}
}
