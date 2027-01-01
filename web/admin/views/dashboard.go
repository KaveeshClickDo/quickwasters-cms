package views

import (
	"strconv"
	"time"

	"quickwasters-cms/repository"
	"quickwasters-cms/services"
)

// SinceDay says how many days ago t was, in London, as the dashboard counts a price's wait: today, yesterday, or
// n days ago. Nothing for no time.
func SinceDay(t *time.Time) string {
	if t == nil {
		return ""
	}
	day := func(x time.Time) time.Time {
		y, m, d := x.In(London).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch n := int(day(Now()).Sub(day(*t)).Hours() / 24); {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	default:
		return strconv.Itoa(n) + " days ago"
	}
}

// PriceWait says what an enquiry's price was and how long it has waited: "£185 emailed 3 days ago".
func PriceWait(p repository.AdminPriceWaiting) string {
	s := "Price emailed"
	if p.PricePence != nil {
		s = services.Pounds(int64(*p.PricePence)) + " emailed"
	}
	if w := SinceDay(p.PriceSentAt); w != "" {
		s += " " + w
	}
	return s
}
