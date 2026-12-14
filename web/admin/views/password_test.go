package views

import (
	"context"
	"strings"
	"testing"
)

// The sign-in page's password field has its eye button: hidden until the admin's script shows it, named for screen
// readers, and pointing at the field it shows and hides. The field keeps its autocomplete for password managers.
func TestPasswordField(t *testing.T) {
	var b strings.Builder
	if err := LoginPage(LoginData{AssetVersion: "test"}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{
		`<label class="field-label" for="field-password">Password</label>`,
		`type="password" id="field-password" name="password" required autocomplete="current-password"`,
		`class="password-toggle" data-password-toggle aria-controls="field-password" aria-label="Show password" aria-pressed="false" hidden`,
		`<span class="when-hidden">`,
		`<span class="when-shown">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the sign-in page has no %s", want)
		}
	}
	if _, ok := iconPaths["eye-off"]; !ok {
		t.Error("no eye-off icon")
	}
}
