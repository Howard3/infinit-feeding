package idcard

import "fmt"

// QRStudentsPerSheet is the existing 5×6 QR grid.
const QRStudentsPerSheet = 30

// QRSheetBatch is how many QR sheets one radio covers, and the batch
// selected on a fresh QR page. 3 sheets × 30 codes = 90 images.
// Change this constant to resize every QR batch.
const QRSheetBatch = 3

// CardSheetBatch is how many ID-card sheets one radio covers, and the
// batch selected on a fresh card page. 5 sheets is 45 cards on A4
// (9 per sheet) and 30 cards on Letter (6 per sheet).
// Change this constant to resize every card batch.
const CardSheetBatch = 5

// StudentsPerSheet is how many students fit on one printed sheet.
func StudentsPerSheet(format Format, paper Paper) uint {
	if NormalizeFormat(string(format)) == FormatCards {
		return uint(SheetLayout(paper).CardsPerPage)
	}
	return QRStudentsPerSheet
}

// SheetBatchSize is the fixed radio size for this format.
func SheetBatchSize(format Format) uint {
	if NormalizeFormat(string(format)) == FormatCards {
		return CardSheetBatch
	}
	return QRSheetBatch
}

// Window is one page of the on-screen roster.
type Window struct {
	Page    uint
	PerPage uint
	Total   uint
	From    uint // 1-based inclusive; 0 when there is nothing to show
	To      uint
	Pages   uint
	Clamped bool
}

// WindowFor pages a roster. perPage 0 uses 30. An empty roster reports
// nothing to show. A page past the end is clamped to the last page.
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

// Choice is one radio in the batch picker. Each choice is SheetBatchSize
// sheets, and the last choice may be shorter.
type Choice struct {
	Index       uint
	SheetFrom   uint
	SheetTo     uint
	StudentFrom uint
	StudentTo   uint
}

// Label is the radio text, for example "Batch 1 · sheets 1–5 / Students 1–45".
func (c Choice) Label() string {
	sheetWord := "sheets"
	if c.SheetFrom == c.SheetTo {
		sheetWord = "sheet"
	}
	if c.SheetFrom == c.SheetTo {
		return fmt.Sprintf("Batch %d · %s %d / Students %d–%d", c.Index, sheetWord, c.SheetFrom, c.StudentFrom, c.StudentTo)
	}
	return fmt.Sprintf("Batch %d · %s %d–%d / Students %d–%d", c.Index, sheetWord, c.SheetFrom, c.SheetTo, c.StudentFrom, c.StudentTo)
}

// Batch is the sheet range that will be printed. The on-screen list
// uses the same 1-based student numbers and does not change this range.
type Batch struct {
	Index         uint // 1-based radio; 0 when the range is custom, everything, or empty
	Custom        bool
	All           bool
	SheetFrom     uint
	SheetTo       uint
	TotalStudents uint
	PerSheet      uint
	BatchSheets   uint
	TotalSheets   uint
	StudentFrom   uint
	StudentTo     uint
	Count         uint
	Clamped       bool
	Choices       []Choice
}

// SheetCount is how many sheets total students fill at perSheet.
func SheetCount(total, perSheet uint) uint {
	if total == 0 || perSheet == 0 {
		return 0
	}
	return (total + perSheet - 1) / perSheet
}

func sheetChoices(total, perSheet, batchSheets uint) []Choice {
	sheets := SheetCount(total, perSheet)
	if sheets == 0 || perSheet == 0 {
		return nil
	}
	if batchSheets == 0 {
		batchSheets = 1
	}
	var out []Choice
	for start := uint(1); start <= sheets; start += batchSheets {
		end := start + batchSheets - 1
		if end > sheets {
			end = sheets
		}
		studentFrom := (start-1)*perSheet + 1
		studentTo := end * perSheet
		if studentTo > total {
			studentTo = total
		}
		out = append(out, Choice{
			Index:       uint(len(out) + 1),
			SheetFrom:   start,
			SheetTo:     end,
			StudentFrom: studentFrom,
			StudentTo:   studentTo,
		})
	}
	return out
}

// ResolveSelection turns the query into a sheet batch.
// index selects a radio. custom uses from/to as sheet numbers.
// Both zero and not custom selects the format's default batch.
// all prints every sheet.
func ResolveSelection(total uint, format Format, paper Paper, index, from, to uint, all, custom bool) Batch {
	per := StudentsPerSheet(format, paper)
	size := SheetBatchSize(format)
	if all {
		return resolve(total, per, size, 1, SheetCount(total, per), true, false)
	}
	choices := sheetChoices(total, per, size)
	if !custom && index > 0 {
		for _, c := range choices {
			if c.Index == index {
				return resolve(total, per, size, c.SheetFrom, c.SheetTo, false, false)
			}
		}
		if len(choices) > 0 {
			last := choices[len(choices)-1]
			b := resolve(total, per, size, last.SheetFrom, last.SheetTo, false, false)
			b.Clamped = true
			return b
		}
		return resolve(total, per, size, 0, 0, false, false)
	}
	if !custom && from == 0 && to == 0 {
		return resolve(total, per, size, 1, size, false, false)
	}
	return resolve(total, per, size, from, to, false, true)
}

func resolve(total, perSheet, batchSheets, from, to uint, all, custom bool) Batch {
	if perSheet == 0 {
		perSheet = 1
	}
	if batchSheets == 0 {
		batchSheets = 1
	}
	b := Batch{
		TotalStudents: total,
		PerSheet:      perSheet,
		BatchSheets:   batchSheets,
		TotalSheets:   SheetCount(total, perSheet),
		Choices:       sheetChoices(total, perSheet, batchSheets),
		All:           all,
		Custom:        custom,
	}
	if total == 0 || b.TotalSheets == 0 {
		return b
	}
	if all {
		from, to = 1, b.TotalSheets
		b.Custom = false
	}
	clampedFrom, clampedTo, clamped := clampSpan(from, to, b.TotalSheets)
	b.Clamped = clamped
	b.SheetFrom, b.SheetTo = clampedFrom, clampedTo
	b.StudentFrom = (b.SheetFrom-1)*perSheet + 1
	b.StudentTo = b.SheetTo * perSheet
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
	if !custom && !all {
		for _, c := range b.Choices {
			if c.SheetFrom == b.SheetFrom && c.SheetTo == b.SheetTo {
				b.Index = c.Index
				break
			}
		}
	}
	return b
}

// ClampNotice is empty when the requested sheets already fit.
func (b Batch) ClampNotice() string {
	if !b.Clamped || b.TotalSheets == 0 || b.SheetFrom == 0 {
		return ""
	}
	if b.TotalSheets == 1 {
		return "There is only 1 sheet; showing sheet 1."
	}
	if b.SheetFrom == b.SheetTo {
		return fmt.Sprintf("There are only %d sheets; showing sheet %d.", b.TotalSheets, b.SheetFrom)
	}
	return fmt.Sprintf("There are only %d sheets; showing sheets %d–%d.", b.TotalSheets, b.SheetFrom, b.SheetTo)
}

// Legend is the fieldset caption, for example "Batch (5 sheets each)".
func (b Batch) Legend() string {
	n := b.BatchSheets
	if n == 0 {
		n = 1
	}
	word := "sheets"
	if n == 1 {
		word = "sheet"
	}
	return fmt.Sprintf("Batch (%d %s each)", n, word)
}

// Summary sits above the radios.
func (b Batch) Summary() string {
	studentWord := "students"
	if b.TotalStudents == 1 {
		studentWord = "student"
	}
	sheetWord := "sheets"
	if b.TotalSheets == 1 {
		sheetWord = "sheet"
	}
	return fmt.Sprintf("%d %s fill %d %s. Print one batch at a time.", b.TotalStudents, studentWord, b.TotalSheets, sheetWord)
}

// PrintLabel is the primary button, for example "Print batch 1 (5 sheets)".
func (b Batch) PrintLabel() string {
	if b.Count == 0 {
		return "Print"
	}
	sheets := b.SheetTo - b.SheetFrom + 1
	word := "sheets"
	if sheets == 1 {
		word = "sheet"
	}
	if b.All {
		return fmt.Sprintf("Print all %d (%d %s)", b.TotalStudents, sheets, word)
	}
	if b.Custom || b.Index == 0 {
		if b.SheetFrom == b.SheetTo {
			return fmt.Sprintf("Print sheet %d (%d %s)", b.SheetFrom, sheets, word)
		}
		return fmt.Sprintf("Print sheets %d–%d (%d %s)", b.SheetFrom, b.SheetTo, sheets, word)
	}
	return fmt.Sprintf("Print batch %d (%d %s)", b.Index, sheets, word)
}

// ResetNotice explains why the batch went back to the default.
// reason is "list", "paper", "qr", or "cards".
func (b Batch) ResetNotice(reason string) string {
	why := "the list changed"
	switch reason {
	case "paper":
		why = "the paper changed"
	case "qr":
		why = "you switched to QR codes"
	case "cards":
		why = "you switched to ID cards"
	}
	if b.SheetFrom == 0 || b.SheetTo == 0 {
		return "Batch reset because " + why + "."
	}
	if b.SheetFrom == b.SheetTo {
		return fmt.Sprintf("Batch reset to sheet %d because %s.", b.SheetFrom, why)
	}
	return fmt.Sprintf("Batch reset to sheets %d–%d because %s.", b.SheetFrom, b.SheetTo, why)
}

// PreviewAllLabel is the quiet link that loads every sheet.
func (b Batch) PreviewAllLabel() string {
	word := "sheets"
	if b.TotalSheets == 1 {
		word = "sheet"
	}
	return fmt.Sprintf("Preview all %d (%d %s, slow on mobile data)", b.TotalStudents, b.TotalSheets, word)
}

// RangeStudents is the live "students X–Y" text for a sheet span.
func RangeStudents(from, to, perSheet, total uint) (uint, uint) {
	if total == 0 || perSheet == 0 {
		return 0, 0
	}
	sheets := SheetCount(total, perSheet)
	from, to, _ = clampSpan(from, to, sheets)
	if from == 0 {
		return 0, 0
	}
	start := (from-1)*perSheet + 1
	end := to * perSheet
	if end > total {
		end = total
	}
	if start > total {
		return 0, 0
	}
	return start, end
}

// clampSpan pulls a 1-based inclusive range into 1..max.
// from 0 means 1. to 0 means max. An open end is not treated as a clamp.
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
