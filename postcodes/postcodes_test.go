package postcodes

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// standIn is a stand-in for postcodes.io: it answers by the address asked
// for, and keeps each address.
func standIn(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.RequestURI())
		mu.Unlock()
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "application/json" || r.Header.Get("User-Agent") != "quickwasters-cms" {
			t.Errorf("asked %s %s with %v", r.Method, r.URL, r.Header)
		}
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

func TestBorough(t *testing.T) {
	srv, asked := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/postcodes/SW1A1AA":
			_, _ = io.WriteString(w, `{"status":200,"result":{"postcode":"SW1A 1AA","region":"London","admin_district":"Westminster","codes":{"admin_district":"E09000033"}}}`)
		case "/postcodes/EC2V7HH":
			_, _ = io.WriteString(w, `{"status":200,"result":{"postcode":"EC2V 7HH","admin_district":" City of London "}}`)
		case "/postcodes/GY11AA": // a postcode with no council area
			_, _ = io.WriteString(w, `{"status":200,"result":{"postcode":"GY1 1AA","admin_district":null}}`)
		case "/postcodes/AB10AA": // one that has gone
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"status":404,"error":"Postcode not found","terminated":{"postcode":"AB1 0AA","year_terminated":1996}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"status":404,"error":"Postcode not found"}`)
		}
	})
	c := &Client{BaseURL: srv.URL + "/"}
	for in, want := range map[string]string{
		"SW1A 1AA": "Westminster", "sw1a1aa": "Westminster", " ec2v  7hh ": "City of London", "GY1 1AA": "", "AB1 0AA": "", "ZZ99 1ZZ": "",
		// Never sent: Northern Ireland's, and anything that isn't a postcode.
		"BT1 1AA": "", "": "", "N12": "", "../admin": "", "SW1A 1AA?x=1": "", "SW1A%201AA": "",
	} {
		got, err := c.Borough(context.Background(), in)
		if err != nil || got != want {
			t.Errorf("Borough(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	got := asked()
	if len(got) != 6 {
		t.Errorf("asked %d times: %q", len(got), got)
	}
	for _, p := range got {
		if !strings.HasPrefix(p, "/postcodes/") || strings.Contains(p, "BT") || strings.ContainsAny(p, " ?%.") {
			t.Errorf("asked for %q", p)
		}
	}
}

// Every failure is an error the form can log: it never holds the postcode.
func TestBoroughErrors(t *testing.T) {
	srv, _ := standIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/postcodes/SW1A1AA": // down
			w.WriteHeader(http.StatusBadGateway)
		case "/postcodes/N129PY": // not JSON
			_, _ = io.WriteString(w, "<html>Service unavailable</html>")
		case "/postcodes/W1A0AX": // sent elsewhere: not followed
			http.Redirect(w, r, "http://elsewhere.example/postcodes/W1A0AX", http.StatusFound)
		case "/postcodes/E11AA": // a name that isn't one
			_, _ = io.WriteString(w, `{"status":200,"result":{"admin_district":"Line one\nLine two"}}`)
		case "/postcodes/E12AA": // too long to be read
			_, _ = io.WriteString(w, `{"status":200,"result":{"admin_district":"`+strings.Repeat("a", maxAnswer)+`"}}`)
		case "/postcodes/E13AA": // too slow
			<-r.Context().Done()
		}
	})
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	for _, tc := range []struct{ url, postcode string }{
		{srv.URL, "SW1A 1AA"}, {srv.URL, "N12 9PY"}, {srv.URL, "W1A 0AX"}, {srv.URL, "E1 1AA"}, {srv.URL, "E1 2AA"}, {srv.URL, "E1 3AA"},
		{dead.URL, "SW1A 1AA"}, // nothing there
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		got, err := (&Client{BaseURL: tc.url}).Borough(ctx, tc.postcode)
		cancel()
		if err == nil || got != "" {
			t.Errorf("%s: %q, %v; want an error", tc.postcode, got, err)
			continue
		}
		if msg := err.Error(); strings.Contains(msg, tc.postcode) || strings.Contains(msg, strings.ReplaceAll(tc.postcode, " ", "")) {
			t.Errorf("%s: the error holds the postcode: %v", tc.postcode, err)
		}
	}
}
