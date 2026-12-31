// Package images makes the responsive WebP variants of stored images (plan
// §3.4): each image gets <url>.w640.webp, .w1080.webp and .w1920.webp next to
// the original. Variants are never upscaled: when the original is narrower
// than a width, that variant keeps the original size, so every name in a
// srcset exists. Re-encoding drops all metadata, EXIF and GPS included.
//
// Encoding is pure Go (libwebp compiled to WebAssembly, run by wazero), so
// the binary stays CGO_ENABLED=0.
package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // decoders for originals
	"image/jpeg"
	"image/png"
	"io"
	"strconv"
	"strings"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Widths are the variant widths, smallest first.
var Widths = []int{640, 1080, 1920}

// Quality is the WebP quality used for every variant.
const Quality = 80

// MaxPixels refuses decompression bombs before decoding.
const MaxPixels = 50_000_000

// CacheControl is set on every variant object: names never change content.
const CacheControl = "public, max-age=31536000, immutable"

// Variant is one encoded width.
type Variant struct {
	Width  int // the requested width (the name), not necessarily the pixel width
	Pixels int // the encoded pixel width
	Data   []byte
}

// Name is the object name of a variant of original.
func Name(original string, width int) string {
	return original + ".w" + strconv.Itoa(width) + ".webp"
}

// IsVariant reports whether name is itself a variant.
func IsVariant(name string) bool {
	for _, w := range Widths {
		if strings.HasSuffix(name, ".w"+strconv.Itoa(w)+".webp") {
			return true
		}
	}
	return false
}

// Make decodes an image and encodes every variant width.
func Make(r io.Reader) ([]Variant, error) { return MakeWidths(r, Widths) }

// MakeWidths decodes an image and encodes the given widths, smallest first, as Make does.
func MakeWidths(r io.Reader, widths []int) ([]Variant, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 40<<20))
	if err != nil {
		return nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not a supported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return nil, errors.New("image dimensions out of range")
	}
	src, err := decode(raw, format)
	if err != nil {
		return nil, err
	}
	out := make([]Variant, 0, len(widths))
	for _, w := range widths {
		img := src
		if b := src.Bounds(); b.Dx() > w {
			h := max(1, b.Dy()*w/b.Dx())
			dst := image.NewNRGBA(image.Rect(0, 0, w, h))
			xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
			img = dst
		}
		var buf bytes.Buffer
		if err := webp.Encode(&buf, img, webp.Options{Quality: Quality}); err != nil {
			return nil, fmt.Errorf("encoding %dpx: %w", w, err)
		}
		data := buf.Bytes()
		// Not resized and the original is already a smaller plain WebP: keep
		// its bytes. Only simple VP8/VP8L files qualify; extended (VP8X) ones
		// can carry EXIF, so they are always re-encoded.
		if img == src && format == "webp" && simpleWebP(raw) && len(raw) <= len(data) && !rotated(raw, format) {
			data = raw
		}
		out = append(out, Variant{Width: w, Pixels: img.Bounds().Dx(), Data: data})
	}
	return out, nil
}

// decode decodes an upright image: the JPEG EXIF orientation is applied.
func decode(raw []byte, format string) (image.Image, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	src = flatten(src)
	if format == "jpeg" {
		src = orient(src, exifOrientation(raw))
	}
	return src, nil
}

func rotated(raw []byte, format string) bool { return format == "jpeg" && exifOrientation(raw) > 1 }

// simpleWebP reports a RIFF WebP whose only chunk is VP8 or VP8L (no
// metadata chunks are possible without the VP8X extended header).
func simpleWebP(b []byte) bool {
	if len(b) < 16 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return false
	}
	switch string(b[12:16]) {
	case "VP8 ", "VP8L":
		return true
	}
	return false
}

// flatten converts paletted and other unusual models to NRGBA so the scaler
// and the encoder see one layout; transparency is kept.
func flatten(src image.Image) image.Image {
	switch src.(type) {
	case *image.NRGBA, *image.RGBA, *image.YCbCr:
		return src
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.Transparent}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// Original re-encodes an uploaded image in its own format, upright and
// without metadata (EXIF, GPS), for storing as the original. Only JPEG, PNG
// and WebP are accepted, judged by content, not by file name.
func Original(raw []byte) (data []byte, ext, contentType string, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", "", fmt.Errorf("not a supported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return nil, "", "", errors.New("image dimensions out of range")
	}
	img, err := decode(raw, format)
	if err != nil {
		return nil, "", "", err
	}
	var buf bytes.Buffer
	switch format {
	case "jpeg":
		err, ext, contentType = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}), "jpg", "image/jpeg"
	case "png":
		err, ext, contentType = png.Encode(&buf, img), "png", "image/png"
	case "webp":
		err, ext, contentType = webp.Encode(&buf, img, webp.Options{Quality: 90}), "webp", "image/webp"
	default:
		return nil, "", "", fmt.Errorf("unsupported image format %q", format)
	}
	return buf.Bytes(), ext, contentType, err
}

// PreviewWidth is the widest a preview of a customer's photo is: enough for a
// laptop screen, a fraction of a phone photo's size.
const PreviewWidth = 1280

// Preview is a photo as a smaller WebP to look at: upright, at most width
// pixels wide and without its metadata (EXIF and GPS). It takes JPEG, PNG,
// GIF (the first frame) and WebP, judged by content.
func Preview(r io.Reader, width int) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 40<<20))
	if err != nil {
		return nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not a supported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return nil, errors.New("image dimensions out of range")
	}
	img, err := decode(raw, format)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() > width {
		dst := image.NewNRGBA(image.Rect(0, 0, width, max(1, b.Dy()*width/b.Dx())))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: Quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
