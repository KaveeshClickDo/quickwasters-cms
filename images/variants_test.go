package images

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	_ "golang.org/x/image/webp"
)

func testJPEG(t *testing.T, w, h int, exif bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if exif {
		// Insert an APP1 Exif segment carrying a GPS marker after SOI.
		app1 := append([]byte{0xFF, 0xE1, 0x00, 0x16}, []byte("Exif\x00\x00GPSLatitude!!")...)
		b = append(append(append([]byte{}, b[:2]...), app1...), b[2:]...)
	}
	return b
}

func TestMakeWidthsAndNoUpscale(t *testing.T) {
	vs, err := Make(bytes.NewReader(testJPEG(t, 1500, 1000, false)))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ width, pixels, height int }{{640, 640, 426}, {1080, 1080, 720}, {1920, 1500, 1000}}
	if len(vs) != len(want) {
		t.Fatalf("%d variants", len(vs))
	}
	for i, v := range vs {
		img, format, err := image.Decode(bytes.NewReader(v.Data))
		if err != nil || format != "webp" {
			t.Fatalf("variant %d: %s %v", v.Width, format, err)
		}
		if v.Width != want[i].width || img.Bounds().Dx() != want[i].pixels || img.Bounds().Dy() != want[i].height {
			t.Errorf("variant %d = %dx%d, want %dx%d", v.Width, img.Bounds().Dx(), img.Bounds().Dy(), want[i].pixels, want[i].height)
		}
	}
}

// MakeWidths encodes only the widths asked for, as Make does: the covers' copies are 640 and 1080 pixels wide.
func TestMakeWidthsAsked(t *testing.T) {
	vs, err := MakeWidths(bytes.NewReader(testJPEG(t, 900, 600, true)), []int{640, 1080})
	if err != nil || len(vs) != 2 {
		t.Fatalf("%d variants, %v", len(vs), err)
	}
	for i, want := range []struct{ width, pixels int }{{640, 640}, {1080, 900}} {
		img, _, err := image.Decode(bytes.NewReader(vs[i].Data))
		if err != nil || vs[i].Width != want.width || img.Bounds().Dx() != want.pixels || bytes.Contains(vs[i].Data, []byte("GPSLatitude")) {
			t.Errorf("copy %d: %d pixels wide, %v", vs[i].Width, img.Bounds().Dx(), err)
		}
	}
}

func TestMakeStripsEXIF(t *testing.T) {
	src := testJPEG(t, 800, 600, true)
	if !bytes.Contains(src, []byte("GPSLatitude")) {
		t.Fatal("test image lacks its EXIF marker")
	}
	vs, err := Make(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if bytes.Contains(v.Data, []byte("GPSLatitude")) || bytes.Contains(v.Data, []byte("EXIF")) || bytes.Contains(v.Data, []byte("Exif")) {
			t.Errorf("variant %d keeps metadata", v.Width)
		}
	}
}

func TestMakeKeepsTransparency(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	img.Set(10, 10, color.NRGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	vs, err := Make(&buf)
	if err != nil {
		t.Fatal(err)
	}
	out, _, _ := image.Decode(bytes.NewReader(vs[0].Data))
	if _, _, _, a := out.At(50, 50).RGBA(); a != 0 {
		t.Errorf("transparent pixel became opaque (alpha %d)", a)
	}
}

func TestMakeRejectsNonImages(t *testing.T) {
	if _, err := Make(bytes.NewReader([]byte("<svg onload=alert(1)>"))); err == nil {
		t.Fatal("accepted a non-image")
	}
}

func TestNames(t *testing.T) {
	u := "https://storage.googleapis.com/b/blogs/x.jpg"
	if Name(u, 640) != u+".w640.webp" || !IsVariant(Name(u, 1920)) || IsVariant(u) {
		t.Fatal("variant naming")
	}
}

func TestSmallWebPOriginalIsReused(t *testing.T) {
	// A plain lossy WebP narrower than every width, encoded at low quality so
	// re-encoding at Quality would be larger.
	vs, err := Make(bytes.NewReader(testJPEG(t, 300, 200, false)))
	if err != nil {
		t.Fatal(err)
	}
	small := vs[0].Data // 300px WebP at Quality
	again, err := Make(bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range again {
		if len(v.Data) > len(small) {
			t.Errorf("variant %d is %d bytes, larger than the %d-byte original", v.Width, len(v.Data), len(small))
		}
	}
	if !simpleWebP(small) || simpleWebP([]byte("RIFF\x00\x00\x00\x00WEBPVP8X")) {
		t.Error("simpleWebP")
	}
}

// jpegWithOrientation prepends an EXIF APP1 segment carrying orientation o.
func jpegWithOrientation(t *testing.T, w, h, o int) []byte {
	t.Helper()
	plain := testJPEG(t, w, h, false)
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(o), 0, 0, 0, 0, 0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}, payload...)
	return append(append(append([]byte{}, plain[:2]...), seg...), plain[2:]...)
}

func TestOrientationIsApplied(t *testing.T) {
	src := jpegWithOrientation(t, 400, 200, 6) // stored landscape, displayed portrait
	if exifOrientation(src) != 6 {
		t.Fatalf("orientation = %d", exifOrientation(src))
	}
	vs, err := Make(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	img, _, _ := image.Decode(bytes.NewReader(vs[0].Data))
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 400 {
		t.Fatalf("variant is %dx%d, want 200x400 (turned upright)", b.Dx(), b.Dy())
	}
	if exifOrientation(testJPEG(t, 10, 10, false)) != 1 {
		t.Error("orientation without EXIF")
	}
}

func TestOriginalStripsMetadataAndChecksContent(t *testing.T) {
	src := jpegWithOrientation(t, 300, 100, 8)
	// A second metadata segment (APP2) carrying GPS-looking bytes.
	src = append(src[:2:2], append([]byte{0xFF, 0xE2, 0x00, 0x10}, append([]byte("GPSLatitude!!!"), src[2:]...)...)...)
	data, ext, ct, err := Original(src)
	if err != nil || ext != "jpg" || ct != "image/jpeg" {
		t.Fatalf("%s %s %v", ext, ct, err)
	}
	if bytes.Contains(data, []byte("GPSLatitude")) || bytes.Contains(data, []byte("Exif")) {
		t.Error("original keeps EXIF")
	}
	img, _, _ := image.Decode(bytes.NewReader(data))
	if img.Bounds().Dx() != 100 || img.Bounds().Dy() != 300 {
		t.Errorf("original not upright: %v", img.Bounds())
	}
	if _, _, _, err := Original([]byte("GIF89a not really")); err == nil {
		t.Error("accepted a fake image")
	}
}

func TestPreview(t *testing.T) {
	// Wide photos shrink to the width; their location data goes.
	src := testJPEG(t, 2000, 1500, true)
	data, err := Preview(bytes.NewReader(src), PreviewWidth)
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil || format != "webp" || img.Bounds().Dx() != PreviewWidth || img.Bounds().Dy() != 960 {
		t.Fatalf("preview: %s %v %v", format, img.Bounds(), err)
	}
	if bytes.Contains(data, []byte("GPSLatitude")) {
		t.Error("the preview kept the location data")
	}
	// Smaller ones keep their size; a phone's sideways photo comes out upright.
	data, err = Preview(bytes.NewReader(jpegWithOrientation(t, 300, 200, 6)), PreviewWidth)
	if err != nil {
		t.Fatal(err)
	}
	if img, _, err = image.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dx() != 200 || img.Bounds().Dy() != 300 {
		t.Fatalf("upright preview: %v %v", img.Bounds(), err)
	}
	if _, err := Preview(bytes.NewReader([]byte("not a picture")), PreviewWidth); err == nil {
		t.Error("a file that isn't a picture must fail")
	}
}
