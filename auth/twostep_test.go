package auth

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

// RFC 6238's test values for HMAC-SHA1: the secret is "12345678901234567890", and a 6-digit code is the last six
// of the RFC's eight.
func TestTOTPCodes(t *testing.T) {
	secret := base32NoPad.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got, err := TOTPCode(secret, TOTPStep(time.Unix(unix, 0))); err != nil || got != want {
			t.Errorf("at %d: %q, %v; want %q", unix, got, err, want)
		}
	}
	if _, err := TOTPCode("not base32!", 1); err == nil {
		t.Error("a secret that isn't base32")
	}
	if s := NewTOTPSecret(); len(s) != 32 || strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || s == NewTOTPSecret() {
		t.Errorf("secret %q", s)
	}
}

// A code is right for now's step or one either side, typed with spaces too, and only after the last step used.
func TestCheckTOTP(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Date(2026, 12, 16, 14, 0, 10, 0, time.UTC)
	step := TOTPStep(now)
	code := func(s int64) string {
		c, _ := TOTPCode(secret, s)
		return c
	}
	for _, s := range []int64{step - 1, step, step + 1} {
		if got := CheckTOTP(secret, code(s), now, 0); got != s {
			t.Errorf("step %+d: %d", s-step, got)
		}
	}
	for _, s := range []int64{step - 2, step + 2} {
		if got := CheckTOTP(secret, code(s), now, 0); got != 0 {
			t.Errorf("step %+d accepted", s-step)
		}
	}
	if got := CheckTOTP(secret, " "+code(step)[:3]+" "+code(step)[3:]+" ", now, 0); got != step {
		t.Errorf("with spaces: %d", got)
	}
	if got := CheckTOTP(secret, code(step), now, step); got != 0 {
		t.Error("a code used already worked again")
	}
	if got := CheckTOTP(secret, code(step+1), now, step); got != step+1 {
		t.Error("the next step's code after this one's")
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456", "ABCDE-FGHIJ"} {
		if CheckTOTP(secret, bad, now, 0) != 0 {
			t.Errorf("%q accepted", bad)
		}
	}
	if !LooksLikeTOTP(" 123 456 ") || LooksLikeTOTP("ABCDE-12345") || LooksLikeTOTP("1234567") {
		t.Error("LooksLikeTOTP")
	}
}

func TestTOTPURI(t *testing.T) {
	got := TOTPURI("Quick Wasters", "ada@example.com", "JBSWY3DPEHPK3PXP")
	if got != "otpauth://totp/Quick%20Wasters:ada@example.com?algorithm=SHA1&digits=6&issuer=Quick+Wasters&period=30&secret=JBSWY3DPEHPK3PXP" {
		t.Errorf("uri %s", got)
	}
}

// A sealed secret opens only for its account and under its key.
func TestSecretBox(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, err := NewSecretBox(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed := box.Seal("u1", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, "JBSWY3DPEHPK3PXP") || sealed == box.Seal("u1", "JBSWY3DPEHPK3PXP") {
		t.Fatalf("sealed %q", sealed)
	}
	if got, err := box.Open("u1", sealed); err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := box.Open("u2", sealed); err == nil {
		t.Error("opened for another account")
	}
	other := make([]byte, 32)
	_, _ = rand.Read(other)
	box2, _ := NewSecretBox(other)
	if _, err := box2.Open("u1", sealed); err == nil {
		t.Error("opened under another key")
	}
	for _, bad := range []string{"", "JBSWY3DPEHPK3PXP", "v1:!!", "v1:" + strings.Repeat("A", 8)} {
		if _, err := box.Open("u1", bad); err == nil {
			t.Errorf("%q opened", bad)
		}
	}
	if _, err := NewSecretBox(key[:16]); err == nil {
		t.Error("a 16-byte key")
	}
}

// Recovery codes are distinct, and their hash ignores how they're typed.
func TestRecoveryCodes(t *testing.T) {
	codes := NewRecoveryCodes()
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' || seen[c] {
			t.Fatalf("codes %v", codes)
		}
		seen[c] = true
	}
	if len(codes) != RecoveryCodeCount {
		t.Fatalf("%d codes", len(codes))
	}
	c := codes[0]
	if !bytes.Equal(RecoveryHash(c), RecoveryHash(" "+strings.ToLower(strings.ReplaceAll(c, "-", " "))+" ")) || bytes.Equal(RecoveryHash(c), RecoveryHash(codes[1])) {
		t.Error("RecoveryHash")
	}
}
