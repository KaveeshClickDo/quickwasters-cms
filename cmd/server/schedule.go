package server

import (
	"context"
	"log/slog"
	"time"
)

// scheduleEvery is how often the CMS looks for scheduled posts whose time has
// come: a post goes out within this of its time.
const scheduleEvery = time.Minute

// goneOut finds the scheduled posts whose time came after one moment, up to
// and including another.
type goneOut interface {
	BlogsGoneOut(ctx context.Context, after, upTo time.Time) ([]string, error)
}

// watchSchedule empties the page cache when a scheduled post's time comes, so
// its page, the blog's lists and the sitemap show it then, not at the next
// save. It looks every scheduleEvery until ctx ends. A post whose time came
// while the CMS was stopped needs nothing: the cache starts empty.
func watchSchedule(ctx context.Context, posts goneOut, purge func(), log *slog.Logger) {
	tick := time.NewTicker(scheduleEvery)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			last = goLive(ctx, posts, purge, log, last, now)
		}
	}
}

// goLive empties the cache if posts went out after one moment, up to another,
// and logs which. It returns where the next look starts: upTo, or after again
// when the database couldn't say, so a post isn't missed.
func goLive(ctx context.Context, posts goneOut, purge func(), log *slog.Logger, after, upTo time.Time) time.Time {
	slugs, err := posts.BlogsGoneOut(ctx, after, upTo)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("scheduled posts: looking for those whose time has come", "err", err)
		}
		return after
	}
	if len(slugs) > 0 {
		purge()
		log.Info("scheduled posts went out", "posts", slugs)
	}
	return upTo
}
