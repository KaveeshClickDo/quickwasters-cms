package views

import (
	"fmt"
	"strings"

	"github.com/a-h/templ"
	"rsc.io/qr"
)

// QRCode draws text as a QR code in SVG: black squares on white, whatever the admin's theme, with the four-square
// quiet zone scanners need around it, and medium error correction.
func QRCode(text, label string) (templ.Component, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	const quiet = 4
	size := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="qr-code" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="%s">`,
		size, size, templ.EscapeString(label))
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="`, size, size)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return templ.Raw(b.String()), nil
}

// KeyGroups writes a secret in groups of four, as people type it into an app.
func KeyGroups(secret string) string {
	var groups []string
	for len(secret) > 4 {
		groups = append(groups, secret[:4])
		secret = secret[4:]
	}
	return strings.Join(append(groups, secret), " ")
}

// TwoStepData is the second step of signing in: setting up an authenticator app, or a code from it.
type TwoStepData struct {
	Setup        bool            // the account has no two-step login yet
	QR           templ.Component // setting up: the app's QR code
	Key          string          // setting up: the secret, to type in instead
	Email        string
	Next         string
	Error        string
	AssetVersion string
}

// RecoveryCodesData shows new recovery codes, once.
type RecoveryCodesData struct {
	Codes        []string
	Next         string // where Continue goes
	AssetVersion string
}
