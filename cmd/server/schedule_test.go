package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// fakeGoneOut answers with slugs or err, and keeps what it was asked.
type fakeGoneOut struct {
	asked [][2]time.Time
	slugs []string
	err   error
}

func (f *fakeGoneOut) BlogsGoneOut(_ context.Context, after, upTo time.Time) ([]string, error) {
	f.asked = append(f.asked, [2]time.Time{after, upTo})
	return f.slugs, f.err
}

func TestGoLive(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	purged := 0
	purge := func() { purged++ }
	t0 := time.Date(2026, 12, 24, 8, 59, 0, 0, time.UTC)
	t1, t2 := t0.Add(time.Minute), t0.Add(2*time.Minute)
	f := &fakeGoneOut{}

	// No post's time came: the cache is kept, and the next look starts here.
	if next := goLive(ctx, f, purge, log, t0, t1); !next.Equal(t1) || purged != 0 || len(f.asked) != 1 || f.asked[0] != [2]time.Time{t0, t1} {
		t.Fatalf("none: next %v, purged %d, asked %v", next, purged, f.asked)
	}
	// One went out: the cache is emptied, and the log says which.
	f.slugs = []string{"christmas-opening-hours"}
	if next := goLive(ctx, f, purge, log, t1, t2); !next.Equal(t2) || purged != 1 || !strings.Contains(logs.String(), "christmas-opening-hours") {
		t.Fatalf("one: next %v, purged %d, log %s", next, purged, logs.String())
	}
	// The database can't say: the next look starts where this one did, so a
	// post isn't missed, and the log says why.
	f.slugs, f.err = nil, errors.New("connection refused")
	if next := goLive(ctx, f, purge, log, t1, t2); !next.Equal(t1) || purged != 1 || !strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("failed: next %v, purged %d, log %s", next, purged, logs.String())
	}
	// Stopping isn't an error.
	logs.Reset()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if next := goLive(stopped, f, purge, log, t1, t2); !next.Equal(t1) || logs.Len() != 0 {
		t.Fatalf("stopping: next %v, log %s", next, logs.String())
	}
}

func TestWatchScheduleStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		watchSchedule(ctx, &fakeGoneOut{}, func() {}, slog.New(slog.DiscardHandler))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the schedule watch didn't stop")
	}
}
