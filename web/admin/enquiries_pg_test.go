//go:build pg

package admin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/web/admin/views"
)

// enquiry keeps an enquiry as a website form does and returns its number.
func (e *env) enquiry(in repository.EnquiryInput) int64 {
	e.t.Helper()
	n, err := e.store.CreateEnquiry(context.Background(), in)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// exec runs SQL in the test's transaction.
func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.tx.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

// get opens an admin page as a browser does, without HTMX.
func (e *env) get(path string, header ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

// threeEnquiries keeps a quote (the oldest), a contact message and a spam
// message, and returns their numbers.
func (e *env) threeEnquiries() (quote, contact, spam int64) {
	quote = e.enquiry(repository.EnquiryInput{
		Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com", Phone: "+44 7554 002511",
		Postcode: "N12 9PY", Address: "1 High Road\nLondon N12 9PY", Message: "Ring the bell twice",
		Answers: []repository.Answer{
			{Q: "Where is your waste located?", A: "Front garden"},
			{Q: "Parking facility", A: "Driveway"},
		},
		SourcePage: "/quote-price/",
		Files:      []repository.EnquiryFile{{StorageKey: "enquiries/test/a1b2.jpg", ContentType: "image/jpeg", Bytes: 1000}},
	})
	contact = e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "Bob <b>Bold</b>", Email: "bob@example.com", Message: "Do you take paint?", SourcePage: "/contact-us/"})
	spam = e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "Spammer", Email: "spam@example.com", Message: "Buy now", SourcePage: "/contact-us/"})
	e.exec("update enquiries set status = 'spam' where number = $1", spam)
	e.exec("update enquiries set created_at = now() - interval '1 day' where number = $1", quote)
	return quote, contact, spam
}

func TestEnquiryInbox(t *testing.T) {
	e := setup(t)
	expect(t, "empty inbox", e.get("/admin/enquiries"), 200, "No enquiries yet", "0 enquiries")
	quote, contact, spam := e.threeEnquiries()

	// Newest first, spam hidden, customers' words escaped.
	w := e.get("/admin/enquiries")
	expect(t, "inbox", w, 200, "2 enquiries", "Jane Smith", "Bob &lt;b&gt;Bold&lt;/b&gt;", "Front garden · Driveway · Ring the bell twice",
		"Quote request", "Contact message", ">New<", `href="/admin/enquiries/`+strconv.FormatInt(quote, 10)+`"`)
	body := w.Body.String()
	if strings.Contains(body, "Spammer") {
		t.Error("spam is shown without its filter")
	}
	if strings.Index(body, "Bob &lt;b&gt;") > strings.Index(body, "Jane Smith") {
		t.Error("the inbox isn't newest first")
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("cache-control %q", w.Header().Get("Cache-Control"))
	}

	// Filters, and searches by each detail.
	for _, tc := range []struct {
		query    string
		shows    []string
		notShown []string
	}{
		{"status=spam", []string{"Spammer", "1 enquiry", ">Spam<"}, []string{"Jane Smith", "Bob &lt;b&gt;"}},
		{"kind=contact", []string{"Bob &lt;b&gt;"}, []string{"Jane Smith", "Spammer"}},
		{"kind=quote&status=new", []string{"Jane Smith", "1 enquiry"}, []string{"Bob &lt;b&gt;"}},
		{"status=booked", []string{"No matches"}, []string{"Jane Smith"}},
		{"status=nonsense&kind=nonsense", []string{"Jane Smith", "Bob &lt;b&gt;"}, []string{"Spammer"}},
		{"q=jane", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=JANE%40EXAMPLE", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=07554+002511", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=n129py", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=high+road", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=front+garden", []string{"Jane Smith"}, []string{"Bob &lt;b&gt;"}},
		{"q=paint", []string{"Bob &lt;b&gt;"}, []string{"Jane Smith"}},
		{"q=" + strconv.FormatInt(contact, 10), []string{"Bob &lt;b&gt;"}, nil},
		{"q=parking", []string{"No matches"}, []string{"Jane Smith"}}, // questions aren't searched
		{"q=%25", []string{"No matches"}, []string{"Jane Smith"}},     // a % is a %, not "anything"
		{"q=buy+now", []string{"No matches"}, []string{"Spammer"}},    // spam stays hidden in a search
		{"q=buy+now&status=spam", []string{"Spammer"}, nil},
	} {
		w := e.get("/admin/enquiries?" + tc.query)
		expect(t, tc.query, w, 200, tc.shows...)
		for _, s := range tc.notShown {
			if strings.Contains(w.Body.String(), s) {
				t.Errorf("%s: shows %q", tc.query, s)
			}
		}
	}

	// An enquiry's page: every answer, links to call and email, the page it came from.
	w = e.get("/admin/enquiries/" + strconv.FormatInt(quote, 10))
	expect(t, "quote page", w, 200, "Quote request "+strconv.FormatInt(quote, 10), "Jane Smith",
		`href="mailto:jane@example.com?subject=Re%3A%20Quote%20request%20`+strconv.FormatInt(quote, 10)+`"`,
		`href="tel:07554002511"`, "Where is your waste located?", "Front garden", "Parking facility", "Driveway",
		"Additional notes", "Ring the bell twice", "1 High Road\nLondon N12 9PY", `href="/quote-price/"`, ">New<")
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("enquiry page cache-control %q", w.Header().Get("Cache-Control"))
	}
	expect(t, "contact page", e.get("/admin/enquiries/"+strconv.FormatInt(contact, 10)), 200, "Contact message "+strconv.FormatInt(contact, 10), "Bob &lt;b&gt;Bold&lt;/b&gt;", "Do you take paint?")
	expect(t, "spam page", e.get("/admin/enquiries/"+strconv.FormatInt(spam, 10)), 200, ">Spam<")

	// Back to the inbox it was opened from, never to another site.
	from := "http://example.com/admin/enquiries?status=spam&q=buy"
	expect(t, "back", e.get("/admin/enquiries/"+strconv.FormatInt(spam, 10), "Referer", from), 200, `href="/admin/enquiries?status=spam&amp;q=buy"`)
	w = e.get("/admin/enquiries/"+strconv.FormatInt(spam, 10), "Referer", "http://elsewhere.example/admin/enquiries?x=1")
	expect(t, "back from elsewhere", w, 200, `class="back-link" href="/admin/enquiries"`)

	for _, p := range []string{"/admin/enquiries/999999999", "/admin/enquiries/0", "/admin/enquiries/abc", "/admin/enquiries/-1"} {
		if w := e.get(p); w.Code != 404 {
			t.Errorf("GET %s = %d", p, w.Code)
		}
	}
}

func TestEnquiryInboxPages(t *testing.T) {
	e := setup(t)
	for i := range repository.InboxPageSize + 2 {
		e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: fmt.Sprintf("Customer %03d", i), Email: "c@example.com", SourcePage: "/contact-us/"})
	}
	w := e.get("/admin/enquiries")
	expect(t, "page 1", w, 200, "52 enquiries", "Page 1 of 2", "Customer 051", `href="/admin/enquiries?page=2"`)
	if strings.Contains(w.Body.String(), "Customer 001") || strings.Count(w.Body.String(), `data-href="/admin/enquiries/`) != repository.InboxPageSize {
		t.Errorf("page 1 holds %d rows", strings.Count(w.Body.String(), `data-href="/admin/enquiries/`))
	}
	w = e.get("/admin/enquiries?page=2")
	expect(t, "page 2", w, 200, "52 enquiries", "Page 2 of 2", "Customer 000", "Customer 001", `href="/admin/enquiries"`)
	if strings.Contains(w.Body.String(), "Customer 002") {
		t.Error("page 2 repeats page 1")
	}
	expect(t, "past the end", e.get("/admin/enquiries?page=9"), 200, "No matches")
	expect(t, "a search keeps its pages", e.get("/admin/enquiries?q=customer&page=2"), 200, "Page 2 of 2", `href="/admin/enquiries?q=customer"`)
}

// The borough filter: offered once an enquiry has a borough, listing the
// ones they have; kept by the export; a borough no enquiry has shows all.
func TestEnquiryBoroughs(t *testing.T) {
	e := setup(t)
	e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "No Borough", Email: "n@example.com", SourcePage: "/contact-us/"})
	if strings.Contains(e.get("/admin/enquiries").Body.String(), `name="borough"`) {
		t.Error("a borough filter with no boroughs to choose")
	}
	barnet := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com",
		Postcode: "N12 9PY", Borough: "Barnet", SourcePage: "/quote-price/"})
	e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Wes Minster", Email: "wes@example.com",
		Postcode: "SW1A 1AA", Borough: "Westminster", SourcePage: "/quote-price/"})
	e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Ann Other", Email: "ann@example.com",
		Postcode: "N12 0AA", Borough: "Barnet", SourcePage: "/quote-price/"})

	// Each borough once, A to Z; shown under the postcode.
	w := e.get("/admin/enquiries")
	expect(t, "inbox", w, 200, `name="borough" aria-label="All boroughs"`, `<option value="Barnet">Barnet</option>`, "<small>Westminster</small>")
	body := w.Body.String()
	if strings.Count(body, `<option value="Barnet"`) != 1 || strings.Index(body, `<option value="Barnet"`) > strings.Index(body, `<option value="Westminster"`) {
		t.Error("the boroughs aren't listed once each, A to Z")
	}

	// One borough: its enquiries, chosen in the filter, kept by the export link.
	w = e.get("/admin/enquiries?borough=Barnet")
	expect(t, "Barnet", w, 200, "2 enquiries", "Jane Smith", "Ann Other", `<option value="Barnet" selected>Barnet</option>`,
		`href="/admin/enquiries/export?borough=Barnet" download`)
	for _, s := range []string{"Wes Minster", "No Borough"} {
		if strings.Contains(w.Body.String(), s) {
			t.Errorf("Barnet shows %q", s)
		}
	}
	expect(t, "Barnet and a search", e.get("/admin/enquiries?borough=Barnet&q=jane"), 200, "1 enquiry", "Jane Smith")
	expect(t, "a search for a borough", e.get("/admin/enquiries?q=westmin"), 200, "1 enquiry", "Wes Minster")
	expect(t, "a borough no enquiry has", e.get("/admin/enquiries?borough=Atlantis"), 200, "4 enquiries")

	w = e.get("/admin/enquiries/export?borough=Westminster")
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][4] != "Wes Minster" || rows[1][8] != "Westminster" {
		t.Errorf("Westminster's export: %q %v", rows, err)
	}
	expect(t, "an enquiry's page", e.get("/admin/enquiries/"+strconv.FormatInt(barnet, 10)), 200, "Borough", "Barnet")
}

func TestEnquiryStatusAndNotes(t *testing.T) {
	e := setup(t)
	quote, _, _ := e.threeEnquiries()
	page := "/admin/enquiries/" + strconv.FormatInt(quote, 10)

	// One press moves it, and the change is noted with who pressed.
	w := e.do("POST", page+"/status", url.Values{"status": {"booked"}})
	expect(t, "to booked", w, 200, "Moved to Booked.", `id="enquiry-status-card"`, ">Booked<",
		`id="enquiry-timeline" hx-swap-oob="true"`, "Status changed from New to Booked.", ">Ada<")
	body := e.get(page).Body.String()
	if strings.Contains(body, `value="booked"`) || !strings.Contains(body, `value="done"`) || !strings.Contains(body, `value="new"`) {
		t.Error("the page should offer every status but the one it has")
	}
	expect(t, "the inbox follows", e.get("/admin/enquiries?status=booked"), 200, "Jane Smith", "1 enquiry")

	// Pressing the status it has changes nothing and notes nothing.
	expect(t, "again", e.do("POST", page+"/status", url.Values{"status": {"booked"}}), 200, "It was Booked already.")
	if n := strings.Count(e.get(page).Body.String(), "Status changed from"); n != 1 {
		t.Errorf("%d status notes, want 1", n)
	}

	// Spam leaves the inbox, and can come back.
	expect(t, "to spam", e.do("POST", page+"/status", url.Values{"status": {"spam"}}), 200, "Moved to Spam.", "Status changed from Booked to Spam.")
	if strings.Contains(e.get("/admin/enquiries").Body.String(), "Jane Smith") {
		t.Error("spam is still in the inbox")
	}
	expect(t, "back to new", e.do("POST", page+"/status", url.Values{"status": {"new"}}), 200, "Status changed from Spam to New.")
	expect(t, "back in the inbox", e.get("/admin/enquiries"), 200, "Jane Smith")

	// Requests that make no sense change nothing.
	expect(t, "unknown status", e.do("POST", page+"/status", url.Values{"status": {"lost"}}), 400, "Choose a status.")
	if w := e.do("POST", "/admin/enquiries/999999999/status", url.Values{"status": {"done"}}); w.Code != 404 {
		t.Errorf("status of an unknown enquiry: %d", w.Code)
	}

	// Notes: checked, kept with who wrote them, oldest first, escaped.
	expect(t, "empty note", e.do("POST", page+"/notes", url.Values{"body": {"   "}}), 422, "Write the note first.")
	expect(t, "long note", e.do("POST", page+"/notes", url.Values{"body": {strings.Repeat("x", 2001)}}), 422, "Keep a note to 2000 characters.", strings.Repeat("x", 2001))
	w = e.do("POST", page+"/notes", url.Values{"body": {"Called back, <b>gate</b> code 4\r\nwants Friday"}})
	expect(t, "note", w, 200, "Note added.", `id="enquiry-history-card"`, "Called back, &lt;b&gt;gate&lt;/b&gt; code 4\nwants Friday", ">Ada<")
	body = e.get(page).Body.String()
	if strings.Contains(body, "<b>gate</b>") {
		t.Error("a note isn't escaped")
	}
	if strings.Index(body, "Status changed from New to Booked.") > strings.Index(body, "Called back") {
		t.Error("notes aren't oldest first")
	}
	if w := e.do("POST", "/admin/enquiries/999999999/notes", url.Values{"body": {"x"}}); w.Code != 404 {
		t.Errorf("a note on an unknown enquiry: %d", w.Code)
	}

	// Notes stay when their writer's account goes.
	e.exec("delete from users where id = $1", e.admin.ID)
	expect(t, "former staff", e.get(page), 200, "Former staff", "Called back")
}

// A form that filled the spam trap arrives as spam: out of the inbox but under
// its filter, its status saying why, until the office moves it out of spam.
func TestSpamFromTheTrap(t *testing.T) {
	e := setup(t)
	reason := "The form's hidden spam trap was filled in."
	n := e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "Caught Bymistake", Email: "real@example.com",
		Message: "Please call me back", SourcePage: "/contact-us/", Status: repository.StatusSpam, SpamReason: reason})
	page := "/admin/enquiries/" + strconv.FormatInt(n, 10)
	if strings.Contains(e.get("/admin/enquiries").Body.String(), "Caught Bymistake") {
		t.Error("spam from the trap is in the inbox")
	}
	expect(t, "spam filter", e.get("/admin/enquiries?status=spam"), 200, "Caught Bymistake", "1 enquiry")
	if c, err := e.store.AdminCountNewEnquiries(context.Background()); err != nil || c != 0 {
		t.Errorf("new enquiries = %d (%v): spam counts as new", c, err)
	}
	w := e.get(page)
	expect(t, "while spam", w, 200, ">Spam<", "Why it", "spam trap was filled in.")
	if strings.Index(w.Body.String(), "spam trap was filled in.") > strings.Index(w.Body.String(), `class="status-steps`) {
		t.Error("the reason isn't with the status")
	}

	// Moved to New: the reason goes with the status, in the answer HTMX swaps in and on the page, and it's in the inbox.
	w = e.do("POST", page+"/status", url.Values{"status": {"new"}})
	expect(t, "to new", w, 200, "Moved to New.", ">New<", "Status changed from Spam to New.")
	if strings.Contains(w.Body.String(), "spam trap") {
		t.Error("the status card still says why it's spam")
	}
	if strings.Contains(e.get(page).Body.String(), "spam trap") {
		t.Error("the page still says why it's spam")
	}
	expect(t, "in the inbox", e.get("/admin/enquiries"), 200, "Caught Bymistake")
}

// flashOf is the toast a response leaves for the next page.
func flashOf(t *testing.T, w *httptest.ResponseRecorder) views.Flash {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == flashCookie && c.Value != "" {
			data, err := base64.RawURLEncoding.DecodeString(c.Value)
			var f views.Flash
			if err != nil || json.Unmarshal(data, &f) != nil {
				t.Fatalf("flash cookie %q", c.Value)
			}
			return f
		}
	}
	return views.Flash{}
}

func TestEmailPrice(t *testing.T) {
	e := setup(t)
	quote, _, _ := e.threeEnquiries()
	page := "/admin/enquiries/" + strconv.FormatInt(quote, 10)
	expect(t, "button", e.get(page), 200, `hx-get="`+page+`/price"`, "Email price")

	// The pop-up starts from the ready reply.
	expect(t, "pop-up", e.do("GET", page+"/price", nil), 200, "Email a price", "To Jane Smith at jane@example.com. Replies come to the office.",
		"Thank you for asking us for a quote.", `name="price"`, `hx-post="`+page+`/price"`)

	// Checked before anything is sent.
	for price, msg := range map[string]string{"": "Write the price in pounds", "abc": "Write the price in pounds", "0": "Write the price in pounds", "100000.01": "more than £100,000"} {
		expect(t, "price "+price, e.do("POST", page+"/price", url.Values{"price": {price}, "message": {"Hi"}}), 422, msg, "Please fix the highlighted fields.")
	}
	expect(t, "no message", e.do("POST", page+"/price", url.Values{"price": {"120"}, "message": {"  "}}), 422, "Write the message.")
	if len(e.prices.sent) != 0 {
		t.Fatal("a price was sent before its checks passed")
	}

	// A failed send changes nothing, and the pop-up keeps what was typed.
	e.prices.err = errors.New("the email service is down")
	expect(t, "failed send", e.do("POST", page+"/price", url.Values{"price": {"120.50"}, "message": {"Hello"}}), 422,
		"The email couldn&#39;t be sent, so nothing has changed.", `value="120.50"`, ">Hello</textarea>")
	e.prices.err = nil
	body := e.get(page).Body.String()
	if strings.Contains(body, "<dt>Price emailed</dt>") || strings.Contains(body, "Emailed a price") || !strings.Contains(body, `class="badge badge-warning">New<`) {
		t.Error("a failed send left a trace")
	}

	// Sent: then kept, noted and moved to Price emailed, and the page opens again with a toast.
	w := e.do("POST", page+"/price", url.Values{"price": {"£1,200.5"}, "message": {"Thanks.\r\n\r\nSee below."}})
	expect(t, "sent", w, 204)
	if w.Header().Get("HX-Redirect") != page {
		t.Errorf("after sending: HX-Redirect %q", w.Header().Get("HX-Redirect"))
	}
	if f := flashOf(t, w); f.Kind != "success" || f.Message != "Price of £1,200.50 emailed to jane@example.com." {
		t.Errorf("toast %+v", f)
	}
	want := services.PriceEmail{Number: quote, Name: "Jane Smith", Email: "jane@example.com", Pence: 120050, Message: "Thanks.\n\nSee below.", SentBy: e.admin.ID}
	if len(e.prices.sent) != 1 || e.prices.sent[0] != want {
		t.Fatalf("sent %+v, want %+v", e.prices.sent, want)
	}
	expect(t, "kept", e.get(page), 200, "<dt>Price emailed</dt>", "£1,200.50 on ", `class="badge badge-info">Price emailed<`,
		"Emailed a price of £1,200.50 to jane@example.com. Status changed from New to Price emailed.")
	expect(t, "the inbox follows", e.get("/admin/enquiries?status=price_sent"), 200, "Jane Smith")

	// A booked job keeps its status when a revised price goes.
	expect(t, "booked", e.do("POST", page+"/status", url.Values{"status": {"booked"}}), 200)
	expect(t, "revised", e.do("POST", page+"/price", url.Values{"price": {"99"}, "message": {"Revised."}}), 204)
	body = e.get(page).Body.String()
	if !strings.Contains(body, "Emailed a price of £99 to jane@example.com.<") || strings.Contains(body, "Status changed from Booked") ||
		!strings.Contains(body, `class="badge badge-success">Booked<`) || !strings.Contains(body, "£99 on ") {
		t.Error("a revised price on a booked job")
	}

	// Data requests take no price, and unknown enquiries none either.
	dr := e.enquiry(repository.EnquiryInput{Kind: repository.KindDataRequest, Name: "Sam", Email: "sam@example.com", Message: "Delete my data", SourcePage: "/privacy-policy/"})
	drPage := "/admin/enquiries/" + strconv.FormatInt(dr, 10)
	if strings.Contains(e.get(drPage).Body.String(), "Email price") {
		t.Error("a data request offers Email price")
	}
	expect(t, "data request pop-up", e.do("GET", drPage+"/price", nil), 409, "A price can't be emailed")
	expect(t, "data request send", e.do("POST", drPage+"/price", url.Values{"price": {"10"}, "message": {"x"}}), 409)
	if w := e.do("GET", "/admin/enquiries/999999999/price", nil); w.Code != 404 {
		t.Errorf("price for an unknown enquiry: %d", w.Code)
	}
	if len(e.prices.sent) != 2 {
		t.Errorf("%d prices sent, want 2", len(e.prices.sent))
	}
}

// keep puts a file in the test's private folder, as the forms do, and
// describes it for an enquiry.
func (e *env) keep(key, contentType string, data []byte) repository.EnquiryFile {
	e.t.Helper()
	if _, err := e.private.Put(key, bytes.NewReader(data)); err != nil {
		e.t.Fatal(err)
	}
	return repository.EnquiryFile{StorageKey: key, ContentType: contentType, Bytes: int64(len(data))}
}

func photo(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(1, 1, color.RGBA{200, 30, 30, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestEnquiryFilesAndDelete(t *testing.T) {
	e := setup(t)
	jpg := photo(t, 2000, 1500)
	heic := append([]byte{0, 0, 0, 24}, []byte("ftypheic and the rest")...)
	mp4 := append([]byte{0, 0, 0, 24}, []byte("ftypisom and the rest of the video")...)
	number := e.enquiry(repository.EnquiryInput{
		Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com", Phone: "07700 900123", SourcePage: "/quote-price/",
		Files: []repository.EnquiryFile{
			e.keep("enquiries/test/a1.jpg", "image/jpeg", jpg),
			e.keep("enquiries/test/b2.heic", "image/heic", heic),
			e.keep("enquiries/test/c3.mp4", "video/mp4", mp4),
		},
	})
	other := e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "Bob", Email: "bob@example.com", SourcePage: "/contact-us/",
		Files: []repository.EnquiryFile{e.keep("enquiries/test/d4.jpg", "image/jpeg", photo(t, 10, 10))}})
	en, err := e.store.AdminEnquiry(context.Background(), number)
	if err != nil || len(en.Files) != 3 {
		t.Fatalf("enquiry: %v %+v", err, en)
	}
	page := "/admin/enquiries/" + strconv.FormatInt(number, 10)
	file := func(i int) string { return page + "/files/" + en.Files[i].ID }

	// The page shows each file its own way.
	expect(t, "page", e.get(page), 200, "Photos and videos", `src="`+file(0)+`/preview"`, `href="`+file(0)+`"`,
		"alt=\"Photo 1 sent with quote request "+strconv.FormatInt(number, 10)+"\"", "iPhone photo (HEIC)", `<video class="file-view" src="`+file(2)+`"`,
		`href="`+file(1)+`?download=1" download`, "Photo 2 · 25 bytes", "Video 3")

	// The file as sent: to look at, or as a download; never run as a page.
	w := e.get(file(0))
	expect(t, "photo", w, 200)
	h := w.Header()
	if h.Get("Content-Type") != "image/jpeg" || !bytes.Equal(w.Body.Bytes(), jpg) || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Cache-Control") != "private, no-store" ||
		h.Get("Content-Disposition") != `inline; filename=quote-request-`+strconv.FormatInt(number, 10)+`-1.jpg` {
		t.Errorf("photo headers: %v", h)
	}
	if d := e.get(file(0) + "?download=1").Header().Get("Content-Disposition"); !strings.HasPrefix(d, "attachment;") {
		t.Errorf("download: %q", d)
	}
	if w := e.get(file(1)); w.Code != 200 || w.Header().Get("Content-Type") != "image/heic" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
		t.Errorf("HEIC: %d %v", w.Code, w.Header())
	}
	// Videos play from any point.
	w = e.get(file(2), "Range", "bytes=4-11")
	if w.Code != 206 || w.Body.String() != "ftypisom" || w.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("video range: %d %q %v", w.Code, w.Body.String(), w.Header())
	}

	// A photo's preview: made the first time, upright WebP, smaller; kept beside it.
	w = e.get(file(0) + "/preview")
	expect(t, "preview", w, 200)
	img, format, err := image.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || format != "webp" || img.Bounds().Dx() != 1280 || w.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("preview: %s %v %v", format, err, w.Header())
	}
	kept := filepath.Join(e.private.Root, "enquiries", "test", "a1.jpg.preview.webp")
	if st, err := os.Stat(kept); err != nil || st.Size() != int64(w.Body.Len()) {
		t.Fatalf("preview not kept: %v", err)
	}
	if again := e.get(file(0) + "/preview"); again.Code != 200 || !bytes.Equal(again.Body.Bytes(), w.Body.Bytes()) {
		t.Error("the kept preview isn't the one sent")
	}
	for _, p := range []string{file(1) + "/preview", file(2) + "/preview", page + "/files/" + en.Files[0].ID + "x", page + "/files/nonsense",
		"/admin/enquiries/" + strconv.FormatInt(other, 10) + "/files/" + en.Files[0].ID, "/admin/enquiries/999999999/files/" + en.Files[0].ID} {
		if w := e.get(p); w.Code != 404 {
			t.Errorf("GET %s = %d", p, w.Code)
		}
	}

	// Deleting asks first; a file that can't be deleted keeps everything.
	expect(t, "confirm", e.do("GET", page+"/delete", nil), 200, "Delete quote request "+strconv.FormatInt(number, 10)+"?", "photos and videos are deleted for good", `hx-delete="`+page+`"`)
	expect(t, "add a note", e.do("POST", page+"/notes", url.Values{"body": {"Spam after all"}}), 200)
	e.private.failDelete = true
	expect(t, "failed delete", e.do("DELETE", page, nil), 500, "couldn't be deleted, so the enquiry is kept")
	e.private.failDelete = false
	expect(t, "still there", e.get(page), 200, "Spam after all")

	// Deleted: its files and preview first, then its rows and notes.
	w = e.do("DELETE", page, nil)
	expect(t, "delete", w, 204)
	if w.Header().Get("HX-Redirect") != "/admin/enquiries" || flashOf(t, w).Message != "Quote request "+strconv.FormatInt(number, 10)+" deleted." {
		t.Errorf("after delete: %q %+v", w.Header().Get("HX-Redirect"), flashOf(t, w))
	}
	for _, name := range []string{"a1.jpg", "a1.jpg.preview.webp", "b2.heic", "c3.mp4"} {
		if _, err := os.Stat(filepath.Join(e.private.Root, "enquiries", "test", name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.private.Root, "enquiries", "test", "d4.jpg")); err != nil {
		t.Errorf("another enquiry's file went too: %v", err)
	}
	if w := e.get(page); w.Code != 404 {
		t.Errorf("deleted enquiry: %d", w.Code)
	}
	var notes int
	if err := e.tx.QueryRow(context.Background(), "select count(*) from enquiry_notes n join enquiries q on q.id = n.enquiry_id where q.number = $1", number).Scan(&notes); err != nil || notes != 0 {
		t.Errorf("notes left: %d %v", notes, err)
	}
	if w := e.do("DELETE", page, nil); w.Code != 404 {
		t.Errorf("deleting twice: %d", w.Code)
	}
	expect(t, "confirm gone", e.do("GET", page+"/delete", nil), 200, "This record no longer exists")
}

func TestEnquiryExport(t *testing.T) {
	e := setup(t)
	quote, contact, spam := e.threeEnquiries()
	formula := e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "=HYPERLINK(\"http://evil.example\",\"Click\")",
		Email: "x@example.com", Phone: "+44 7700 900123", Message: "-1+1", SourcePage: "/contact-us/"})
	expect(t, "price", e.do("POST", "/admin/enquiries/"+strconv.FormatInt(quote, 10)+"/price", url.Values{"price": {"1,200.5"}, "message": {"Hi"}}), 204)

	// The inbox links to the export of what it shows.
	expect(t, "link", e.get("/admin/enquiries?kind=contact&q=example"), 200, `href="/admin/enquiries/export?kind=contact&amp;q=example" download`, "Export CSV")
	if strings.Contains(e.get("/admin/enquiries?q=nobody-at-all").Body.String(), "Export CSV") {
		t.Error("an export link for nothing")
	}

	read := func(query string) [][]string {
		t.Helper()
		w := e.get("/admin/enquiries/export" + query)
		if w.Code != 200 || w.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment; filename=enquiries-") ||
			w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("export%s: %d %v", query, w.Code, w.Header())
		}
		body := w.Body.String()
		if !strings.HasPrefix(body, "\ufeffReference,Received,Form,Status,") || !strings.Contains(body, "\r\n") {
			t.Fatalf("export%s: no byte-order mark, header or CRLF: %.200q", query, body)
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	// Every enquiry but spam, newest first, on every page; the columns as named.
	rows := read("")
	if len(rows) != 4 || len(rows[0]) != 17 || rows[0][13] != "Price (£)" {
		t.Fatalf("export: %d rows, header %v", len(rows), rows[0])
	}
	byRef := map[string][]string{}
	for _, r := range rows[1:] {
		byRef[r[0]] = r
	}
	q := byRef[strconv.FormatInt(quote, 10)]
	if q == nil || q[2] != "Quote request" || q[3] != "Price emailed" || q[4] != "Jane Smith" || q[6] != "'+44 7554 002511" || q[7] != "N12 9PY" ||
		q[9] != "1 High Road\nLondon N12 9PY" || q[10] != "Ring the bell twice" ||
		q[11] != "Where is your waste located?: Front garden\nParking facility: Driveway" || q[12] != "1" || q[13] != "1200.50" ||
		q[14] == "" || q[15] != "/quote-price/" {
		t.Errorf("quote row: %q", q)
	}
	if _, err := time.ParseInLocation("2006-01-02 15:04", q[1], views.London); err != nil {
		t.Errorf("received: %q", q[1])
	}
	// What a customer typed can't run as a formula.
	if f := byRef[strconv.FormatInt(formula, 10)]; f == nil || f[4] != "'=HYPERLINK(\"http://evil.example\",\"Click\")" || f[6] != "'+44 7700 900123" || f[10] != "'-1+1" {
		t.Errorf("formula row: %q", f)
	}
	if byRef[strconv.FormatInt(spam, 10)] != nil || byRef[strconv.FormatInt(contact, 10)] == nil {
		t.Error("the export should leave spam out, as the inbox does")
	}

	// The filter and search, as in the inbox; never just one page.
	if rows := read("?status=spam"); len(rows) != 2 || rows[1][0] != strconv.FormatInt(spam, 10) {
		t.Errorf("spam export: %q", rows)
	}
	if rows := read("?kind=quote&q=jane"); len(rows) != 2 || rows[1][4] != "Jane Smith" {
		t.Errorf("filtered export: %q", rows)
	}
	for i := range repository.InboxPageSize + 5 {
		e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: fmt.Sprintf("Customer %d", i), Email: "c@example.com", SourcePage: "/contact-us/"})
	}
	if rows := read("?page=2"); len(rows) != 1+3+repository.InboxPageSize+5 {
		t.Errorf("export of every page: %d rows", len(rows))
	}
}

func TestNewEnquiriesShown(t *testing.T) {
	e := setup(t)
	if strings.Contains(e.get("/admin/blogs").Body.String(), "nav-count") {
		t.Error("a number beside Enquiries with none waiting")
	}
	expect(t, "empty dashboard", e.get("/admin"), 200, "New enquiries", "Nothing waiting", "No enquiries yet")
	quote, _, _ := e.threeEnquiries()

	// Two are new (spam isn't): on the dashboard, newest first, and beside the link on every page.
	w := e.get("/admin")
	expect(t, "dashboard", w, 200, `<strong class="stat-value">2</strong>`, "Waiting for the office", `href="/admin/enquiries?status=new"`,
		"Latest enquiries", "Quote request "+strconv.FormatInt(quote, 10)+" · ", `href="/admin/enquiries/`+strconv.FormatInt(quote, 10)+`"`)
	body := w.Body.String()
	if strings.Contains(body, "Spammer") || strings.Index(body, "Bob &lt;b&gt;") > strings.Index(body, "Jane Smith") {
		t.Error("the dashboard's latest enquiries: spam shown, or not newest first")
	}
	for _, p := range []string{"/admin", "/admin/blogs", "/admin/enquiries", "/admin/enquiries/" + strconv.FormatInt(quote, 10)} {
		expect(t, "sidebar on "+p, e.get(p), 200, `<span class="nav-count">2<span class="visually-hidden"> new</span></span>`)
	}
	expect(t, "booked", e.do("POST", "/admin/enquiries/"+strconv.FormatInt(quote, 10)+"/status", url.Values{"status": {"booked"}}), 200)
	expect(t, "one left", e.get("/admin/blog-categories"), 200, `<span class="nav-count">1<span`)
}

// An enquiry's page lists its emails, oldest first: what each was, when, to
// whom and by whom it was sent, whether it went, and its words.
func TestEnquiryEmailsShown(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	quote := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com"})
	page := views.EnquiryURL(quote)
	expect(t, "none yet", e.get(page), 200, "<h2 id=\"enquiry-history\">History</h2>", "<strong>Received</strong>")
	for _, m := range []repository.EnquiryEmailIn{
		{Number: quote, Kind: "office", To: "office@example.test", Subject: "Quote request 1 from Jane Smith", Text: "Full name:\nJane Smith", Status: repository.EmailSent},
		{Number: quote, Kind: "confirmation", To: "jane@example.com", Subject: "We've received your quote request", Text: "Your reference is 1.", Status: repository.EmailFailed, Error: "the email service said no"},
		{Number: quote, Kind: "price", To: "jane@example.com", Subject: "Your quote from Quick Wasters (reference 1)", Text: "Our price:\n£90 & <b>no tags</b>", Status: repository.EmailSkipped, SentBy: e.admin.ID},
	} {
		if err := e.store.LogEnquiryEmail(ctx, m); err != nil {
			t.Fatal(err)
		}
		// Kept in one transaction, the emails would share a time: each is made older as the next comes, as
		// separate sends are, so the order they were sent in is the one the page must show.
		e.exec("update email_outbox o set created_at = o.created_at - interval '1 second' from enquiries q where q.id = o.enquiry_id and q.number = $1", quote)
	}
	body := e.get(page).Body.String()
	var at []int
	for _, want := range []string{
		"Sent to the office", "To office@example.test, sent by the site", "<summary>Quote request 1 from Jane Smith</summary>", "Full name:\nJane Smith",
		"Confirmation to the customer", "the email service said no",
		"<strong>Price emailed</strong>", "To jane@example.com, sent by Ada", "Emails are switched off on this server, so it went nowhere.", "£90 &amp; &lt;b&gt;no tags&lt;/b&gt;",
	} {
		i := strings.Index(body, want)
		if i < 0 {
			t.Fatalf("the page lacks %q", want)
		}
		at = append(at, i)
	}
	if !sort.IntsAreSorted(at) {
		t.Errorf("not oldest first: %v", at)
	}
	if strings.Count(body, ">Not sent<") != 2 {
		t.Errorf("%d marked not sent, want 2", strings.Count(body, ">Not sent<"))
	}
}

// The office replies to the customer from the enquiry's page: any message, by
// email from the site, with who sent it; an enquiry without an email address
// can't be replied to.
func TestEnquiryReply(t *testing.T) {
	e := setup(t)
	quote := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Jane Smith", Email: "jane@example.com"})
	page := views.EnquiryURL(quote)
	expect(t, "the button", e.get(page), 200, `hx-get="`+page+`/reply"`, " Reply</button>", " Mail app</a>")
	expect(t, "the box", e.get(page+"/reply"), 200, "Reply to the customer", "To Jane Smith at jane@example.com.",
		fmt.Sprintf(`value="Your enquiry with Quick Wasters (reference %d)"`, quote), "The email starts &#34;Dear Jane Smith,&#34;")

	expect(t, "nothing written", e.do("POST", page+"/reply", url.Values{"subject": {"  "}, "message": {""}}), 422, "Write the subject.", "Write the message.")
	expect(t, "subject too long", e.do("POST", page+"/reply", url.Values{"subject": {strings.Repeat("a", 151)}, "message": {"Hi"}}), 422, "Keep the subject to 150 characters.")
	if len(e.prices.replies) != 0 {
		t.Fatal("sent with errors")
	}
	e.prices.err = errors.New("the email service is down")
	expect(t, "not sent", e.do("POST", page+"/reply", url.Values{"subject": {"Re: your sofa"}, "message": {"Hi"}}), 422, "The email couldn&#39;t be sent.")
	e.prices.err = nil

	w := e.do("POST", page+"/reply", url.Values{"subject": {" Re:  your sofa "}, "message": {"Is Tuesday good?\r\n\r\nThanks."}})
	expect(t, "sent", w, 204)
	if w.Header().Get("HX-Redirect") != page {
		t.Errorf("after sending: HX-Redirect %q", w.Header().Get("HX-Redirect"))
	}
	if f := flashOf(t, w); f.Kind != "success" || f.Message != "Email sent to jane@example.com." {
		t.Errorf("toast %+v", f)
	}
	want := services.ReplyEmail{Number: quote, Name: "Jane Smith", Email: "jane@example.com", Subject: "Re: your sofa", Message: "Is Tuesday good?\n\nThanks.", SentBy: e.admin.ID}
	if len(e.prices.replies) != 1 || e.prices.replies[0] != want {
		t.Fatalf("sent %+v, want %+v", e.prices.replies, want)
	}
	var summary string
	if err := e.tx.QueryRow(context.Background(), "select summary from audit_log where action = 'enquiry.reply' and subject_id = $1", strconv.FormatInt(quote, 10)).Scan(&summary); err != nil || summary != fmt.Sprintf("Emailed the customer of enquiry %d", quote) {
		t.Errorf("change log: %q, %v", summary, err)
	}

	// A data request can be answered too; an enquiry with no email address can't.
	data := e.enquiry(repository.EnquiryInput{Kind: repository.KindDataRequest, Name: "Dee", Email: "dee@example.com"})
	expect(t, "data request", e.get(views.EnquiryURL(data)+"/reply"), 200, "Reply to the customer")
	none := e.enquiry(repository.EnquiryInput{Kind: repository.KindContact, Name: "No Email", Phone: "07554 002511"})
	expect(t, "no email address", e.get(views.EnquiryURL(none)+"/reply"), 409)
	if body := e.get(views.EnquiryURL(none)).Body.String(); strings.Contains(body, "/reply\"") {
		t.Error("a Reply button without an email address")
	}
}

// The inbox's status tabs count what the other filters match; each row opens its enquiry and calls its customer; and
// ticked enquiries move to a status at once, each change noted and in the change log.
func TestInboxTabsAndMovingSeveral(t *testing.T) {
	e := setup(t)
	quote, contact, spam := e.threeEnquiries()
	q, c := strconv.FormatInt(quote, 10), strconv.FormatInt(contact, 10)

	// Two new, one spam: All but spam 2, New 2, Spam 1; the chosen tab checked.
	w := e.get("/admin/enquiries")
	expect(t, "tabs", w, 200, `<input type="radio" name="status" value="" checked>`, `id="tab-count-all">2<`, `id="tab-count-new">2<`,
		`id="tab-count-spam">1<`, `id="tab-count-booked">0<`, `hx-select-oob="#result-count,#tab-count-all,#tab-count-new,#tab-count-price_sent,#tab-count-booked,#tab-count-done,#tab-count-spam"`,
		`data-href="/admin/enquiries/`+q+`"`, `class="enquiry-call" href="tel:07554002511"`, "Just now", `data-pick-all`, `name="number" value="`+q+`"`)
	expect(t, "the contact form's tabs", e.get("/admin/enquiries?kind=contact"), 200, `id="tab-count-all">1<`, `id="tab-count-new">1<`, `id="tab-count-spam">1<`)
	expect(t, "the quote form's tabs", e.get("/admin/enquiries?kind=quote"), 200, `id="tab-count-all">1<`, `id="tab-count-new">1<`, `id="tab-count-spam">0<`)
	expect(t, "the spam tab", e.get("/admin/enquiries?status=spam"), 200, `<input type="radio" name="status" value="spam" checked>`)

	// Two ticked to Done: both moved, noted and logged; the list asked to draw itself again.
	w = e.do("POST", "/admin/enquiries/status", url.Values{"status": {"done"}, "number": {q, c, c, "999999999"}})
	if w.Code != 204 || !strings.Contains(w.Header().Get("HX-Trigger"), `"refresh":true`) || !strings.Contains(w.Header().Get("HX-Trigger"), "Moved 2 enquiries to Done.") {
		t.Fatalf("moved: %d %s", w.Code, w.Header().Get("HX-Trigger"))
	}
	for _, n := range []int64{quote, contact} {
		var status string
		var notes int
		if err := e.tx.QueryRow(context.Background(), "select status, (select count(*) from enquiry_notes n where n.enquiry_id = e.id and n.body = 'Status changed from New to Done.') from enquiries e where number = $1", n).Scan(&status, &notes); err != nil {
			t.Fatal(err)
		}
		if status != "done" || notes != 1 || countLog(t, e, strconv.FormatInt(n, 10), "enquiry.status") != 1 {
			t.Errorf("enquiry %d: %s, %d notes, %d logged", n, status, notes, countLog(t, e, strconv.FormatInt(n, 10), "enquiry.status"))
		}
	}
	if s := e.do("POST", "/admin/enquiries/status", url.Values{"status": {"done"}, "number": {q}}); !strings.Contains(s.Header().Get("HX-Trigger"), "They were Done already.") {
		t.Errorf("again: %s", s.Header().Get("HX-Trigger"))
	}
	if s := e.do("POST", "/admin/enquiries/status", url.Values{"status": {"spam"}, "number": {strconv.FormatInt(spam, 10), q}}); !strings.Contains(s.Header().Get("HX-Trigger"), "Moved 1 enquiry to Spam.") {
		t.Errorf("one moved: %s", s.Header().Get("HX-Trigger"))
	}
	for name, form := range map[string]url.Values{
		"no status":        {"number": {q}},
		"a status unknown": {"status": {"nonsense"}, "number": {q}},
		"none ticked":      {"status": {"done"}},
	} {
		expect(t, name, e.do("POST", "/admin/enquiries/status", form), 400)
	}
}

// An enquiry's status as steps, with the next one it usually takes as the main button and Spam apart; and its history
// as one list, oldest first: when it came, its emails and its notes.
func TestEnquiryStepsAndHistory(t *testing.T) {
	e := setup(t)
	quote, _, _ := e.threeEnquiries()
	page := views.EnquiryURL(quote)
	steps := func(status string) string {
		if status != "new" {
			expect(t, "to "+status, e.do("POST", page+"/status", url.Values{"status": {status}}), 200)
		}
		return e.get(page).Body.String()
	}
	for _, tc := range []struct {
		status, next string
		passed       []string
		spam         bool // the Mark as spam button shows
	}{
		{"new", `value="booked" class="btn btn-primary btn-sm">`, nil, true},
		{"price_sent", `value="booked" class="btn btn-primary btn-sm">`, []string{"New"}, true},
		{"booked", `value="done" class="btn btn-primary btn-sm">`, []string{"New", "Price emailed"}, true},
		{"done", "", []string{"New", "Price emailed", "Booked"}, true},
		{"spam", `value="new" class="btn btn-primary btn-sm">`, nil, false},
	} {
		body := steps(tc.status)
		label := repository.StatusLabel(tc.status)
		if tc.status != "spam" && !strings.Contains(body, `<li class="status-step is-current"><span class="status-step-label" aria-current="step">`) {
			t.Errorf("%s: no current step", tc.status)
		}
		if tc.status != "spam" && strings.Contains(body, `name="status" value="`+tc.status+`" class="status-step-label"`) {
			t.Errorf("%s: the step it's at is a button", tc.status)
		}
		if tc.next == "" && strings.Contains(body, `class="btn btn-primary btn-sm">`) || tc.next != "" && !strings.Contains(body, tc.next) {
			t.Errorf("%s: the next step's button isn't %q", tc.status, tc.next)
		}
		if got := strings.Count(body, "status-step is-passed"); got != len(tc.passed) {
			t.Errorf("%s (%s): %d steps passed, want %d", tc.status, label, got, len(tc.passed))
		}
		if strings.Contains(body, "Mark as spam") != tc.spam || strings.Contains(body, `class="status-steps is-spam"`) == tc.spam {
			t.Errorf("%s: Mark as spam shown %v", tc.status, !tc.spam)
		}
	}
	expect(t, "spam's way back", e.get(page), 200, "Not spam: move to New")

	// The history: when it came first, then the notes in the order they were written (the status changes are notes).
	expect(t, "note", e.do("POST", page+"/notes", url.Values{"body": {"Called: Saturday suits."}}), 200, `id="enquiry-history-card"`)
	body := e.get(page).Body.String()
	received, first, note := strings.Index(body, "<strong>Received</strong>"), strings.Index(body, "Status changed from New to Price emailed."), strings.Index(body, "Called: Saturday suits.")
	if received < 0 || first < received || note < first {
		t.Errorf("not oldest first, when it came at the top: %d, %d, %d", received, first, note)
	}
	if !strings.Contains(body, `<li class="timeline-item is-status">`) || !strings.Contains(body, "Quote request from the website, sent from ") {
		t.Error("the status changes aren't marked, or where it came from isn't said")
	}
}

// The dashboard shows the work waiting: the enquiries at each step, the emails not sent, the blog's posts by status,
// and the prices waiting longest for an answer, the longest first, with the price and how long ago it went.
func TestDashboardShowsTheWorkWaiting(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	quote, contact, _ := e.threeEnquiries()
	older := e.enquiry(repository.EnquiryInput{Kind: repository.KindQuote, Name: "Pat Older", Email: "pat@example.com"})
	e.exec("update enquiries set status = 'price_sent', price_pence = 18500, price_sent_at = now() - interval '3 days' where number = $1", quote)
	e.exec("update enquiries set status = 'price_sent', price_pence = 9000, price_sent_at = now() - interval '6 days' where number = $1", older)
	e.exec("update enquiries set status = 'booked' where number = $1", contact)
	count := func(q string) string {
		var n int
		if err := e.tx.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return strconv.Itoa(n)
	}
	body := e.get("/admin").Body.String()
	for label, want := range map[string]string{
		"New enquiries":                count("select count(*) from enquiries where status = 'new'"),
		"Prices waiting for an answer": count("select count(*) from enquiries where status = 'price_sent'"),
		"Booked jobs":                  count("select count(*) from enquiries where status = 'booked'"),
		"Emails not sent":              "0",
		"Draft posts":                  count("select count(*) from blog_posts where status = 'draft'"),
		"Scheduled posts":              count("select count(*) from blog_posts where status = 'published' and published_at > now()"),
		"Published posts":              count("select count(*) from blog_posts where status = 'published' and published_at <= now()"),
	} {
		if !regexp.MustCompile(regexp.QuoteMeta(label+"</span>") + `\s*<strong class="stat-value">` + want + `</strong>`).MatchString(body) {
			t.Errorf("the dashboard's %q isn't %s", label, want)
		}
	}
	expect(t, "dashboard", e.get("/admin"), 200, "All sent", `href="/admin/emails"`, `href="/admin/enquiries?status=price_sent"`,
		`href="/admin/enquiries?status=booked"`, "Prices waiting longest", "£90 emailed 6 days ago", "£185 emailed 3 days ago")
	prices := body[strings.Index(body, `id="prices-waiting"`):]
	if older, newer := strings.Index(prices, "Pat Older"), strings.Index(prices, "Jane Smith"); older < 0 || newer < older {
		t.Error("the prices waiting aren't the longest first")
	}
	if strings.Contains(body, "Blog categories") || strings.Contains(body, `class="stat-label">Staff accounts`) {
		t.Error("the dashboard still counts categories or staff accounts")
	}
}
