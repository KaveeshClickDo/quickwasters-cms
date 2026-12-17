package storage

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGCSMultipartUpload(t *testing.T) {
	var meta, body, ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upload/storage/v1/b/bkt/o" || r.URL.Query().Get("uploadType") != "multipart" {
			w.WriteHeader(404)
			return
		}
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		p, _ := mr.NextPart()
		b, _ := io.ReadAll(p)
		meta = string(b)
		p, _ = mr.NextPart()
		ctype = p.Header.Get("Content-Type")
		b, _ = io.ReadAll(p)
		body = string(b)
	}))
	defer srv.Close()
	g := &GCS{Bucket: "bkt", client: srv.Client(), endpoint: srv.URL}
	if err := g.Put(context.Background(), "public/images/reviews/x.jpg", "image/jpeg", "public, max-age=60", []byte("JPEG")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"name":"public/images/reviews/x.jpg"`) || !strings.Contains(meta, `"cacheControl":"public, max-age=60"`) || ctype != "image/jpeg" || body != "JPEG" {
		t.Fatalf("meta %s ctype %s body %s", meta, ctype, body)
	}
	if g.URL("a/b.jpg") != "https://storage.googleapis.com/bkt/a/b.jpg" {
		t.Error(g.URL("a/b.jpg"))
	}
}

func TestDirStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	d := Dir{Root: root, BaseURL: "http://localhost/uploads"}
	if err := d.Put(context.Background(), "../../escape.txt", "", "", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal("file not written inside the root")
	}
}

func TestDeleteWithVariants(t *testing.T) {
	root := t.TempDir()
	d := Dir{Root: root, BaseURL: "http://localhost/uploads"}
	ctx := context.Background()
	for _, n := range []string{"a/x.jpg", "a/x.jpg.w640.webp", "a/x.jpg.w1080.webp", "a/x.jpg.w1920.webp", "a/keep.jpg"} {
		_ = d.Put(ctx, n, "", "", []byte("x"))
	}
	if err := DeleteWithVariants(ctx, d, "http://localhost/uploads/a/x.jpg"); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(root, "a", "*"))
	if len(left) != 1 || filepath.Base(left[0]) != "keep.jpg" {
		t.Fatalf("left %v", left)
	}
	if err := DeleteWithVariants(ctx, d, "https://elsewhere.example/a/keep.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "a", "keep.jpg")); err != nil {
		t.Fatal("deleted a file for a URL outside the store")
	}
}

// The folder's files are served with a year's caching; folders, names starting with a dot, missing files and
// anything outside the folder aren't.
func TestDirHandler(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "uploads")
	for name, body := range map[string]string{"uploads/blog/a.jpg": "jpeg", "uploads/.hidden": "x", "outside.txt": "secret"} {
		p := filepath.Join(parent, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := Dir{Root: root}.Handler()
	serve := func(target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		return w
	}
	if w := serve("/blog/a.jpg"); w.Code != 200 || w.Body.String() != "jpeg" || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("a file: %d %q %v", w.Code, w.Body, w.Header())
	}
	for _, target := range []string{"/blog", "/blog/", "/", "/.hidden", "/../outside.txt", "/blog/../../outside.txt", "/missing.jpg"} {
		if w := serve(target); w.Code != 404 {
			t.Errorf("%s: %d, want 404", target, w.Code)
		}
	}
}
