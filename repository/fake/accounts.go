package fake

import (
	"context"
	"strings"
	"sync"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
)

// Accounts is an in-memory repository.Accounts.
type Accounts struct {
	mu    sync.Mutex
	Users []repository.Account
}

var _ repository.Accounts = (*Accounts)(nil)

func (a *Accounts) UserByID(_ context.Context, id string) (*auth.User, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.Users {
		if u.ID == id {
			x := u.User
			return &x, nil
		}
	}
	return nil, auth.ErrNoUser
}

func (a *Accounts) AccountByEmail(_ context.Context, email string) (*repository.Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.Users {
		if strings.EqualFold(u.Email, strings.TrimSpace(email)) {
			x := u
			return &x, nil
		}
	}
	return nil, repository.ErrNotFound
}
