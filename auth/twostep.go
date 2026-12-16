package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Two-step login: time-based one-time passwords (RFC 6238) as authenticator apps make them, with HMAC-SHA1, 30-second
// steps and 6 digits; the secrets encrypted at rest; and recovery codes for a lost phone.

const (
	totpPeriod = 30 // seconds a code lasts
	totpDigits = 6
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret is a new secret: 20 random bytes, as RFC 4226 advises, in the base32 apps take (32 characters).
func NewTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // never fails
	return base32NoPad.EncodeToString(b)
}

// TOTPStep is the time step t is in.
func TOTPStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// TOTPCode is a secret's code for a time step.
func TOTPCode(secret string, step int64) (string, error) {
	key, err := base32NoPad.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", fmt.Errorf("two-step secret: %w", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000), nil
}

// CheckTOTP is the time step a code is right for: now's, or one either side for a clock a little off, and only a
// step after last, the last one used, so a code works once. 0: the code is wrong, or used.
func CheckTOTP(secret, code string, now time.Time, last int64) int64 {
	code = strings.Join(strings.Fields(code), "")
	if len(code) != totpDigits || strings.Trim(code, "0123456789") != "" {
		return 0
	}
	step := TOTPStep(now)
	for _, s := range []int64{step - 1, step, step + 1} {
		if s <= last {
			continue
		}
		if want, err := TOTPCode(secret, s); err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return s
		}
	}
	return 0
}

// TOTPURI is the otpauth address a QR code gives an authenticator app.
func TOTPURI(issuer, account, secret string) string {
	v := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
}

// SecretBox encrypts two-step secrets with AES-256-GCM under a key from the server's settings (TOTP_KEY), so a copy of
// the database alone can't make codes. The account's ID is authenticated with each secret, so one can't be moved to
// another account.
type SecretBox struct{ aead cipher.AEAD }

// NewSecretBox takes a 32-byte key.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != 32 {
		return nil, errors.New("the two-step key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SecretBox{aead: aead}, nil
}

const sealedPrefix = "v1:"

// Seal encrypts an account's secret.
func (b *SecretBox) Seal(userID, secret string) string {
	nonce := make([]byte, b.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return sealedPrefix + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(secret), []byte(userID)))
}

// Open decrypts an account's secret; it fails for another account's, or under another key.
func (b *SecretBox) Open(userID, sealed string) (string, error) {
	rest, ok := strings.CutPrefix(sealed, sealedPrefix)
	if !ok {
		return "", errors.New("two-step secret: not sealed")
	}
	data, err := base64.RawStdEncoding.DecodeString(rest)
	if err != nil || len(data) < b.aead.NonceSize() {
		return "", errors.New("two-step secret: damaged")
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, data[:n], data[n:], []byte(userID))
	if err != nil {
		return "", errors.New("two-step secret: wrong key or account")
	}
	return string(plain), nil
}

// RecoveryCodeCount is how many recovery codes an account gets.
const RecoveryCodeCount = 10

// NewRecoveryCodes are new recovery codes: 10 letters and digits each (50 random bits), written XXXXX-XXXXX.
func NewRecoveryCodes() []string {
	out := make([]string, RecoveryCodeCount)
	for i := range out {
		t := rand.Text()
		out[i] = t[:5] + "-" + t[5:10]
	}
	return out
}

// RecoveryHash is the hash a recovery code is kept as: its letters and digits in capitals, without spaces or dashes,
// as people may type it.
func RecoveryHash(code string) []byte {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return Hash(b.String())
}

// LooksLikeTOTP reports whether what was typed is a 6-digit code rather than a recovery code.
func LooksLikeTOTP(code string) bool {
	code = strings.Join(strings.Fields(code), "")
	return len(code) == totpDigits && strings.Trim(code, "0123456789") == ""
}
