package idcard

import "strings"

// QRStudentsPerSheet is the existing 5×6 QR grid.
const QRStudentsPerSheet = 30

// DefaultSheetBatch is the print batch offered before someone asks for everything.
const DefaultSheetBatch = 10

// DefaultStudentBatch is the student-range batch offered by default (about 10 QR sheets).
const DefaultStudentBatch = 90

// StudentsPerSheet is how many students fit on one printed sheet.
func StudentsPerSheet(format Format, paper Paper) uint {
	if NormalizeFormat(string(format)) == FormatCards {
		return uint(SheetLayout(paper).CardsPerPage)
	}
	return QRStudentsPerSheet
}

// Window is one page of the on-screen roster.
type Window struct {
	Page    uint
	PerPage uint
	Total   uint
	From    uint // 1-based inclusive; 0 when there is nothing to show
	To      uint
	Pages   uint
	Clamped bool // page was past the last page and was pulled back
}

// WindowFor pages a roster. perPage 0 uses 30. An empty roster reports
// "showing 0 of 0". A page past the end is clamped to the last page.
func WindowFor(page, perPage, total uint) Window {
	if perPage == 0 {
		perPage = 30
	}
	if perPage > 100 {
		perPage = 100
	}
	w := Window{PerPage: perPage, Total: total, Page: 1}
	if total == 0 {
		return w
	}
	w.Pages = (total + perPage - 1) / perPage
	if page == 0 {
		page = 1
	}
	if page > w.Pages {
		page = w.Pages
		w.Clamped = true
	}
	w.Page = page
	w.From = (page-1)*perPage + 1
	w.To = page * perPage
	if w.To > total {
		w.To = total
	}
	return w
}

// Batch is the slice of the stable roster that will be printed.
type Batch struct {
	Unit          string // sheets, students, or all
	From          uint   // 1-based in Unit
	To            uint
	TotalStudents uint
	PerSheet      uint
	TotalSheets   uint
	StudentFrom   uint // 1-based inclusive; 0 when nothing is printed
	StudentTo     uint
	Count         uint
	Clamped       bool
}

// SheetCount is how many sheets total students fill at perSheet.
func SheetCount(total, perSheet uint) uint {
	if total == 0 || perSheet == 0 {
		return 0
	}
	return (total + perSheet - 1) / perSheet
}

// ResolveBatch picks the students to print.
// from and to are 1-based. Zero means "use the default" (sheets 1–10, or
// students 1–90), not an empty range. all prints the whole set.
func ResolveBatch(total, perSheet uint, unit string, from, to uint, all bool) Batch {
	if perSheet == 0 {
		perSheet = 1
	}
	b := Batch{
		TotalStudents: total,
		PerSheet:      perSheet,
		TotalSheets:   SheetCount(total, perSheet),
	}
	if total == 0 {
		return b
	}
	unit = strings.ToLower(strings.TrimSpace(unit))
	if all || unit == "all" {
		b.Unit = "all"
		b.From = 1
		b.To = total
		b.StudentFrom = 1
		b.StudentTo = total
		b.Count = total
		return b
	}
	if unit == "students" {
		b.Unit = "students"
		if from == 0 && to == 0 {
			from = 1
			to = DefaultStudentBatch
		}
		from, to, b.Clamped = clampSpan(from, to, total)
		b.From, b.To = from, to
		b.StudentFrom, b.StudentTo = from, to
		b.Count = to - from + 1
		return b
	}
	b.Unit = "sheets"
	if from == 0 && to == 0 {
		from = 1
		to = DefaultSheetBatch
	}
	from, to, b.Clamped = clampSpan(from, to, b.TotalSheets)
	b.From, b.To = from, to
	b.StudentFrom = (from-1)*perSheet + 1
	b.StudentTo = to * perSheet
	if b.StudentTo > total {
		b.StudentTo = total
	}
	if b.StudentFrom > total {
		b.StudentFrom = 0
		b.StudentTo = 0
		b.Count = 0
		return b
	}
	b.Count = b.StudentTo - b.StudentFrom + 1
	return b
}

// clampSpan pulls a 1-based inclusive range into 1..max.
// from 0 means 1. to 0 means max (the open end), which is not treated as a clamp.
func clampSpan(from, to, max uint) (uint, uint, bool) {
	if max == 0 {
		return 0, 0, false
	}
	clamped := false
	if from == 0 {
		from = 1
	} else if from > max {
		from = max
		clamped = true
	}
	if to == 0 {
		to = max
	} else if to > max {
		to = max
		clamped = true
	}
	if to < from {
		to = from
		clamped = true
	}
	return from, to, clamped
}
