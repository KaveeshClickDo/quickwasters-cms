package repository

import (
	"context"
	"errors"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/db/sqlc"
)

// Staff accounts as the owner manages them, the emailed links that set a password, and each person's own account.

// StaffMember is a staff account as the admin lists it.
type StaffMember struct {
	ID, Name, Email, Role string
	Disabled              bool
	HasPassword           bool       // false until the person sets one from their invite
	LastLogin             *time.Time // their last sign-in
	InviteEnds            *time.Time // when their newest unused invite ends, if they have one
	LockedUntil           *time.Time // after too many wrong passwords in a row
	TwoStepOn             bool       // two-step login is set up
}

// Label is the person's name, or their email when they have none.
func (s StaffMember) Label() string {
	if s.Name != "" {
		return s.Name
	}
	return s.Email
}

// StaffInput is an invite, or the owner's change to an account (the email stays).
type StaffInput struct{ Name, Email, Role string }

// ErrLastOwner: the change would leave the admin without an enabled owner.
var ErrLastOwner = errors.New("the last owner")

// What an emailed link is for (user_tokens.purpose).
const (
	LinkInvite = "invite"
	LinkReset  = "reset"
)

// AdminStaff lists every staff account, disabled ones too, by name.
func (p *Postgres) AdminStaff(ctx context.Context) ([]StaffMember, error) {
	rows, err := p.q.AdminListStaff(ctx)
	if err != nil {
		return nil, err
	}
	invites, err := p.openInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StaffMember, 0, len(rows))
	for _, r := range rows {
		out = append(out, staffMember(sqlc.AdminGetStaffRow(r), invites))
	}
	return out, nil
}

// AdminStaffMember is one staff account, or ErrNotFound.
func (p *Postgres) AdminStaffMember(ctx context.Context, id string) (StaffMember, error) {
	if !validID(id) {
		return StaffMember{}, ErrNotFound
	}
	r, err := p.q.AdminGetStaff(ctx, id)
	if err != nil {
		return StaffMember{}, notFound(err)
	}
	invites, err := p.openInvites(ctx)
	if err != nil {
		return StaffMember{}, err
	}
	return staffMember(r, invites), nil
}

func staffMember(r sqlc.AdminGetStaffRow, invites map[string]time.Time) StaffMember {
	m := StaffMember{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role, Disabled: r.DisabledAt != nil, HasPassword: r.HasPassword,
		LastLogin: r.LastLoginAt, LockedUntil: r.LockedUntil, TwoStepOn: r.TotpEnabledAt != nil}
	if ends, ok := invites[r.ID]; ok {
		m.InviteEnds = &ends
	}
	return m
}

// openInvites are when each account's newest unused invite ends.
func (p *Postgres) openInvites(ctx context.Context) (map[string]time.Time, error) {
	rows, err := p.q.AdminListOpenInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		out[r.UserID] = r.ExpiresAt
	}
	return out, nil
}

// AdminInviteStaff makes an account with no password, and its invite link: the token's hash, working until
// expires. An email another account has is ErrDuplicate{"email"}.
func (p *Postgres) AdminInviteStaff(ctx context.Context, in StaffInput, tokenHash []byte, expires, now time.Time) (string, error) {
	var id string
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		var err error
		if id, err = q.AdminCreateStaff(ctx, sqlc.AdminCreateStaffParams{Email: in.Email, Name: in.Name, Role: in.Role}); err != nil {
			return dbErr(err)
		}
		return newLink(ctx, q, id, LinkInvite, tokenHash, expires, now)
	})
	return id, err
}

// AdminNewLink gives an account a new link of one kind, in place of its unused ones.
func (p *Postgres) AdminNewLink(ctx context.Context, userID, purpose string, tokenHash []byte, expires, now time.Time) error {
	if !validID(userID) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error { return newLink(ctx, q, userID, purpose, tokenHash, expires, now) })
}

// newLink stores a link in place of the account's unused ones of its kind, and clears out ended links.
func newLink(ctx context.Context, q *sqlc.Queries, userID, purpose string, tokenHash []byte, expires, now time.Time) error {
	if err := q.DeleteExpiredUserTokens(ctx, now); err != nil {
		return err
	}
	if err := q.DeleteUserTokens(ctx, sqlc.DeleteUserTokensParams{UserID: userID, Purpose: purpose}); err != nil {
		return err
	}
	return q.CreateUserToken(ctx, sqlc.CreateUserTokenParams{TokenHash: tokenHash, UserID: userID, Purpose: purpose, ExpiresAt: expires})
}

// AdminUpdateStaff changes an account's name and role. Taking the owner's role from the last enabled owner is
// ErrLastOwner.
func (p *Postgres) AdminUpdateStaff(ctx context.Context, id string, in StaffInput) error {
	if !validID(id) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		if in.Role != auth.RoleOwner {
			if err := lastOwner(ctx, q, id); err != nil {
				return err
			}
		}
		return rows(q.AdminUpdateStaff(ctx, sqlc.AdminUpdateStaffParams{ID: id, Name: in.Name, Role: in.Role}))
	})
}

// AdminDisableStaff disables an account: it can't sign in, and its sessions and unused links end. The last
// enabled owner can't be disabled (ErrLastOwner); an account that is disabled already is ErrNotFound.
func (p *Postgres) AdminDisableStaff(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		if err := lastOwner(ctx, q, id); err != nil {
			return err
		}
		if err := rows(q.AdminDisableStaff(ctx, id)); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, sqlc.DeleteUserSessionsParams{UserID: id, Keep: []byte{}}); err != nil {
			return err
		}
		for _, purpose := range []string{LinkInvite, LinkReset} {
			if err := q.DeleteUserTokens(ctx, sqlc.DeleteUserTokensParams{UserID: id, Purpose: purpose}); err != nil {
				return err
			}
		}
		return nil
	})
}

// AdminEnableStaff enables a disabled account again, unlocked; an enabled one is ErrNotFound.
func (p *Postgres) AdminEnableStaff(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminEnableStaff(ctx, id))
}

// AdminUnlockStaff unlocks an account locked at now; one that isn't is ErrNotFound.
func (p *Postgres) AdminUnlockStaff(ctx context.Context, id string, now time.Time) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.AdminUnlockStaff(ctx, sqlc.AdminUnlockStaffParams{ID: id, Now: now}))
}

// lastOwner is ErrLastOwner when id is the only enabled owner. It locks the owners' rows until the transaction ends,
// so two changes at once can't each take one of the last two.
func lastOwner(ctx context.Context, q *sqlc.Queries, id string) error {
	owners, err := q.AdminLockOwners(ctx)
	if err != nil {
		return err
	}
	if len(owners) == 1 && owners[0] == id {
		return ErrLastOwner
	}
	return nil
}

// ---- Links ---------------------------------------------------------------------

// LinkAccount is the account a link is for while it can be used, and when it ends; ErrNotFound when it's unknown,
// used or ended, or the account is disabled.
func (p *Postgres) LinkAccount(ctx context.Context, tokenHash []byte, purpose string, now time.Time) (auth.User, time.Time, error) {
	r, err := p.q.GetUserToken(ctx, sqlc.GetUserTokenParams{TokenHash: tokenHash, Purpose: purpose, Now: now})
	if err != nil {
		return auth.User{}, time.Time{}, notFound(err)
	}
	return auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}, r.ExpiresAt, nil
}

// UseLink uses a link, once, to set its account's password, which signs the account out everywhere; ErrNotFound
// when the link can't be used.
func (p *Postgres) UseLink(ctx context.Context, tokenHash []byte, purpose, passwordHash string, now time.Time) (auth.User, error) {
	var u auth.User
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		id, err := q.UseUserToken(ctx, sqlc.UseUserTokenParams{TokenHash: tokenHash, Purpose: purpose, Now: now})
		if err != nil {
			return notFound(err)
		}
		if err := rows(q.SetUserPassword(ctx, sqlc.SetUserPasswordParams{ID: id, PasswordHash: passwordHash})); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, sqlc.DeleteUserSessionsParams{UserID: id, Keep: []byte{}}); err != nil {
			return err
		}
		r, err := q.GetUserByID(ctx, id)
		if err != nil {
			return notFound(err)
		}
		u = auth.User{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role}
		return nil
	})
	return u, err
}

// ---- One's own account -----------------------------------------------------------

// Device is a signed-in device: a session.
type Device struct {
	IDHash             []byte
	SignedIn, LastSeen time.Time
	IP, UserAgent      string
}

// AdminDevices are an account's signed-in devices, the latest used first.
func (p *Postgres) AdminDevices(ctx context.Context, userID string, now time.Time) ([]Device, error) {
	if !validID(userID) {
		return []Device{}, nil
	}
	rows, err := p.q.ListUserSessions(ctx, sqlc.ListUserSessionsParams{UserID: userID, Now: now})
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		d := Device{IDHash: r.IDHash, SignedIn: r.CreatedAt, LastSeen: r.LastSeenAt, UserAgent: r.UserAgent}
		if r.Ip != nil {
			d.IP = r.Ip.String()
		}
		out = append(out, d)
	}
	return out, nil
}

// AdminSetName changes an account's name.
func (p *Postgres) AdminSetName(ctx context.Context, id, name string) error {
	if !validID(id) {
		return ErrNotFound
	}
	return rows(p.q.SetUserName(ctx, sqlc.SetUserNameParams{ID: id, Name: name}))
}

// AdminPasswordHash is an enabled account's password hash.
func (p *Postgres) AdminPasswordHash(ctx context.Context, id string) (string, error) {
	if !validID(id) {
		return "", ErrNotFound
	}
	h, err := p.q.GetUserPasswordHash(ctx, id)
	return h, notFound(err)
}

// AdminSetPassword sets an account's password and signs it out everywhere but on the device whose session has the
// hash keep.
func (p *Postgres) AdminSetPassword(ctx context.Context, id, passwordHash string, keep []byte) error {
	if !validID(id) {
		return ErrNotFound
	}
	if keep == nil {
		keep = []byte{}
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		if err := rows(q.SetUserPassword(ctx, sqlc.SetUserPasswordParams{ID: id, PasswordHash: passwordHash})); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, sqlc.DeleteUserSessionsParams{UserID: id, Keep: keep})
	})
}
