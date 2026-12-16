package auth

import (
	"errors"
	"strconv"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLength is the fewest characters a new password may have.
const MinPasswordLength = 12

// maxPasswordBytes is bcrypt's limit: it ignores anything past it.
const maxPasswordBytes = 72

// PasswordProblem says what's wrong with a new password, or "" when it will do.
func PasswordProblem(pw string) string {
	switch {
	case utf8.RuneCountInString(pw) < MinPasswordLength:
		return "Use at least " + strconv.Itoa(MinPasswordLength) + " characters."
	case len(pw) > maxPasswordBytes:
		return "Use at most 72 bytes: about 72 letters, fewer with accents or emoji."
	}
	return ""
}

// HashPassword hashes with bcrypt cost 10, as bcryptjs did, so both sites
// can verify each other's hashes while they share the database.
func HashPassword(pw string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), 10)
	return string(h), err
}

// CheckPassword compares a bcryptjs ($2a$/$2b$) or Go hash with a password.
// A missing hash never matches.
func CheckPassword(hash, pw string) bool {
	if hash == "" {
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
	return err == nil
}

// dummyHash is compared against when the email is unknown, so a failed
// sign-in takes the same time whether or not the account exists.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not a password"), 10)

// CheckUnknown burns the same time as CheckPassword for an unknown email.
func CheckUnknown(pw string) { _ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw)) }

// ErrBadCredentials is the one message for a wrong email or password.
var ErrBadCredentials = errors.New("invalid email or password")
