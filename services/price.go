package services

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"quickwasters-cms/mail"
)

// PriceEmail is a price the office sends a customer from the enquiry inbox.
type PriceEmail struct {
	Number  int64  // the enquiry's reference
	Name    string // the customer's name
	Email   string // where it goes
	Pence   int64  // the price
	Message string // the office's words, which may run over several paragraphs
	SentBy  string // the staff member who sends it, for the enquiry's history
}

// DefaultPriceMessage is the reply the office starts from. It states nothing
// but what the site does: the office's number, and that a price is given once
// the job's details are in.
const DefaultPriceMessage = "Thank you for asking us for a quote. Based on the details you sent us, our price for the job is below.\n\n" +
	"To book, reply to this email or call us on 020 3538 0765, and let us know a day that suits you."

// SendPrice emails a price to the customer, with replies going to the office.
// The email is kept for the enquiry's history; the caller records the price
// once it's sent.
func (s *Enquiries) SendPrice(ctx context.Context, p PriceEmail) error {
	if s.From == "" {
		return fmt.Errorf("enquiry email is not configured")
	}
	if p.Email == "" {
		return fmt.Errorf("enquiry %d has no email address", p.Number)
	}
	html, err := PriceHTML(p)
	if err != nil {
		return err
	}
	return s.send(ctx, p.Number, "price", p.SentBy, mail.Message{
		From: s.From, To: []string{p.Email}, ReplyTo: s.replyTo(ctx),
		Subject: PriceSubject(p.Number), HTML: html,
	})
}

// PriceSubject is the price email's subject.
func PriceSubject(number int64) string {
	return fmt.Sprintf("Your quote from Quick Wasters (reference %d)", number)
}

// Pounds writes pence as the site writes money: "£120", "£1,200", "£120.50".
func Pounds(pence int64) string {
	sign := ""
	if pence < 0 {
		sign, pence = "-", -pence
	}
	whole := strconv.FormatInt(pence/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if p := pence % 100; p != 0 {
		return fmt.Sprintf("%s£%s.%02d", sign, b.String(), p)
	}
	return sign + "£" + b.String()
}

var priceEmail = template.Must(template.New("p").Funcs(emailFuncs).Parse(`<!DOCTYPE html>
<html lang="en-GB"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Your quote from Quick Wasters</title>
` + emailStyle + `
</head><body><div class="container">
<h1>Your quote from Quick Wasters</h1>
<div class="content">
<p>Dear {{ .P.Name }},</p>
{{ range .Paragraphs }}<p>{{ range $i, $l := lines . }}{{ if $i }}<br>{{ end }}{{ $l }}{{ end }}</p>
{{ end }}<div class="field"><div class="label">Our price:</div><div class="value"><strong>{{ .Price }}</strong></div></div>
<p>Your reference is {{ .P.Number }}.</p>
</div>
<div class="footer"><p>Quick Wasters</p></div>
</div></body></html>`))

// PriceHTML is the price email: the office's message, a paragraph for each
// blank-line break, then the price and the reference.
func PriceHTML(p PriceEmail) (string, error) {
	p.Name = greetingName(p.Name)
	var b bytes.Buffer
	err := priceEmail.Execute(&b, map[string]any{"P": p, "Paragraphs": paragraphs(p.Message), "Price": Pounds(p.Pence)})
	return b.String(), err
}

// paragraphs splits the office's message at its blank lines.
func paragraphs(message string) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n\n") {
		if para = strings.TrimSpace(para); para != "" {
			out = append(out, para)
		}
	}
	return out
}

// greetingName is who an email to a customer is to: "Dear Jane Smith,", or
// "Dear customer," when the form left the name out.
func greetingName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "customer"
	}
	return name
}
