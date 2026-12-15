package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivate(t *testing.T) {
	p := Private{Root: t.TempDir()}
	n, err := p.Put("enquiries/2026/12/a.jpg", strings.NewReader("photo"))
	if err != nil || n != 5 {
		t.Fatalf("put: %d, %v", n, err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Root, "enquiries", "2026", "12", "a.jpg")); err != nil || string(b) != "photo" {
		t.Fatalf("read back: %q, %v", b, err)
	}
	// A file there already isn't overwritten.
	if _, err := p.Put("enquiries/2026/12/a.jpg", strings.NewReader("other")); err == nil {
		t.Fatal("overwrote a kept file")
	}
	// Names that would leave the folder are refused.
	for _, bad := range []string{"", "/etc/passwd", "../a.jpg", "enquiries/../../a.jpg", `enquiries\a.jpg`, "a//b.jpg"} {
		if _, err := p.Put(bad, strings.NewReader("x")); err == nil {
			t.Errorf("put %q: no error", bad)
		}
	}
	if err := p.Delete("enquiries/2026/12/a.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete("enquiries/2026/12/a.jpg"); err != nil {
		t.Fatalf("deleting twice: %v", err)
	}
}

func TestPrivateOpenAndWrite(t *testing.T) {
	p := Private{Root: t.TempDir()}
	name := "enquiries/2026/12/a.jpg"
	if _, err := p.Open(name); !os.IsNotExist(err) {
		t.Fatalf("open before it's there: %v", err)
	}
	if err := p.Write(PreviewOf(name), []byte("small")); err != nil {
		t.Fatal(err)
	}
	if err := p.Write(PreviewOf(name), []byte("smaller")); err != nil {
		t.Fatalf("replacing: %v", err)
	}
	f, err := p.Open("enquiries/2026/12/a.jpg.preview.webp")
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 16)
	n, _ := f.Read(b)
	_ = f.Close()
	if string(b[:n]) != "smaller" {
		t.Fatalf("read %q", b[:n])
	}
	left, _ := os.ReadDir(filepath.Join(p.Root, "enquiries", "2026", "12"))
	if len(left) != 1 {
		t.Errorf("files left beside it: %v", left)
	}
	for _, bad := range []string{"../a.jpg", "/a.jpg"} {
		if _, err := p.Open(bad); err == nil {
			t.Errorf("open %q: no error", bad)
		}
		if err := p.Write(bad, []byte("x")); err == nil {
			t.Errorf("write %q: no error", bad)
		}
	}
}
