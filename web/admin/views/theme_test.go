package views

import (
	"context"
	"strings"
	"testing"
)

// The admin opens light for everyone, the sign-in pages too: only dark picked with the sun and moon button, which the
// browser keeps, makes it dark, never the device's own dark-mode setting.
func TestThemeIsLightByDefault(t *testing.T) {
	var b strings.Builder
	if err := head("Dashboard", "v1").Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "prefers-color-scheme") || !strings.Contains(out, `document.documentElement.dataset.theme = theme === "dark" ? "dark" : "light";`) ||
		!strings.Contains(out, `localStorage.getItem("qw-admin-theme")`) {
		t.Errorf("the head's theme script isn't light by default: %s", out)
	}
}
