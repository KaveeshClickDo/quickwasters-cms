package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"quickwasters-cms/repository"
)

// fakeBoroughs stands in for postcodes.io: it answers from known, or fails
// with err, and keeps each postcode asked for and how long it could wait.
type fakeBoroughs struct {
	mu    sync.Mutex
	known map[string]string
	err   error
	asked []string
	waits []time.Duration
}

func (f *fakeBoroughs) Borough(ctx context.Context, postcode string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, postcode)
	if d, ok := ctx.Deadline(); ok {
		f.waits = append(f.waits, time.Until(d))
	}
	if f.err != nil {
		return "", f.err
	}
	return f.known[postcode], nil
}

// stamp signs a form's render time the way the forms check it.
func stamp(at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, testSecret)
	m.Write([]byte("form:" + ts))
	return ts + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// contactForm is the contact page's form, filled in, by its own field names.
func contactForm(stamp string) url.Values {
	return url.Values{"t": {stamp}, "name-1": {"Eve <Visitor>"}, "email-1": {"eve@example.com"}, "phone-1": {"020 3538 0765"},
		"textarea-1": {"Hello, can you collect a sofa next week?\nIt's on the ground floor."}}
}

// postMultipart posts a form with files: files maps a field name to the
// files' names and contents.
func postMultipart(h http.Handler, path string, form url.Values, files map[string][][2]string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, vs := range form {
		for _, v := range vs {
			_ = w.WriteField(k, v)
		}
	}
	for field, fs := range files {
		for _, f := range fs {
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+f[0]+`"`)
			hdr.Set("Content-Type", "application/octet-stream")
			p, _ := w.CreatePart(hdr)
			_, _ = p.Write([]byte(f[1]))
		}
	}
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, path, &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// A JPEG's first bytes, and an iPhone video's (QuickTime).
const (
	jpegBytes = "\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00 photo"
	movBytes  = "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt   video"
)

func TestFormStamp(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	rec := get(e.h, "/api/forms/stamp")
	if rec.Code != 200 || rec.Body.String() != stamp(e.now) || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("stamp: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
}

func TestContactForm(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	trap := contactForm(s)
	trap.Set("qw-extra", "http://spam.example")
	// Too fast: a bot, with the trap filled or not.
	for _, form := range []url.Values{contactForm(s), trap} {
		if rec := post(e.h, "/api/forms/contact", form); rec.Code != 422 || len(e.mail.msgs) != 0 || len(e.enquiries.Saved) != 0 {
			t.Fatalf("instant post: %d, %d mails", rec.Code, len(e.mail.msgs))
		}
	}
	// No stamp, or one the CMS didn't sign: expired.
	for _, bad := range []string{"", strconv.FormatInt(e.now.Unix(), 10) + ".forged"} {
		if rec := post(e.h, "/api/forms/contact", contactForm(bad)); rec.Code != 422 || !strings.Contains(rec.Body.String(), "This form expired") {
			t.Fatalf("stamp %q: %d", bad, rec.Code)
		}
	}
	e.now = e.now.Add(10 * time.Second)
	// The trap filled, by a bot or by a browser's autofill: kept as spam with its reason, the page any form gets, no
	// email to anyone, and a log line with the form and the reference only.
	rec := post(e.h, "/api/forms/contact", trap)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your message has been sent") || !strings.Contains(rec.Body.String(), "Your reference is <strong>1001</strong>") {
		t.Fatalf("trap: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.enquiries.Saved[0]; got.Status != repository.StatusSpam || !strings.Contains(got.SpamReason, "spam trap was filled in") ||
		got.Name != "Eve <Visitor>" || got.Email != "eve@example.com" || got.SourcePage != "/contact-us/" {
		t.Fatalf("trap kept %+v", got)
	}
	if len(e.mail.msgs) != 0 {
		t.Fatalf("the trap sent %d emails", len(e.mail.msgs))
	}
	if logs := e.logs.String(); !strings.Contains(logs, "form kept as spam") || !strings.Contains(logs, "form=contact enquiry=1001") ||
		strings.Contains(logs, "eve@example.com") || strings.Contains(logs, "Visitor") || strings.Contains(logs, "spam.example") {
		t.Fatalf("log: %s", logs)
	}
	// Checks, in the form's order, in the HTMX block.
	bad := contactForm(s)
	bad.Del("name-1")
	bad.Set("phone-1", "12345")
	rec = post(e.h, "/api/forms/contact", bad, func(r *http.Request) { r.Header.Set("HX-Request", "true") })
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "<html") || !strings.Contains(body, "Full name is required.") ||
		!strings.Contains(body, "Phone number: please enter a UK phone number.") || strings.Index(body, "Full name") > strings.Index(body, "Phone number") {
		t.Fatalf("checks block: %d %s", rec.Code, body)
	}
	// Sent: kept as new, the office told (reply goes to the visitor), the visitor's copy, input escaped.
	rec = post(e.h, "/api/forms/contact", contactForm(s))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your message has been sent") || !strings.Contains(rec.Body.String(), "Your reference is <strong>1002</strong>") {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	got := e.enquiries.Saved[1]
	if got.Kind != repository.KindContact || got.Status != "" || got.SpamReason != "" || got.Name != "Eve <Visitor>" || got.Email != "eve@example.com" ||
		got.Phone != "020 3538 0765" || got.Message != "Hello, can you collect a sofa next week?\nIt's on the ground floor." || got.SourcePage != "/contact-us/" ||
		len(got.Answers) != 0 {
		t.Fatalf("kept %+v", got)
	}
	if len(e.mail.msgs) != 2 {
		t.Fatalf("%d mails", len(e.mail.msgs))
	}
	office, copy := e.mail.msgs[0], e.mail.msgs[1]
	if office.To[0] != "office@example.test" || office.ReplyTo != "eve@example.com" || office.Subject != "Contact message 1002 from Eve <Visitor>" ||
		strings.Contains(office.HTML, "<Visitor>") || !strings.Contains(office.HTML, "next week?<br>It&#39;s on the ground floor.") {
		t.Fatalf("office email %+v", office)
	}
	if copy.To[0] != "eve@example.com" || !strings.Contains(copy.HTML, "Your reference is 1002") {
		t.Fatalf("visitor's copy %+v", copy)
	}
	// 5 forms per 10 minutes from one address.
	for i := 0; i < 5; i++ {
		rec = post(e.h, "/api/forms/contact", contactForm(s))
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6th form = %d", rec.Code)
	}
}

func quoteForm(stamp string) url.Values {
	return url.Values{"t": {stamp}, "name-1": {"Sam Smith"}, "email-1": {"sam@example.com"}, "phone-1": {"+44 7554 002511"},
		"address-1-street_address": {"1 High Road, London"}, "text-1": {"n129py"}, "select-1": {"one"}, "select-2": {"Driveway"},
		"textarea-2": {""}, "textarea-1": {"A sofa and six bags."}}
}

func TestQuoteForm(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	e.now = e.now.Add(time.Minute)
	// A photo and a video, kept privately, the list answers in the visitor's words.
	rec := postMultipart(e.h, "/api/forms/quote", quoteForm(s), map[string][][2]string{
		"upload-1[]": {{"sofa.jpg", jpegBytes}}, "upload-2[]": {{"bags.mov", movBytes}},
	})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your quote request has been sent") {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	got := e.enquiries.Saved[0]
	if got.Kind != repository.KindQuote || got.Postcode != "N12 9PY" || got.Address != "1 High Road, London" || got.Message != "A sofa and six bags." ||
		len(got.Answers) != 2 || got.Answers[0] != (repository.Answer{Q: "Where is your waste located?", A: "Front garden"}) ||
		got.Answers[1] != (repository.Answer{Q: "Parking facility", A: "Driveway"}) {
		t.Fatalf("kept %+v", got)
	}
	if len(got.Files) != 2 || got.Files[0].ContentType != "image/jpeg" || got.Files[1].ContentType != "video/quicktime" ||
		!strings.HasPrefix(got.Files[0].StorageKey, "enquiries/") || !strings.HasSuffix(got.Files[0].StorageKey, ".jpg") {
		t.Fatalf("files %+v", got.Files)
	}
	if b, err := os.ReadFile(filepath.Join(e.private, filepath.FromSlash(got.Files[0].StorageKey))); err != nil || string(b) != jpegBytes {
		t.Fatalf("the photo isn't kept: %v", err)
	}
	// Both emails are kept for the enquiry's history, as sent.
	if em := e.enquiries.Emails; len(em) != 2 || em[0].Number != 1001 || em[0].Kind != "office" || em[0].Status != repository.EmailSent ||
		em[1].Kind != "confirmation" || em[1].To != "sam@example.com" || !strings.Contains(em[1].Text, "Your reference is 1001") || em[0].SentBy != "" {
		t.Fatalf("the emails kept: %+v", em)
	}
	if !strings.Contains(e.mail.msgs[0].HTML, "2 kept with the enquiry") || !strings.Contains(e.mail.msgs[0].Subject, "Quote request 1001 from Sam Smith") {
		t.Fatalf("office email %+v", e.mail.msgs[0])
	}
	// The postcode's borough, looked up once with a short wait, for the office only.
	if got.Borough != "Barnet" || len(e.boroughs.asked) != 1 || e.boroughs.asked[0] != "N12 9PY" {
		t.Fatalf("borough %q, asked %q", got.Borough, e.boroughs.asked)
	}
	if w := e.boroughs.waits[0]; w <= 0 || w > 2*time.Second {
		t.Errorf("the lookup could wait %s", w)
	}
	if !strings.Contains(e.mail.msgs[0].HTML, "Barnet") || strings.Contains(e.mail.msgs[1].HTML, "Barnet") {
		t.Error("the borough belongs in the office's email only")
	}
	// Not a photo, an answer not in the list, a postcode that isn't one: nothing kept.
	bad := quoteForm(s)
	bad.Set("select-1", "the moon")
	bad.Set("text-1", "12345")
	rec = postMultipart(e.h, "/api/forms/quote", bad, map[string][][2]string{"upload-1[]": {{"notes.txt", "just text"}}})
	body := rec.Body.String()
	if rec.Code != 422 || len(e.enquiries.Saved) != 1 || !strings.Contains(body, "please enter a UK postcode") ||
		!strings.Contains(body, "Where is your waste located?: please choose one of the answers.") || !strings.Contains(body, "notes.txt isn&#39;t a photo") {
		t.Fatalf("bad quote: %d %s", rec.Code, body)
	}
	if len(e.boroughs.asked) != 1 {
		t.Errorf("a quote with mistakes was looked up: %q", e.boroughs.asked)
	}
	// The database fails: not sent, no email, no file left behind.
	e.enquiries.Err = errors.New("database down")
	rec = postMultipart(e.h, "/api/forms/quote", quoteForm(s), map[string][][2]string{"upload-1[]": {{"sofa.jpg", jpegBytes}}})
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "couldn&#39;t be sent") || len(e.mail.msgs) != 2 {
		t.Fatalf("database down: %d, %d mails", rec.Code, len(e.mail.msgs))
	}
	n := 0
	_ = filepath.Walk(e.private, func(_ string, fi os.FileInfo, _ error) error {
		if fi != nil && !fi.IsDir() {
			n++
		}
		return nil
	})
	if n != 2 {
		t.Fatalf("%d files kept, want the first quote's 2", n)
	}
}

// A quote that fills the trap is kept as spam like any quote, its photo and
// borough too, and nobody is emailed; one with mistakes is refused, as a
// person's would be.
func TestQuoteFormTrap(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	e.now = e.now.Add(time.Minute)
	form := quoteForm(s)
	form.Set("qw-extra", "x")
	bad := quoteForm(s)
	bad.Set("qw-extra", "x")
	bad.Set("text-1", "12345")
	if rec := post(e.h, "/api/forms/quote", bad); rec.Code != 422 || !strings.Contains(rec.Body.String(), "please enter a UK postcode") || len(e.enquiries.Saved) != 0 {
		t.Fatalf("trap with mistakes: %d %s", rec.Code, rec.Body.String())
	}
	rec := postMultipart(e.h, "/api/forms/quote", form, map[string][][2]string{"upload-1[]": {{"sofa.jpg", jpegBytes}}})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your quote request has been sent") || !strings.Contains(rec.Body.String(), "Your reference is <strong>1001</strong>") {
		t.Fatalf("trap: %d %s", rec.Code, rec.Body.String())
	}
	got := e.enquiries.Saved[0]
	if got.Status != repository.StatusSpam || got.SpamReason == "" || got.Kind != repository.KindQuote || got.Postcode != "N12 9PY" ||
		got.Borough != "Barnet" || len(got.Files) != 1 || len(got.Answers) != 2 {
		t.Fatalf("trap kept %+v", got)
	}
	if len(e.mail.msgs) != 0 || !strings.Contains(e.logs.String(), "form=quote enquiry=1001") {
		t.Fatalf("%d mails, log %s", len(e.mail.msgs), e.logs.String())
	}
}

// The borough never stops a quote: with no postcode, or when the lookup
// fails, the quote is kept and sent without one, and the log holds no postcode.
func TestQuoteFormBorough(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	e.now = e.now.Add(time.Minute)
	noPostcode := quoteForm(s)
	noPostcode.Del("text-1")
	if rec := post(e.h, "/api/forms/quote", noPostcode); rec.Code != 200 || e.enquiries.Saved[0].Borough != "" || len(e.boroughs.asked) != 0 {
		t.Fatalf("no postcode: %d, asked %q", rec.Code, e.boroughs.asked)
	}
	e.boroughs.err = errors.New("postcodes.io: status 502")
	if rec := post(e.h, "/api/forms/quote", quoteForm(s)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your quote request has been sent") {
		t.Fatalf("failed lookup: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.enquiries.Saved[1]; got.Borough != "" || got.Postcode != "N12 9PY" || len(e.mail.msgs) != 4 || strings.Contains(e.mail.msgs[2].HTML, "Borough") {
		t.Fatalf("failed lookup: kept %+v, %d mails", got, len(e.mail.msgs))
	}
	if logs := e.logs.String(); !strings.Contains(logs, "borough lookup") || !strings.Contains(logs, "status 502") || strings.Contains(logs, "N12") {
		t.Fatalf("log: %s", logs)
	}
	// The other forms have no postcode to look up.
	if rec := post(e.h, "/api/forms/contact", contactForm(s)); rec.Code != 200 || len(e.boroughs.asked) != 1 {
		t.Fatalf("contact form: %d, asked %q", rec.Code, e.boroughs.asked)
	}
}

func TestDataRequestForm(t *testing.T) {
	e := newEnv(t, nil, nil, content())
	s := stamp(e.now)
	e.now = e.now.Add(time.Minute)
	e.mail.err = errors.New("mail service down")
	form := url.Values{"t": {s}, "optradio": {"Request Export of Data"}, "form-fname": {"Ada"}, "form-lname": {"Lovelace"},
		"form-email": {"ada@example.com"}, "form-number": {"07554 002511"}, "form-input-text": {"Please send me my data."}, "form_submit_but": {"Send"}}
	// The email fails, but the request is kept, so the visitor sees it sent.
	rec := post(e.h, "/api/forms/data-request", form)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Your request has been sent") {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	got := e.enquiries.Saved[0]
	if got.Kind != repository.KindDataRequest || got.Name != "Ada Lovelace" || got.Phone != "07554 002511" || got.Message != "Please send me my data." ||
		len(got.Answers) != 1 || got.Answers[0].A != "Request export of data" || got.SourcePage != "/privacy-policy/" {
		t.Fatalf("kept %+v", got)
	}
	if !strings.Contains(e.logs.String(), "mail service down") {
		t.Fatal("the failed email isn't logged")
	}
	// An address that isn't a form.
	if rec := post(e.h, "/api/forms/newsletter", form); rec.Code != 404 {
		t.Fatalf("unknown form = %d", rec.Code)
	}
}
