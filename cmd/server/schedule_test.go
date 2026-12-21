package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"quickwasters-cms/repository"
)

// fakeGoneOut answers with posts or err, and keeps what it was asked.
type fakeGoneOut struct {
	asked [][2]time.Time
	posts []repository.PostPages
	err   error
}

func (f *fakeGoneOut) BlogsGoneOut(_ context.Context, after, upTo time.Time) ([]repository.PostPages, error) {
	f.asked = append(f.asked, [2]time.Time{after, upTo})
	return f.posts, f.err
}

func TestGoLive(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	purged := 0
	purge := func() { purged++ }
	var told []string // the addresses search engines were told of
	notify := func(paths ...string) { told = append(told, paths...) }
	t0 := time.Date(2026, 12, 24, 8, 59, 0, 0, time.UTC)
	t1, t2 := t0.Add(time.Minute), t0.Add(2*time.Minute)
	f := &fakeGoneOut{}

	// No post's time came: the cache is kept, and the next look starts here.
	if next := goLive(ctx, f, purge, notify, log, t0, t1); !next.Equal(t1) || purged != 0 || len(told) != 0 || len(f.asked) != 1 || f.asked[0] != [2]time.Time{t0, t1} {
		t.Fatalf("none: next %v, purged %d, told %v, asked %v", next, purged, told, f.asked)
	}
	// One went out: the cache is emptied, search engines are told of its
	// pages, and the log says which.
	f.posts = []repository.PostPages{{Slug: "christmas-opening-hours", Categories: []string{"news", "seasonal"}}}
	if next := goLive(ctx, f, purge, notify, log, t1, t2); !next.Equal(t2) || purged != 1 || !strings.Contains(logs.String(), "christmas-opening-hours") {
		t.Fatalf("one: next %v, purged %d, log %s", next, purged, logs.String())
	}
	if strings.Join(told, " ") != "/christmas-opening-hours/ /blog/ /category/news/ /category/seasonal/" {
		t.Fatalf("told %v", told)
	}
	// With IndexNow off, the same without the notice.
	if next := goLive(ctx, f, purge, nil, log, t1, t2); !next.Equal(t2) || purged != 2 {
		t.Fatalf("IndexNow off: next %v, purged %d", next, purged)
	}
	// The database can't say: the next look starts where this one did, so a
	// post isn't missed, and the log says why.
	f.posts, f.err = nil, errors.New("connection refused")
	if next := goLive(ctx, f, purge, notify, log, t1, t2); !next.Equal(t1) || purged != 2 || !strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("failed: next %v, purged %d, log %s", next, purged, logs.String())
	}
	// Stopping isn't an error.
	logs.Reset()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if next := goLive(stopped, f, purge, notify, log, t1, t2); !next.Equal(t1) || logs.Len() != 0 {
		t.Fatalf("stopping: next %v, log %s", next, logs.String())
	}
}

func TestWatchScheduleStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		watchSchedule(ctx, &fakeGoneOut{}, func() {}, nil, slog.New(slog.DiscardHandler))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the schedule watch didn't stop")
	}
}
