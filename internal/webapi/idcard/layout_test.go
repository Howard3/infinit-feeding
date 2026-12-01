package idcard

import (
	"bytes"
	"encoding/base64"
	"image"
	"net/url"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	qrdecoder "github.com/makiuchi-d/gozxing/qrcode"
	qrcode "github.com/skip2/go-qrcode"
)

func TestSheetLayoutFitsPageWithSafeMargins(t *testing.T) {
	cases := []struct {
		paper        Paper
		cols, rows   int
		pageW, pageH float64
	}{
		{PaperA4, 3, 3, 210, 297},
		{PaperLetter, 3, 2, 215.9, 279.4},
	}
	for _, tc := range cases {
		l := SheetLayout(tc.paper)
		if l.Columns != tc.cols || l.Rows != tc.rows {
			t.Fatalf("%s grid = %dx%d, want %dx%d", tc.paper, l.Columns, l.Rows, tc.cols, tc.rows)
		}
		if l.CardsPerPage != tc.cols*tc.rows {
			t.Fatalf("%s cards per page = %d", tc.paper, l.CardsPerPage)
		}
		if l.PageWidthMM != tc.pageW || l.PageHeightMM != tc.pageH {
			t.Fatalf("%s page = %.1f×%.1f", tc.paper, l.PageWidthMM, l.PageHeightMM)
		}
		usedW := float64(l.Columns)*CardWidthMM + float64(l.Columns-1)*l.GapMM
		usedH := float64(l.Rows)*CardHeightMM + float64(l.Rows-1)*l.GapMM
		if got := usedW + 2*l.MarginXMM; mathAbs(got-l.PageWidthMM) > 0.05 {
			t.Fatalf("%s width %.3f != page %.3f", tc.paper, got, l.PageWidthMM)
		}
		if got := usedH + 2*l.MarginYMM; mathAbs(got-l.PageHeightMM) > 0.05 {
			t.Fatalf("%s height %.3f != page %.3f", tc.paper, got, l.PageHeightMM)
		}
		if l.MarginXMM < 10 || l.MarginYMM < 10 {
			t.Fatalf("%s margins %.2f×%.2f are tighter than 10mm", tc.paper, l.MarginXMM, l.MarginYMM)
		}
		if l.GapMM < 5 {
			t.Fatalf("%s gap %.2f is too tight to crop", tc.paper, l.GapMM)
		}
		style := l.PageStyle()
		if !strings.Contains(style, "54.00mm") || !strings.Contains(style, "85.00mm") {
			t.Fatalf("%s page style missing card size: %s", tc.paper, style)
		}
	}
}

func TestNormalizePaperAndFormat(t *testing.T) {
	if NormalizePaper("") != PaperA4 || NormalizePaper("A4") != PaperA4 {
		t.Fatal("A4 should be the default paper")
	}
	if NormalizePaper("Letter") != PaperLetter || NormalizePaper("us-letter") != PaperLetter {
		t.Fatal("letter aliases")
	}
	if NormalizeFormat("") != FormatQR || NormalizeFormat("nope") != FormatQR {
		t.Fatal("unknown format must stay on the existing QR sheet")
	}
	if NormalizeFormat("Cards") != FormatCards {
		t.Fatal("cards format")
	}
}

func TestDisplayNameAndFont(t *testing.T) {
	name := DisplayName("  Juan ", "dela   cruz")
	if name != "JUAN DELA CRUZ" {
		t.Fatalf("name = %q", name)
	}
	if got := DisplayName("niña", "peña"); got != "NIÑA PEÑA" {
		t.Fatalf("unicode name = %q", got)
	}
	short := NameFontMM(name)
	longName := "MARIA CRISTINA MAGDALENA SANTOS DELA CRUZ Y FERNANDEZ"
	long := NameFontMM(longName)
	if short <= long {
		t.Fatalf("long name font %.2f should be smaller than short %.2f", long, short)
	}
	if short > nameMaxMM || long < nameMinMM {
		t.Fatalf("fonts out of range short=%.2f long=%.2f", short, long)
	}
	if wrapLines(longName, long) > 3 {
		t.Fatalf("long name still overflows at %.2fmm (%d lines)", long, wrapLines(longName, long))
	}
	if NameFontMM("") != nameMaxMM {
		t.Fatal("empty name uses the display size")
	}
	if LRNFontMM("123456789012") != 2.6 {
		t.Fatal("12-digit LRN stays at the mockup size")
	}
	if LRNFontMM("") != 2.6 {
		t.Fatal("empty LRN keeps the label size")
	}
	if _, err := EncodeLookupQR("   ", 256); err == nil {
		t.Fatal("blank lookup code must not encode")
	}
	if LRNFontMM(strings.Repeat("9", 40)) < 2.0 {
		t.Fatal("long LRN still has a floor")
	}
}

func TestQRPayloadIsTheLookupCode(t *testing.T) {
	const code = "K7mnpQR3st"
	if QRPayload(code) != code {
		t.Fatal("payload must be the lookup code with no prefix or URL")
	}
	param := QRDataParam(code)
	png, err := EncodeLookupQR(code, PrintQRPixels)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	result, err := qrdecoder.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.GetText() != code {
		t.Fatalf("decoded %q, want lookup code %q", result.GetText(), code)
	}

	// The admin endpoint decodes this param and encodes that string.
	// Round-trip the param the same way so the card cannot drift.
	decodedBytes, err := base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(param)
	if err != nil {
		t.Fatal(err)
	}
	if string(decodedBytes) != code {
		t.Fatalf("data param decoded to %q", decodedBytes)
	}

	module, err := SymbolModuleMM(code)
	if err != nil {
		t.Fatal(err)
	}
	if module < 0.5 {
		t.Fatalf("module %.3fmm is below a reliable phone-scan size", module)
	}

	q, err := qrcode.New(code, qrcode.Highest)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Bitmap()) > 45 {
		t.Fatalf("symbol is version-heavy (%d modules) for a lookup code", len(q.Bitmap()))
	}
}

func TestSiblingPathKeepsSelection(t *testing.T) {
	q := url.Values{}
	q.Set("school_id", "12")
	q.Add("student_ids[]", "4")
	q.Add("student_ids[]", "9")
	q.Set("page", "3")
	q.Set("limit", "30")

	cards := SiblingPath(q, FormatCards, PaperLetter)
	parsed, err := url.Parse(cards)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/admin/reports/student-qr-bulk" {
		t.Fatal(parsed.Path)
	}
	got := parsed.Query()
	if got.Get("format") != "cards" || got.Get("paper") != "letter" || got.Get("school_id") != "12" {
		t.Fatalf("cards query = %v", got)
	}
	if ids := got["student_ids[]"]; len(ids) != 2 || ids[0] != "4" || ids[1] != "9" {
		t.Fatalf("student ids = %v", ids)
	}
	if got.Get("page") != "" || got.Get("limit") != "" {
		t.Fatal("card link should not carry the QR grid page")
	}

	back := SiblingPath(got, FormatQR, PaperA4)
	backQ, _ := url.Parse(back)
	if backQ.Query().Get("format") != "" || backQ.Query().Get("school_id") != "12" {
		t.Fatalf("qr link = %s", back)
	}
}

func TestChunk(t *testing.T) {
	items := []int{1, 2, 3, 4, 5, 6, 7}
	pages := Chunk(items, 3)
	if len(pages) != 3 || len(pages[2]) != 1 || pages[0][0] != 1 {
		t.Fatalf("pages = %#v", pages)
	}
	if Chunk([]int{}, 9) != nil {
		t.Fatal("empty")
	}
}

func mathAbs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
