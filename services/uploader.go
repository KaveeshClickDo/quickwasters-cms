package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime/multipart"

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
		if fh.Size > u.MaxBytes {
			return nil, ErrUpload{fmt.Sprintf("%s is too large. Maximum size is %d MB", fh.Filename, u.MaxBytes>>20)}
		}
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(f, u.MaxBytes+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(raw)) > u.MaxBytes {
			return nil, ErrUpload{fmt.Sprintf("%s is too large. Maximum size is %d MB", fh.Filename, u.MaxBytes>>20)}
		}
		url, err := u.store(ctx, prefix, raw)
		var bad ErrUpload
		if errors.As(err, &bad) {
			return nil, ErrUpload{fmt.Sprintf("%s: %s", fh.Filename, bad.Msg)}
		} else if err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}

func (u *ImageUploader) store(ctx context.Context, prefix string, raw []byte) (string, error) {
	data, ext, contentType, err := images.Original(raw)
	if err != nil {
		return "", ErrUpload{"only JPEG, PNG and WebP images are allowed"}
	}
	variants, err := images.Make(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	name := prefix + "/" + newUUID() + "." + ext
	for _, v := range variants {
		if err := u.Store.Put(ctx, images.Name(name, v.Width), "image/webp", images.CacheControl, v.Data); err != nil {
			return "", err
		}
	}
	if err := u.Store.Put(ctx, name, contentType, images.CacheControl, data); err != nil {
		return "", err
	}
	return u.Store.URL(name), nil
}

// newUUID is a random (version 4) UUID.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
