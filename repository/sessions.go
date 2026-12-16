package repository

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/db/sqlc"
)

// The sessions table: one row per signed-in device (auth.Store).

var _ auth.Store = (*Postgres)(nil)

// CreateSession stores a sign-in. An address that doesn't parse is left out.
func (p *Postgres) CreateSession(ctx context.Context, s auth.NewSession) error {
	var ip *netip.Addr
	if a, err := netip.ParseAddr(s.IP); err == nil {
		ip = &a
	}
	return p.q.CreateSession(ctx, sqlc.CreateSessionParams{IDHash: s.IDHash, UserID: s.UserID, ExpiresAt: s.ExpiresAt, Ip: ip, UserAgent: s.UserAgent})
}

// SessionByHash returns the session and its account while the session lasts and the account isn't disabled, or
// auth.ErrNoSession.
func (p *Postgres) SessionByHash(ctx context.Context, idHash []byte, now time.Time) (*auth.Session, error) {
	r, err := p.q.GetSessionUser(ctx, sqlc.GetSessionUserParams{IDHash: idHash, Now: now})
	if err != nil {
		if errors.Is(notFound(err), ErrNotFound) {
			return nil, auth.ErrNoSession
		}
		return nil, err
	}
	return &auth.Session{User: auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}, IDHash: idHash, LastSeen: r.LastSeenAt, MFAAt: r.MfaAt}, nil
}

// TouchSession sets the session's last-seen time.
func (p *Postgres) TouchSession(ctx context.Context, idHash []byte, now time.Time) error {
	return p.q.TouchSession(ctx, sqlc.TouchSessionParams{IDHash: idHash, Now: now})
}

// DeleteSession signs one device out.
func (p *Postgres) DeleteSession(ctx context.Context, idHash []byte) error {
	return p.q.DeleteSession(ctx, idHash)
}

// DeleteUserSessions signs an account out everywhere but on the device whose key has the hash keep.
func (p *Postgres) DeleteUserSessions(ctx context.Context, userID string, keep []byte) error {
	if !validID(userID) {
		return nil
	}
	if keep == nil {
		keep = []byte{}
	}
	return p.q.DeleteUserSessions(ctx, sqlc.DeleteUserSessionsParams{UserID: userID, Keep: keep})
}

// DeleteExpiredSessions deletes the sessions that have ended, and says how many.
func (p *Postgres) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	return p.q.DeleteExpiredSessions(ctx, now)
}
