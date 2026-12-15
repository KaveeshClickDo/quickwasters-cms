// Package postcodes finds the council area a UK postcode is in, through the
// postcodes.io API (https://postcodes.io): free, with no key, from the ONS
// Postcode Directory. For a London postcode the council area is its borough.
// Only the postcode is sent, and only to the address the CMS is given.
//
// Great Britain's postcode data is used under the OS OpenData licence:
// Contains OS data © Crown copyright and database right; Contains Royal Mail
// data © Royal Mail copyright and database right; Contains National
// Statistics data © Crown copyright and database right. Northern Ireland's
// (postcodes starting BT) is free for non-commercial use only, so those are
// never looked up.
package postcodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// maxAnswer is the most of an answer read; a postcode's is about 3 KB.
	maxAnswer = 64 << 10
	// maxName is the longest council name taken, in characters.
	maxName = 100
)

// Client looks postcodes up in postcodes.io, or in a copy of it.
type Client struct {
	BaseURL string       // "https://api.postcodes.io"
	HTTP    *http.Client // nil: one that waits 10 seconds at most and follows no redirect
}

// defaultClient follows no redirect, so a postcode only ever goes to the
// address the CMS is given.
var defaultClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// compactRE is a UK postcode in capitals without its space: "SW1A1AA".
var compactRE = regexp.MustCompile(`^[A-Z]{1,2}[0-9][A-Z0-9]?[0-9][A-Z]{2}$`)

// Borough is the council area postcode is in, as postcodes.io names it:
// "Westminster", "City of London", "Barnet". It is "" with no error when the
// postcode isn't one, when postcodes.io doesn't know it, or when it is in
// Northern Ireland. Errors never hold the postcode, so they can be logged.
func (c *Client) Borough(ctx context.Context, postcode string) (string, error) {
	pc := strings.ToUpper(strings.Join(strings.Fields(postcode), ""))
	if !compactRE.MatchString(pc) || strings.HasPrefix(pc, "BT") {
		return "", nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/postcodes/"+pc, nil)
	if err != nil {
		return "", errors.New("postcodes.io: its address can't be used")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "quickwasters-cms")
	client := c.HTTP
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// A *url.Error names the address asked for, and so the postcode:
		// keep only what went wrong.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "", fmt.Errorf("postcodes.io: %w", err)
	}
	body := io.LimitReader(resp.Body, maxAnswer)
	defer func() {
		_, _ = io.Copy(io.Discard, body) // read to the end, so the connection is used again
		_ = resp.Body.Close()
	}()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound: // not a postcode it knows, or no longer one
		return "", nil
	default:
		return "", fmt.Errorf("postcodes.io: status %d", resp.StatusCode)
	}
	var answer struct {
		Result *struct {
			AdminDistrict *string `json:"admin_district"`
		} `json:"result"`
	}
	if err := json.NewDecoder(body).Decode(&answer); err != nil {
		return "", fmt.Errorf("postcodes.io: reading its answer: %w", err)
	}
	if answer.Result == nil || answer.Result.AdminDistrict == nil {
		return "", nil
	}
	name := strings.TrimSpace(*answer.Result.AdminDistrict)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("postcodes.io: its council name isn't one")
	}
	return name, nil
}
