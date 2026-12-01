// Package idcard lays out CR80 portrait student ID cards for print.
//
// Cards are 54mm wide by 85mm tall (the 8.5cm × 5.4cm portrait size from
// the feeding-program mockup). Sheet geometry is in millimetres so a
// browser print at 100% scale, or a PDF with a matching @page size, comes
// out at true physical size.
package idcard

import (
	"encoding/base64"
	"fmt"
	"math"
	"net/url"
	"strings"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	// CardWidthMM and CardHeightMM are the CR80 portrait face.
	CardWidthMM  = 54.0
	CardHeightMM = 85.0

	// PrintQRBoxMM is the printed QR image, quiet zone included.
	// A 10-character lookup code at error-correction level H is a
	// version 2–3 symbol. At 26mm the modules stay above 0.5mm, which
	// phone cameras scan reliably.
	PrintQRBoxMM = 26.0

	// ScreenQRPixels is the PNG size the existing admin QR endpoint
	// returns when no size is requested.
	ScreenQRPixels = 256
	// PrintQRPixels is requested by the card <img> so the symbol stays
	// sharp at print resolution (~500 dpi across 26mm).
	PrintQRPixels = 640

	nameContentMM   = 36.0
	nameMaxMM       = 3.4
	nameMinMM       = 2.0
	nameWidthFactor = 0.70

	// Gap between cards. Wide enough for crop ticks that do not collide.
	sheetGapMM = 6.0
)

// Format selects the printable sheet. Empty and unknown values stay on
// the original QR grid so existing links keep working.
type Format string

const (
	FormatQR    Format = "qr"
	FormatCards Format = "cards"
)

// Paper is the sheet the cards are tiled onto.
type Paper string

const (
	PaperA4     Paper = "a4"
	PaperLetter Paper = "letter"
)

// Layout is one printed sheet of cards.
type Layout struct {
	Paper        Paper
	PageWidthMM  float64
	PageHeightMM float64
	Columns      int
	Rows         int
	CardsPerPage int
	GapMM        float64
	MarginXMM    float64
	MarginYMM    float64
}

// NormalizeFormat returns FormatCards only for the explicit card format.
func NormalizeFormat(raw string) Format {
	if strings.EqualFold(strings.TrimSpace(raw), string(FormatCards)) {
		return FormatCards
	}
	return FormatQR
}

// NormalizePaper defaults to A4, which is the paper used in the Philippines.
func NormalizePaper(raw string) Paper {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "letter", "us-letter", "usletter":
		return PaperLetter
	default:
		return PaperA4
	}
}

// SheetLayout tiles 54×85mm cards onto the page with even margins.
//
// A4 fits 3×3. US Letter is too short for a third 85mm row once crop
// gaps and a printer-safe margin are reserved, so Letter is 3×2.
func SheetLayout(paper Paper) Layout {
	paper = NormalizePaper(string(paper))
	pageW, pageH := 210.0, 297.0
	cols, rows := 3, 3
	if paper == PaperLetter {
		pageW, pageH = 215.9, 279.4
		cols, rows = 3, 2
	}
	usedW := float64(cols)*CardWidthMM + float64(cols-1)*sheetGapMM
	usedH := float64(rows)*CardHeightMM + float64(rows-1)*sheetGapMM
	return Layout{
		Paper:        paper,
		PageWidthMM:  pageW,
		PageHeightMM: pageH,
		Columns:      cols,
		Rows:         rows,
		CardsPerPage: cols * rows,
		GapMM:        sheetGapMM,
		MarginXMM:    (pageW - usedW) / 2,
		MarginYMM:    (pageH - usedH) / 2,
	}
}

// PageSizeCSS is the @page size name for this layout.
func (l Layout) PageSizeCSS() string {
	if l.Paper == PaperLetter {
		return "letter"
	}
	return "A4"
}

// PageStyle is the inline style for one physical sheet. Tests assert this
// string so the printed CSS cannot drift from the millimetre math.
func (l Layout) PageStyle() string {
	return fmt.Sprintf(
		"width:%.2fmm;height:%.2fmm;padding:%.2fmm %.2fmm;grid-template-columns:repeat(%d, %.2fmm);grid-template-rows:repeat(%d, %.2fmm);column-gap:%.2fmm;row-gap:%.2fmm;",
		l.PageWidthMM, l.PageHeightMM, l.MarginYMM, l.MarginXMM,
		l.Columns, CardWidthMM, l.Rows, CardHeightMM, l.GapMM, l.GapMM,
	)
}

// Chunk splits items into sheets of size n.
func Chunk[T any](items []T, size int) [][]T {
	if size < 1 {
		size = 1
	}
	if len(items) == 0 {
		return nil
	}
	pages := make([][]T, 0, (len(items)+size-1)/size)
	for i := 0; i < len(items); i += size {
		j := i + size
		if j > len(items) {
			j = len(items)
		}
		pages = append(pages, items[i:j])
	}
	return pages
}

// DisplayName is the card face name: first name, then last name, in capitals.
// "Juan" + "Dela Cruz" becomes "JUAN DELA CRUZ", matching the mockup.
func DisplayName(first, last string) string {
	name := strings.Join(strings.Fields(first+" "+last), " ")
	return strings.ToUpper(name)
}

// NameFontMM shrinks the name so it wraps onto at most two lines inside
// the card. The template still clamps a third line for names that cannot
// fit even at the minimum size.
func NameFontMM(name string) float64 {
	name = strings.TrimSpace(name)
	if name == "" {
		return nameMaxMM
	}
	if wrapLines(name, nameMaxMM) <= 1 {
		return nameMaxMM
	}
	size := 3.1
	for size > nameMinMM && wrapLines(name, size) > 2 {
		size -= 0.1
	}
	if size < nameMinMM {
		return nameMinMM
	}
	return math.Round(size*10) / 10
}

func wrapLines(name string, fontMM float64) int {
	words := strings.Fields(name)
	if len(words) == 0 {
		return 1
	}
	charW := fontMM * nameWidthFactor
	lines := 1
	used := 0.0
	for _, word := range words {
		ww := float64(utf8.RuneCountInString(word)) * charW
		if ww > nameContentMM {
			// A single word wider than the card takes extra lines.
			extra := int(math.Ceil(ww/nameContentMM)) - 1
			if used > 0 {
				lines++
			}
			lines += extra
			used = math.Mod(ww, nameContentMM)
			if used == 0 {
				used = nameContentMM
			}
			continue
		}
		if used == 0 {
			used = ww
			continue
		}
		if used+charW+ww > nameContentMM {
			lines++
			used = ww
			continue
		}
		used += charW + ww
	}
	return lines
}

// LRNFontMM keeps "LRN" plus the number on one line.
func LRNFontMM(lrn string) float64 {
	n := utf8.RuneCountInString(strings.TrimSpace(lrn))
	if n <= 14 {
		return 2.6
	}
	size := 36.0 / (float64(n+4) * nameWidthFactor)
	if size < nameMinMM {
		return nameMinMM
	}
	if size > 2.6 {
		return 2.6
	}
	return size
}

// QRPayload is the string encoded in the symbol.
// It is the student lookup code unchanged: the same bytes stored in
// student_code_lookup and the same string the existing QR sheet and the
// admin QR image encode. Scanners look that code up directly.
func QRPayload(code string) string {
	return code
}

// QRDataParam is the query value for /admin/student/QRCode, matching the
// base64 used on the student admin page.
func QRDataParam(code string) string {
	return base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte(QRPayload(code)))
}

// EncodeLookupQR renders the lookup code as a PNG at the same error
// correction the admin QR endpoint has always used (level H).
func EncodeLookupQR(code string, px int) ([]byte, error) {
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("lookup code is empty")
	}
	if px < 64 || px > 1024 {
		px = ScreenQRPixels
	}
	return qrcode.Encode(QRPayload(code), qrcode.Highest, px)
}

// SymbolModuleMM estimates the printed module size for code inside a
// PrintQRBoxMM image, including the four-module quiet zone on each side.
func SymbolModuleMM(code string) (float64, error) {
	q, err := qrcode.New(QRPayload(code), qrcode.Highest)
	if err != nil {
		return 0, err
	}
	modules := len(q.Bitmap())
	if modules == 0 {
		return 0, fmt.Errorf("empty qr bitmap")
	}
	return PrintQRBoxMM / float64(modules+8), nil
}

// SiblingPath builds the QR-sheet or ID-card URL, keeping the school, the
// search query, and any explicitly selected students. Page and limit are
// dropped so a card job starts at the first sheet.
func SiblingPath(q url.Values, format Format, paper Paper) string {
	next := url.Values{}
	for _, key := range []string{"school_id", "q", "student_ids[]", "student_ids"} {
		for _, v := range q[key] {
			if v == "" {
				continue
			}
			next.Add(key, v)
		}
	}
	if format == FormatCards {
		next.Set("format", string(FormatCards))
		next.Set("paper", string(NormalizePaper(string(paper))))
	}
	enc := next.Encode()
	if enc == "" {
		return "/admin/reports/student-qr-bulk"
	}
	return "/admin/reports/student-qr-bulk?" + enc
}
