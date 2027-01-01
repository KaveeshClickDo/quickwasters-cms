//go:build pg

package admin

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The sending log lists every email newest first, with what became of each and Try again for a form's email that
// wasn't sent; the enquiry's page says when one waiting is tried next; Try again brings it forward from either page,
// but not an email a person sent; and the dashboard says when the forms' emails wait or couldn't be sent.
func TestSendingLog(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	quote := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com"})
	page := views.EnquiryURL(quote)
	next := time.Date(2030, 1, 2, 15, 4, 0, 0, time.UTC)
	for _, m := range []repository.EnquiryEmailIn{
		{Number: quote, Kind: "office", To: "office@example.test", Subject: "Quote request 1 from Jane Smith", Text: "Full name:\nJane Smith",
			Status: repository.EmailPending, Error: "the email service is down", NextAttempt: next},
		{Number: quote, Kind: "confirmation", To: "jane@example.com", Subject: "We've received your quote request", Text: "Your reference is 1.",
			Status: repository.EmailFailed, Error: "the address was refused"},
		{Number: quote, Kind: "price", To: "jane@example.com", Subject: "Your quote from Quick Wasters (reference 1)", Text: "Our price:\n£90",
			Status: repository.EmailFailed, Error: "the email service said no", SentBy: e.admin.ID},
	} {
		if err := e.store.LogEnquiryEmail(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	// Kept in one transaction, the three share a time, so they're found by kind.
	byKind := func() map[string]repository.EnquiryEmail {
		emails, err := e.store.AdminEnquiryEmails(ctx, quote)
		if err != nil || len(emails) != 3 {
			t.Fatalf("%d emails, %v", len(emails), err)
		}
		out := map[string]repository.EnquiryEmail{}
		for _, m := range emails {
			out[m.Kind] = m
		}
		return out
	}
	kinds := byKind()
	office, confirmation, price := kinds["office"].ID, kinds["confirmation"].ID, kinds["price"].ID
	waiting := "Not sent yet, tried once: it&#39;s tried again at 15:04 on 2 Jan 2030. The last try: the email service is down"

	log := e.get("/admin/emails")
	expect(t, "the log", log, 200, "<h1", "Sent emails", "3 emails", "Sending again", waiting, "Quote request 1 from Jane Smith",
		"the address was refused", "Your quote from Quick Wasters (reference 1)", "Sent by Ada", `href="`+page+`"`)
	if n := strings.Count(log.Body.String(), "Try again now"); n != 2 {
		t.Errorf("Try again on %d emails, want 2: the form's two", n)
	}
	expect(t, "waiting", e.get("/admin/emails?status=pending"), 200, "1 email", "Quote request 1 from Jane Smith")
	if body := e.get("/admin/emails?status=pending").Body.String(); strings.Contains(body, "Your quote from") {
		t.Error("the price listed among the emails waiting")
	}
	expect(t, "prices", e.get("/admin/emails?kind=price"), 200, "1 email", "Your quote from Quick Wasters (reference 1)")
	expect(t, "an odd filter shows all", e.get("/admin/emails?status=bounced"), 200, "3 emails")
	expect(t, "the dashboard", e.get("/admin"), 200, "1 email from the forms couldn&#39;t be sent yet", `href="/admin/emails?status=pending"`,
		"1 email from the forms couldn&#39;t be sent this week, after every try.", `href="/admin/emails?status=failed"`)
	expect(t, "the enquiry", e.get(page), 200, "Sending again", waiting, `hx-post="`+page+"/emails/"+office+`/retry"`,
		`hx-post="`+page+"/emails/"+confirmation+`/retry"`)
	if strings.Contains(e.get(page).Body.String(), "/emails/"+price+"/retry") {
		t.Error("Try again on the price a person sent")
	}

	// From the enquiry's page: its emails again, the confirmation waiting, and the change log says who asked.
	w := e.do("POST", page+"/emails/"+confirmation+"/retry", nil)
	expect(t, "tried again", w, 200, `id="enquiry-timeline"`, `hx-target="#enquiry-timeline"`)
	if !strings.Contains(w.Header().Get("HX-Trigger"), "It will be tried again within a minute.") {
		t.Errorf("toast: %q", w.Header().Get("HX-Trigger"))
	}
	if got := byKind()["confirmation"].Status; got != repository.EmailPending {
		t.Errorf("the confirmation is %s", got)
	}
	var summary string
	if err := e.tx.QueryRow(ctx, "select summary from audit_log where action = 'enquiry.email_retry' order by at desc limit 1").Scan(&summary); err != nil ||
		summary != "Had the customer's confirmation of enquiry "+strconv.FormatInt(quote, 10)+" tried again" {
		t.Errorf("change log: %q %v", summary, err)
	}

	// From the log: back to the page it was on, and only to the log.
	for back, want := range map[string]string{"/admin/emails?status=pending": "/admin/emails?status=pending", "https://example.com/": "/admin/emails"} {
		w := e.do("POST", page+"/emails/"+office+"/retry", map[string][]string{"from": {"log"}, "back": {back}})
		if w.Code != 204 || w.Header().Get("HX-Redirect") != want {
			t.Errorf("back %q: %d to %q", back, w.Code, w.Header().Get("HX-Redirect"))
		}
	}

	// Not an email a person sent, nor another enquiry's.
	expect(t, "a price", e.do("POST", page+"/emails/"+price+"/retry", nil), 404)
	expect(t, "another enquiry's", e.do("POST", views.EnquiryURL(quote+1)+"/emails/"+office+"/retry", nil), 404)
}

// The sending log: a search by the address an email went to, each email naming its enquiry with a link, and a sent one
// marked with a green badge like the others' colours.
func TestSentEmailsSearchAndEnquiry(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	quote := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com"})
	contact := e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "Bob Other", Email: "bob@example.com", Message: "Hi", SourcePage: "/contact-us/"})
	for _, m := range []repository.EnquiryEmailIn{
		{Number: quote, Kind: "confirmation", To: "jane@example.com", Subject: "Zq to Jane", Text: "Hello", Status: repository.EmailSent},
		{Number: contact, Kind: "confirmation", To: "bob@example.com", Subject: "Zq to Bob", Text: "Hello", Status: repository.EmailSent},
	} {
		if err := e.store.LogEnquiryEmail(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	w := e.get("/admin/emails?q=JANE%40example")
	expect(t, "searched", w, 200, "Zq to Jane", "1 email", `<a class="email-enquiry" href="/admin/enquiries/`+strconv.FormatInt(quote, 10)+`">Quote request `+strconv.FormatInt(quote, 10)+`</a>`,
		`<span class="badge badge-success">Sent</span>`, `name="q" value="JANE@example"`)
	if strings.Contains(w.Body.String(), "Zq to Bob") {
		t.Error("the search shows an email to another address")
	}
	expect(t, "a search keeps its pages", e.get("/admin/emails?q=zq-none"), 200, "No matches", "Try another search, status or kind.")
	expect(t, "a % is a %", e.get("/admin/emails?q=%25"), 200, "No matches")
}
