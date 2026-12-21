package indexnow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// testKey is a made-up key, built so the secret scan doesn't take it for a
// real one.
var testKey = strings.Repeat("a1", 16)

// fakeIndexNow is IndexNow's endpoint: it keeps each notice, and answers
// with status (200 unless set), and Retry-After when retry is set.
type fakeIndexNow struct {
	mu      sync.Mutex
	notices []notice
	status  int
	retry   string
	during  func() // called while a notice is being answered
}

type notice struct {
	ContentType string
	Host        string   `json:"host"`
	Key         string   `json:"key"`
	KeyLocation string   `json:"keyLocation"`
	URLList     []string `json:"urlList"`
}

func (f *fakeIndexNow) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var n notice
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&n) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n.ContentType = r.Header.Get("Content-Type")
	f.mu.Lock()
	f.notices = append(f.notices, n)
	status, retry, during := f.status, f.retry, f.during
	f.mu.Unlock()
	if during != nil {
		during()
	}
	if retry != "" {
		w.Header().Set("Retry-After", retry)
	}
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
}

func (f *fakeIndexNow) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notices)
}

func (f *fakeIndexNow) last() notice {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.notices[len(f.notices)-1]
}

func (f *fakeIndexNow) whileAnswering(do func()) {
	f.mu.Lock()
	f.during = do
	f.mu.Unlock()
}

func (f *fakeIndexNow) answer(status int, retry string) {
	f.mu.Lock()
	f.status, f.retry = status, retry
	f.mu.Unlock()
}

// setup is a Notifier for https://www.example.co.uk sending to a fake
// IndexNow, on a clock the test moves, and the log it writes.
func setup(t *testing.T) (*Notifier, *fakeIndexNow, *time.Time, *bytes.Buffer) {
	t.Helper()
	fake := &fakeIndexNow{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	logs := &bytes.Buffer{}
	n, err := New(srv.URL, "https://www.example.co.uk/", testKey, slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	n.now = func() time.Time { return clock }
	return n, fake, &clock, logs
}

func TestValidKey(t *testing.T) {
	for key, want := range map[string]bool{
		testKey: true, "abcd1234": true, "Key-With-Dashes-1": true, strings.Repeat("a", 128): true,
		"": false, "abc1234": false, strings.Repeat("a", 129): false, "under_score1": false, "with space1": false, "dots.1234": false,
	} {
		if ValidKey(key) != want {
			t.Errorf("ValidKey(%q) = %t", key, !want)
		}
	}
	if _, err := New(Endpoint, "https://www.example.co.uk", "short", nil); err == nil {
		t.Error("New took a short key")
	}
	if _, err := New(Endpoint, "/no-host", testKey, nil); err == nil {
		t.Error("New took a site with no host")
	}
}

func TestSend(t *testing.T) {
	ctx := context.Background()
	n, fake, clock, logs := setup(t)

	// A change waits a little, so the saves made together go as one notice.
	n.Changed("/sofa-disposal/", "/blog/", "/category/furniture/", "no-slash")
	if sent := n.Send(ctx); sent != 0 || fake.count() != 0 {
		t.Fatalf("sent %d at once", sent)
	}
	*clock = clock.Add(Settle)
	if sent := n.Send(ctx); sent != 3 || fake.count() != 1 {
		t.Fatalf("after %v: sent %d in %d notices", Settle, sent, fake.count())
	}
	got := fake.last()
	want := notice{ContentType: "application/json; charset=utf-8", Host: "www.example.co.uk", Key: testKey,
		KeyLocation: "https://www.example.co.uk/" + testKey + ".txt",
		URLList:     []string{"https://www.example.co.uk/blog/", "https://www.example.co.uk/category/furniture/", "https://www.example.co.uk/sofa-disposal/"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the notice:\n%+v\nwant\n%+v", got, want)
	}
	if !strings.Contains(logs.String(), "indexnow: sent") || !strings.Contains(logs.String(), "https://www.example.co.uk/sofa-disposal/") {
		t.Errorf("the log: %s", logs)
	}
	sentAt := *clock

	// The same address again: not within 5 minutes of the last time.
	n.Changed("/sofa-disposal/")
	*clock = clock.Add(Settle)
	if sent := n.Send(ctx); sent != 0 {
		t.Fatalf("sent %d again within 5 minutes", sent)
	}
	*clock = sentAt.Add(Again)
	if sent := n.Send(ctx); sent != 1 || fmt.Sprint(fake.last().URLList) != "[https://www.example.co.uk/sofa-disposal/]" {
		t.Fatalf("after 5 minutes: sent %d, %v", sent, fake.last().URLList)
	}
	if sent := n.Send(ctx); sent != 0 {
		t.Fatalf("sent %d with nothing changed", sent)
	}

	// A change made while a notice is going stays queued.
	*clock = clock.Add(Again)
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	fake.whileAnswering(func() { n.Changed("/blog/") })
	if sent := n.Send(ctx); sent != 1 {
		t.Fatalf("sent %d", sent)
	}
	fake.whileAnswering(nil)
	*clock = clock.Add(Again)
	if sent := n.Send(ctx); sent != 1 {
		t.Fatalf("the change made while sending: sent %d", sent)
	}
}

func TestSendRefusals(t *testing.T) {
	ctx := context.Background()

	// Too many requests: nothing for at least 10 minutes, or as long as
	// IndexNow asks; the addresses wait.
	n, fake, clock, logs := setup(t)
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	fake.answer(http.StatusTooManyRequests, "1200")
	if sent := n.Send(ctx); sent != 0 || !strings.Contains(logs.String(), "too many requests") {
		t.Fatalf("429: sent %d; log %s", sent, logs)
	}
	fake.answer(http.StatusOK, "")
	*clock = clock.Add(Pause)
	if sent := n.Send(ctx); sent != 0 || fake.count() != 1 {
		t.Fatalf("sent %d before the 20 minutes asked", sent)
	}
	*clock = clock.Add(10 * time.Minute)
	if sent := n.Send(ctx); sent != 1 {
		t.Fatalf("after the wait: sent %d", sent)
	}

	// A 429 with no Retry-After: 10 minutes.
	n, fake, clock, _ = setup(t)
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	fake.answer(http.StatusTooManyRequests, "")
	n.Send(ctx)
	fake.answer(http.StatusOK, "")
	*clock = clock.Add(Pause - time.Second)
	if n.Send(ctx) != 0 {
		t.Fatal("sent within 10 minutes of a 429")
	}
	*clock = clock.Add(time.Second)
	if n.Send(ctx) != 1 {
		t.Fatal("not sent 10 minutes after a 429")
	}

	// Refused (a key file that isn't right, an address not the site's):
	// logged, and not tried again.
	n, fake, clock, logs = setup(t)
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	fake.answer(http.StatusForbidden, "")
	if n.Send(ctx) != 0 || !strings.Contains(logs.String(), "level=ERROR msg=\"indexnow: refused\" status=403") {
		t.Fatalf("403: log %s", logs)
	}
	fake.answer(http.StatusOK, "")
	*clock = clock.Add(time.Hour)
	if n.Send(ctx) != 0 || fake.count() != 1 {
		t.Fatal("a refused notice was sent again")
	}

	// IndexNow failing: tried again 5 minutes later.
	n, fake, clock, _ = setup(t)
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	fake.answer(http.StatusServiceUnavailable, "")
	n.Send(ctx)
	fake.answer(http.StatusOK, "")
	*clock = clock.Add(Again - time.Second)
	if n.Send(ctx) != 0 {
		t.Fatal("tried again within 5 minutes of a failure")
	}
	*clock = clock.Add(time.Second)
	if n.Send(ctx) != 1 {
		t.Fatal("not tried again 5 minutes after a failure")
	}

	// Unreachable: the same.
	n, _, clock, logs = setup(t)
	n.endpoint = "http://127.0.0.1:1/indexnow"
	n.Changed("/blog/")
	*clock = clock.Add(Settle)
	if n.Send(ctx) != 0 || !strings.Contains(logs.String(), "trying again in 5 minutes") || len(n.pending) != 1 {
		t.Fatalf("unreachable: log %s", logs)
	}
}

func TestSendMany(t *testing.T) {
	ctx := context.Background()
	n, fake, clock, _ := setup(t)
	for i := range MaxURLs + 1 {
		n.Changed(fmt.Sprintf("/post-%05d/", i))
	}
	*clock = clock.Add(Settle)
	if sent := n.Send(ctx); sent != MaxURLs || len(fake.last().URLList) != MaxURLs {
		t.Fatalf("sent %d at once", sent)
	}
	if sent := n.Send(ctx); sent != 1 || fake.last().URLList[0] != "https://www.example.co.uk/post-10000/" {
		t.Fatalf("then %d: %v", sent, fake.last().URLList)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Duration{
		"": 0, "120": 2 * time.Minute, "soon": 0, "-5": 0,
		now.Add(time.Hour).Format(http.TimeFormat): time.Hour, now.Add(-time.Hour).Format(http.TimeFormat): 0,
	} {
		if got := retryAfter(v, now); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestRunStops(t *testing.T) {
	n, _, _, _ := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		n.Run(ctx, time.Hour)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't stop")
	}
}
