// Package indexnow tells search engines when the site's pages change, through
// IndexNow (https://www.indexnow.org/documentation): one POST names the
// changed addresses, and IndexNow shares it with every search engine taking
// part (Bing, Yandex, Seznam, Naver, Yep and Amazon; not Google, which reads
// the sitemap). The site proves it's ours by serving the key at /{key}.txt.
//
// Changes are queued and sent from a goroutine of their own, so a save never
// waits for IndexNow or fails because of it. As IndexNow asks, an address is
// sent at most once every 5 minutes, nothing is sent for at least 10 minutes
// after "too many requests", and a failed notice is only logged.
package indexnow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Endpoint is IndexNow's own address, which passes each notice to every
// search engine taking part.
const Endpoint = "https://api.indexnow.org/indexnow"

const (
	// Again is the least time before an address is sent again.
	Again = 5 * time.Minute
	// Pause is the least wait after IndexNow answers "too many requests".
	Pause = 10 * time.Minute
	// Settle is how long a change waits before it's sent, so the saves made
	// one after another (the text, then the cover, then the SEO fields) go
	// as one notice.
	Settle = 30 * time.Second
	// MaxURLs is the most addresses one notice may hold.
	MaxURLs = 10000
)

// keyPattern is what a key may be: 8 to 128 letters, digits and dashes.
var keyPattern = regexp.MustCompile(`^[a-zA-Z0-9-]{8,128}$`)

// ValidKey reports whether key is one IndexNow takes.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// Notifier queues the site's changed addresses and sends them. Make one with
// New; it sends nothing until Run.
type Notifier struct {
	endpoint string
	site     *url.URL // the site's base: its host, and the start of each address
	key      string
	http     *http.Client
	log      *slog.Logger

	mu      sync.Mutex
	pending map[string]time.Time // address → when it changed
	sent    map[string]time.Time // address → when it was last sent
	until   time.Time            // nothing is sent before this
	now     func() time.Time
}

// New makes a Notifier for the site at siteURL ("https://www.example.co.uk")
// with key, sending to endpoint (Endpoint, unless a test's).
func New(endpoint, siteURL, key string, log *slog.Logger) (*Notifier, error) {
	site, err := url.Parse(strings.TrimRight(siteURL, "/"))
	if err != nil || site.Host == "" {
		return nil, fmt.Errorf("indexnow: the site's address %q isn't one", siteURL)
	}
	if !ValidKey(key) {
		return nil, fmt.Errorf("indexnow: a key is 8 to 128 letters, digits and dashes")
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Notifier{endpoint: endpoint, site: site, key: key, http: &http.Client{Timeout: 15 * time.Second}, log: log,
		pending: map[string]time.Time{}, sent: map[string]time.Time{}, now: time.Now}, nil
}

// Key is the site's key, served at /{key}.txt.
func (n *Notifier) Key() string { return n.key }

// Changed queues the site's paths ("/sofa-disposal/") to be sent. It never
// waits.
func (n *Notifier) Changed(paths ...string) {
	now := n.now()
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range paths {
		if strings.HasPrefix(p, "/") {
			n.pending[n.site.String()+p] = now
		}
	}
}

// Run sends what's due every tick, until ctx ends.
func (n *Notifier) Run(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.Send(ctx)
		}
	}
}

// Send sends, in one notice, the addresses that changed at least Settle ago
// and weren't sent in the last 5 minutes. It returns how many went.
func (n *Notifier) Send(ctx context.Context) int {
	now := n.now()
	n.mu.Lock()
	if now.Before(n.until) {
		n.mu.Unlock()
		return 0
	}
	due := map[string]time.Time{}
	for addr, at := range n.pending {
		if now.Sub(at) >= Settle && now.Sub(n.sent[addr]) >= Again {
			due[addr] = at
		}
	}
	for addr, at := range n.sent {
		if now.Sub(at) >= Again {
			delete(n.sent, addr)
		}
	}
	n.mu.Unlock()
	if len(due) == 0 {
		return 0
	}
	urls := slices.Sorted(maps.Keys(due))
	if len(urls) > MaxURLs {
		urls = urls[:MaxURLs]
	}

	status, wait, answer, err := n.post(ctx, urls)

	n.mu.Lock()
	defer n.mu.Unlock()
	// done takes the addresses off the queue, unless one changed again while
	// the notice was going.
	done := func(markSent bool) {
		for _, addr := range urls {
			if n.pending[addr].Equal(due[addr]) {
				delete(n.pending, addr)
			}
			if markSent {
				n.sent[addr] = now
			}
		}
	}
	switch {
	case err != nil || status >= 500:
		if ctx.Err() != nil {
			return 0
		}
		n.until = now.Add(Again)
		n.log.Warn("indexnow: not sent; trying again in 5 minutes", "addresses", len(urls), "status", status, "err", err, "answer", answer)
		return 0
	case status == http.StatusOK || status == http.StatusAccepted:
		done(true)
		n.log.Info("indexnow: sent", "status", status, "addresses", len(urls), "urls", strings.Join(first(urls, 20), " "))
		return len(urls)
	case status == http.StatusTooManyRequests:
		n.until = now.Add(max(Pause, wait))
		n.log.Warn("indexnow: too many requests; waiting", "until", n.until.Format(time.RFC3339), "addresses", len(urls))
		return 0
	default: // 400, 403 (the key file isn't right), 422: sending again wouldn't help
		done(false)
		n.log.Error("indexnow: refused", "status", status, "answer", answer, "addresses", len(urls), "urls", strings.Join(first(urls, 20), " "))
		return 0
	}
}

// post sends one notice. It returns IndexNow's answer: the status, how long
// it asks to wait (Retry-After), and the start of its text.
func (n *Notifier) post(ctx context.Context, urls []string) (int, time.Duration, string, error) {
	body, err := json.Marshal(map[string]any{
		"host":        n.site.Hostname(),
		"key":         n.key,
		"keyLocation": n.site.String() + "/" + n.key + ".txt",
		"urlList":     urls,
	})
	if err != nil {
		return 0, 0, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, 0, "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	res, err := n.http.Do(req)
	if err != nil {
		return 0, 0, "", err
	}
	defer res.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	return res.StatusCode, retryAfter(res.Header.Get("Retry-After"), n.now()), strings.TrimSpace(string(text)), nil
}

// retryAfter reads a Retry-After header: seconds, or a date.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func first(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
