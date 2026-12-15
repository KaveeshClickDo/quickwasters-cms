package repository

import "testing"

func TestPhoneDigits(t *testing.T) {
	for q, want := range map[string]string{
		"07554 002511":       "7554002511",
		"+44 7554 002511":    "7554002511",
		"+44 (0) 7554002511": "7554002511",
		"0044 7554 002511":   "7554002511",
		"002511":             "02511",
		"020 3538":           "203538",
		"12":                 "",
		"N12 9PY":            "",
		"jane":               "",
		"":                   "",
	} {
		if got := phoneDigits(q); got != want {
			t.Errorf("phoneDigits(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestEnquirySearch(t *testing.T) {
	if s := newEnquirySearch("  "); s.pattern != nil || s.compact != nil || s.digits != nil || s.number != nil {
		t.Errorf("blank search: %+v", s)
	}
	s := newEnquirySearch(" 50%_off\\ ")
	if *s.pattern != `%50\%\_off\\%` || *s.compact != `%50\%\_off\\%` || s.number != nil || s.digits != nil {
		t.Errorf("escaped: %q %q %v %v", *s.pattern, *s.compact, s.number, s.digits)
	}
	s = newEnquirySearch("#1042")
	if s.number == nil || *s.number != 1042 {
		t.Errorf("reference: %v", s.number)
	}
	s = newEnquirySearch("n12 9py")
	if *s.compact != "%n129py%" || s.digits != nil || s.number != nil {
		t.Errorf("postcode: %q %v %v", *s.compact, s.digits, s.number)
	}
	s = newEnquirySearch("07554 002511")
	if s.digits == nil || *s.digits != "%7554002511%" {
		t.Errorf("phone: %v", s.digits)
	}
}
