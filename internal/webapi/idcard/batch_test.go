package idcard

import "testing"

func TestWindowForBoundaries(t *testing.T) {
	empty := WindowFor(1, 30, 0)
	if empty.From != 0 || empty.To != 0 || empty.Pages != 0 || empty.Total != 0 {
		t.Fatalf("empty window = %+v", empty)
	}

	lastFull := WindowFor(3, 30, 90)
	if lastFull.Pages != 3 || lastFull.From != 61 || lastFull.To != 90 || lastFull.Clamped {
		t.Fatalf("exact last page = %+v", lastFull)
	}

	partial := WindowFor(4, 30, 95)
	if partial.Pages != 4 || partial.From != 91 || partial.To != 95 {
		t.Fatalf("partial page = %+v", partial)
	}

	out := WindowFor(99, 30, 95)
	if !out.Clamped || out.Page != 4 || out.From != 91 || out.To != 95 {
		t.Fatalf("out-of-range page = %+v", out)
	}

	first := WindowFor(0, 0, 10)
	if first.Page != 1 || first.PerPage != 30 || first.From != 1 || first.To != 10 || first.Pages != 1 {
		t.Fatalf("defaults = %+v", first)
	}
}

func TestBatchChoicesByFormat(t *testing.T) {
	// QR: 30 per sheet, radios of 3. 90 students is one exact batch.
	qrExact := ResolveSelection(90, FormatQR, PaperA4, 0, 0, 0, false, false)
	if qrExact.PerSheet != 30 || qrExact.BatchSheets != QRSheetBatch || qrExact.TotalSheets != 3 {
		t.Fatalf("qr exact size = %+v", qrExact)
	}
	if len(qrExact.Choices) != 1 || qrExact.Index != 1 || qrExact.SheetFrom != 1 || qrExact.SheetTo != 3 {
		t.Fatalf("qr exact choice = %+v", qrExact)
	}
	if qrExact.StudentFrom != 1 || qrExact.StudentTo != 90 || qrExact.Count != 90 {
		t.Fatalf("qr exact students = %+v", qrExact)
	}

	// 100 students is 4 sheets: a full batch, then a partial last batch.
	qrPartial := ResolveSelection(100, FormatQR, PaperA4, 0, 0, 0, false, false)
	if qrPartial.TotalSheets != 4 || len(qrPartial.Choices) != 2 {
		t.Fatalf("qr partial choices = %+v", qrPartial.Choices)
	}
	last := qrPartial.Choices[1]
	if last.SheetFrom != 4 || last.SheetTo != 4 || last.StudentFrom != 91 || last.StudentTo != 100 {
		t.Fatalf("qr partial last = %+v", last)
	}
	picked := ResolveSelection(100, FormatQR, PaperA4, 2, 0, 0, false, false)
	if picked.Index != 2 || picked.Count != 10 || picked.Custom {
		t.Fatalf("qr pick last = %+v", picked)
	}

	// A4 cards: 9 per sheet, radios of 5. 45 students is one exact batch.
	a4Exact := ResolveSelection(45, FormatCards, PaperA4, 0, 0, 0, false, false)
	if a4Exact.PerSheet != 9 || a4Exact.BatchSheets != CardSheetBatch || a4Exact.TotalSheets != 5 || len(a4Exact.Choices) != 1 {
		t.Fatalf("a4 exact = %+v choices=%v", a4Exact, a4Exact.Choices)
	}
	if a4Exact.StudentTo != 45 {
		t.Fatalf("a4 exact students = %+v", a4Exact)
	}

	// 250 students → 28 sheets → batches of 5, last one partial (sheets 26–28).
	a4 := ResolveSelection(250, FormatCards, PaperA4, 0, 0, 0, false, false)
	if a4.TotalSheets != 28 || len(a4.Choices) != 6 {
		t.Fatalf("a4 250 = %d sheets, %d choices", a4.TotalSheets, len(a4.Choices))
	}
	if a4.Choices[0].Label() != "Batch 1 · sheets 1–5 / Students 1–45" {
		t.Fatalf("a4 label = %q", a4.Choices[0].Label())
	}
	tail := a4.Choices[5]
	if tail.SheetFrom != 26 || tail.SheetTo != 28 || tail.StudentFrom != 226 || tail.StudentTo != 250 {
		t.Fatalf("a4 last batch = %+v", tail)
	}

	// Letter: 6 per sheet. 12 students is under one batch of 5 sheets.
	letter := ResolveSelection(12, FormatCards, PaperLetter, 0, 0, 0, false, false)
	if letter.PerSheet != 6 || letter.TotalSheets != 2 || len(letter.Choices) != 1 {
		t.Fatalf("letter under-batch = %+v", letter)
	}
	if letter.SheetTo != 2 || letter.StudentFrom != 1 || letter.StudentTo != 12 || letter.Count != 12 {
		t.Fatalf("letter span = %+v", letter)
	}

	// Letter exact multiple of the batch size: 30 students = 5 sheets = 1 batch.
	letterExact := ResolveSelection(30, FormatCards, PaperLetter, 0, 0, 0, false, false)
	if letterExact.TotalSheets != 5 || len(letterExact.Choices) != 1 || letterExact.StudentTo != 30 {
		t.Fatalf("letter exact = %+v", letterExact)
	}

	none := ResolveSelection(0, FormatCards, PaperA4, 0, 0, 0, false, false)
	if none.TotalSheets != 0 || none.Count != 0 || len(none.Choices) != 0 || none.StudentFrom != 0 {
		t.Fatalf("empty = %+v", none)
	}
	if none.Legend() != "Batch (5 sheets each)" || SheetBatchSize(FormatQR) != 3 {
		t.Fatalf("legend/size = %q qr=%d", none.Legend(), SheetBatchSize(FormatQR))
	}
}

func TestResetNoticeReason(t *testing.T) {
	cards := ResolveSelection(54, FormatCards, PaperA4, 0, 0, 0, false, false)
	if got := cards.ResetNotice("paper"); got != "Batch reset to sheets 1–5 because the paper changed." {
		t.Fatalf("paper = %q", got)
	}
	if got := cards.ResetNotice("list"); got != "Batch reset to sheets 1–5 because the list changed." {
		t.Fatalf("list = %q", got)
	}
	if got := cards.ResetNotice("cards"); got != "Batch reset to sheets 1–5 because you switched to ID cards." {
		t.Fatalf("cards = %q", got)
	}
	qr := ResolveSelection(100, FormatQR, PaperA4, 0, 0, 0, false, false)
	if got := qr.ResetNotice("qr"); got != "Batch reset to sheets 1–3 because you switched to QR codes." {
		t.Fatalf("qr = %q", got)
	}
}

func TestCustomSheetRangeClamps(t *testing.T) {
	// 5 sheets exist; asking for 1–9 clamps and says so.
	got := ResolveSelection(40, FormatCards, PaperA4, 0, 1, 9, false, true)
	if !got.Custom || !got.Clamped || got.SheetFrom != 1 || got.SheetTo != 5 {
		t.Fatalf("clamp = %+v", got)
	}
	if got.StudentFrom != 1 || got.StudentTo != 40 || got.Count != 40 {
		t.Fatalf("clamp students = %+v", got)
	}
	if got.ClampNotice() != "There are only 5 sheets; showing sheets 1–5." {
		t.Fatalf("notice = %q", got.ClampNotice())
	}

	// A range that already fits is not custom-clamped.
	fit := ResolveSelection(40, FormatCards, PaperA4, 0, 2, 3, false, true)
	if fit.Clamped || fit.SheetFrom != 2 || fit.SheetTo != 3 || !fit.Custom {
		t.Fatalf("fit = %+v", fit)
	}
	from, to := RangeStudents(2, 3, fit.PerSheet, 40)
	if from != 10 || to != 27 {
		t.Fatalf("live range = %d–%d", from, to)
	}

	all := ResolveSelection(40, FormatCards, PaperA4, 0, 1, 1, true, false)
	if !all.All || all.SheetFrom != 1 || all.SheetTo != 5 || all.Count != 40 {
		t.Fatalf("all = %+v", all)
	}
}
