package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// memStore keeps sessions in memory and answers as the database does.
type memStore struct {
	rows     map[string]*memRow // by the key's hash
	users    map[string]User
	disabled map[string]bool
	fail     error
	touched  int
}

type memRow struct {
	s        NewSession
	lastSeen time.Time
}

func newStore() *memStore {
	return &memStore{rows: map[string]*memRow{}, disabled: map[string]bool{}, users: map[string]User{
		"u1": {ID: "u1", Name: "Ann", Email: "ann@example.com", Role: RoleOwner},
		"u2": {ID: "u2", Name: "Bob", Email: "bob@example.com", Role: RoleOffice},
	}}
}

func (m *memStore) CreateSession(_ context.Context, s NewSession) error {
	if m.fail != nil {
		return m.fail
	}
	m.rows[string(s.IDHash)] = &memRow{s: s, lastSeen: s.ExpiresAt.Add(-TTL)}
	return nil
}

func (m *memStore) SessionByHash(_ context.Context, h []byte, now time.Time) (*Session, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	row, ok := m.rows[string(h)]
	if !ok || !row.s.ExpiresAt.After(now) || m.disabled[row.s.UserID] {
		return nil, ErrNoSession
	}
	return &Session{User: m.users[row.s.UserID], IDHash: h, LastSeen: row.lastSeen}, nil
}

func (m *memStore) TouchSession(_ context.Context, h []byte, now time.Time) error {
	m.touched++
	m.rows[string(h)].lastSeen = now
	return nil
}

func (m *memStore) DeleteSession(_ context.Context, h []byte) error {
	if m.fail != nil {
		return m.fail
	}
	delete(m.rows, string(h))
	return nil
}

func (m *memStore) DeleteUserSessions(_ context.Context, userID string, keep []byte) error {
	for k, row := range m.rows {
		if row.s.UserID == userID && k != string(keep) {
			delete(m.rows, k)
		}
	}
	return nil
}

func (m *memStore) DeleteExpiredSessions(_ context.Context, now time.Time) (int64, error) {
	n := int64(0)
	for k, row := range m.rows {
		if !row.s.ExpiresAt.After(now) {
			delete(m.rows, k)
			n++
		}
	}
	return n, nil
}

// clock is a time that tests move on.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newSessions(store *memStore, c *clock) *Sessions {
	return &Sessions{Store: store, Secure: true, Now: c.now, ClientIP: func(*http.Request) string { return "203.0.113.9" }}
}

// signIn starts a session for the user with this ID and returns its cookie.
func signIn(t *testing.T, s *Sessions, id string, mod ...func(*http.Request)) *http.Cookie {
	t.Helper()
	r := httptest.NewRequest("POST", "/admin/login", nil)
	r.Header.Set("User-Agent", "Test browser")
	for _, m := range mod {
		m(r)
	}
	w := httptest.NewRecorder()
	if err := s.Start(w, r, &User{ID: id}); err != nil {
		t.Fatal(err)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("%d cookies", len(cs))
	}
	return cs[0]
}

// visit sends a request with the cookie through the middleware, and returns who it found and the response.
func visit(s *Sessions, c *http.Cookie) (*User, *httptest.ResponseRecorder) {
	var got *User
	h := s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = FromContext(r.Context()) }))
	r := httptest.NewRequest("GET", "/admin", nil)
	if c != nil {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return got, rec
}

// cleared reports whether a response deletes the sign-in cookie from the admin's path.
func cleared(rec *httptest.ResponseRecorder) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == CookieName && c.MaxAge < 0 && c.Path == CookiePath {
			return true
		}
	}
	return false
}

func TestSignInAndOut(t *testing.T) {
	store, c := newStore(), &clock{time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	s := newSessions(store, c)
	cookie := signIn(t, s, "u1")
	if cookie.Name != CookieName || cookie.Path != "/admin" || !cookie.HttpOnly || !cookie.Secure ||
		cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != int(TTL.Seconds()) || cookie.Domain != "" {
		t.Fatalf("cookie: %+v", cookie)
	}
	if len(store.rows) != 1 {
		t.Fatalf("%d sessions stored", len(store.rows))
	}
	for k, row := range store.rows {
		// Only the key's hash is kept, never the key.
		if k != string(Hash(cookie.Value)) || bytes.Contains([]byte(k), []byte(cookie.Value)) {
			t.Fatal("the stored session isn't the key's hash")
		}
		if row.s.UserID != "u1" || row.s.IP != "203.0.113.9" || row.s.UserAgent != "Test browser" || !row.s.ExpiresAt.Equal(c.t.Add(12*time.Hour)) {
			t.Fatalf("stored: %+v", row.s)
		}
	}
	if got, rec := visit(s, cookie); got == nil || got.Email != "ann@example.com" || cleared(rec) {
		t.Fatalf("signed in: %+v", got)
	}

	// Signing out deletes the session, so the same cookie no longer works.
	r := httptest.NewRequest("POST", "/admin/logout", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	if err := s.End(w, r); err != nil || len(store.rows) != 0 || !cleared(w) {
		t.Fatalf("End: %v, %d sessions left", err, len(store.rows))
	}
	if got, rec := visit(s, cookie); got != nil || !cleared(rec) {
		t.Fatal("the cookie still works after signing out")
	}
}

func TestEverySignInGetsANewKey(t *testing.T) {
	store, c := newStore(), &clock{time.Now()}
	s := newSessions(store, c)
	first := signIn(t, s, "u1")
	// Signing in again on the same browser ends the session it had.
	second := signIn(t, s, "u2", func(r *http.Request) { r.AddCookie(first) })
	if first.Value == second.Value || len(first.Value) < 26 {
		t.Fatalf("keys %q and %q", first.Value, second.Value)
	}
	if got, _ := visit(s, first); got != nil {
		t.Fatal("the earlier session still works")
	}
	if got, _ := visit(s, second); got == nil || got.ID != "u2" {
		t.Fatalf("new session: %+v", got)
	}
}

func TestRefusedSessionsAreCleared(t *testing.T) {
	store, c := newStore(), &clock{time.Now()}
	s := newSessions(store, c)
	cookie := signIn(t, s, "u2")
	if got, rec := visit(s, &http.Cookie{Name: CookieName, Value: "made-up"}); got != nil || !cleared(rec) {
		t.Fatal("a made-up key was accepted")
	}
	store.disabled["u2"] = true
	if got, rec := visit(s, cookie); got != nil || !cleared(rec) {
		t.Fatal("a disabled account stayed signed in")
	}
	store.disabled["u2"] = false
	c.t = c.t.Add(TTL)
	if got, rec := visit(s, cookie); got != nil || !cleared(rec) {
		t.Fatal("an expired session was accepted")
	}
	// The expired row goes at the next sign-in.
	signIn(t, s, "u1")
	if len(store.rows) != 1 {
		t.Fatalf("%d sessions after the next sign-in", len(store.rows))
	}
	if got, rec := visit(s, nil); got != nil || len(rec.Result().Cookies()) != 0 {
		t.Fatal("a visitor without a cookie")
	}
}

func TestDatabaseErrorIsNotASignOut(t *testing.T) {
	store, c := newStore(), &clock{time.Now()}
	s := newSessions(store, c)
	cookie := signIn(t, s, "u1")
	store.fail = errors.New("db down")
	_, rec := visit(s, cookie)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("got %d, set-cookie %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
	// Signing out clears the cookie even when the database fails.
	r := httptest.NewRequest("POST", "/admin/logout", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	if err := s.End(w, r); err == nil || !cleared(w) {
		t.Fatalf("End with the database down: %v", err)
	}
}

func TestLastSeenUpdatedOnceAMinute(t *testing.T) {
	store, c := newStore(), &clock{time.Now()}
	s := newSessions(store, c)
	cookie := signIn(t, s, "u1")
	visit(s, cookie)
	c.t = c.t.Add(59 * time.Second)
	visit(s, cookie)
	if store.touched != 0 {
		t.Fatalf("touched %d times within the minute", store.touched)
	}
	c.t = c.t.Add(time.Second)
	visit(s, cookie)
	visit(s, cookie)
	if store.touched != 1 {
		t.Fatalf("touched %d times, want 1", store.touched)
	}
}

func TestUserAgentKeptShort(t *testing.T) {
	store, c := newStore(), &clock{time.Now()}
	s := newSessions(store, c)
	signIn(t, s, "u1", func(r *http.Request) { r.Header.Set("User-Agent", strings.Repeat("é", 200)) })
	for _, row := range store.rows {
		if len(row.s.UserAgent) > 255 || !utf8.ValidString(row.s.UserAgent) || row.s.UserAgent == "" {
			t.Fatalf("user agent %d bytes, valid %v", len(row.s.UserAgent), utf8.ValidString(row.s.UserAgent))
		}
	}
}

func TestNoSessionsPassesThrough(t *testing.T) {
	var s *Sessions
	called := false
	s.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/admin", nil))
	if !called {
		t.Fatal("request not passed on")
	}
	if FromContext(context.Background()) != nil || FromContext(WithUser(context.Background(), &User{ID: "u1"})).ID != "u1" {
		t.Fatal("WithUser")
	}
}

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
