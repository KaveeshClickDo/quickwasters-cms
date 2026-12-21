package server

import (
	"context"
	"log/slog"
	"time"

	"quickwasters-cms/repository"
)

// scheduleEvery is how often the CMS looks for scheduled posts whose time has
// come: a post goes out within this of its time.
const scheduleEvery = time.Minute

// goneOut finds the scheduled posts whose time came after one moment, up to
// and including another.
type goneOut interface {
	BlogsGoneOut(ctx context.Context, after, upTo time.Time) ([]repository.PostPages, error)
}

// watchSchedule empties the page cache when a scheduled post's time comes, so
// its page, the blog's lists and the sitemap show it then, not at the next
// save, and tells search engines through notify (IndexNow; nil when it's
// off). It looks every scheduleEvery until ctx ends. A post whose time came
// while the CMS was stopped is on the site when it starts: the cache starts
// empty.
func watchSchedule(ctx context.Context, posts goneOut, purge func(), notify func(paths ...string), log *slog.Logger) {
	tick := time.NewTicker(scheduleEvery)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			last = goLive(ctx, posts, purge, notify, log, last, now)
		}
	}
}

// goLive empties the cache if posts went out after one moment, up to another,
// tells search engines about their pages, and logs which. It returns where
// the next look starts: upTo, or after again when the database couldn't say,
// so a post isn't missed.
func goLive(ctx context.Context, posts goneOut, purge func(), notify func(paths ...string), log *slog.Logger, after, upTo time.Time) time.Time {
	out, err := posts.BlogsGoneOut(ctx, after, upTo)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("scheduled posts: looking for those whose time has come", "err", err)
		}
		return after
	}
	if len(out) > 0 {
		purge()
		slugs := make([]string, 0, len(out))
		for _, p := range out {
			slugs = append(slugs, p.Slug)
			if notify != nil {
				notify(p.Paths()...)
			}
		}
		log.Info("scheduled posts went out", "posts", slugs)
	}
	return upTo
}
