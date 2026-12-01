package reportstempl

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"

	"geevly/internal/student"
	"geevly/internal/webapi/idcard"
)

func TestRosterPageRendersShowingAndBatch(t *testing.T) {
	roster := []*student.ProjectedStudent{
		{ID: 1, FirstName: "Ana", LastName: "Cruz", StudentID: "111"},
		{ID: 2, FirstName: "Bea", LastName: "Cruz", StudentID: "222"},
	}
	var buf strings.Builder
	err := StudentIDCards(IDCardView{
		Students: []*student.ProjectedStudent{
			{ID: 1, FirstName: "Ana", LastName: "Cruz", StudentID: "111", QRCode: "abcdefghij"},
		},
		SchoolName: "School 3",
		Layout:     idcard.SheetLayout(idcard.PaperA4),
		List: PrintList{
			Show:       true,
			SchoolName: "School 3",
			Query:      "cruz",
			Roster:     roster,
			Window:     idcard.WindowFor(1, 2, 5),
			Batch:      idcard.ResolveSelection(5, idcard.FormatCards, idcard.PaperA4, 0, 0, 0, false, false),
			Paper:      idcard.PaperA4,
			Format:     idcard.FormatCards,
			Filters:    map[string][]string{"school_id": {"3"}, "q": {"cruz"}, "format": {"cards"}, "paper": {"a4"}, "batch_index": {"1"}},
			QRHref:     "/admin/reports/student-qr-bulk?school_id=3&q=cruz&batch_reset=1",
			A4Href:     "/admin/reports/student-qr-bulk?format=cards&paper=a4&school_id=3&q=cruz&batch_reset=1",
			LetterHref: "/admin/reports/student-qr-bulk?format=cards&paper=letter&school_id=3&q=cruz&batch_reset=1",
		},
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	for _, want := range []string{
		"Print student ID cards",
		"School 3 · 5 active students",
		"Showing 1–2 of 5",
		"Step 1: Choose a batch",
		"Step 2 (optional): Check the student list",
		"Batch (5 sheets each)",
		"school_id=3",
		"q=cruz",
		"No.",
		"In batch",
		"Print batch 1",
		"Preview all 5",
		"slow on mobile data",
		`id="roster"`,
		`id="batch-choice-1"`,
		`id="format-qr"`,
		`id="format-a4"`,
		`id="format-letter"`,
		`id="roster-search-btn"`,
		`name="prev_q"`,
		`hx-disabled-elt="find button"`,
		`id="print-status-live"`,
		`hx-target="#roster"`,
		`loading="lazy"`,
	} {
		got := strings.Contains(body, want)
		if want == `loading="lazy"` {
			if got {
				t.Fatal("preview images must not be lazy")
			}
			continue
		}
		if !got {
			t.Errorf("markup missing %q", want)
		}
	}
	if strings.Contains(body, `id="print-status" role="status"`) {
		t.Fatal("the visible image counter is a live region")
	}
}

func TestWritePagedPreview(t *testing.T) {
	dir := os.Getenv("CARD_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set CARD_SAMPLE_DIR to write rendered samples")
	}
	names := []struct{ first, last string }{
		{"Ana", "Cruz"}, {"Bea", "Cruz"}, {"Juan", "Dela Cruz"}, {"Liza", "Garcia"},
		{"Pedro", "Mendoza"}, {"Rosa", "Navarro"}, {"Sofia", "Ocampo"}, {"Tomas", "Perez"},
		{"Uma", "Quinto"}, {"Vera", "Ramos"}, {"Wella", "Santos"}, {"Xeno", "Torres"},
		{"Yana", "Uy"}, {"Zeke", "Villanueva"}, {"Nico", "Wong"},
	}
	roster := make([]*student.ProjectedStudent, len(names))
	for i, n := range names {
		photo := ""
		if i == 4 {
			photo = "no-such-photo"
		}
		roster[i] = &student.ProjectedStudent{
			ID: uint(i + 1), FirstName: n.first, LastName: n.last,
			StudentID: fmt.Sprintf("100%d", i+1), QRCode: "abcdefghij",
			ProfilePhotoID: photo,
		}
	}
	filters := map[string][]string{
		"school_id": {"3"}, "q": {"cruz"}, "limit": {"15"}, "batch_index": {"1"},
	}
	cardBatch := idcard.ResolveSelection(54, idcard.FormatCards, idcard.PaperA4, 0, 0, 0, false, false)
	cardList := PrintList{
		Show: true, SchoolName: "School 3", Query: "cruz", Roster: roster,
		Window: idcard.WindowFor(1, 15, 54), Batch: cardBatch,
		Paper: idcard.PaperA4, Format: idcard.FormatCards, Filters: filters,
		QRHref:     "/admin/reports/student-qr-bulk?school_id=3&q=cruz&batch_reset=1",
		A4Href:     "/admin/reports/student-qr-bulk?format=cards&paper=a4&school_id=3&q=cruz&batch_reset=1",
		LetterHref: "/admin/reports/student-qr-bulk?format=cards&paper=letter&school_id=3&q=cruz&batch_reset=1",
	}
	writeSample(t, dir+"/cards.html", StudentIDCards(IDCardView{
		Students: roster[:9], SchoolName: "School 3", Layout: idcard.SheetLayout(idcard.PaperA4), List: cardList,
	}))
	custom := idcard.ResolveSelection(54, idcard.FormatCards, idcard.PaperA4, 0, 8, 12, false, true)
	cardList.Batch = custom
	cardList.Filters = map[string][]string{
		"school_id": {"3"}, "q": {"cruz"}, "limit": {"15"}, "custom": {"1"},
		"batch_from": {"1"}, "batch_to": {"5"},
	}
	writeSample(t, dir+"/cards-custom.html", StudentIDCards(IDCardView{
		Students: roster[:9], SchoolName: "School 3", Layout: idcard.SheetLayout(idcard.PaperA4), List: cardList,
	}))
	qrBatch := idcard.ResolveSelection(100, idcard.FormatQR, idcard.PaperA4, 0, 0, 0, false, false)
	qrFilters := map[string][]string{"school_id": {"3"}, "q": {"cruz"}, "limit": {"15"}, "batch_index": {"1"}}
	qrList := PrintList{
		Show: true, SchoolName: "School 3", Query: "cruz", Roster: roster,
		Window: idcard.WindowFor(1, 15, 100), Batch: qrBatch,
		Paper: idcard.PaperA4, Format: idcard.FormatQR, Filters: qrFilters,
		QRHref:     "/admin/reports/student-qr-bulk?school_id=3&q=cruz&batch_reset=1",
		A4Href:     "/admin/reports/student-qr-bulk?format=cards&paper=a4&school_id=3&q=cruz&batch_reset=1",
		LetterHref: "/admin/reports/student-qr-bulk?format=cards&paper=letter&school_id=3&q=cruz&batch_reset=1",
	}
	writeSample(t, dir+"/qr.html", StudentQRBulk(roster[:6], qrList))
}

func writeSample(t *testing.T, path string, component templComponent) {
	t.Helper()
	var buf strings.Builder
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	page := buf.String()
	png, err := idcard.EncodeLookupQR("abcdefghij", 180)
	if err != nil {
		t.Fatal(err)
	}
	qrURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	qrURL := "/admin/student/QRCode?data=" + idcard.QRDataParam("abcdefghij") + "&amp;size=" + fmt.Sprintf("%d", idcard.PrintQRPixels)
	page = strings.ReplaceAll(page, qrURL, qrURI)
	logo, err := os.ReadFile("../../../../../static/img/iogf-logo.png")
	if err != nil {
		t.Fatal(err)
	}
	page = strings.ReplaceAll(page, "/static/img/iogf-logo.png", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(logo))
	page = "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>Print</title><script src=\"/static/qrcode.min.js\"></script></head><body style=\"margin:0;background:#f3f4f6\">" + page + "</body></html>"
	if err := os.WriteFile(path, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
}

// templComponent is the Render method both pages share.
type templComponent interface {
	Render(context.Context, io.Writer) error
}

func TestLeadInCardsButtonLabel(t *testing.T) {
	var buf strings.Builder
	if err := StudentQRLeadIn(map[string]string{"3": "School 3"}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	if !strings.Contains(body, "Generate ID cards") || !strings.Contains(body, "Generate QR codes") {
		t.Fatal("submit button does not switch with the format")
	}
}

func TestCardNameNil(t *testing.T) {
	if cardName(nil) != "" {
		t.Fatal("nil student should not panic")
	}
}

func TestStudentIDCardsMarkup(t *testing.T) {
	const code = "K7mnpQR3st"
	students := []*student.ProjectedStudent{
		{ID: 1, FirstName: "Juan", LastName: "Dela Cruz", StudentID: "123456789012", QRCode: code},
		{
			ID:             2,
			FirstName:      "Maria Cristina Magdalena",
			LastName:       "Santos Dela Cruz",
			StudentID:      "109876543210",
			QRCode:         "bcdfghjklm",
			ProfilePhotoID: "photo-9",
		},
		{ID: 3, FirstName: "Ana", LastName: "Reyes", StudentID: "555", QRCode: ""},
	}
	html := renderCards(t, students, idcard.SheetLayout(idcard.PaperA4))

	for _, want := range []string{
		"54mm",
		"85mm",
		"width:210.00mm",
		"height:297.00mm",
		"@page { size: A4; margin: 0; }",
		"JUAN DELA CRUZ",
		"LRN",
		"123456789012",
		"FEEDING PROGRAM",
		"/static/img/iogf-logo.png",
		"id-photo-fallback",
		"No QR code yet",
		"/student/profile/photo/photo-9",
		"MARIA CRISTINA MAGDALENA SANTOS DELA CRUZ",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("markup missing %q", want)
		}
	}

	shortSize := nameSize(html, "JUAN DELA CRUZ")
	longSize := nameSize(html, "MARIA CRISTINA MAGDALENA SANTOS DELA CRUZ")
	if shortSize == "" || longSize == "" || shortSize == longSize {
		t.Fatalf("name sizes short=%q long=%q", shortSize, longSize)
	}

	param := idcard.QRDataParam(code)
	if !strings.Contains(html, "/admin/student/QRCode?data="+param) {
		t.Fatal("card QR does not use the admin lookup-code endpoint")
	}
	decoded, err := base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(param)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != code {
		t.Fatalf("qr encodes %q", decoded)
	}
	qrIdx := strings.Index(html, "/admin/student/QRCode?data=")
	if qrIdx < 0 {
		t.Fatal("missing QR image")
	}
	qrTag := html[qrIdx : qrIdx+120]
	if strings.Contains(qrTag, "http://") || strings.Contains(qrTag, "https://") {
		t.Fatalf("card QR must not be wrapped in a URL: %s", qrTag)
	}

	letter := renderCards(t, students, idcard.SheetLayout(idcard.PaperLetter))
	if !strings.Contains(letter, "@page { size: letter; margin: 0; }") || !strings.Contains(letter, "width:215.90mm") {
		t.Fatal("letter sheet is not sized for US Letter")
	}
	for _, want := range []string{
		`font-family: "Roboto"`,
		`--card-font: Roboto, "Helvetica Neue", Arial, sans-serif`,
		"--card-red: #cb2129",
		"--card-ink: #343433",
		"Roboto-Bold.woff2",
		"break-after: page",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("brand or print CSS missing %q", want)
		}
	}
}

func TestCardSheetsMatchPaper(t *testing.T) {
	students := make([]*student.ProjectedStudent, 10)
	for i := range students {
		students[i] = &student.ProjectedStudent{
			ID:        uint(i + 1),
			FirstName: "niña",
			LastName:  "peña",
			StudentID: "1",
			QRCode:    "abcdefghij",
		}
	}
	a4 := renderCards(t, students, idcard.SheetLayout(idcard.PaperA4))
	if got := strings.Count(a4, `class="id-page"`); got != 2 {
		t.Fatalf("A4 sheets = %d, want 2 (9+1)", got)
	}
	if got := strings.Count(a4, `class="id-slot"`); got != 10 {
		t.Fatalf("A4 cards = %d, want 10", got)
	}
	if !strings.Contains(a4, "NIÑA PEÑA") {
		t.Fatal("unicode name was not uppercased on the card")
	}

	letterStudents := students[:7]
	letterStudents[0].StudentID = ""
	letter := renderCards(t, letterStudents, idcard.SheetLayout(idcard.PaperLetter))
	if got := strings.Count(letter, `class="id-page"`); got != 2 {
		t.Fatalf("Letter sheets = %d, want 2 (6+1)", got)
	}
	if !strings.Contains(letter, "id-lrn-missing") {
		t.Fatal("empty LRN should keep the label and a placeholder")
	}
}

func renderCards(t *testing.T, students []*student.ProjectedStudent, layout idcard.Layout) string {
	t.Helper()
	var buf strings.Builder
	err := StudentIDCards(IDCardView{
		Students:   students,
		SchoolName: "Sample School",
		Layout:     layout,
		QRHref:     "/admin/reports/student-qr-bulk?school_id=1",
		A4Href:     "/admin/reports/student-qr-bulk?format=cards&paper=a4",
		LetterHref: "/admin/reports/student-qr-bulk?format=cards&paper=letter",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func nameSize(html, name string) string {
	idx := strings.Index(html, name)
	if idx < 0 {
		return ""
	}
	start := strings.LastIndex(html[:idx], "font-size:")
	if start < 0 {
		return ""
	}
	rest := html[start+len("font-size:"):]
	end := strings.Index(rest, "mm")
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func TestWriteCardSamples(t *testing.T) {
	dir := os.Getenv("CARD_SAMPLE_DIR")
	if dir == "" {
		t.Skip("set CARD_SAMPLE_DIR to write rendered samples")
	}
	photo, err := os.ReadFile("../../../../../static/img/jasmine.jpeg")
	if err != nil {
		t.Fatal(err)
	}
	photoURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(photo)
	logo, err := os.ReadFile("../../../../../static/img/iogf-logo.png")
	if err != nil {
		t.Fatal(err)
	}
	logoURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(logo)

	names := []struct{ first, last, lrn, code, photo string }{
		{"Juan", "Dela Cruz", "123456789012", "K7mnpQR3st", ""},
		{"Maria Cristina Magdalena", "Santos Dela Cruz", "109876543210", "bcdfghjklm", "photo-maria"},
		{"Ana", "Reyes", "445566778899", "npqrstvwxyz", ""},
		{"Jose", "Santos", "202400000001", "BCDFGHJKLM", ""},
		{"Liza", "Garcia", "202400000002", "2345678901", ""},
		{"Pedro", "Mendoza", "202400000003", "mnpqrstvwx", ""},
		{"Rosa", "Villanueva", "202400000004", "hjklmnpqrs", ""},
		{"Carlo", "Aquino", "202400000005", "vwxyz12345", ""},
		{"Fe", "Domingo", "202400000006", "", ""},
	}
	students := make([]*student.ProjectedStudent, len(names))
	for i, n := range names {
		students[i] = &student.ProjectedStudent{
			ID:             uint(i + 1),
			FirstName:      n.first,
			LastName:       n.last,
			StudentID:      n.lrn,
			QRCode:         n.code,
			ProfilePhotoID: n.photo,
		}
	}
	html := renderCards(t, students, idcard.SheetLayout(idcard.PaperA4))
	html = inlineQR(t, html)
	html = strings.ReplaceAll(html, "/student/profile/photo/photo-maria?w=320&amp;v=2", photoURI)
	html = strings.ReplaceAll(html, "/static/img/iogf-logo.png", logoURI)
	html = strings.ReplaceAll(html, "/static/fonts/roboto/", "fonts/")
	page := "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>ID cards</title></head><body style=\"margin:0;background:#e5e7eb\">" + html + "</body></html>"
	if err := os.WriteFile(dir+"/id-cards-a4.html", []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}

	one := renderCards(t, students[:1], idcard.SheetLayout(idcard.PaperA4))
	one = inlineQR(t, one)
	one = strings.ReplaceAll(one, "/static/img/iogf-logo.png", logoURI)
	one = strings.ReplaceAll(one, "/static/fonts/roboto/", "fonts/")
	// Keep a single card, not the full empty A4 sheet, for the close-up.
	start := strings.Index(one, `<div class="id-slot">`)
	end := strings.Index(one, `</section>`)
	if start < 0 || end < 0 {
		t.Fatal("single card markup")
	}
	card := one[start:end]
	styleStart := strings.Index(one, "<style>")
	styleEnd := strings.LastIndex(one, "</style>")
	if styleStart < 0 || styleEnd < 0 {
		t.Fatal("style")
	}
	style := one[styleStart : styleEnd+len("</style>")]
	singlePage := "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>ID card</title>" + style +
		"</head><body style=\"margin:16px;background:#f3f4f6\"><div class=\"id-print\">" + card + "</div></body></html>"
	if err := os.WriteFile(dir+"/id-card-single.html", []byte(singlePage), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir + "/fonts"); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir+"/fonts", os.DirFS("../../../../../static/fonts/roboto")); err != nil {
		t.Fatal(err)
	}
	fmt.Println("wrote samples to", dir)
}

func inlineQR(t *testing.T, html string) string {
	t.Helper()
	const marker = "/admin/student/QRCode?data="
	var b strings.Builder
	rest := html
	for {
		i := strings.Index(rest, marker)
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		rest = rest[i+len(marker):]
		end := strings.Index(rest, "\"")
		if end < 0 {
			t.Fatal("qr src")
		}
		query := rest[:end]
		param := query
		if amp := strings.Index(query, "&"); amp >= 0 {
			param = query[:amp]
		}
		raw, err := base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(param)
		if err != nil {
			t.Fatal(err)
		}
		png, err := idcard.EncodeLookupQR(string(raw), idcard.PrintQRPixels)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString("data:image/png;base64,")
		b.WriteString(base64.StdEncoding.EncodeToString(png))
		rest = rest[end:]
	}
	return b.String()
}

func TestQRHrefKeepsSelection(t *testing.T) {
	q, _ := url.ParseQuery("school_id=4&student_ids[]=8&format=cards&paper=a4&page=2")
	back := idcard.SiblingPath(q, idcard.FormatQR, idcard.PaperA4)
	if strings.Contains(back, "format=") || !strings.Contains(back, "school_id=4") {
		t.Fatal(back)
	}
}
