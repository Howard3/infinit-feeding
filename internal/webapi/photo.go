package webapi

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"strconv"

	"golang.org/x/image/webp"
)

// cardPhotoEdge is the longest side, in pixels, of a profile photo
// requested by an ID card. The photo box is about 24mm, so 320px is
// enough for a sharp print and much smaller than a camera original.
const cardPhotoEdge = 320

// maxPhotoPixels refuses to decode anything larger than this.
// 40 megapixels is enough to reject a decode that would allocate
// hundreds of megabytes. The original file is served instead.
const maxPhotoPixels = 40_000_000

func init() {
	// WebP's magic is not a single prefix (RIFF….WEBP), so image.Decode
	// will not find it. DecodeConfig/Decode are called explicitly.
	_ = webp.Decode
}

// fitPhoto shrinks a photo so its longest side is at most maxEdge.
// The resized body is a JPEG. Any decode error, encode error, or
// image over maxPhotoPixels returns the original bytes and their
// sniffed content type. The request must still succeed.
func fitPhoto(src []byte, maxEdge int) (body []byte, contentType string) {
	contentType = sniffImageType(src)
	if maxEdge < 32 || len(src) == 0 {
		return src, contentType
	}
	img, cfg, err := decodePhoto(src)
	if err != nil || img == nil {
		return src, contentType
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 {
		b := img.Bounds()
		w, h = b.Dx(), b.Dy()
	}
	if w <= maxEdge && h <= maxEdge {
		return src, contentType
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
		sy := y * h / dstH
		if sy >= h {
			sy = h - 1
		}
		for x := 0; x < dstW; x++ {
			sx := x * w / dstW
			if sx >= w {
				sx = w - 1
			}
			dst.Set(x, y, img.At(img.Bounds().Min.X+sx, img.Bounds().Min.Y+sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 72}); err != nil || buf.Len() == 0 {
		return src, contentType
	}
	// A resize that does not decode as JPEG is unusable in an <img>.
	// Serve the original instead of a file the browser will reject.
	if _, err := jpeg.Decode(bytes.NewReader(buf.Bytes())); err != nil {
		return src, contentType
	}
	return buf.Bytes(), "image/jpeg"
}

func decodePhoto(src []byte) (image.Image, image.Config, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if err == nil && format != "" {
		if tooManyPixels(cfg.Width, cfg.Height) {
			return nil, cfg, errTooBig
		}
		img, _, err := image.Decode(bytes.NewReader(src))
		return img, cfg, err
	}
	wcfg, werr := webp.DecodeConfig(bytes.NewReader(src))
	if werr != nil {
		if err != nil {
			return nil, image.Config{}, err
		}
		return nil, image.Config{}, werr
	}
	if tooManyPixels(wcfg.Width, wcfg.Height) {
		return nil, wcfg, errTooBig
	}
	img, err := webp.Decode(bytes.NewReader(src))
	return img, wcfg, err
}

func tooManyPixels(w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	return uint64(w)*uint64(h) > maxPhotoPixels
}

var errTooBig = errString("image exceeds pixel cap")

type errString string

func (e errString) Error() string { return string(e) }

func sniffImageType(src []byte) string {
	if len(src) >= 12 && string(src[0:4]) == "RIFF" && string(src[8:12]) == "WEBP" {
		return "image/webp"
	}
	ct := http.DetectContentType(src)
	if len(ct) >= 6 && ct[:6] == "image/" {
		return ct
	}
	return "application/octet-stream"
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
