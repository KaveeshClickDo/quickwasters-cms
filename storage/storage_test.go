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
