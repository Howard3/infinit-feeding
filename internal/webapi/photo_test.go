package webapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestFitJPEGShrinksLargePhotos(t *testing.T) {
	src := jpegBytes(t, 800, 400)
	out := fitJPEG(src, cardPhotoEdge)
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != cardPhotoEdge || b.Dy() != 160 {
		t.Fatalf("resized = %dx%d", b.Dx(), b.Dy())
	}
	if len(out) >= len(src) {
		t.Fatalf("resized %d bytes is not smaller than %d", len(out), len(src))
	}

	small := jpegBytes(t, 100, 80)
	if got := fitJPEG(small, cardPhotoEdge); !bytes.Equal(got, small) {
		t.Fatal("a photo already under the edge should be left as-is")
	}
	if fitJPEG([]byte("not a jpeg"), 320) == nil {
		t.Fatal("non-jpeg should pass through")
	}
	if photoEdge("") != 0 || photoEdge("nope") != 0 || photoEdge("320") != 320 || photoEdge("9000") != 640 {
		t.Fatal("photoEdge clamp")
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
