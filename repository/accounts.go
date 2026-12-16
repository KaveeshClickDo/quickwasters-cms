package repository

import (
	"context"
	"errors"
	"strings"

	"quickwasters-cms/auth"
)

// Account is a staff user with the password hash, for sign-in only.
type Account struct {
	auth.User
	PasswordHash string
}

// Accounts is the sign-in side of the database: the staff accounts and their sessions.
type Accounts interface {
	auth.Store
	UserByID(ctx context.Context, id string) (*auth.User, error)
	AccountByEmail(ctx context.Context, email string) (*Account, error)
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
	return &Account{User: auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}, PasswordHash: r.PasswordHash}, nil
}
