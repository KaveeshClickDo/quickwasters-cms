package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"image"
	"io"
	"mime/multipart"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"quickwasters-cms/images"
	"quickwasters-cms/storage"
)

// ImageUploader stores visitor and admin images: checked by content (JPEG,
// PNG or WebP), turned upright, stripped of metadata, with every WebP variant
// written before the original, so an image URL never exists without them.
type ImageUploader struct {
	Store    storage.Store
	MaxFiles int
	MaxBytes int64
}

// ErrUpload is a problem with the visitor's file, safe to show.
type ErrUpload struct{ Msg string }

func (e ErrUpload) Error() string { return e.Msg }

// Upload saves files under prefix (e.g. "public/images/reviews") and returns
// their public URLs.
func (u *ImageUploader) Upload(ctx context.Context, prefix string, files []*multipart.FileHeader) ([]string, error) {
	if len(files) > u.MaxFiles {
		return nil, ErrUpload{fmt.Sprintf("Maximum %d files allowed", u.MaxFiles)}
	}
	var urls []string
	for _, fh := range files {
		st, err := u.one(ctx, prefix+"/"+newUUID(), fh)
		if err != nil {
			return nil, err
		}
		urls = append(urls, st.URL)
	}
	return urls, nil
}

// Stored is an image the uploader kept: its object name, its public URL, and
// the original as kept (upright, without its metadata).
type Stored struct {
	Name, URL, ContentType string
	Bytes                  int64
	Width, Height          int
}

// UploadNamed keeps one image under prefix with a name that says what it
// shows: base (an alt text, say) as lower-case words joined by dashes, then a
// short random part, as in prefix/old-sofa-on-a-van-3f9c2a1b.jpg.
func (u *ImageUploader) UploadNamed(ctx context.Context, prefix, base string, fh *multipart.FileHeader) (Stored, error) {
	return u.one(ctx, prefix+"/"+NameBase(base)+"-"+randomHex(4), fh)
}

// one checks and keeps one file as stem plus its type's extension.
func (u *ImageUploader) one(ctx context.Context, stem string, fh *multipart.FileHeader) (Stored, error) {
	if fh.Size > u.MaxBytes {
		return Stored{}, ErrUpload{fmt.Sprintf("%s is too large. Maximum size is %d MB", fh.Filename, u.MaxBytes>>20)}
	}
	f, err := fh.Open()
	if err != nil {
		return Stored{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, u.MaxBytes+1))
	f.Close()
	if err != nil {
		return Stored{}, err
	}
	if int64(len(raw)) > u.MaxBytes {
		return Stored{}, ErrUpload{fmt.Sprintf("%s is too large. Maximum size is %d MB", fh.Filename, u.MaxBytes>>20)}
	}
	st, err := u.store(ctx, stem, raw)
	var bad ErrUpload
	if errors.As(err, &bad) {
		return Stored{}, ErrUpload{fmt.Sprintf("%s: %s", fh.Filename, bad.Msg)}
	}
	return st, err
}

func (u *ImageUploader) store(ctx context.Context, stem string, raw []byte) (Stored, error) {
	data, ext, contentType, err := images.Original(raw)
	if err != nil {
		return Stored{}, ErrUpload{"only JPEG, PNG and WebP images are allowed"}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Stored{}, err
	}
	variants, err := images.Make(bytes.NewReader(data))
	if err != nil {
		return Stored{}, err
	}
	name := stem + "." + ext
	for _, v := range variants {
		if err := u.Store.Put(ctx, images.Name(name, v.Width), "image/webp", images.CacheControl, v.Data); err != nil {
			return Stored{}, err
		}
	}
	if err := u.Store.Put(ctx, name, contentType, images.CacheControl, data); err != nil {
		return Stored{}, err
	}
	return Stored{Name: name, URL: u.Store.URL(name), ContentType: contentType, Bytes: int64(len(data)), Width: cfg.Width, Height: cfg.Height}, nil
}

// NameBase makes base fit a file name: lower-case letters and digits joined by
// single dashes, at most 60 characters, cut at a dash; "picture" when nothing
// is left.
func NameBase(base string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(norm.NFKD.String(base)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		case unicode.Is(unicode.Mn, r): // an accent, split off by NFKD
		default:
			dash = true
		}
	}
	s := b.String()
	if len(s) > 60 {
		s = s[:60]
		if i := strings.LastIndexByte(s, '-'); i > 20 {
			s = s[:i]
		}
		s = strings.Trim(s, "-")
	}
	if s == "" {
		return "picture"
	}
	return s
}

// randomHex is n random bytes in hex.
func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// newUUID is a random (version 4) UUID.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
