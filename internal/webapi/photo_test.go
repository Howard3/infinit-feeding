package webapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

func TestFitPhotoJPEGTypes(t *testing.T) {
	baseline := jpegBytes(t, 800, 400)
	body, ctype := fitPhoto(baseline, cardPhotoEdge)
	assertJPEGSize(t, body, ctype, cardPhotoEdge, 160)

	prog := readFixture(t, "prog")
	body, ctype = fitPhoto(prog, 32)
	if ctype != "image/jpeg" {
		t.Fatalf("progressive content type %s", ctype)
	}
	if _, err := jpeg.Decode(bytes.NewReader(body)); err != nil {
		t.Fatalf("progressive resize is not a jpeg: %v", err)
	}
	pcfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil || pcfg.Width != 32 {
		t.Fatalf("progressive size %+v err=%v", pcfg, err)
	}

	cmyk := readFixture(t, "cmyk")
	body, ctype = fitPhoto(cmyk, 20)
	if ctype != "image/jpeg" {
		t.Fatalf("cmyk content type %s", ctype)
	}
	if _, err := jpeg.Decode(bytes.NewReader(body)); err != nil {
		t.Fatalf("cmyk resize is not a jpeg: %v", err)
	}

	phone := jpegBytes(t, 1200, 800)
	body, ctype = fitPhoto(phone, cardPhotoEdge)
	assertJPEGSize(t, body, ctype, cardPhotoEdge, 213)
}

func TestFitPhotoPNGAndWebP(t *testing.T) {
	pngBytes := pngBytesOf(t, 800, 400)
	body, ctype := fitPhoto(pngBytes, cardPhotoEdge)
	assertJPEGSize(t, body, ctype, cardPhotoEdge, 160)

	small := pngBytesOf(t, 100, 80)
	body, ctype = fitPhoto(small, cardPhotoEdge)
	if ctype != "image/png" || !bytes.Equal(body, small) {
		t.Fatalf("small png should pass through, type=%s same=%v", ctype, bytes.Equal(body, small))
	}

	web := readFixture(t, "webp")
	body, ctype = fitPhoto(web, 32)
	if ctype != "image/jpeg" {
		t.Fatalf("webp resize type %s", ctype)
	}
	if _, err := jpeg.Decode(bytes.NewReader(body)); err != nil {
		t.Fatalf("webp resize is not a jpeg: %v", err)
	}
}

func TestFitPhotoFallsBack(t *testing.T) {
	garbage := []byte("this is not an image at all, really")
	body, ctype := fitPhoto(garbage, cardPhotoEdge)
	if !bytes.Equal(body, garbage) {
		t.Fatal("undecodable bytes were replaced")
	}
	if ctype == "image/jpeg" {
		t.Fatalf("fallback content type must not claim jpeg, got %s", ctype)
	}

	huge := jpegSOF(20000, 20000)
	body, ctype = fitPhoto(huge, cardPhotoEdge)
	if !bytes.Equal(body, huge) {
		t.Fatal("over-cap image was decoded and replaced")
	}
	if ctype != "image/jpeg" {
		t.Fatalf("original jpeg type = %s", ctype)
	}

	if photoEdge("") != 0 || photoEdge("nope") != 0 || photoEdge("320") != 320 || photoEdge("9000") != 640 {
		t.Fatal("photoEdge clamp")
	}
}

func assertJPEGSize(t *testing.T, body []byte, ctype string, w, h int) {
	t.Helper()
	if ctype != "image/jpeg" {
		t.Fatalf("content type %s", ctype)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != w || cfg.Height != h {
		t.Fatalf("size = %dx%d, want %dx%d", cfg.Width, cfg.Height, w, h)
	}
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBytesOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// jpegSOF is a JPEG header whose frame claims a huge pixel count.
// DecodeConfig can read it. A full decode must not be attempted.
func jpegSOF(w, h int) []byte {
	return []byte{
		0xff, 0xd8,
		0xff, 0xc0, 0x00, 0x0b, 0x08,
		byte(h >> 8), byte(h),
		byte(w >> 8), byte(w),
		0x01, 0x01, 0x11, 0x00,
		0xff, 0xd9,
	}
}
