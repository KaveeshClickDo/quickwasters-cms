// Package httpx holds the small HTTP helpers the standard library leaves out:
// middleware chaining, route groups, panic recovery, request logging, the real
// client IP behind Nginx, and JSON/redirect responses. There is deliberately
// no framework: handlers are plain http.Handler values.
package httpx

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware so the first one listed runs first (outermost).
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// Group registers routes that share middleware. Patterns are passed to
// ServeMux unchanged ("GET /admin/blogs/{id}"), so a group never rewrites paths.
type Group struct {
	mux *http.ServeMux
	mw  []Middleware
}

// NewGroup returns a group on mux whose routes all get mw.
func NewGroup(mux *http.ServeMux, mw ...Middleware) *Group { return &Group{mux: mux, mw: mw} }

// Handle registers h for pattern with the group's middleware.
func (g *Group) Handle(pattern string, h http.Handler) { g.mux.Handle(pattern, Chain(h, g.mw...)) }

// HandleFunc registers f for pattern with the group's middleware.
func (g *Group) HandleFunc(pattern string, f http.HandlerFunc) { g.Handle(pattern, f) }

// With returns a sub-group with extra middleware appended.
func (g *Group) With(mw ...Middleware) *Group {
	return &Group{mux: g.mux, mw: append(append([]Middleware(nil), g.mw...), mw...)}
}

// Recover turns a panic into a 500 response, rendered by onPanic (the themed
// error page) when the handler has not written anything yet.
// A path under one of the secret prefixes is logged as in Logger.
func Recover(log *slog.Logger, onPanic http.Handler, secret ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &recorder{ResponseWriter: w}
			defer func() {
				if v := recover(); v != nil {
					if v == http.ErrAbortHandler {
						panic(v)
					}
					log.Error("panic", "method", r.Method, "path", logPath(r.URL.Path, secret), "panic", v, "stack", string(debug.Stack()))
					if !rec.wrote {
						if onPanic != nil {
							onPanic.ServeHTTP(w, r)
						} else {
							http.Error(w, "Internal Server Error", http.StatusInternalServerError)
						}
					}
				}
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// Logger logs one line per request: method, path, status, bytes, duration and
// client IP. The query string is never logged (it may hold tokens).
//
// An address under one of the secret prefixes is logged as the prefix and "…": the rest is a secret, such as an
// emailed link's token.
func Logger(log *slog.Logger, ip func(*http.Request) string, secret ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &recorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Info("request", "method", r.Method, "path", logPath(r.URL.Path, secret), "status", status,
				"bytes", rec.bytes, "ms", time.Since(start).Milliseconds(), "ip", ip(r))
		})
	}
}

// logPath is a path as the log writes it: under a secret prefix, the prefix and "…".
func logPath(path string, secret []string) string {
	for _, prefix := range secret {
		if strings.HasPrefix(path, prefix) && len(path) > len(prefix) {
			return prefix + "…"
		}
	}
	return path
}

// ClientIP returns a function giving the client address. X-Forwarded-For is
// believed only when the direct peer is one of the trusted proxies (Nginx);
// then the right-most untrusted address in the header is used.
func ClientIP(trusted []string) func(*http.Request) string {
	set := map[string]bool{}
	for _, t := range trusted {
		if ip := net.ParseIP(strings.TrimSpace(t)); ip != nil {
			set[ip.String()] = true
		}
	}
	return func(r *http.Request) string {
		peer := r.RemoteAddr
		if host, _, err := net.SplitHostPort(peer); err == nil {
			peer = host
		}
		if ip := net.ParseIP(peer); ip == nil || !set[ip.String()] {
			return peer
		}
		hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			ip := net.ParseIP(strings.TrimSpace(hops[i]))
			if ip == nil {
				break
			}
			if !set[ip.String()] {
				return ip.String()
			}
		}
		return peer
	}
}

// JSON writes v as a JSON response.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Redirect sends a redirect to a local path only (never an absolute URL from
// user input), so it cannot become an open redirect.
func Redirect(w http.ResponseWriter, r *http.Request, path string, status int) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, "/\\") {
		path = "/"
	}
	http.Redirect(w, r, path, status)
}

// recorder remembers the status and size written.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (r *recorder) WriteHeader(code int) {
	if !r.wrote {
		r.status, r.wrote = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status, r.wrote = http.StatusOK, true
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer (flush, deadlines).
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
