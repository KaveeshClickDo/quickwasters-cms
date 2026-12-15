package views

import (
	"testing"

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
