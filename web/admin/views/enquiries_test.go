package views

import (
	"testing"
	"time"

	"quickwasters-cms/repository"
)

func TestEnquiryLinks(t *testing.T) {
	for phone, want := range map[string]string{
		"07554 002511":        "tel:07554002511",
		"+44 7554 002511":     "tel:07554002511",
		"+44 (0)20 3538 0765": "tel:02035380765",
		"0044 20 3538 0765":   "tel:02035380765",
		"020-3538-0765":       "tel:02035380765",
		"none":                "",
		"":                    "",
	} {
		if got := string(TelURL(phone)); got != want {
			t.Errorf("TelURL(%q) = %q, want %q", phone, got, want)
		}
	}
	if got := string(MailtoURL("jane@example.com", "Re: Quote request 12")); got != "mailto:jane@example.com?subject=Re%3A%20Quote%20request%2012" {
		t.Errorf("mailto: %q", got)
	}
	// A "?" in the address can't start a query that adds recipients.
	if got := string(MailtoURL("a@b.co?bcc=x@y.z", "Hi")); got != "mailto:a@b.co%3Fbcc=x@y.z?subject=Hi" {
		t.Errorf("mailto with a question mark: %q", got)
	}
	for p, want := range map[string]string{"/quote-price/": "/quote-price/", "//evil.example/": "", "https://evil.example/": "", "javascript:alert(1)": "", "": "", "/a b/": ""} {
		if got := string(SitePath(p)); got != want {
			t.Errorf("SitePath(%q) = %q, want %q", p, got, want)
		}
	}
	if got := InboxURL("", "", "", "", 1); got != "/admin/enquiries" {
		t.Errorf("InboxURL: %q", got)
	}
	if got := InboxURL("new", "quote", "", "n12 9py", 3); got != "/admin/enquiries?kind=quote&page=3&q=n12+9py&status=new" {
		t.Errorf("InboxURL: %q", got)
	}
	if got := InboxURL("", "", "Kensington and Chelsea", "", 2); got != "/admin/enquiries?borough=Kensington+and+Chelsea&page=2" {
		t.Errorf("InboxURL with a borough: %q", got)
	}
}

func TestEnquirySummary(t *testing.T) {
	r := repository.AdminEnquiryRow{Message: "Gate code\nis 4", Answers: []repository.Answer{{Q: "Where?", A: "Front garden"}, {Q: "Parking", A: "Driveway"}, {Q: "More", A: "Third"}}}
	if got := EnquirySummary(r); got != "Front garden · Driveway · Gate code is 4" {
		t.Errorf("summary: %q", got)
	}
	if got := EnquirySummary(repository.AdminEnquiryRow{}); got != "" {
		t.Errorf("empty summary: %q", got)
	}
	if StatusOf("price_sent").Label != "Price emailed" || KindLabel("data_request") != "Data request" || KindLabel("trade") != "Trade enquiry" {
		t.Error("labels")
	}
}

// The inbox says when an enquiry came as minutes ago within the hour, then Today and Yesterday in London, then the date.
func TestReceivedDay(t *testing.T) {
	now := time.Date(2027, 1, 1, 10, 30, 0, 0, time.UTC) // 10:30 in London (GMT)
	Now = func() time.Time { return now }
	t.Cleanup(func() { Now = time.Now })
	for _, tc := range []struct {
		ago  time.Duration
		want string
	}{
		{20 * time.Second, "Just now"},
		{90 * time.Second, "1 min ago"},
		{59 * time.Minute, "59 min ago"},
		{61 * time.Minute, "Today"},
		{10*time.Hour + 29*time.Minute, "Today"},
		{10*time.Hour + 31*time.Minute, "Yesterday"},
		{34 * time.Hour, "Yesterday"},
		{35 * time.Hour, "30 Dec 2026"},
		{-time.Minute, "Today"}, // a clock a little ahead still counts as today
	} {
		if got := ReceivedDay(now.Add(-tc.ago)); got != tc.want {
			t.Errorf("%v ago: %q, want %q", tc.ago, got, tc.want)
		}
	}
	// In summer London is an hour ahead: 00:15 there on 2 July is still 1 July in UTC, but today in London at 02:30.
	now = time.Date(2027, 7, 2, 1, 30, 0, 0, time.UTC)
	if got := ReceivedDay(time.Date(2027, 7, 1, 23, 15, 0, 0, time.UTC)); got != "Today" {
		t.Errorf("summer: %q", got)
	}
}
