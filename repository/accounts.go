package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/db/sqlc"
)

// Account is a staff user with the password hash, for sign-in only.
type Account struct {
	auth.User
	PasswordHash string
	LockedUntil  *time.Time // after too many wrong passwords in a row
}

// Locked reports whether the account is locked at now.
func (a *Account) Locked(now time.Time) bool { return a.LockedUntil != nil && a.LockedUntil.After(now) }

// Accounts is the sign-in side of the database: the staff accounts and their sessions.
type Accounts interface {
	auth.Store
	UserByID(ctx context.Context, id string) (*auth.User, error)
	AccountByEmail(ctx context.Context, email string) (*Account, error)
	RecordFailedLogin(ctx context.Context, id string, max int, lockUntil time.Time) (*time.Time, error)
}

// UserByID returns an account by its ID, or auth.ErrNoUser. A disabled account counts as gone.
func (p *Postgres) UserByID(ctx context.Context, id string) (*auth.User, error) {
	if !validID(id) {
		return nil, auth.ErrNoUser
	}
	r, err := p.q.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(notFound(err), ErrNotFound) {
			return nil, auth.ErrNoUser
		}
		return nil, err
	}
	return &auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}, nil
}

// AccountByEmail finds the account with this email (ignoring case), or
// ErrNotFound when there is none or it's disabled.
func (p *Postgres) AccountByEmail(ctx context.Context, email string) (*Account, error) {
	r, err := p.q.GetUserByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		return nil, notFound(err)
	}
	if r.DisabledAt != nil {
		return nil, ErrNotFound
	}
	return &Account{User: auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}, PasswordHash: r.PasswordHash, LockedUntil: r.LockedUntil}, nil
}

// RecordFailedLogin counts a wrong password or code. The one that makes max in a row locks the account until
// lockUntil; it gives the account's locked_until, nil when it has never been locked.
func (p *Postgres) RecordFailedLogin(ctx context.Context, id string, max int, lockUntil time.Time) (*time.Time, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	until, err := p.q.RecordFailedLogin(ctx, sqlc.RecordFailedLoginParams{ID: id, Max: int32(max), LockUntil: lockUntil})
	return until, notFound(err)
}
