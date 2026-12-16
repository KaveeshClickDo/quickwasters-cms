package repository

import (
	"context"
	"time"

	"quickwasters-cms/db/sqlc"
)

// Two-step login: an account's secret (sealed by auth.SecretBox), the last code's time step, and its recovery
// codes, kept as hashes.

// TwoStep is an account's two-step login.
type TwoStep struct {
	Secret       string     // sealed; empty until setting up begins
	EnabledAt    *time.Time // nil until it's set up
	LastStep     int64      // the time step of the last code used
	LockedUntil  *time.Time
	RecoveryLeft int // unused recovery codes
}

// AdminTwoStep is an enabled account's two-step login, or ErrNotFound.
func (p *Postgres) AdminTwoStep(ctx context.Context, userID string) (TwoStep, error) {
	if !validID(userID) {
		return TwoStep{}, ErrNotFound
	}
	r, err := p.q.GetTwoStep(ctx, userID)
	if err != nil {
		return TwoStep{}, notFound(err)
	}
	return TwoStep{Secret: r.TotpSecret, EnabledAt: r.TotpEnabledAt, LastStep: r.TotpLastStep, LockedUntil: r.LockedUntil, RecoveryLeft: int(r.RecoveryLeft)}, nil
}

// AdminSetPendingSecret keeps the sealed secret of an account setting up two-step login; one with it on keeps its
// own (ErrNotFound).
func (p *Postgres) AdminSetPendingSecret(ctx context.Context, userID, sealed string) error {
	if !validID(userID) {
		return ErrNotFound
	}
	return rows(p.q.SetPendingTOTPSecret(ctx, sqlc.SetPendingTOTPSecretParams{ID: userID, Secret: sealed}))
}

// AdminEnableTwoStep turns two-step login on once its first code (at step) is right, with new recovery codes, and
// completes the sign-in of the session whose key has the hash sessionHash. ErrNotFound: it's on already.
func (p *Postgres) AdminEnableTwoStep(ctx context.Context, userID string, step int64, recovery [][]byte, sessionHash []byte, now time.Time) error {
	if !validID(userID) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error {
		if err := rows(q.EnableTOTP(ctx, sqlc.EnableTOTPParams{ID: userID, Step: step, Now: now})); err != nil {
			return err
		}
		if err := replaceRecoveryCodes(ctx, q, userID, recovery); err != nil {
			return err
		}
		return q.PassSecondStep(ctx, sqlc.PassSecondStepParams{IDHash: sessionHash, Now: now})
	})
}

// AdminPassWithCode completes a sign-in with a code from the app, for its time step, once: false when a code for that
// step or a later one was used already.
func (p *Postgres) AdminPassWithCode(ctx context.Context, userID string, step int64, sessionHash []byte, now time.Time) (bool, error) {
	if !validID(userID) {
		return false, ErrNotFound
	}
	used := false
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		n, err := q.UseTOTPStep(ctx, sqlc.UseTOTPStepParams{ID: userID, Step: step})
		if err != nil || n == 0 {
			return err
		}
		used = true
		return q.PassSecondStep(ctx, sqlc.PassSecondStepParams{IDHash: sessionHash, Now: now})
	})
	return used, err
}

// AdminPassWithRecoveryCode completes a sign-in with a recovery code, once: false when it isn't one of the account's
// unused codes.
func (p *Postgres) AdminPassWithRecoveryCode(ctx context.Context, userID string, codeHash, sessionHash []byte, now time.Time) (bool, error) {
	if !validID(userID) {
		return false, ErrNotFound
	}
	used := false
	err := p.inTx(ctx, func(q *sqlc.Queries) error {
		n, err := q.UseRecoveryCode(ctx, sqlc.UseRecoveryCodeParams{UserID: userID, CodeHash: codeHash, Now: now})
		if err != nil || n == 0 {
			return err
		}
		used = true
		return q.PassSecondStep(ctx, sqlc.PassSecondStepParams{IDHash: sessionHash, Now: now})
	})
	return used, err
}

// AdminNewRecoveryCodes replaces an account's recovery codes.
func (p *Postgres) AdminNewRecoveryCodes(ctx context.Context, userID string, recovery [][]byte) error {
	if !validID(userID) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error { return replaceRecoveryCodes(ctx, q, userID, recovery) })
}

func replaceRecoveryCodes(ctx context.Context, q *sqlc.Queries, userID string, recovery [][]byte) error {
	if err := q.DeleteRecoveryCodes(ctx, userID); err != nil {
		return err
	}
	for _, h := range recovery {
		if err := q.AddRecoveryCode(ctx, sqlc.AddRecoveryCodeParams{UserID: userID, CodeHash: h}); err != nil {
			return err
		}
	}
	return nil
}

// AdminResetTwoStep turns an account's two-step login off, so it's set up again at the next sign-in: the secret and
// the recovery codes go, and so do its sessions.
func (p *Postgres) AdminResetTwoStep(ctx context.Context, userID string) error {
	if !validID(userID) {
		return ErrNotFound
	}
	return p.inTx(ctx, func(q *sqlc.Queries) error { return clearTwoStep(ctx, q, userID) })
}

func clearTwoStep(ctx context.Context, q *sqlc.Queries, userID string) error {
	if err := rows(q.ResetTOTP(ctx, userID)); err != nil {
		return err
	}
	if err := q.DeleteRecoveryCodes(ctx, userID); err != nil {
		return err
	}
	return q.DeleteUserSessions(ctx, sqlc.DeleteUserSessionsParams{UserID: userID, Keep: []byte{}})
}
