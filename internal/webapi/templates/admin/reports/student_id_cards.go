package reportstempl

import (
	"fmt"
	"net/url"

	"geevly/internal/student"
	"geevly/internal/webapi/idcard"

	"github.com/a-h/templ"
)

func cardSheets(students []*student.ProjectedStudent, per int) [][]*student.ProjectedStudent {
	return idcard.Chunk(students, per)
}

func cardName(s *student.ProjectedStudent) string {
	if s == nil {
		return ""
	}
	return idcard.DisplayName(s.FirstName, s.LastName)
}

func nameCSS(s *student.ProjectedStudent) templ.SafeCSS {
	return templ.SafeCSS(fmt.Sprintf("font-size:%.2fmm", idcard.NameFontMM(cardName(s))))
}

func lrnCSS(s *student.ProjectedStudent) templ.SafeCSS {
	return templ.SafeCSS(fmt.Sprintf("font-size:%.2fmm", idcard.LRNFontMM(s.StudentID)))
}

func pageCSS(l idcard.Layout) templ.SafeCSS {
	return templ.SafeCSS(l.PageStyle())
}

func qrSrc(code string) templ.SafeURL {
	return templ.SafeURL(fmt.Sprintf("/admin/student/QRCode?data=%s&size=%d", idcard.QRDataParam(code), idcard.PrintQRPixels))
}

func photoSrc(id string) templ.SafeURL {
	// w=320 matches webapi.cardPhotoEdge. v=2 bypasses a cached response
	// from the first resize, which labeled non-JPEG bytes as image/jpeg.
	return templ.SafeURL("/student/profile/photo/" + url.PathEscape(id) + "?w=320&v=2")
}
