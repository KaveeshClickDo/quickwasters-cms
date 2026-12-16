// Package auth handles staff sign-ins. Each sign-in is a row in the sessions table: the cookie holds a random key,
// and the database keeps only the key's SHA-256, so a copy of the table can't sign anyone in, and deleting a row signs
// that device out at once. The cookie goes only to the admin's addresses (/admin), from the host that set it, and a
// sign-in lasts until sign-out or TTL.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// CookieName is the sign-in cookie.
	CookieName = "qw_admin"
	// CookiePath limits the cookie to the admin: the public pages never get it.
	CookiePath = "/admin"
	// TTL is how long a sign-in lasts.
	TTL = 12 * time.Hour
	// touchEvery is how stale a session's last-seen time may get before a request updates it.
	touchEvery = time.Minute
	// maxUserAgent is the most of a browser's name kept with its session, in bytes.
	maxUserAgent = 255
)

// Staff roles, as in users.role. Customers have no accounts.
const (
	RoleOwner  = "owner"
	RoleOffice = "office"
	RoleWriter = "writer"
	RoleCrew   = "crew"
)

// User is a signed-in member of staff.
type User struct {
	ID    string
	Name  string
	Email string
	Role  string
}

// IsAdmin reports a user who may use the admin. Until each role has its own
// screens, that is owners only.
func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleOwner }

// DisplayName is the name, or the email when there is none.
func (u *User) DisplayName() string {
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

// ErrNoUser is returned when an ID matches no account, or a disabled one.
var ErrNoUser = errors.New("no such user")

// Session is a signed-in device: whose it is, and the hash of its key, which names it.
type Session struct {
	User     User
	IDHash   []byte
	LastSeen time.Time
	// MFAAt is when the sign-in's second step was passed; nil until then.
	MFAAt *time.Time
}

// NewSession is a sign-in for Store.CreateSession.
type NewSession struct {
	IDHash    []byte
	UserID    string
	ExpiresAt time.Time
	IP        string // the visitor's address; may be empty
	UserAgent string
}

// ErrNoSession is returned for a key that names no session, an expired one, or a disabled account's.
var ErrNoSession = errors.New("no such session")

// Store keeps the sessions.
type Store interface {
	CreateSession(ctx context.Context, s NewSession) error
	// SessionByHash returns the session whose key has this hash, or ErrNoSession.
	SessionByHash(ctx context.Context, idHash []byte, now time.Time) (*Session, error)
	// TouchSession sets the session's last-seen time.
	TouchSession(ctx context.Context, idHash []byte, now time.Time) error
	DeleteSession(ctx context.Context, idHash []byte) error
	// DeleteUserSessions signs an account out everywhere but on the device whose key has the hash keep (none:
	// everywhere).
	DeleteUserSessions(ctx context.Context, userID string, keep []byte) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
}

// Sessions starts, checks and ends sign-ins.
type Sessions struct {
	Store    Store
	Secure   bool                       // set the cookie's Secure flag (production)
	ClientIP func(*http.Request) string // the visitor's address; nil: the connection's
	Now      func() time.Time
	Log      *slog.Logger // may be nil
}

func (s *Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Start signs u in on this device. Every sign-in gets a new key, so a key someone saw before it is worth nothing,
// and a session the request already had (someone else's, say) ends.
func (s *Sessions) Start(w http.ResponseWriter, r *http.Request, u *User) error {
	ctx := r.Context()
	now := s.now()
	// Sign-ins are rare: a good time to drop the expired rows.
	if _, err := s.Store.DeleteExpiredSessions(ctx, now); err != nil {
		s.warn("sessions: expired ones not deleted", err)
	}
	key := rand.Text() // 26 base32 characters, 130 random bits
	ip := ""
	if s.ClientIP != nil {
		ip = s.ClientIP(r)
	} else if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		ip = host
	}
	if err := s.Store.CreateSession(ctx, NewSession{IDHash: Hash(key), UserID: u.ID, ExpiresAt: now.Add(TTL), IP: ip, UserAgent: userAgent(r)}); err != nil {
		return err
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if err := s.Store.DeleteSession(ctx, Hash(c.Value)); err != nil {
			s.warn("sessions: the earlier one not deleted", err)
		}
	}
	http.SetCookie(w, s.cookie(key, int(TTL.Seconds())))
	return nil
}

// End signs this device out: its session is deleted and the cookie cleared. The cookie is cleared even when the
// database fails, and the error is returned.
func (s *Sessions) End(w http.ResponseWriter, r *http.Request) error {
	http.SetCookie(w, s.cookie("", -1))
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		return s.Store.DeleteSession(r.Context(), Hash(c.Value))
	}
	return nil
}

// Middleware puts the signed-in member of staff in the request's context. A key that names no session, an expired
// one, or a disabled account's, is cleared, and the visitor is signed out. A nil Sessions passes requests through.
func (s *Sessions) Middleware(next http.Handler) http.Handler {
	if s == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		now := s.now()
		sess, err := s.Store.SessionByHash(r.Context(), Hash(c.Value), now)
		switch {
		case errors.Is(err, ErrNoSession):
			http.SetCookie(w, s.cookie("", -1))
		case err != nil:
			if s.Log != nil {
				s.Log.Error("sessions: lookup", "err", err)
			}
			http.Error(w, "Could not check your session", http.StatusServiceUnavailable)
			return
		default:
			if now.Sub(sess.LastSeen) >= touchEvery {
				if err := s.Store.TouchSession(r.Context(), sess.IDHash, now); err != nil {
					s.warn("sessions: last seen not updated", err)
				}
			}
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Sessions) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: value, Path: CookiePath, MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode}
}

func (s *Sessions) warn(msg string, err error) {
	if s.Log != nil {
		s.Log.Warn(msg, "err", err)
	}
}

// Hash is the SHA-256 of a session's key, as the database keeps it.
func Hash(key string) []byte {
	h := sha256.Sum256([]byte(key))
	return h[:]
}

// userAgent is the browser's name, cut to maxUserAgent bytes at a character's edge.
func userAgent(r *http.Request) string {
	ua := r.UserAgent()
	if len(ua) > maxUserAgent {
		ua = strings.ToValidUTF8(ua[:maxUserAgent], "")
	}
	return ua
}

type ctxKey struct{}

// SessionFromContext returns the request's session, or nil when no one is signed in.
func SessionFromContext(ctx context.Context) *Session {
	s, _ := ctx.Value(ctxKey{}).(*Session)
	return s
}

// FromContext returns the signed-in user, or nil.
func FromContext(ctx context.Context) *User {
	if s := SessionFromContext(ctx); s != nil {
		return &s.User
	}
	return nil
}

// WithUser returns a context carrying a session for u (tests and internal calls).
func WithUser(ctx context.Context, u *User) context.Context {
	if u == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, &Session{User: *u})
}
