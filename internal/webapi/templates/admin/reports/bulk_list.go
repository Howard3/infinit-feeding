package reportstempl

import (
	"fmt"
	"net/url"
	"strconv"

	"geevly/internal/student"
	"geevly/internal/webapi/idcard"
)

const bulkPrintPath = "/admin/reports/student-qr-bulk"

// PrintList is the batch that prints and the roster used to check it.
// Filters is the query that page links must keep, without the page number.
type PrintList struct {
	Show        bool
	Selected    bool
	Reset       bool
	ResetReason string
	SchoolName  string
	Query       string
	Roster      []*student.ProjectedStudent
	Window      idcard.Window
	Batch       idcard.Batch
	Paper       idcard.Paper
	Format      idcard.Format
	Filters     url.Values
	QRHref      string
	A4Href      string
	LetterHref  string
}

// rosterRow is one body line, plus the sheet divider that precedes it.
type rosterRow struct {
	No        uint
	Name      string
	LRN       string
	InBatch   bool
	NewSheet  bool
	SheetText string
}

func (p PrintList) heading() string {
	if p.Format == idcard.FormatCards {
		return "Print student ID cards"
	}
	return "Print student QR codes"
}

func (p PrintList) subtitle() string {
	n := p.Window.Total
	word := "active students"
	if p.Selected {
		if n == 1 {
			word = "student"
		} else {
			word = "students"
		}
	} else if n == 1 {
		word = "active student"
	}
	return fmt.Sprintf("%s · %d %s", p.SchoolName, n, word)
}

func (p PrintList) resetNotice() string {
	return p.Batch.ResetNotice(p.ResetReason)
}

// rangeSlow is true when a custom sheet span is wider than one radio batch.
func (p PrintList) rangeSlow() bool {
	if !p.Batch.Custom || p.Batch.SheetFrom == 0 || p.Batch.SheetTo < p.Batch.SheetFrom {
		return false
	}
	size := p.Batch.BatchSheets
	if size == 0 {
		size = 1
	}
	return p.Batch.SheetTo-p.Batch.SheetFrom+1 > size
}

func (p PrintList) showing() string {
	if p.Window.Total == 0 || p.Window.From == 0 {
		return "Showing 0 of 0"
	}
	return fmt.Sprintf("Showing %d–%d of %d", p.Window.From, p.Window.To, p.Window.Total)
}

func (p PrintList) caption() string {
	if p.Window.Total == 0 || p.Window.From == 0 {
		return "No students match this school and search."
	}
	where := "the current batch"
	switch {
	case p.Batch.All:
		where = "the full set"
	case p.Batch.Index > 0:
		where = fmt.Sprintf("batch %d", p.Batch.Index)
	case p.Batch.SheetFrom > 0 && p.Batch.SheetFrom == p.Batch.SheetTo:
		where = fmt.Sprintf("sheet %d", p.Batch.SheetFrom)
	case p.Batch.SheetFrom > 0:
		where = fmt.Sprintf("sheets %d–%d", p.Batch.SheetFrom, p.Batch.SheetTo)
	}
	return fmt.Sprintf("Students %d–%d of %d · marked rows are in %s", p.Window.From, p.Window.To, p.Window.Total, where)
}

func (p PrintList) rows() []rosterRow {
	rows := make([]rosterRow, 0, len(p.Roster))
	var prevSheet uint
	for i, raw := range p.Roster {
		no := p.ordinal(i)
		sheet := p.sheetOf(no)
		lrn := ""
		if raw != nil {
			lrn = raw.StudentID
		}
		row := rosterRow{
			No:       no,
			Name:     rosterName(raw),
			LRN:      lrn,
			InBatch:  p.inBatch(no),
			NewSheet: i == 0 || sheet != prevSheet,
		}
		if row.NewSheet {
			row.SheetText = p.sheetText(sheet)
		}
		prevSheet = sheet
		rows = append(rows, row)
	}
	return rows
}

func (p PrintList) ordinal(i int) uint {
	if p.Window.From == 0 {
		return uint(i + 1)
	}
	return p.Window.From + uint(i)
}

func (p PrintList) sheetOf(no uint) uint {
	per := p.Batch.PerSheet
	if per == 0 || no == 0 {
		return 1
	}
	return (no-1)/per + 1
}

func (p PrintList) sheetText(sheet uint) string {
	per := p.Batch.PerSheet
	if per == 0 {
		per = 1
	}
	from := (sheet-1)*per + 1
	to := sheet * per
	if p.Window.Total > 0 && to > p.Window.Total {
		to = p.Window.Total
	}
	return fmt.Sprintf("Sheet %d · Nos. %d–%d", sheet, from, to)
}

func (p PrintList) inBatch(no uint) bool {
	if p.Batch.Count == 0 || no == 0 {
		return false
	}
	return no >= p.Batch.StudentFrom && no <= p.Batch.StudentTo
}

func (p PrintList) pageHref(page uint) string {
	v := cloneValues(p.Filters)
	if page == 0 {
		page = 1
	}
	v.Set("page", strconv.FormatUint(uint64(page), 10))
	v.Del("batch_reset")
	per := p.Window.PerPage
	if per == 0 {
		per = 30
	}
	v.Set("limit", strconv.FormatUint(uint64(per), 10))
	return bulkPrintPath + "?" + v.Encode()
}

func (p PrintList) allHref() string {
	v := cloneValues(p.Filters)
	v.Set("batch", "all")
	v.Del("batch_index")
	v.Del("batch_from")
	v.Del("batch_to")
	v.Del("custom")
	v.Del("batch_reset")
	if p.Window.Page > 0 {
		v.Set("page", strconv.FormatUint(uint64(p.Window.Page), 10))
	}
	if p.Window.PerPage > 0 {
		v.Set("limit", strconv.FormatUint(uint64(p.Window.PerPage), 10))
	}
	return bulkPrintPath + "?" + v.Encode()
}

// pagerTokens is the desktop page list. 0 is an ellipsis.
func (p PrintList) pagerTokens() []int {
	pages := p.Window.Pages
	page := p.Window.Page
	if pages == 0 {
		return nil
	}
	if page == 0 {
		page = 1
	}
	if pages <= 7 {
		out := make([]int, 0, pages)
		for i := uint(1); i <= pages; i++ {
			out = append(out, int(i))
		}
		return out
	}
	var out []int
	push := func(n int) {
		if len(out) > 0 && out[len(out)-1] == n {
			return
		}
		out = append(out, n)
	}
	push(1)
	if page > 3 {
		push(0)
	}
	start := page - 1
	if start < 2 {
		start = 2
	}
	end := page + 1
	if end > pages-1 {
		end = pages - 1
	}
	for i := start; i <= end; i++ {
		push(int(i))
	}
	if page+2 < pages {
		push(0)
	}
	push(int(pages))
	return out
}

func (p PrintList) rangeText() string {
	from, to := idcard.RangeStudents(p.Batch.SheetFrom, p.Batch.SheetTo, p.Batch.PerSheet, p.Batch.TotalStudents)
	if from == 0 {
		return "= no students"
	}
	return fmt.Sprintf("= students %d–%d", from, to)
}

func rosterName(s *student.ProjectedStudent) string {
	if s == nil {
		return ""
	}
	return s.LastName + ", " + s.FirstName
}

func cloneValues(in url.Values) url.Values {
	out := url.Values{}
	for k, vs := range in {
		for _, v := range vs {
			out.Add(k, v)
		}
	}
	return out
}
