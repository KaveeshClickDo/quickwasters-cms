package admin

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// The inbox as a spreadsheet: every enquiry its filter and search match, not
// only one page, as a CSV file that opens in Excel.

// csvHeader names the export's columns.
var csvHeader = []string{
	"Reference", "Received", "Form", "Status", "Name", "Email", "Phone", "Postcode", "Borough", "Address",
	"Message", "Answers", "Photos and videos", "Price (£)", "Price emailed", "Sent from", "Last changed",
}

// csvTime is how the export writes a time: London time, a form Excel reads.
func csvTime(t time.Time) string { return t.In(views.London).Format("2006-01-02 15:04") }

// safeCell keeps what a customer typed from running as a formula when the
// file is opened in a spreadsheet: a cell starting with =, +, -, @, a tab or
// a return gets a ' first, as OWASP advises.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// csvRow is one enquiry's row, in csvHeader's order.
func csvRow(e repository.AdminEnquiryRow) []string {
	answers := make([]string, 0, len(e.Answers))
	for _, a := range e.Answers {
		answers = append(answers, a.Q+": "+a.A)
	}
	price, sent := "", ""
	if e.PricePence != nil {
		price = fmt.Sprintf("%d.%02d", *e.PricePence/100, *e.PricePence%100)
	}
	if e.PriceSentAt != nil {
		sent = csvTime(*e.PriceSentAt)
	}
	row := []string{
		strconv.FormatInt(e.Number, 10), csvTime(e.CreatedAt), views.KindLabel(e.Kind), repository.StatusLabel(e.Status),
		e.Name, e.Email, e.Phone, e.Postcode, e.Borough, e.Address, e.Message, strings.Join(answers, "\n"),
		strconv.Itoa(e.Files), price, sent, e.SourcePage, csvTime(e.UpdatedAt),
	}
	for i := range row {
		row[i] = safeCell(row[i])
	}
	return row
}

// exportEnquiries sends the enquiries the inbox's filter matches as a CSV
// file, UTF-8 with a byte-order mark so Excel reads "£" right.
func (a *Admin) exportEnquiries(w http.ResponseWriter, r *http.Request) {
	boroughs, err := a.Store.AdminEnquiryBoroughs(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	f := enquiryFilter(r, boroughs)
	f.All = true
	res, err := a.Store.AdminEnquiries(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	name := "enquiries-" + time.Now().In(views.London).Format("2006-01-02") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	out := csv.NewWriter(w)
	out.UseCRLF = true
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // the byte-order mark
	_ = out.Write(csvHeader)
	for _, e := range res.Rows {
		_ = out.Write(csvRow(e))
	}
	out.Flush()
	if err := out.Error(); err != nil {
		a.log(slog.LevelWarn, "admin: enquiry export", "err", err)
	}
	a.record(r, "enquiry.export", "enquiry", "", exportSummary(len(res.Rows), f))
}

// exportSummary is how the log names an export: how many enquiries, and the filter without the search's words,
// which can be a customer's name.
func exportSummary(n int, f repository.EnquiryFilter) string {
	s := "Exported " + strconv.Itoa(n) + " enquiries to a CSV file"
	if n == 1 {
		s = "Exported 1 enquiry to a CSV file"
	}
	var by []string
	if f.Status != "" {
		by = append(by, "status "+repository.StatusLabel(f.Status))
	}
	if f.Kind != "" {
		by = append(by, "form "+views.KindLabel(f.Kind))
	}
	if f.Borough != "" {
		by = append(by, "borough "+f.Borough)
	}
	if f.Query != "" {
		by = append(by, "a search")
	}
	if len(by) > 0 {
		s += " (" + strings.Join(by, ", ") + ")"
	}
	return s
}
