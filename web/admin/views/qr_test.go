package views

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"rsc.io/qr"
)

// The SVG draws exactly the library's code: each black square where it has one, inside a quiet zone of four, on
// white; the label is escaped.
func TestQRCode(t *testing.T) {
	text := "otpauth://totp/Quick%20Wasters:ada@example.com?algorithm=SHA1&digits=6&issuer=Quick+Wasters&period=30&secret=JBSWY3DPEHPK3PXP"
	c, err := QRCode(text, `For "your" app <now>`)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	svg := b.String()
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		t.Fatal(err)
	}
	size := strconv.Itoa(code.Size + 8)
	for _, want := range []string{
		`viewBox="0 0 ` + size + ` ` + size + `"`, `<rect width="` + size + `" height="` + size + `" fill="#ffffff"/>`,
		`aria-label="For &#34;your&#34; app &lt;now&gt;"`, `shape-rendering="crispEdges"`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("svg lacks %s", want)
		}
	}
	black := map[[2]int]bool{}
	for _, m := range regexp.MustCompile(`M(\d+) (\d+)h1v1h-1z`).FindAllStringSubmatch(svg, -1) {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		black[[2]int{x, y}] = true
	}
	n := 0
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				n++
			}
			if code.Black(x, y) != black[[2]int{x + 4, y + 4}] {
				t.Fatalf("square %d,%d differs", x, y)
			}
		}
	}
	if n != len(black) || n == 0 {
		t.Fatalf("%d black squares drawn, %d in the code", len(black), n)
	}
	if KeyGroups("JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP") != "JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP" || KeyGroups("ABCDEF") != "ABCD EF" {
		t.Error("KeyGroups")
	}
}
