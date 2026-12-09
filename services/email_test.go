package services

import (
	"strings"
	"testing"
	"time"
)

func TestContactEmailsEscapeInput(t *testing.T) {
	m := ContactMessage{FirstName: `<b>Eve</b>`, LastName: "X", Email: "eve@example.com", Subject: `<script>alert(1)</script>`, Message: "line one\n<img src=x onerror=alert(1)>"}
	n, err := ContactNotificationHTML(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<b>Eve</b>", "<script>", "<img src=x"} {
		if strings.Contains(n, bad) {
			t.Errorf("notification contains %q", bad)
		}
	}
	if !strings.Contains(n, "line one<br>&lt;img") {
		t.Errorf("message lines not joined with <br>: %s", n)
	}
	c, err := ContactConfirmationHTML(m, time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC))
	if err != nil || strings.Contains(c, "<script>") || strings.Contains(c, "<b>Eve") || !strings.Contains(c, "30 November 2026 at 14:05") {
		t.Fatalf("confirmation: %v\n%s", err, c)
	}
}
