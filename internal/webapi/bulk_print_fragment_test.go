package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"geevly/internal/student"
	"geevly/internal/webapi/idcard"
	reportstempl "geevly/internal/webapi/templates/admin/reports"
)

func TestRosterFragmentOmitsPreview(t *testing.T) {
	roster := []*student.ProjectedStudent{
		{ID: 1, FirstName: "Ana", LastName: "Cruz", StudentID: "111"},
		{ID: 2, FirstName: "Bea", LastName: "Cruz", StudentID: "222"},
	}
	list := reportstempl.PrintList{
		Show:       true,
		SchoolName: "School 3",
		Query:      "cruz",
		Roster:     roster,
		Window:     idcard.WindowFor(2, 30, 40),
		Batch:      idcard.ResolveSelection(40, idcard.FormatCards, idcard.PaperA4, 1, 0, 0, false, false),
		Paper:      idcard.PaperA4,
		Format:     idcard.FormatCards,
		Filters: urlValues(map[string]string{
			"school_id": "3", "q": "cruz", "format": "cards", "paper": "a4", "batch_index": "1", "limit": "30",
		}),
	}
	printed := []*student.ProjectedStudent{{ID: 9, FirstName: "Uma", LastName: "Quinto", QRCode: "abcdefghij"}}
	s := &Server{}

	req := httptest.NewRequest(http.MethodGet, "/admin/reports/student-qr-bulk?school_id=3&q=cruz&page=2", nil)
	req.Header.Set("HX-Target", "roster")
	rec := httptest.NewRecorder()
	s.writeBulkPrint(rec, req, list, printed, idcard.SheetLayout(idcard.PaperA4))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{`id="roster"`, `id="roster-status"`, `hx-swap-oob="true"`, "Showing 31–40 of 40", "school_id=3", "q=cruz"} {
		if !strings.Contains(body, want) {
			t.Errorf("fragment missing %q", want)
		}
	}
	for _, banned := range []string{"id-page", "qr-grid", "print-asset", "Print student ID cards", "<html"} {
		if strings.Contains(body, banned) {
			t.Errorf("roster fragment included preview markup %q", banned)
		}
	}

	full := httptest.NewRequest(http.MethodGet, "/admin/reports/student-qr-bulk?format=cards&school_id=3", nil)
	fullRec := httptest.NewRecorder()
	s.writeBulkPrint(fullRec, full, list, printed, idcard.SheetLayout(idcard.PaperA4))
	fullBody := fullRec.Body.String()
	if !strings.Contains(fullBody, "id-page") || !strings.Contains(fullBody, "print-asset") {
		t.Fatal("full page dropped the card preview")
	}
}

func TestSearchResetsBatchOnlyWhenQueryChanges(t *testing.T) {
	if searchResetsBatch(false, "", "cruz") {
		t.Fatal("a first visit has no previous query")
	}
	if searchResetsBatch(true, "cruz", "cruz") {
		t.Fatal("rows per page must keep the batch")
	}
	if searchResetsBatch(true, " cruz ", "cruz") {
		t.Fatal("surrounding space is the same query")
	}
	if !searchResetsBatch(true, "cruz", "ana") {
		t.Fatal("a new search resets the batch")
	}
	if !searchResetsBatch(true, "", "ana") {
		t.Fatal("typing into an empty search resets the batch")
	}
	if batchResetReason("qr") != "qr" || batchResetReason("paper") != "paper" || batchResetReason("1") != "list" || batchResetReason("") != "" {
		t.Fatal("batch reset tokens")
	}
}

func urlValues(in map[string]string) map[string][]string {
	out := map[string][]string{}
	for k, v := range in {
		out[k] = []string{v}
	}
	return out
}
