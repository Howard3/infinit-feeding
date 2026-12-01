package idcard

import "testing"

func TestWindowForBoundaries(t *testing.T) {
	empty := WindowFor(1, 30, 0)
	if empty.From != 0 || empty.To != 0 || empty.Pages != 0 || empty.Total != 0 {
		t.Fatalf("empty window = %+v", empty)
	}

	// Exact multiple: 90 students, 30 per page, last page is full.
	lastFull := WindowFor(3, 30, 90)
	if lastFull.Pages != 3 || lastFull.From != 61 || lastFull.To != 90 || lastFull.Clamped {
		t.Fatalf("exact last page = %+v", lastFull)
	}

	// Last partial page.
	partial := WindowFor(4, 30, 95)
	if partial.Pages != 4 || partial.From != 91 || partial.To != 95 {
		t.Fatalf("partial page = %+v", partial)
	}

	// Page past the end clamps to the last partial page.
	out := WindowFor(99, 30, 95)
	if !out.Clamped || out.Page != 4 || out.From != 91 || out.To != 95 {
		t.Fatalf("out-of-range page = %+v", out)
	}

	first := WindowFor(0, 0, 10)
	if first.Page != 1 || first.PerPage != 30 || first.From != 1 || first.To != 10 || first.Pages != 1 {
		t.Fatalf("defaults = %+v", first)
	}
}

func TestResolveBatchSheetsAndStudents(t *testing.T) {
	// 95 students, A4 cards: 9 per sheet → 11 sheets. Default is sheets 1–10.
	a4 := ResolveBatch(95, StudentsPerSheet(FormatCards, PaperA4), "", 0, 0, false)
	if a4.PerSheet != 9 || a4.TotalSheets != 11 {
		t.Fatalf("A4 sheets = %+v", a4)
	}
	if a4.Unit != "sheets" || a4.From != 1 || a4.To != 10 {
		t.Fatalf("default sheet batch = %+v", a4)
	}
	if a4.StudentFrom != 1 || a4.StudentTo != 90 || a4.Count != 90 {
		t.Fatalf("default A4 student span = %+v", a4)
	}

	// Exact multiple on Letter: 12 students, 6 per sheet → 2 sheets. Asking for sheet 2 is the last full sheet.
	letter := ResolveBatch(12, StudentsPerSheet(FormatCards, PaperLetter), "sheets", 2, 2, false)
	if letter.PerSheet != 6 || letter.TotalSheets != 2 || letter.StudentFrom != 7 || letter.StudentTo != 12 || letter.Count != 6 {
		t.Fatalf("letter sheet 2 = %+v", letter)
	}

	// QR grid is 30 per sheet. Students 1–90 is three full sheets.
	qr := ResolveBatch(100, StudentsPerSheet(FormatQR, PaperA4), "students", 1, 90, false)
	if qr.PerSheet != 30 || qr.TotalSheets != 4 || qr.StudentFrom != 1 || qr.StudentTo != 90 || qr.Count != 90 {
		t.Fatalf("qr student batch = %+v", qr)
	}

	// Last partial sheet of a 95-student QR set is sheet 4 (students 91–95).
	tail := ResolveBatch(95, 30, "sheets", 4, 4, false)
	if tail.StudentFrom != 91 || tail.StudentTo != 95 || tail.Count != 5 || tail.TotalSheets != 4 {
		t.Fatalf("partial qr sheet = %+v", tail)
	}

	// Out-of-range sheet clamps to the last sheet.
	far := ResolveBatch(95, 9, "sheets", 40, 50, false)
	if !far.Clamped || far.From != 11 || far.To != 11 || far.TotalSheets != 11 {
		t.Fatalf("out-of-range sheets = %+v", far)
	}

	all := ResolveBatch(95, 9, "sheets", 1, 1, true)
	if all.Unit != "all" || all.StudentFrom != 1 || all.StudentTo != 95 || all.Count != 95 {
		t.Fatalf("print all = %+v", all)
	}

	none := ResolveBatch(0, 9, "sheets", 1, 10, false)
	if none.TotalSheets != 0 || none.Count != 0 || none.StudentFrom != 0 {
		t.Fatalf("empty batch = %+v", none)
	}
}
