// Package storage writes public objects: a folder on this server, which the CMS
// serves (development's, and production's with UPLOADS_DIR), or a GCS bucket
// (through the JSON API with a service-account key, no Cloud SDK).
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2/jwt"
)

// Store saves objects that are then publicly readable at URL(name).
type Store interface {
	Put(ctx context.Context, name, contentType, cacheControl string, data []byte) error
	URL(name string) string
	// Delete removes an object; a missing object is not an error.
	Delete(ctx context.Context, name string) error
	// NameOf maps a public URL back to an object name, when this store owns it.
	NameOf(url string) (string, bool)
}

// variantSuffixes are the WebP variants written next to every image (images.Name).
var variantSuffixes = []string{".w640.webp", ".w1080.webp", ".w1920.webp"}

// DeleteWithVariants deletes an image the store owns and its WebP variants.
// URLs outside the store are left alone.
func DeleteWithVariants(ctx context.Context, s Store, url string) error {
	name, ok := s.NameOf(url)
	if !ok {
		return nil
	}
	for _, suffix := range append([]string{""}, variantSuffixes...) {
		if err := s.Delete(ctx, name+suffix); err != nil {
			return err
		}
	}
	return nil
}

// GCS writes to a Google Cloud Storage bucket.
type GCS struct {
	Bucket   string
	client   *http.Client
	endpoint string // tests
}

// NewGCS reads a service-account key file (GOOGLE_APPLICATION_CREDENTIALS).
func NewGCS(bucket, credentialsFile string) (*GCS, error) {
	raw, err := os.ReadFile(credentialsFile)
	if err != nil {
		return nil, err
	}
	var key struct {
		Email      string `json:"client_email"`
		PrivateKey string `json:"private_key"`
		TokenURI   string `json:"token_uri"`
	}
	if err := json.Unmarshal(raw, &key); err != nil || key.Email == "" || key.PrivateKey == "" {
		return nil, fmt.Errorf("%s is not a service-account key", credentialsFile)
	}
	if key.TokenURI == "" {
		key.TokenURI = "https://oauth2.googleapis.com/token"
	}
	cfg := &jwt.Config{Email: key.Email, PrivateKey: []byte(key.PrivateKey), TokenURL: key.TokenURI,
		Scopes: []string{"https://www.googleapis.com/auth/devstorage.read_write"}}
	c := cfg.Client(context.Background())
	c.Timeout = 60 * time.Second
	return &GCS{Bucket: bucket, client: c, endpoint: "https://storage.googleapis.com"}, nil
}

// URL is the object's public URL (the form the database already stores).
func (g *GCS) URL(name string) string {
	return "https://storage.googleapis.com/" + g.Bucket + "/" + name
}

// NameOf returns the object name of a URL in this bucket.
func (g *GCS) NameOf(u string) (string, bool) {
	name, ok := strings.CutPrefix(u, g.URL(""))
	return name, ok && name != ""
}

// Delete removes an object (404 counts as done).
func (g *GCS) Delete(ctx context.Context, name string) error {
	u := g.endpoint + "/storage/v1/b/" + url.PathEscape(g.Bucket) + "/o/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("gcs delete %s: status %d", name, resp.StatusCode)
	}
	return nil
}

// Put uploads with a multipart request so Content-Type and Cache-Control are
// set in the same call.
func (g *GCS) Put(ctx context.Context, name, contentType, cacheControl string, data []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	meta, _ := json.Marshal(map[string]string{"name": name, "contentType": contentType, "cacheControl": cacheControl})
	part, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	_, _ = part.Write(meta)
	part, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
	_, _ = part.Write(data)
	_ = mw.Close()
	u := g.endpoint + "/upload/storage/v1/b/" + url.PathEscape(g.Bucket) + "/o?uploadType=multipart"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "multipart/related; boundary="+mw.Boundary())
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("gcs upload %s: status %d: %s", name, resp.StatusCode, bytes.TrimSpace(detail))
	}
	return nil
}

// Dir writes under a folder on this server, served at BaseURL by Handler.
type Dir struct {
	Root    string
	BaseURL string // e.g. http://localhost:8090/uploads
}

func (d Dir) URL(name string) string { return strings.TrimRight(d.BaseURL, "/") + "/" + name }

func (d Dir) NameOf(u string) (string, bool) {
	name, ok := strings.CutPrefix(u, d.URL(""))
	return name, ok && name != ""
}

func (d Dir) Delete(_ context.Context, name string) error {
	err := os.Remove(filepath.Join(d.Root, filepath.Clean("/"+name)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (d Dir) Put(_ context.Context, name, _, _ string, data []byte) error {
	clean := filepath.Clean("/" + name)
	path := filepath.Join(d.Root, clean)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Handler serves the folder's files, as the bucket would serve its objects: every
// upload has a new name (a random ID), so browsers may keep a file for a year.
// Folders aren't listed, names starting with a dot aren't served, and nothing
// outside Root can be reached.
func (d Dir) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		for _, part := range strings.Split(name, "/") {
			if part == "" || strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		f, err := os.Open(filepath.Join(d.Root, filepath.FromSlash(name)))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}
