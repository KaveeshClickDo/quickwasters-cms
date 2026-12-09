package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"quickwasters-cms/services"
)

// ContactForm is the contact form's state, shown by pages/form-result.html.
type ContactForm struct {
	Values map[string]string
	Errors map[string]string
	Error  string // form-level message
	Sent   bool
	Stamp  string // signed render time: posts sooner than minFillTime are bots
}

const (
	minFillTime = 3 * time.Second
	maxFillTime = 24 * time.Hour
)

var contactFields = []string{"firstName", "lastName", "email", "phone", "subject", "message"}

// emailRE: something@something.something, no spaces.
var emailRE = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func (h *Handlers) stamp(now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	m := hmac.New(sha256.New, h.Secret)
	m.Write([]byte("contact:" + ts))
	return ts + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// stampAge verifies a stamp and returns how long ago it was issued.
func (h *Handlers) stampAge(s string, now time.Time) (time.Duration, bool) {
	ts, _, ok := strings.Cut(s, ".")
	if !ok || !hmac.Equal([]byte(h.stamp(time.Unix(atoi64(ts), 0))), []byte(s)) {
		return 0, false
	}
	return now.Sub(time.Unix(atoi64(ts), 0)), true
}

func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// NewContactForm is an empty form with a fresh stamp.
func (h *Handlers) NewContactForm() *ContactForm {
	return &ContactForm{Values: map[string]string{}, Errors: map[string]string{}, Stamp: h.stamp(h.now())}
}

// validateContact checks each field and returns the errors by field name.
func validateContact(v map[string]string) map[string]string {
	errs := map[string]string{}
	count := func(s string) int { return utf8.RuneCountInString(s) }
	req := func(field, label string, maxLen int) {
		switch s := v[field]; {
		case strings.TrimSpace(s) == "":
			errs[field] = label + " is required"
		case count(s) > maxLen:
			errs[field] = label + " must be less than " + strconv.Itoa(maxLen) + " characters"
		}
	}
	req("firstName", "First name", 50)
	req("lastName", "Last name", 50)
	req("subject", "Subject", 200)
	switch e := v["email"]; {
	case strings.TrimSpace(e) == "":
		errs["email"] = "Email is required"
	case !emailRE.MatchString(e) || count(e) > 254:
		errs["email"] = "Please enter a valid email address"
	}
	if count(v["phone"]) > 40 {
		errs["phone"] = "Phone number must be less than 40 characters"
	}
	switch m := v["message"]; {
	case strings.TrimSpace(m) == "":
		errs["message"] = "Message is required"
	case count(m) < 10:
		errs["message"] = "Message must be at least 10 characters"
	case count(m) > 2000:
		errs["message"] = "Message must be less than 2000 characters"
	}
	return errs
}

// ContactSubmit serves POST /api/forms/contact. HTMX gets the "result" block
// of pages/form-result.html back; a plain post gets the whole result page.
func (h *Handlers) ContactSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	now := h.now()
	form := h.NewContactForm()
	for _, f := range contactFields {
		form.Values[f] = strings.TrimSpace(r.PostFormValue(f))
	}
	form.Values["message"] = strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("message"), "\r\n", "\n"))
	status := http.StatusOK

	age, valid := h.stampAge(r.PostFormValue("t"), now)
	if valid && age <= maxFillTime {
		// Keep the first render's time: fixing a field quickly is not a bot.
		form.Stamp = r.PostFormValue("t")
	}
	switch {
	case r.PostFormValue("website") != "":
		// Honeypot filled: a bot. Look successful, send nothing.
		form.Sent = true
	case !valid || age > maxFillTime:
		form.Error, status = "This form expired. Please send it again.", http.StatusUnprocessableEntity
	case age < minFillTime:
		form.Error, status = "Please take a moment to check your message, then send it again.", http.StatusUnprocessableEntity
	case !h.ContactLimit.Allow(h.clientIP(r)):
		form.Error, status = "Too many messages from your connection. Please try again in a few minutes.", http.StatusTooManyRequests
	default:
		if form.Errors = validateContact(form.Values); len(form.Errors) > 0 {
			form.Error, status = "Please fix the errors in the form.", http.StatusUnprocessableEntity
			break
		}
		err := h.Contact.Send(r.Context(), services.ContactMessage{
			FirstName: form.Values["firstName"], LastName: form.Values["lastName"], Email: form.Values["email"],
			Phone: form.Values["phone"], Subject: form.Values["subject"], Message: form.Values["message"],
		})
		if err != nil {
			h.Log.Error("contact form", "err", err)
			form.Error, status = "Failed to send your message. Please try again later.", http.StatusBadGateway
			break
		}
		form.Sent = true
	}

	w.Header().Set("Cache-Control", "private, no-store")
	if r.Header.Get("HX-Request") == "true" {
		// HTMX swaps only 2xx answers by default; errors are shown in the block.
		h.Views.RenderBlock(w, http.StatusOK, "form-result.html", "result", PageData{Page: form})
		return
	}
	m := DefaultMeta("")
	m.Title = PageTitle("Message not sent")
	if form.Sent {
		m.Title = PageTitle("Message sent")
	}
	m.Robots = "noindex"
	h.render(w, r, status, "form-result.html", PageData{Meta: m, Page: form})
}
