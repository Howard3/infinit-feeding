package reportstempl

import (
	"fmt"
	"net/url"
	"strconv"

	"geevly/internal/student"
	"geevly/internal/webapi/idcard"
)

// PrintList is the on-screen roster and the print-batch controls.
// Filters is the query without page and limit.
type PrintList struct {
	Show       bool
	SchoolName string
	Query      string
	Roster     []*student.ProjectedStudent
	Window     idcard.Window
	Batch      idcard.Batch
	Paper      idcard.Paper
	Format     idcard.Format
	Filters    url.Values
}

func (p PrintList) showing() string {
	if p.Window.Total == 0 || p.Window.From == 0 {
		return "Showing 0 of 0"
	}
	return fmt.Sprintf("Showing %d-%d of %d", p.Window.From, p.Window.To, p.Window.Total)
}

func (p PrintList) batchSummary() string {
	per := p.Batch.PerSheet
	if p.Batch.TotalStudents == 0 {
		return "Full set: 0 students, 0 sheets."
	}
	what := "QR codes"
	if p.Format == idcard.FormatCards {
		what = "ID cards"
	}
	printing := "nothing to print"
	if p.Batch.Count > 0 {
		printing = fmt.Sprintf("printing students %d-%d", p.Batch.StudentFrom, p.Batch.StudentTo)
	}
	sheetWord := "sheets"
	if p.Batch.TotalSheets == 1 {
		sheetWord = "sheet"
	}
	return fmt.Sprintf("Full set: %d students, %d %s of %s (%d per sheet). This batch is %s.",
		p.Batch.TotalStudents, p.Batch.TotalSheets, sheetWord, what, per, printing)
}

func (p PrintList) pageHref(page uint) string {
	v := cloneValues(p.Filters)
	if page == 0 {
		page = 1
	}
	v.Set("page", strconv.FormatUint(uint64(page), 10))
	per := p.Window.PerPage
	if per == 0 {
		per = 30
	}
	v.Set("limit", strconv.FormatUint(uint64(per), 10))
	return "/admin/reports/student-qr-bulk?" + v.Encode()
}

func (p PrintList) limitHref(limit uint) string {
	v := cloneValues(p.Filters)
	v.Set("page", "1")
	v.Set("limit", strconv.FormatUint(uint64(limit), 10))
	return "/admin/reports/student-qr-bulk?" + v.Encode()
}

func (p PrintList) allHref() string {
	v := cloneValues(p.Filters)
	v.Set("batch", "all")
	v.Del("batch_from")
	v.Del("batch_to")
	if p.Window.PerPage > 0 {
		v.Set("limit", strconv.FormatUint(uint64(p.Window.PerPage), 10))
	}
	if p.Window.Page > 0 {
		v.Set("page", strconv.FormatUint(uint64(p.Window.Page), 10))
	}
	return "/admin/reports/student-qr-bulk?" + v.Encode()
}

func (p PrintList) ordinal(i int) uint {
	if p.Window.From == 0 {
		return uint(i + 1)
	}
	return p.Window.From + uint(i)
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

func rosterName(s *student.ProjectedStudent) string {
	if s == nil {
		return ""
	}
	return s.LastName + ", " + s.FirstName
}
