// Package cache is the in-memory page cache for anonymous visitors.
// Rendered HTML and XML for GET requests on an allow-list is kept in
// an LRU; any content write calls Purge, which empties it, so a cached page
// is never stale. The pages are the same for everyone: the staff's sign-in
// cookie goes only to the admin, which the cache never serves.
package cache

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Cache is a size-bounded LRU of rendered responses. The zero value is not
// usable; call New.
type Cache struct {
	mu         sync.Mutex
	order      *list.List // front = most recently used
	items      map[string]*list.Element
	bytes      int
	maxEntries int
	maxBytes   int
	maxItem    int

	hits, misses atomic.Int64
}

type entry struct {
	key         string
	contentType string
	cacheCtl    string
	etag        string
	body        []byte
}

// New makes a cache holding at most maxEntries responses and maxBytes of
// bodies; a single body over maxBytes/8 is not stored.
func New(maxEntries, maxBytes int) *Cache {
	return &Cache{order: list.New(), items: map[string]*list.Element{}, maxEntries: maxEntries, maxBytes: maxBytes, maxItem: maxBytes / 8}
}

// Purge empties the cache. Call it after every content write commits.
func (c *Cache) Purge() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.order.Init()
	c.items = map[string]*list.Element{}
	c.bytes = 0
	c.mu.Unlock()
}

// Stats reports the number of entries and hits/misses since start.
func (c *Cache) Stats() (entries int, hits, misses int64) {
	c.mu.Lock()
	entries = c.order.Len()
	c.mu.Unlock()
	return entries, c.hits.Load(), c.misses.Load()
}

func (c *Cache) get(key string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*entry)
}

func (c *Cache) put(e *entry) {
	if len(e.body) > c.maxItem {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[e.key]; ok {
		c.bytes -= len(el.Value.(*entry).body)
		c.order.Remove(el)
	}
	c.items[e.key] = c.order.PushFront(e)
	c.bytes += len(e.body)
	for c.order.Len() > c.maxEntries || c.bytes > c.maxBytes {
		old := c.order.Back()
		oe := old.Value.(*entry)
		c.order.Remove(old)
		delete(c.items, oe.key)
		c.bytes -= len(oe.body)
	}
}

// Key normalises a request URL: path plus the query with empty values
// dropped and keys sorted, so equivalent filter URLs share one entry.
func Key(u *url.URL) string {
	q := u.Query()
	keys := make([]string, 0, len(q))
	for k, v := range q {
		if len(v) > 0 && v[0] != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return u.Path
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(u.Path)
	for i, k := range keys {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(q.Get(k)))
	}
	return b.String()
}

// Cacheable reports whether a request may use the cache at all.
func Cacheable(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return true
}

// Middleware serves allowed, anonymous GET requests from the cache and
// stores successful HTML/XML responses. Every response it handles gets an
// ETag and answers a matching If-None-Match with 304. Cached pages default to
// "public, max-age=0, must-revalidate", so browsers and crawlers revalidate
// on every visit and see an edit immediately.
func (c *Cache) Middleware(allow func(path string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c == nil || !Cacheable(r) || !allow(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			key := Key(r.URL)
			if e := c.get(key); e != nil {
				c.hits.Add(1)
				w.Header().Set("X-Cache", "HIT")
				serve(w, r, e)
				return
			}
			c.misses.Add(1)
			rec := &recorder{header: http.Header{}, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			ct := rec.header.Get("Content-Type")
			// A page may keep itself out (Cache-Control: no-store or private), as
			// the blog's search results do: each search would be an entry.
			cc := strings.ToLower(rec.header.Get("Cache-Control"))
			if rec.status != http.StatusOK || rec.header.Get("Set-Cookie") != "" ||
				strings.Contains(cc, "no-store") || strings.Contains(cc, "private") ||
				!(strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/xml")) {
				rec.flush(w)
				return
			}
			sum := sha256.Sum256(rec.body.Bytes())
			e := &entry{
				key: key, contentType: ct, cacheCtl: rec.header.Get("Cache-Control"),
				etag: `"` + hex.EncodeToString(sum[:12]) + `"`, body: bytes.Clone(rec.body.Bytes()),
			}
			if e.cacheCtl == "" {
				e.cacheCtl = "public, max-age=0, must-revalidate"
			}
			c.put(e)
			for k, v := range rec.header {
				if k != "Content-Type" && k != "Cache-Control" && k != "Content-Length" {
					w.Header()[k] = v
				}
			}
			w.Header().Set("X-Cache", "MISS")
			serve(w, r, e)
		})
	}
}

func serve(w http.ResponseWriter, r *http.Request, e *entry) {
	h := w.Header()
	h.Set("Content-Type", e.contentType)
	h.Set("Cache-Control", e.cacheCtl)
	h.Set("ETag", e.etag)
	if match := r.Header.Get("If-None-Match"); match != "" && etagMatches(match, e.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(e.body)
}

func etagMatches(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "W/"))
		if part == etag || part == "*" {
			return true
		}
	}
	return false
}

// recorder buffers a response so it can be stored before it is sent.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	wrote  bool
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(code int) {
	if !r.wrote {
		r.status, r.wrote = code, true
	}
}
func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.body.Write(b)
}

func (r *recorder) flush(w http.ResponseWriter) {
	for k, v := range r.header {
		w.Header()[k] = v
	}
	w.WriteHeader(r.status)
	_, _ = w.Write(r.body.Bytes())
}
