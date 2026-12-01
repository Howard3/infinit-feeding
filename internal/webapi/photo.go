package webapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"strconv"
)

// cardPhotoEdge is the longest side, in pixels, of a profile photo
// requested by an ID card. The photo box is about 24mm, so 320px is
// enough for a sharp print and much smaller than a camera original.
const cardPhotoEdge = 320

// fitJPEG scales a JPEG so its longest side is at most maxEdge.
// A file that is already small, or not a JPEG, is returned unchanged.
func fitJPEG(src []byte, maxEdge int) []byte {
	if maxEdge < 32 || len(src) == 0 {
		return src
	}
	img, err := jpeg.Decode(bytes.NewReader(src))
	if err != nil {
		return src
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return src
	}
	dstW, dstH := w, h
	if w >= h {
		dstW = maxEdge
		dstH = h * maxEdge / w
	} else {
		dstH = maxEdge
		dstW = w * maxEdge / h
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + y*h/dstH
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + x*w/dstW
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 72}); err != nil {
		return src
	}
	return buf.Bytes()
}

// photoEdge reads ?w= and clamps it. Zero means "serve the original".
func photoEdge(raw string) int {
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	if n < 32 {
		return 32
	}
	if n > 640 {
		return 640
	}
	return n
}
