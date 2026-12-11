//go:build pg

package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"quickwasters-cms/db"
)

// TestRun starts the whole server as the program does, on the test database:
// the settings, the built-in templates, the start-up checks (migrations and
// queries), the routes and the page cache. It stops cleanly when its context
// ends.
func TestRun(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Migrate(ctx, pool)
	pool.Close()
	if err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0") // a free port
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	for _, name := range []string{"TEMPLATE_DIR", "JWT_SECRET", "RESEND_API_KEY", "GOOGLE_CLOUD_BUCKET", "GOOGLE_APPLICATION_CREDENTIALS",
		"CONTACT_TO_EMAIL", "CONTACT_FROM_EMAIL", "TRUSTED_PROXIES", "SITE_TIMEZONE", "IMAGE_VARIANTS"} {
		t.Setenv(name, "")
	}
	t.Setenv("ENV", "dev")
	t.Setenv("DATABASE_URL", url)
	t.Setenv("LISTEN_ADDR", addr)
	t.Setenv("SITE_URL", "http://"+addr)
	t.Setenv("PAGE_CACHE", "on")

	done := make(chan error, 1)
	go func() { done <- Run(ctx) }()

	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	status := func(path string) (int, error) {
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	for start := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		if code, err := status("/healthz"); err == nil && code == http.StatusOK {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the server stopped at start-up: %v", err)
		default:
		}
		if time.Since(start) > 20*time.Second {
			t.Fatal("the server didn't answer /healthz")
		}
	}
	for path, want := range map[string]int{
		"/blog/":            http.StatusOK,
		"/sitemap-blog.xml": http.StatusOK,
		"/robots.txt":       http.StatusOK,
		"/admin/login":      http.StatusOK,
		"/admin":            http.StatusSeeOther, // to the sign-in page
		"/no-such-page/":    http.StatusNotFound,
	} {
		if code, err := status(path); err != nil || code != want {
			t.Errorf("GET %s = %d (%v), want %d", path, code, err, want)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the server didn't stop")
	}
}
