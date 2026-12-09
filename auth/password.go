package auth

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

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
