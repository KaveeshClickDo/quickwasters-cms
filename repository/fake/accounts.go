package fake

import (
	"context"
	"strings"
	"sync"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/repository"
)

// Accounts is an in-memory repository.Accounts.
type Accounts struct {
	mu       sync.Mutex
	Users    []repository.Account
	Disabled map[string]bool // by ID: signed out, as a disabled account is
	sessions map[string]fakeSession
	failed   map[string]int // wrong passwords in a row, by ID
}

type fakeSession struct {
	auth.NewSession
	lastSeen time.Time
	mfaAt    *time.Time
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

// Sessions, kept as the database keeps them: by the key's hash.

func (a *Accounts) CreateSession(_ context.Context, s auth.NewSession) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions == nil {
		a.sessions = map[string]fakeSession{}
	}
	delete(a.failed, s.UserID) // signing in forgets the wrong tries
	a.sessions[string(s.IDHash)] = fakeSession{NewSession: s, lastSeen: s.ExpiresAt.Add(-auth.TTL)}
	return nil
}

func (a *Accounts) SessionByHash(_ context.Context, h []byte, now time.Time) (*auth.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[string(h)]
	if !ok || !s.ExpiresAt.After(now) || a.Disabled[s.UserID] {
		return nil, auth.ErrNoSession
	}
	for _, u := range a.Users {
		if u.ID == s.UserID {
			return &auth.Session{User: u.User, IDHash: h, LastSeen: s.lastSeen, MFAAt: s.mfaAt}, nil
		}
	}
	return nil, auth.ErrNoSession
}

func (a *Accounts) TouchSession(_ context.Context, h []byte, now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[string(h)]; ok {
		s.lastSeen = now
		a.sessions[string(h)] = s
	}
	return nil
}

func (a *Accounts) DeleteSession(_ context.Context, h []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, string(h))
	return nil
}

func (a *Accounts) DeleteUserSessions(_ context.Context, userID string, keep []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, s := range a.sessions {
		if s.UserID == userID && k != string(keep) {
			delete(a.sessions, k)
		}
	}
	return nil
}

func (a *Accounts) DeleteExpiredSessions(_ context.Context, now time.Time) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := int64(0)
	for k, s := range a.sessions {
		if !s.ExpiresAt.After(now) {
			delete(a.sessions, k)
			n++
		}
	}
	return n, nil
}

// RecordFailedLogin counts a wrong password as the database does: the max-th in a row locks the account.
func (a *Accounts) RecordFailedLogin(_ context.Context, id string, max int, lockUntil time.Time) (*time.Time, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failed == nil {
		a.failed = map[string]int{}
	}
	for i, u := range a.Users {
		if u.ID == id {
			if a.failed[id]++; a.failed[id] >= max {
				a.failed[id] = 0
				until := lockUntil
				a.Users[i].LockedUntil = &until
			}
			return a.Users[i].LockedUntil, nil
		}
	}
	return nil, repository.ErrNotFound
}

// PassSecondStep marks a session as past two-step login, as the admin's second step does.
func (a *Accounts) PassSecondStep(h []byte, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[string(h)]; ok {
		s.mfaAt = &at
		a.sessions[string(h)] = s
	}
}

// Sessions says how many sessions are stored.
func (a *Accounts) Sessions() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.sessions)
}
