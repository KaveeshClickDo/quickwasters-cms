package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"quickwasters-cms/config"
)

type switches struct {
	search, training bool
	err              error
}

func (s switches) AISwitches(context.Context) (bool, bool, error) { return s.search, s.training, s.err }

// robots.txt lets every crawler read everything but the form handlers; each AI switch that is off adds one group
// per bot shutting it out, and a fault reading the switches leaves both on.
func TestRobotsSwitches(t *testing.T) {
	const site = "https://www.example.test"
	base := "User-agent: *\nDisallow: /api/\n"
	sitemap := "\nSitemap: https://www.example.test/sitemap.xml\n"
	shut := func(bots ...string) string {
		var b strings.Builder
		for _, bot := range bots {
			b.WriteString("\nUser-agent: " + bot + "\nDisallow: /\n")
		}
		return b.String()
	}
	training := shut("GPTBot", "ClaudeBot", "Google-Extended", "Applebot-Extended", "CCBot")
	search := shut("OAI-SearchBot", "Claude-SearchBot", "PerplexityBot")
	for _, c := range []struct {
		search, training bool
		want             string
	}{
		{true, true, base + sitemap},
		{true, false, base + training + sitemap},
		{false, true, base + search + sitemap},
		{false, false, base + training + search + sitemap},
	} {
		if got := Robots(site, c.search, c.training); got != c.want {
			t.Errorf("search %v, training %v:\n%s\nwant\n%s", c.search, c.training, got, c.want)
		}
	}
	for _, person := range []string{"ChatGPT-User", "Claude-User", "Perplexity-User"} {
		if strings.Contains(Robots(site, false, false), person) {
			t.Errorf("%s shut out", person)
		}
	}

	h := &Handlers{Config: &config.Config{SiteURL: site}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for name, c := range map[string]struct {
		s    CrawlerSettings
		want string
	}{
		"training off":  {switches{search: true}, base + training + sitemap},
		"a fault":       {switches{err: errors.New("down")}, base + sitemap},
		"none set here": {nil, base + sitemap},
	} {
		h.Crawlers = c.s
		rec := httptest.NewRecorder()
		h.Robots(rec, httptest.NewRequest("GET", "/robots.txt", nil))
		if rec.Body.String() != c.want || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("%s: %q", name, rec.Body.String())
		}
	}
}
