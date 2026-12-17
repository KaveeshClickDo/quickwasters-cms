package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"quickwasters-cms/repository"
	"quickwasters-cms/services"
)

// The website's forms post here: the contact, quote and data request forms.
// Each one is checked again (the pages' own checks can be skipped), kept as an
// enquiry, and sent to the office by email with a copy to the visitor. A
// quote's postcode is looked up for its borough before it's kept.
//
// Against spam: a time stamp the CMS signs, which a person can't send back
// sooner than minFillTime, a limit per address, and a trap: a hidden field
// people leave empty and bots fill in. The pages are static files, so the stamp
// comes from GET /api/forms/stamp, which nginx writes into each form as it
// sends the page (SSI). A form that fills the trap and passes the rest is kept
// as spam, with no email to anyone, rather than thrown away: a browser's
// autofill can fill the trap too, and the office can move a person's message
// out of spam. Its visitor sees what any form's visitor sees.

// trapField is the trap's name: the website writes it into each form
// (TrapField in its internal/cleanup), out of the page's layout so that
// autofill doesn't fill it, under a name no autofill uses.
const trapField = "qw-extra"

// trapReason is why a form that filled the trap is spam, as the office reads it.
const trapReason = "The form's hidden spam trap was filled in. Bots do that, and so can a browser's autofill, so check it before you delete it."

const (
	minFillTime = 3 * time.Second
	maxFillTime = 24 * time.Hour

	maxFormBytes    = 64 << 10 // a form without files
	maxUploadBytes  = 30 << 20 // a form with files, as nginx allows
	maxFiles        = 10
	maxFileBytes    = 25 << 20
	formMemoryBytes = 8 << 20 // uploads beyond this wait in temporary files
)

// BoroughFinder finds the borough a postcode is in (postcodes.Client): "" when
// it isn't known. Its errors never hold the postcode.
type BoroughFinder interface {
	Borough(ctx context.Context, postcode string) (string, error)
}

// boroughWait is the longest a form waits for its postcode's borough. A slow
// or failed lookup leaves the borough empty; it never stops the form.
const boroughWait = 2 * time.Second

// Checks a field's answer must pass.
const (
	checkEmail    = "email"
	checkPhone    = "phone"    // a UK number
	checkPostcode = "postcode" // a UK postcode
)

// formField is one field of a form, by the name the page's form gives it.
type formField struct {
	Name     string            // its name in the page's form
	Label    string            // the question, as the emails and error messages give it
	Into     string            // the enquiry column it fills: name, email, phone, postcode, address or message; "" keeps it as an answer
	Required bool              // as the page marks it
	Max      int               // characters
	Check    string            // checkEmail, checkPhone or checkPostcode
	Options  map[string]string // a list's values, and the words the visitor saw
}

// fileField is a form's file input and what it takes.
type fileField struct {
	Name  string // "upload-1[]"
	Label string
	Video bool // videos; otherwise photos
}

// siteForm is one of the website's forms.
type siteForm struct {
	Kind   string // the enquiry's kind
	Title  string // what it sends, in words: "Quote request"
	Page   string // the page it's on
	Thanks string // shown once it's sent
	Fields []formField
	Files  []fileField
}

// siteForms are the forms on the website's pages, by the last part of the
// address they post to. Their field names are the pages' own.
var siteForms = map[string]siteForm{
	"contact": {
		Kind: repository.KindContact, Title: "Contact message", Page: "/contact-us/",
		Thanks: "Thank you. Your message has been sent, and we'll get back to you as soon as we can.",
		Fields: []formField{
			{Name: "name-1", Label: "Full name", Into: "name", Required: true, Max: 100},
			{Name: "email-1", Label: "Email address", Into: "email", Required: true, Max: 254, Check: checkEmail},
			{Name: "phone-1", Label: "Phone number", Into: "phone", Max: 40, Check: checkPhone},
			{Name: "textarea-1", Label: "Message", Into: "message", Max: 2000},
		},
	},
	"quote": {
		Kind: repository.KindQuote, Title: "Quote request", Page: "/quote-price/",
		Thanks: "Thank you. Your quote request has been sent, and we'll be in touch with a price soon.",
		Fields: []formField{
			{Name: "name-1", Label: "Full name", Into: "name", Required: true, Max: 100},
			{Name: "email-1", Label: "Email address", Into: "email", Required: true, Max: 254, Check: checkEmail},
			{Name: "phone-1", Label: "Phone number", Into: "phone", Required: true, Max: 40, Check: checkPhone},
			{Name: "address-1-street_address", Label: "Address and postcode", Into: "address", Required: true, Max: 300},
			{Name: "text-1", Label: "Postcode", Into: "postcode", Max: 10, Check: checkPostcode},
			{Name: "select-1", Label: "Where is your waste located?", Max: 100, Options: map[string]string{
				"one": "Front garden", "two": "Back garden", "Inside-the-property": "Inside the property",
				"Upstairs": "Upstairs", "Basement": "Basement", "Other-(please-specify)": "Other (please specify)",
			}},
			{Name: "select-2", Label: "Parking facility", Max: 100, Options: map[string]string{
				"one": "Very near and easy access", "Infront-of-the-house": "In front of the house", "Driveway": "Driveway",
				"Back-alleyway": "Back alleyway", "two": "Please specify",
			}},
			{Name: "textarea-2", Label: "More information about location", Max: 1000},
			{Name: "textarea-3", Label: "More information about parking", Max: 1000},
			{Name: "textarea-1", Label: "Additional notes", Into: "message", Max: 500},
		},
		Files: []fileField{
			{Name: "upload-1[]", Label: "Photos of the rubbish"},
			{Name: "upload-2[]", Label: "Video of the rubbish", Video: true},
		},
	},
	"data-request": {
		Kind: repository.KindDataRequest, Title: "Data request", Page: "/privacy-policy/",
		Thanks: "Thank you. Your request has been sent, and we'll reply to you by email.",
		Fields: []formField{
			{Name: "optradio", Label: "Request", Max: 100, Options: map[string]string{
				"Request Deletion data": "Request deletion of data", "Request Export of Data": "Request export of data",
			}},
			{Name: "form-fname", Label: "First name", Into: "name", Required: true, Max: 50},
			{Name: "form-lname", Label: "Last name", Into: "name", Required: true, Max: 50},
			{Name: "form-email", Label: "Email", Into: "email", Required: true, Max: 254, Check: checkEmail},
			{Name: "form-number", Label: "Phone number", Into: "phone", Required: true, Max: 40, Check: checkPhone},
			{Name: "form-input-text", Label: "Your request in detail", Into: "message", Required: true, Max: 2000},
		},
	},
}

// FormResult is a form post's answer, shown by pages/form-result.html.
type FormResult struct {
	Title  string   // "Quote request"
	Back   string   // the form's page
	Sent   bool     // kept (and the office told, or about to be)
	Thanks string   // shown when sent
	Number int64    // the enquiry's reference, when kept
	Error  string   // why it wasn't sent
	Errors []string // the fields to fix, in the form's order
}

// emailRE: something@something.something, no spaces.
var emailRE = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// postcodeRE is the shape of a UK postcode, written in capitals with its space.
var postcodeRE = regexp.MustCompile(`^[A-Z]{1,2}[0-9][A-Z0-9]? [0-9][A-Z]{2}$`)

// ukPhone writes a UK number as its national digits ("02035380765"), or
// returns "" when it isn't one.
func ukPhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '+':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return ""
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "+44"):
		d = "0" + strings.TrimPrefix(strings.TrimPrefix(d, "+44"), "0")
	case strings.HasPrefix(d, "0044"):
		d = "0" + strings.TrimPrefix(strings.TrimPrefix(d, "0044"), "0")
	}
	if strings.Contains(d, "+") || !strings.HasPrefix(d, "0") || len(d) < 10 || len(d) > 11 {
		return ""
	}
	return d
}

// ukPostcode writes a postcode in capitals with one space before its last
// three characters ("N12 9PY"), or returns "" when it isn't one.
func ukPostcode(s string) string {
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	if len(s) < 5 {
		return ""
	}
	s = s[:len(s)-3] + " " + s[len(s)-3:]
	if !postcodeRE.MatchString(s) {
		return ""
	}
	return s
}

func (h *Handlers) stamp(now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	m := hmac.New(sha256.New, h.Secret)
	m.Write([]byte("form:" + ts))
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

// FormStamp serves GET /api/forms/stamp: a fresh signed time stamp, as plain
// text, for nginx to write into a form's hidden "t" field.
func (h *Handlers) FormStamp(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, h.stamp(h.now()))
}

// FormSubmit serves POST /api/forms/{form}. HTMX gets the "result" block of
// pages/form-result.html back; a plain post gets the whole result page.
func (h *Handlers) FormSubmit(w http.ResponseWriter, r *http.Request) {
	form, ok := siteForms[r.PathValue("form")]
	if !ok {
		h.NotFound(w, r)
		return
	}
	res := &FormResult{Title: form.Title, Back: form.Page, Thanks: form.Thanks}
	status := h.submit(r, w, form, res)
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Header.Get("HX-Request") == "true" {
		// HTMX swaps only 2xx answers by default; errors are shown in the block.
		h.Views.RenderBlock(w, http.StatusOK, "form-result.html", "result", PageData{Page: res})
		return
	}
	m := DefaultMeta("")
	m.Title = PageTitle(form.Title + " not sent")
	if res.Sent {
		m.Title = PageTitle(form.Title + " sent")
	}
	m.Robots = "noindex"
	h.render(w, r, status, "form-result.html", PageData{Meta: m, Page: res})
}

// submit checks, keeps and sends one post, fills res and returns the status.
func (h *Handlers) submit(r *http.Request, w http.ResponseWriter, form siteForm, res *FormResult) int {
	limit := int64(maxFormBytes)
	if len(form.Files) > 0 {
		limit = maxUploadBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var err error
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		err = r.ParseMultipartForm(formMemoryBytes)
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			res.Error = "Your files are too big to send together. Please send fewer or smaller ones, or send them on WhatsApp."
			return http.StatusRequestEntityTooLarge
		}
		res.Error = "Your form couldn't be read. Please send it again."
		return http.StatusBadRequest
	}

	now := h.now()
	age, valid := h.stampAge(r.PostFormValue("t"), now)
	switch {
	case !valid || age > maxFillTime:
		res.Error = "This form expired. Please go back, reload the page and send it again."
		return http.StatusUnprocessableEntity
	case age < minFillTime:
		res.Error = "Please take a moment to check your answers, then send them again."
		return http.StatusUnprocessableEntity
	case !h.FormLimit.Allow(h.clientIP(r)):
		res.Error = "Too many forms from your connection. Please try again in a few minutes, or call us."
		return http.StatusTooManyRequests
	}

	in, fields := readForm(r, form, res)
	files := uploads(r, form, res)
	if len(res.Errors) > 0 {
		res.Error = "Please go back and fix these answers:"
		return http.StatusUnprocessableEntity
	}

	// The trap filled: spam, kept like any other form, with the same lookup and
	// answer page, so a bot can't tell it was caught.
	spam := r.PostFormValue(trapField) != ""
	if spam {
		in.Status, in.SpamReason = repository.StatusSpam, trapReason
	}
	in.SourcePage = form.Page
	in.Borough = h.borough(r.Context(), in.Postcode)
	saved, err := h.keepFiles(files, now)
	if err != nil {
		h.Log.Error("form files", "form", form.Kind, "err", err)
		res.Error = "Your photos couldn't be kept. Please send the form again, or send them on WhatsApp."
		return http.StatusInternalServerError
	}
	in.Files = saved
	number, err := h.EnquiryStore.CreateEnquiry(r.Context(), in)
	if err != nil {
		h.Log.Error("form", "form", form.Kind, "err", err)
		for _, f := range saved {
			_ = h.Private.Delete(f.StorageKey)
		}
		res.Error = "Your " + strings.ToLower(form.Title) + " couldn't be sent. Please try again later, or call us."
		return http.StatusInternalServerError
	}
	res.Sent, res.Number = true, number
	if spam {
		// No email: the office finds it under Spam, and the address in the
		// form, which a bot sets, gets nothing.
		h.Log.Warn("form kept as spam: its trap was filled", "form", form.Kind, "enquiry", number)
		return http.StatusOK
	}
	// Kept: a failed email loses nothing, so the visitor still sees it sent.
	if err := h.Enquiries.Notify(r.Context(), services.Enquiry{
		Number: number, Form: form.Title, Name: in.Name, Email: in.Email, Fields: fields,
		Borough: in.Borough, Files: len(saved), Page: form.Page, When: now,
	}); err != nil {
		h.Log.Error("form email", "form", form.Kind, "enquiry", number, "err", err)
	}
	return http.StatusOK
}

// borough is the borough of a form's postcode, or "" when there is no
// postcode, no lookup, or no answer in time.
func (h *Handlers) borough(ctx context.Context, postcode string) string {
	if h.Boroughs == nil || postcode == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, boroughWait)
	defer cancel()
	b, err := h.Boroughs.Borough(ctx, postcode)
	if err != nil {
		h.Log.Warn("borough lookup", "err", err) // the error holds no postcode
		return ""
	}
	return b
}

// readForm checks each field and fills the enquiry, and returns every answer
// in the form's order for the emails. Errors go into res.
func readForm(r *http.Request, form siteForm, res *FormResult) (repository.EnquiryInput, []services.Field) {
	in := repository.EnquiryInput{Kind: form.Kind}
	var fields []services.Field
	for _, f := range form.Fields {
		v := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue(f.Name), "\r\n", "\n"))
		switch {
		case v == "":
			if f.Required {
				res.Errors = append(res.Errors, f.Label+" is required.")
			}
			continue
		case utf8.RuneCountInString(v) > f.Max:
			res.Errors = append(res.Errors, f.Label+" must be at most "+strconv.Itoa(f.Max)+" characters.")
			continue
		}
		if f.Options != nil {
			words, ok := f.Options[v]
			if !ok {
				res.Errors = append(res.Errors, f.Label+": please choose one of the answers.")
				continue
			}
			v = words
		}
		switch f.Check {
		case checkEmail:
			if !emailRE.MatchString(v) {
				res.Errors = append(res.Errors, f.Label+": please enter a valid email address.")
				continue
			}
		case checkPhone:
			if ukPhone(v) == "" {
				res.Errors = append(res.Errors, f.Label+": please enter a UK phone number.")
				continue
			}
		case checkPostcode:
			if v = ukPostcode(v); v == "" {
				res.Errors = append(res.Errors, f.Label+": please enter a UK postcode, such as N12 9PY.")
				continue
			}
		}
		fields = append(fields, services.Field{Label: f.Label, Value: v})
		switch f.Into {
		case "name":
			in.Name = strings.TrimSpace(in.Name + " " + v)
		case "email":
			in.Email = v
		case "phone":
			in.Phone = v
		case "postcode":
			in.Postcode = v
		case "address":
			in.Address = v
		case "message":
			in.Message = v
		default:
			in.Answers = append(in.Answers, repository.Answer{Q: f.Label, A: v})
		}
	}
	return in, fields
}

// upload is a checked file, not kept yet.
type upload struct {
	header      *multipart.FileHeader
	contentType string
	ext         string
}

// Photos and videos a form takes, by the type their first bytes show.
var (
	photoTypes = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/heic": ".heic"}
	videoTypes = map[string]string{"video/mp4": ".mp4", "video/quicktime": ".mov", "video/webm": ".webm", "video/3gpp": ".3gp"}
)

// sniff tells a file's type from its first bytes. Phones' photos and videos
// (HEIC, QuickTime, MP4) start with an ISO "ftyp" box naming their brand; Go's
// own check doesn't know the first two, and knows MP4 only from the whole box.
func sniff(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch brand := string(head[8:12]); brand {
		case "heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1":
			return "image/heic"
		case "qt  ":
			return "video/quicktime"
		case "isom", "iso2", "mp41", "mp42", "avc1", "M4V ", "dash":
			return "video/mp4"
		case "3gp4", "3gp5", "3gp6", "3g2a":
			return "video/3gpp"
		}
	}
	return http.DetectContentType(head)
}

// uploads checks a form's files: what each input takes, and how many and how
// big. Errors go into res.
func uploads(r *http.Request, form siteForm, res *FormResult) []upload {
	if r.MultipartForm == nil {
		return nil
	}
	var out []upload
	for _, ff := range form.Files {
		for _, fh := range r.MultipartForm.File[ff.Name] {
			if fh.Size == 0 && fh.Filename == "" {
				continue // an empty file input
			}
			if len(out) == maxFiles {
				res.Errors = append(res.Errors, "Please send at most "+strconv.Itoa(maxFiles)+" files.")
				return nil
			}
			if fh.Size > maxFileBytes {
				res.Errors = append(res.Errors, fh.Filename+" is too big: each file can be up to "+strconv.Itoa(maxFileBytes>>20)+" MB.")
				continue
			}
			f, err := fh.Open()
			if err != nil {
				res.Errors = append(res.Errors, fh.Filename+" couldn't be read.")
				continue
			}
			head := make([]byte, 512)
			n, _ := io.ReadFull(f, head)
			_ = f.Close()
			ct, _, _ := strings.Cut(sniff(head[:n]), ";")
			types, kind := photoTypes, "a photo"
			if ff.Video {
				types, kind = videoTypes, "a video"
			}
			ext, ok := types[ct]
			if !ok {
				res.Errors = append(res.Errors, ff.Label+": "+fh.Filename+" isn't "+kind+" we can take.")
				continue
			}
			out = append(out, upload{header: fh, contentType: ct, ext: ext})
		}
	}
	return out
}

// keepFiles writes the checked files to the private store under random names,
// and removes them all again if one fails.
func (h *Handlers) keepFiles(files []upload, now time.Time) ([]repository.EnquiryFile, error) {
	var kept []repository.EnquiryFile
	fail := func(err error) ([]repository.EnquiryFile, error) {
		for _, k := range kept {
			_ = h.Private.Delete(k.StorageKey)
		}
		return nil, err
	}
	for _, u := range files {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return fail(err)
		}
		key := path.Join("enquiries", now.Format("2006/01"), hex.EncodeToString(id[:])+u.ext)
		f, err := u.header.Open()
		if err != nil {
			return fail(err)
		}
		n, err := h.Private.Put(key, f)
		_ = f.Close()
		if err != nil {
			return fail(err)
		}
		kept = append(kept, repository.EnquiryFile{StorageKey: key, ContentType: u.contentType, Bytes: n})
	}
	return kept, nil
}
