package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type users map[string]*User

func (u users) UserByID(_ context.Context, id string) (*User, error) {
	if x, ok := u[id]; ok {
		return x, nil
	}
	return nil, ErrNoUser
}

func sessions(now time.Time) *Sessions {
	return &Sessions{Secret: []byte(strings.Repeat("k", 32)), Secure: true, Now: func() time.Time { return now },
		Users: users{"u1": {ID: "u1", Name: "Ann", Email: "ann@example.com", Role: RoleCrew}}}
}

// roundTrip starts a session, then sends its cookie through the middleware.
func roundTrip(t *testing.T, issue, check *Sessions, u *User) (*User, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	if err := issue.Start(w, u); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Name != CookieName {
		t.Fatalf("cookie flags: %+v", cookie)
	}
	var got *User
	h := check.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = FromContext(r.Context()) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return got, rec
}

func TestSessionRoundTrip(t *testing.T) {
	now := time.Now()
	got, rec := roundTrip(t, sessions(now), sessions(now), &User{ID: "u1", Role: RoleCrew})
	if got == nil || got.Email != "ann@example.com" || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("user %+v, set-cookie %q", got, rec.Header().Get("Set-Cookie"))
	}
}

func TestRejectedSessionsAreCleared(t *testing.T) {
	now := time.Now()
	other := sessions(now)
	other.Secret = []byte(strings.Repeat("x", 32))
	for name, tc := range map[string]struct {
		issue, check *Sessions
		user         *User
	}{
		"wrong secret": {other, sessions(now), &User{ID: "u1"}},
		"expired":      {sessions(now.Add(-8 * 24 * time.Hour)), sessions(now), &User{ID: "u1"}},
		"deleted user": {sessions(now), sessions(now), &User{ID: "gone"}},
	} {
		got, rec := roundTrip(t, tc.issue, tc.check, tc.user)
		if got != nil || !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
			t.Errorf("%s: user %+v, set-cookie %q", name, got, rec.Header().Get("Set-Cookie"))
		}
	}
}

func TestAlgNoneAndForgedRoleRejected(t *testing.T) {
	s := sessions(time.Now())
	none := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "u1", "role": "owner", "iss": issuer, "exp": time.Now().Add(time.Hour).Unix()})
	raw, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := s.userID(raw); err == nil {
		t.Fatal("alg none accepted")
	}
	// The role in the token is never trusted: the user is loaded from the database.
	forged := &User{ID: "u1", Role: RoleOwner}
	got, _ := roundTrip(t, s, s, forged)
	if got.IsAdmin() {
		t.Fatal("role taken from the token instead of the database")
	}
}

func TestDatabaseErrorIsNotASignOut(t *testing.T) {
	s := sessions(time.Now())
	s.Users = failing{}
	w := httptest.NewRecorder()
	_ = s.Start(w, &User{ID: "u1"})
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	rec := httptest.NewRecorder()
	s.Middleware(http.NotFoundHandler()).ServeHTTP(rec, r)
	if rec.Code != 503 || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("got %d, set-cookie %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
}

type failing struct{}

func (failing) UserByID(context.Context, string) (*User, error) { return nil, errors.New("db down") }

func TestPasswords(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil || !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") || CheckPassword("", "x") {
		t.Fatal("bcrypt round trip")
	}
	// A $2a$ hash (as other bcrypt libraries write) verifies as is.
	if !CheckPassword("$2a$10$rMVzDPXfJTrhU7zFNoUoYOlzPEXWn7Q8rDiKBzYZ2xmxITnCRJSvm", "secret123") || CheckPassword("$2a$10$rMVzDPXfJTrhU7zFNoUoYOlzPEXWn7Q8rDiKBzYZ2xmxITnCRJSvm", "secret124") {
		t.Fatal("bcryptjs hash")
	}
}
