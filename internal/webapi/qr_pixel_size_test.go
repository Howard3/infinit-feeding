package webapi

import "testing"

func TestQRPixelSize(t *testing.T) {
	if qrPixelSize("") != 256 {
		t.Fatal("default size must stay 256px so existing QR images do not change")
	}
	if qrPixelSize("640") != 640 {
		t.Fatal("print size")
	}
	if qrPixelSize("10") != 256 || qrPixelSize("5000") != 256 || qrPixelSize("nope") != 256 {
		t.Fatal("out of range sizes fall back")
	}
}
