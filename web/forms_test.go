package web

import "testing"

func TestUKPhoneAndPostcode(t *testing.T) {
	for in, want := range map[string]string{
		"020 3538 0765": "02035380765", "+44 (0)20 3538 0765": "02035380765", "+44 7554 002511": "07554002511",
		"0044 7554 002511": "07554002511", "0800 567 7755": "08005677755", "12345": "", "020 3538 0765 ext": "", "+1 202 555 0100": "",
	} {
		if got := ukPhone(in); got != want {
			t.Errorf("ukPhone(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"n129py": "N12 9PY", "SW1A 1AA": "SW1A 1AA", " w1a  0ax ": "W1A 0AX", "12345": "", "N12": ""} {
		if got := ukPostcode(in); got != want {
			t.Errorf("ukPostcode(%q) = %q, want %q", in, got, want)
		}
	}
}

// The iPhone's photos and videos start with an ISO "ftyp" box, which Go's own
// check doesn't know.
func TestSniff(t *testing.T) {
	for in, want := range map[string]string{
		"\x00\x00\x00\x18ftypheic\x00\x00\x00\x00": "image/heic",
		"\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00": "image/heic",
		"\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00": "video/quicktime",
		"\x00\x00\x00\x18ftypisom\x00\x00\x02\x00": "video/mp4",
		"\xff\xd8\xff\xe0\x00\x10JFIF":             "image/jpeg",
		"plain text":                               "text/plain; charset=utf-8",
	} {
		if got := sniff([]byte(in)); got != want {
			t.Errorf("sniff(%q) = %q, want %q", in, got, want)
		}
	}
}
