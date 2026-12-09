// Package auth handles sign-in sessions: a signed JWT in the HttpOnly "token"
// cookie (claims id, role, exp), checked on every request, with the user
// loaded from the database so role changes and deletions take effect at once.
// Every token is verified (HS256, expiry, issuer).
package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// CookieName is the session cookie; the page cache skips requests that carry it.
const CookieName = "token"

// TTL is how long a session lasts.
const TTL = 7 * 24 * time.Hour

const issuer = "quickwasters-cms"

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

// Users loads a user by ID; ErrNoUser when there is none.
type Users interface {
	UserByID(ctx context.Context, id string) (*User, error)
}

// ErrNoUser is returned by Users when the ID matches nothing.
var ErrNoUser = errors.New("no such user")

// Sessions issues and checks session cookies.
type Sessions struct {
	Secret []byte
	Secure bool // set the Secure flag (production)
	Users  Users
	Now    func() time.Time
}

type claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func (s *Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Start signs the user in: sets the session cookie.
func (s *Sessions) Start(w http.ResponseWriter, u *User) error {
	now := s.now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Role: u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: u.ID, Issuer: issuer,
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(TTL)),
		},
	})
	signed, err := token.SignedString(s.Secret)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: signed, Path: "/", MaxAge: int(TTL.Seconds()),
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// End signs the visitor out.
func (s *Sessions) End(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// userID verifies a token and returns its subject.
func (s *Sessions) userID(raw string) (string, error) {
	var c claims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return s.Secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil {
		return "", err
	}
	if c.Subject == "" {
		return "", errors.New("token has no subject")
	}
	return c.Subject, nil
}

type ctxKey struct{}

// Middleware loads the signed-in user into the request context. A token that
// fails to verify, or whose user no longer exists, is cleared so the visitor
// is treated as signed out (and served cached pages again).
func (s *Sessions) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		id, err := s.userID(c.Value)
		if err == nil {
			var u *User
			if u, err = s.Users.UserByID(r.Context(), id); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, u))
			}
		}
		if err != nil {
			if !errors.Is(err, ErrNoUser) && !isTokenError(err) {
				http.Error(w, "Could not check your session", http.StatusServiceUnavailable)
				return
			}
			s.End(w)
			// The cookie stays on this request; drop it so the cache treats it as anonymous.
			r = withoutSessionCookie(r)
		}
		next.ServeHTTP(w, r)
	})
}

func isTokenError(err error) bool {
	return errors.Is(err, jwt.ErrTokenMalformed) || errors.Is(err, jwt.ErrTokenSignatureInvalid) ||
		errors.Is(err, jwt.ErrTokenExpired) || errors.Is(err, jwt.ErrTokenInvalidIssuer) ||
		errors.Is(err, jwt.ErrTokenNotValidYet) || errors.Is(err, jwt.ErrTokenUnverifiable) ||
		errors.Is(err, jwt.ErrTokenRequiredClaimMissing) || errors.Is(err, jwt.ErrTokenInvalidClaims)
}

func withoutSessionCookie(r *http.Request) *http.Request {
	r = r.Clone(r.Context())
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != CookieName {
			r.AddCookie(c)
		}
	}
	return r
}

// FromContext returns the signed-in user, or nil.
func FromContext(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

// WithUser returns a context carrying u (tests and internal calls).
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}
