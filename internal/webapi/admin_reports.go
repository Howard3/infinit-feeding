package webapi

import (
	"context"
	"encoding/csv"
	"fmt"
	"geevly/internal/student"
	"geevly/internal/webapi/idcard"
	reportstempl "geevly/internal/webapi/templates/admin/reports"
	components "geevly/internal/webapi/templates/components"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	vex "github.com/Howard3/valueextractor"
	"github.com/go-chi/chi/v5"
)

func (s *Server) adminReports(r chi.Router) {
	r.Get("/", s.reportsHome)
	r.Get("/sponsored-students", s.adminSponsoredStudentsReport)
	r.Get("/recent-feedings", s.adminRecentFeedingsReport)
	r.Get("/health-csv", s.adminHealthCSV)
	r.Get("/grades-csv", s.adminGradesCSV)
	r.Post("/export", s.exportFeedingReport)
	r.Get("/student-qr", s.studentQRLeadIn)
	r.Get("/student-qr-bulk", s.exportStudentQRBulk)
	// HTMX endpoints for QR student selection
	r.Get("/student-search", s.adminReportStudentSearch)
	r.Get("/student-chip", s.adminReportStudentChip)
	// Data completeness reports
	r.Get("/completeness/grades", s.adminGradeCompletenessCSV)
	r.Get("/completeness/health", s.adminHealthCompletenessCSV)
	r.Get("/completeness/feedings", s.adminFeedingCompletenessCSV)
	// Event stream viewer
	r.Get("/events", s.adminEventsViewer)
}

func (s *Server) reportsHome(w http.ResponseWriter, r *http.Request) {
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	schoolStrMap := make(map[string]string)
	for k, v := range schoolMap {
		schoolStrMap[fmt.Sprintf("%d", k)] = v
	}

	s.renderTempl(w, r, reportstempl.ReportsHome(schoolStrMap))
}

func (s *Server) studentQRLeadIn(w http.ResponseWriter, r *http.Request) {
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	schoolStrMap := make(map[string]string)
	for k, v := range schoolMap {
		schoolStrMap[fmt.Sprintf("%d", k)] = v
	}

	s.renderTempl(w, r, reportstempl.StudentQRLeadIn(schoolStrMap))
}

func AsDate(ref *time.Time) vex.Converter {
	return func(ec *vex.Extractor, value string) error {
		// parse and require YYYY-MM-DD
		t, err := time.Parse("2006-01-02", value)
		if err != nil {
			return fmt.Errorf("invalid date format (expected YYYY-MM-DD): %w", err)
		}
		*ref = t
		return nil
	}
}

func (s *Server) adminReportStudentSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	// Limit results to a reasonable number for the typeahead
	limit := uint(30)
	page := uint(1)

	listOptions := []student.ListOption{student.ActiveOnly()}
	if q != "" {
		listOptions = append(listOptions, student.WithNameSearch(q))
	}
	if schoolID := r.URL.Query().Get("school_id"); schoolID != "" {
		if id, err := strconv.ParseUint(schoolID, 10, 64); err == nil {
			listOptions = append(listOptions, student.InSchools(id))
		}
	}

	res, err := s.Services.StudentSvc.ListStudents(r.Context(), limit, page, listOptions...)
	if err != nil {
		s.errorPage(w, r, "Error searching students", err)
		return
	}

	// Build school map to show school names in results
	schoolMap, mapErr := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if mapErr != nil {
		// proceed with empty map on error
		schoolMap = map[uint64]string{}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	for _, st := range res.Students {
		// Resolve school name
		schoolName := ""
		if sid, err := strconv.ParseUint(st.SchoolID, 10, 64); err == nil {
			if name, ok := schoolMap[sid]; ok {
				schoolName = name
			}
		}
		if schoolName == "" {
			schoolName = "Unknown School"
		}

		// Each result is a button that appends a chip to the selected list
		fmt.Fprintf(w, `<button type="button" class="w-full text-left px-3 py-2 hover:bg-indigo-50/60 focus:bg-indigo-50 flex items-center justify-between"
			hx-get="/admin/reports/student-chip?student_id=%d" hx-target="#selected-students" hx-swap="beforeend" hx-push-url="false">
		  <div class="min-w-0">
		    <div class="font-medium text-gray-900 truncate">%s %s</div>
		    <div class="text-xs text-gray-500 truncate">LRN %s · %s</div>
		  </div>
		  <span class="ml-3 inline-flex items-center rounded-md bg-indigo-50 px-2 py-1 text-[10px] font-medium text-indigo-700 ring-1 ring-inset ring-indigo-600/20">Add</span>
		</button>`,
			st.ID, st.FirstName, st.LastName, st.StudentID, schoolName)
	}
}

func (s *Server) adminReportStudentChip(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("student_id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("missing student_id"))
		return
	}
	students, err := s.Services.StudentSvc.FetchManyStudentProjections(r.Context(), []string{id})
	if err != nil || len(students) == 0 {
		s.errorPage(w, r, "Error loading student", err)
		return
	}
	st := students[0]
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Inline chip HTML with hidden input so the form submits student_ids[]
	fmt.Fprintf(w, `<span class="inline-flex items-center gap-2 bg-indigo-50 text-indigo-700 rounded-full px-2 py-1 text-xs mr-2 mb-2" data-chip>
  <input type="hidden" name="student_ids[]" value="%d"/>
  <span>%s %s · LRN %s</span>
  <button type="button" class="text-indigo-500 hover:text-red-600" onclick="this.closest('[data-chip]').remove()" aria-label="Remove">&times;</button>
</span>`, st.ID, st.FirstName, st.LastName, st.StudentID)
}

func (s *Server) exportStudentQRBulk(w http.ResponseWriter, r *http.Request) {
	s.renderBulkPrint(w, r)
}

// renderBulkPrint shows a paged roster for /admin/reports/student-qr-bulk and
// a print preview of one batch (QR grid or ID cards). school_id and q stay
// on every page link. Printing everything is batch=all.
func (s *Server) renderBulkPrint(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	format := idcard.NormalizeFormat(q.Get("format"))
	paper := idcard.NormalizePaper(q.Get("paper"))
	layout := idcard.SheetLayout(paper)
	search := strings.TrimSpace(q.Get("q"))
	schoolID := q.Get("school_id")

	studentIDs := q["student_ids[]"]
	if len(studentIDs) == 0 {
		studentIDs = q["student_ids"]
	}

	opts := []student.ListOption{student.ActiveOnly()}
	schoolName := "All Schools"
	if len(studentIDs) == 0 && schoolID != "" {
		id, err := strconv.ParseUint(schoolID, 10, 64)
		if err != nil {
			s.errorPage(w, r, "Invalid school", err)
			return
		}
		opts = append(opts, student.InSchools(id))
		schoolName, err = s.lookupSchoolName(r.Context(), id)
		if err != nil {
			s.errorPage(w, r, "Error fetching school", err)
			return
		}
	}
	if len(studentIDs) == 0 && search != "" {
		opts = append(opts, student.WithNameSearch(search))
	}

	var (
		memory []*student.ProjectedStudent
		total  uint
	)
	if len(studentIDs) > 0 {
		found, err := s.Services.StudentSvc.FetchManyStudentProjections(r.Context(), studentIDs)
		if err != nil {
			s.errorPage(w, r, "Error fetching selected students", err)
			return
		}
		sort.Slice(found, func(i, j int) bool {
			if found[i].LastName != found[j].LastName {
				return found[i].LastName < found[j].LastName
			}
			if found[i].FirstName != found[j].FirstName {
				return found[i].FirstName < found[j].FirstName
			}
			return found[i].ID < found[j].ID
		})
		memory = found
		total = uint(len(found))
		schoolName = "Selected Students"
	} else {
		probe, err := s.Services.StudentSvc.ListStudents(r.Context(), 1, 1, opts...)
		if err != nil {
			s.errorPage(w, r, "Error fetching students", err)
			return
		}
		total = probe.Count
	}

	perPage := queryUint(q, "limit")
	if perPage == 0 {
		perPage = queryUint(q, "per_page")
	}
	resetReason := batchResetReason(q.Get("batch_reset"))
	if searchResetsBatch(q.Has("prev_q"), q.Get("prev_q"), search) {
		resetReason = "list"
	}
	reset := resetReason != ""
	all := !reset && (q.Get("batch") == "all" || q.Get("print_all") == "1")
	custom := !reset && !all && q.Get("custom") == "1"
	var index, from, to uint
	if !reset && !all {
		if custom {
			from = queryUint(q, "batch_from")
			to = queryUint(q, "batch_to")
		} else if idx := queryUint(q, "batch_index"); idx > 0 {
			index = idx
		}
	}
	batch := idcard.ResolveSelection(total, format, paper, index, from, to, all, custom)
	window := idcard.WindowFor(s.pageQuery(r), perPage, total)
	// Paging the list must not rebuild the preview. HTMX sends HX-Target.
	rosterOnly := r.Header.Get("HX-Target") == "roster"

	var roster, printed []*student.ProjectedStudent
	if memory != nil || len(studentIDs) > 0 {
		roster = sliceStudents(memory, window.From, window.To)
		if !rosterOnly {
			printed = sliceStudents(memory, batch.StudentFrom, batch.StudentTo)
		}
	} else {
		if window.From > 0 {
			res, listErr := s.Services.StudentSvc.ListStudents(r.Context(), window.PerPage, window.Page, opts...)
			if listErr != nil {
				s.errorPage(w, r, "Error fetching students", listErr)
				return
			}
			roster = res.Students
		}
		if !rosterOnly && batch.Count > 0 {
			res, listErr := s.Services.StudentSvc.ListStudentRange(r.Context(), batch.StudentFrom-1, batch.Count, opts...)
			if listErr != nil {
				s.errorPage(w, r, "Error fetching students", listErr)
				return
			}
			printed = res.Students
		}
	}

	filters := bulkFilterValues(schoolID, search, format, paper, batch, studentIDs, window.PerPage)
	list := reportstempl.PrintList{
		Show:        true,
		Selected:    len(studentIDs) > 0,
		Reset:       reset,
		ResetReason: resetReason,
		SchoolName:  schoolName,
		Query:       search,
		Roster:      roster,
		Window:      window,
		Batch:       batch,
		Paper:       paper,
		Format:      format,
		Filters:     filters,
	}
	cardReason := "paper"
	if format != idcard.FormatCards {
		cardReason = "cards"
	}
	list.QRHref = filterHref(filters, func(v url.Values) {
		v.Del("format")
		v.Del("paper")
		clearBatch(v)
		v.Set("batch_reset", "qr")
		v.Set("page", strconv.FormatUint(uint64(window.Page), 10))
	})
	list.A4Href = filterHref(filters, func(v url.Values) {
		v.Set("format", "cards")
		v.Set("paper", "a4")
		clearBatch(v)
		v.Set("batch_reset", cardReason)
		v.Set("page", strconv.FormatUint(uint64(window.Page), 10))
	})
	list.LetterHref = filterHref(filters, func(v url.Values) {
		v.Set("format", "cards")
		v.Set("paper", "letter")
		clearBatch(v)
		v.Set("batch_reset", cardReason)
		v.Set("page", strconv.FormatUint(uint64(window.Page), 10))
	})
	s.writeBulkPrint(w, r, list, printed, layout)
}

// writeBulkPrint renders the full print page, or only the roster when the
// list is paging. The fragment does not include the preview, so the browser
// keeps the images it already fetched.
func (s *Server) writeBulkPrint(w http.ResponseWriter, r *http.Request, list reportstempl.PrintList, printed []*student.ProjectedStudent, layout idcard.Layout) {
	if r.Header.Get("HX-Target") == "roster" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := reportstempl.RosterFragment(list).Render(r.Context(), w); err != nil {
			http.Error(w, "render failed", http.StatusInternalServerError)
		}
		return
	}
	if list.Format == idcard.FormatCards {
		s.renderTempl(w, r, reportstempl.StudentIDCards(reportstempl.IDCardView{
			Students:   printed,
			SchoolName: list.SchoolName,
			Layout:     layout,
			QRHref:     list.QRHref,
			A4Href:     list.A4Href,
			LetterHref: list.LetterHref,
			List:       list,
		}))
		return
	}
	s.renderTempl(w, r, reportstempl.StudentQRBulk(printed, list))
}

// batchResetReason maps the batch_reset query to a notice reason.
// "1" is the older "list changed" token.
func batchResetReason(raw string) string {
	switch raw {
	case "1", "list":
		return "list"
	case "paper", "qr", "cards":
		return raw
	default:
		return ""
	}
}

// searchResetsBatch is true only when the search form is submitted with a
// different q than the page it came from. Changing rows per page keeps the batch.
func searchResetsBatch(hasPrev bool, prevQ, q string) bool {
	if !hasPrev {
		return false
	}
	return strings.TrimSpace(prevQ) != strings.TrimSpace(q)
}

func clearBatch(v url.Values) {
	v.Del("batch")
	v.Del("batch_index")
	v.Del("batch_from")
	v.Del("batch_to")
	v.Del("custom")
	v.Del("batch_reset")
}

func sliceStudents(all []*student.ProjectedStudent, from, to uint) []*student.ProjectedStudent {
	if from == 0 || to < from || len(all) == 0 {
		return nil
	}
	start := int(from - 1)
	end := int(to)
	if start >= len(all) {
		return nil
	}
	if end > len(all) {
		end = len(all)
	}
	return all[start:end]
}

func queryUint(q url.Values, key string) uint {
	raw := strings.TrimSpace(q.Get(key))
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0
	}
	return uint(n)
}

func bulkFilterValues(schoolID, search string, format idcard.Format, paper idcard.Paper, batch idcard.Batch, studentIDs []string, perPage uint) url.Values {
	v := url.Values{}
	if len(studentIDs) > 0 {
		for _, id := range studentIDs {
			v.Add("student_ids[]", id)
		}
	} else {
		if schoolID != "" {
			v.Set("school_id", schoolID)
		}
		if search != "" {
			v.Set("q", search)
		}
	}
	if format == idcard.FormatCards {
		v.Set("format", string(idcard.FormatCards))
		v.Set("paper", string(paper))
	}
	if perPage > 0 {
		v.Set("limit", strconv.FormatUint(uint64(perPage), 10))
	}
	switch {
	case batch.All:
		v.Set("batch", "all")
	case batch.Custom:
		v.Set("custom", "1")
		v.Set("batch_from", strconv.FormatUint(uint64(batch.SheetFrom), 10))
		v.Set("batch_to", strconv.FormatUint(uint64(batch.SheetTo), 10))
	case batch.Index > 0:
		v.Set("batch_index", strconv.FormatUint(uint64(batch.Index), 10))
	}
	return v
}

func filterHref(base url.Values, edit func(url.Values)) string {
	v := url.Values{}
	for key, values := range base {
		for _, value := range values {
			v.Add(key, value)
		}
	}
	edit(v)
	enc := v.Encode()
	if enc == "" {
		return "/admin/reports/student-qr-bulk"
	}
	return "/admin/reports/student-qr-bulk?" + enc
}

func (s *Server) lookupSchoolName(ctx context.Context, id uint64) (string, error) {
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(ctx)
	if err != nil {
		return "", err
	}
	if name, ok := schoolMap[id]; ok {
		return name, nil
	}
	return "School", nil
}

func (s *Server) listAllStudents(ctx context.Context, opts ...student.ListOption) ([]*student.ProjectedStudent, error) {
	const maxPages = 500
	var all []*student.ProjectedStudent
	for page := uint(1); page <= maxPages; page++ {
		res, err := s.Services.StudentSvc.ListStudents(ctx, student.MaxPageSize, page, opts...)
		if err != nil {
			return nil, err
		}
		all = append(all, res.Students...)
		if len(res.Students) == 0 || len(all) >= int(res.Count) || len(res.Students) < int(student.MaxPageSize) {
			return all, nil
		}
	}
	return nil, fmt.Errorf("student list exceeded %d pages", maxPages)
}

func (s *Server) exportFeedingReport(w http.ResponseWriter, r *http.Request) {
	ex := vex.Using(&vex.FormExtractor{Request: r})
	schoolID := vex.Result(ex, "school_id", vex.AsString)
	startDate := vex.Result(ex, "start_date", AsDate)
	endDate := vex.Result(ex, "end_date", AsDate)
	output := vex.Result(ex, "output", vex.AsString)

	if err := ex.Errors(); err != nil {
		s.errorPage(w, r, "Error parsing form", ex.JoinedErrors())
		return
	}

	if output != "html" && output != "csv" {
		s.errorPage(w, r, "Invalid output format", fmt.Errorf("invalid output format: %s", output))
		return
	}

	// Form dates are YYYY-MM-DD calendar days in the school timezone (Manila).
	// Convert to UTC instants so SQLite text compares against stored RFC3339 match
	// early-morning PHT feeds. endDate is exclusive for both the query and columns.
	from := student.StartOfFeedingCalendarDate(startDate.Year(), startDate.Month(), startDate.Day()).UTC()
	to := student.StartOfFeedingCalendarDate(endDate.Year(), endDate.Month(), endDate.Day()).UTC()

	studentList, err := s.Services.StudentSvc.ListForSchool(r.Context(), schoolID)
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	students, err := s.Services.StudentSvc.GetSchoolFeedingEvents(r.Context(), schoolID, from, to)
	if err != nil {
		s.errorPage(w, r, "Error fetching feeding events", err)
		return
	}

	dateColumns := make([]time.Time, 0)
	for d := startDate; d.Before(endDate); d = d.AddDate(0, 0, 1) {
		dateColumns = append(dateColumns, student.StartOfFeedingCalendarDate(d.Year(), d.Month(), d.Day()))
	}

	students = s.addMissingStudentsToReport(studentList, students)

	switch output {
	case "html":
		s.renderTempl(w, r, reportstempl.FeedingReport(students, dateColumns))
	case "csv":
		s.feedingReportCSV(w, students, dateColumns)
	default:
		s.errorPage(w, r, "Invalid output format", fmt.Errorf("invalid output format: %s", output))
	}
}

// addMissingStudentsToReport ensures that all students in the studentList are included in the report,
// even if they don't have any feeding events. This function adds students from the studentList
// who are not present in the groupedByFeedingEvents to the report with empty feeding event data.
// It returns an updated slice of GroupedByStudentReturn that includes all students.
func (s *Server) addMissingStudentsToReport(studentList []*student.ProjectedStudent, groupedByFeedingEvents []*student.GroupedByStudentReturn) []*student.GroupedByStudentReturn {
	// Create a map of existing students in groupedByFeedingEvents for quick lookup
	existingStudents := make(map[string]bool)
	for _, event := range groupedByFeedingEvents {
		existingStudents[event.Student.StudentID] = true
	}

	// Add missing students to groupedByFeedingEvents
	for _, projectedStudent := range studentList {
		if _, exists := existingStudents[projectedStudent.StudentID]; !exists {
			groupedByFeedingEvents = append(groupedByFeedingEvents, &student.GroupedByStudentReturn{
				Student: *projectedStudent,
			})
		}
	}

	return groupedByFeedingEvents
}

func (s *Server) feedingReportCSV(w http.ResponseWriter, students []*student.GroupedByStudentReturn, dateColumns []time.Time) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=feeding_report_%s.csv", time.Now().Format("2006-01-02")))

	csvWriter := csv.NewWriter(w)
	defer csvWriter.Flush()

	rows := make([][]string, 0, len(students)+2)
	// write Header
	header := []string{"Student ID", "Student Last Name"}
	for _, d := range dateColumns {
		header = append(header, d.Format("2006-01-02"))
	}
	header = append(header, "Total")
	rows = append(rows, header)
	totalFed := 0
	totalFedByDay := make(map[time.Time]int)

	for _, student := range students {
		row := make([]string, 0, len(dateColumns)+3)
		row = append(row, student.Student.StudentID, student.Student.LastName)
		daysFed := 0
		for _, d := range dateColumns {
			fedOnThisDay := student.WasFedOnDay(d)
			if fedOnThisDay {
				row = append(row, "1")
				daysFed++
				totalFedByDay[d]++
			} else {
				row = append(row, "")
			}
		}
		row = append(row, fmt.Sprintf("%d", daysFed))
		rows = append(rows, row)
		totalFed += daysFed
	}

	// write total row
	totalRow := make([]string, 0, len(header))
	totalRow = append(totalRow, "", "Total")
	for _, d := range dateColumns {
		totalRow = append(totalRow, fmt.Sprintf("%d", totalFedByDay[d]))
	}
	totalRow = append(totalRow, fmt.Sprintf("%d", totalFed))
	rows = append(rows, totalRow)

	csvWriter.WriteAll(rows)
}

func (s *Server) adminSponsoredStudentsReport(w http.ResponseWriter, r *http.Request) {
	// Get all current sponsorships
	sponsorships, err := s.Services.StudentSvc.GetAllCurrentSponsorships(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching sponsorships", err)
		return
	}

	// Group sponsorships by sponsor ID
	sponsorMap := make(map[string][]reportstempl.SponsoredStudent)
	for _, sp := range sponsorships {
		// Convert string ID to uint64
		studentID, err := strconv.ParseUint(sp.StudentID, 10, 64)
		if err != nil {
			s.errorPage(w, r, "Error parsing student ID", err)
			return
		}

		// Get student details
		student, err := s.Services.StudentSvc.GetStudent(r.Context(), studentID)
		if err != nil {
			s.errorPage(w, r, "Error fetching student details", err)
			return
		}

		sponsoredStudent := reportstempl.SponsoredStudent{
			StudentID:   sp.StudentID,
			StudentName: fmt.Sprintf("%s %s", student.GetStudent().FirstName, student.GetStudent().LastName),
			SponsorID:   sp.SponsorID,
			StartDate:   sp.StartDate,
			EndDate:     sp.EndDate,
		}
		sponsorMap[sp.SponsorID] = append(sponsorMap[sp.SponsorID], sponsoredStudent)
	}

	// Convert map to slice of groups and enrich with Clerk sponsor data
	// TODO: Performance optimization - consider:
	// 1. Concurrent goroutines for parallel sponsor fetches (quick win)
	// 2. Sponsor projection table with caching (robust solution)
	// 3. Batch API if Clerk supports it
	groups := make([]reportstempl.SponsorGroup, 0, len(sponsorMap))
	for sponsorID, students := range sponsorMap {
		group := reportstempl.SponsorGroup{
			SponsorID: sponsorID,
			Students:  students,
		}

		// Fetch sponsor details from Sponsor Clerk instance (graceful degradation if fails)
		// NOTE: Sequential API call - one per sponsor. See TODO above for optimization.
		if clerkUser, err := s.SponsorClerk.Users().Read(sponsorID); err == nil {
			// Build sponsor name from available fields
			var nameParts []string
			if clerkUser.FirstName != nil && *clerkUser.FirstName != "" {
				nameParts = append(nameParts, *clerkUser.FirstName)
			}
			if clerkUser.LastName != nil && *clerkUser.LastName != "" {
				nameParts = append(nameParts, *clerkUser.LastName)
			}

			if len(nameParts) > 0 {
				group.SponsorName = fmt.Sprintf("%s", nameParts[0])
				if len(nameParts) > 1 {
					group.SponsorName = fmt.Sprintf("%s %s", nameParts[0], nameParts[1])
				}
			} else if clerkUser.Username != nil && *clerkUser.Username != "" {
				group.SponsorName = *clerkUser.Username
			}

			// Get primary email if available
			if len(clerkUser.EmailAddresses) > 0 {
				for _, email := range clerkUser.EmailAddresses {
					if clerkUser.PrimaryEmailAddressID != nil && email.ID == *clerkUser.PrimaryEmailAddressID {
						group.SponsorEmail = email.EmailAddress
						break
					}
				}
				// Fallback to first email if primary not found
				if group.SponsorEmail == "" {
					group.SponsorEmail = clerkUser.EmailAddresses[0].EmailAddress
				}
			}
		}
		// If Clerk fetch fails, the group will just show the sponsor ID (graceful degradation)

		groups = append(groups, group)
	}

	// Sort groups by sponsor name (with fallback to ID for unnamed sponsors)
	sort.Slice(groups, func(i, j int) bool {
		nameI := groups[i].SponsorName
		if nameI == "" {
			nameI = groups[i].SponsorID
		}
		nameJ := groups[j].SponsorName
		if nameJ == "" {
			nameJ = groups[j].SponsorID
		}
		return nameI < nameJ
	})

	s.renderTempl(w, r, reportstempl.SponsoredStudentsReport(groups))
}

func (s *Server) adminRecentFeedingsReport(w http.ResponseWriter, r *http.Request) {
	page := s.pageQuery(r)
	limit := 20
	feedingEvents, total, err := s.Services.StudentSvc.GetRecentFeedingEvents(r.Context(), int(page), limit)
	if err != nil {
		s.errorPage(w, r, "Error fetching recent feedings", err)
		return
	}

	// Get school names
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	// Convert to template format
	recentFeedings := make([]reportstempl.RecentFeeding, 0, len(feedingEvents))
	for _, event := range feedingEvents {
		schoolID, _ := strconv.ParseUint(event.SchoolID, 10, 64)
		schoolName := schoolMap[schoolID]
		recentFeedings = append(recentFeedings, reportstempl.RecentFeeding{
			StudentID:      event.StudentID,
			StudentName:    event.StudentName,
			SchoolID:       event.SchoolID,
			SchoolName:     schoolName,
			FeedingTime:    event.FeedingTime,
			FeedingImageID: event.FeedingImageID,
		})
	}

	pagination := components.NewPagination(page, uint(limit), uint(total))
	pagination.URL = "/admin/reports/recent-feedings"
	s.renderTempl(w, r, reportstempl.RecentFeedingsReport(recentFeedings, pagination))
}

// adminHealthCSV streams a CSV of height and weight assessments
func (s *Server) adminHealthCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	schoolID := q.Get("school_id")
	startStr := q.Get("start_date")
	endStr := q.Get("end_date")

	var startDate, endDate time.Time
	var err error
	if startStr != "" {
		startDate, err = time.Parse("2006-01-02", startStr)
		if err != nil {
			s.errorPage(w, r, "Invalid start date", err)
			return
		}
	}
	if endStr != "" {
		endDate, err = time.Parse("2006-01-02", endStr)
		if err != nil {
			s.errorPage(w, r, "Invalid end date", err)
			return
		}
	}

	recs, err := s.Services.StudentSvc.GetHealthAssessments(r.Context(), schoolID, startDate, endDate)
	if err != nil {
		s.errorPage(w, r, "Error fetching health assessments", err)
		return
	}

	// Only include students that are actually referenced in the projections
	studentIDs := student.CollectDistinctStudentAggIDs(recs)
	sts, err := s.Services.StudentSvc.FetchManyStudentProjections(r.Context(), studentIDs)
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	studentsByAggID := make(map[string]*student.ProjectedStudent)
	for _, st := range sts {
		studentsByAggID[fmt.Sprintf("%d", st.ID)] = st
	}

	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=health_report_%s.csv", time.Now().Format("2006-01-02")))
	cw := csv.NewWriter(w)
	defer cw.Flush()

	// header (combined Health + BMI + Nutrition)
	_ = cw.Write([]string{"Student ID", "Student LRN", "First Name", "Last Name", "School", "Assessment Date", "Height (cm)", "Weight (kg)", "BMI", "Nutritional Status"})
	for _, rec := range recs {
		sid, _ := strconv.ParseUint(rec.SchoolID, 10, 64)
		schoolName := schoolMap[sid]
		bmiStr := ""
		if rec.BMI.Valid {
			bmiStr = fmt.Sprintf("%.1f", rec.BMI.Float64)
		}
		st := studentsByAggID[rec.GetStudentAggID()]
		lrn := ""
		firstName := ""
		lastName := ""
		if st != nil {
			lrn = st.StudentID
			firstName = st.FirstName
			lastName = st.LastName
		}
		row := []string{
			rec.StudentID,
			lrn,
			firstName,
			lastName,
			schoolName,
			rec.AssessmentDate.Format("2006-01-02"),
			fmt.Sprintf("%.1f", rec.HeightCM),
			fmt.Sprintf("%.1f", rec.WeightKG),
			bmiStr,
			rec.NutritionalStatus.String,
		}
		_ = cw.Write(row)
	}
}

// adminGradesCSV streams a CSV of student grades
func (s *Server) adminGradesCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	schoolID := q.Get("school_id")
	startStr := q.Get("start_date")
	endStr := q.Get("end_date")

	var startDate, endDate time.Time
	var err error
	if startStr != "" {
		startDate, err = time.Parse("2006-01-02", startStr)
		if err != nil {
			s.errorPage(w, r, "Invalid start date", err)
			return
		}
	}
	if endStr != "" {
		endDate, err = time.Parse("2006-01-02", endStr)
		if err != nil {
			s.errorPage(w, r, "Invalid end date", err)
			return
		}
	}

	recs, err := s.Services.StudentSvc.GetGrades(r.Context(), schoolID, startDate, endDate)
	if err != nil {
		s.errorPage(w, r, "Error fetching grades", err)
		return
	}

	// Build student map for enriching rows with LRN and names
	studentIDs := student.CollectDistinctStudentAggIDs(recs)
	sts, err := s.Services.StudentSvc.FetchManyStudentProjections(r.Context(), studentIDs)
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	var studentsByAggID = make(map[string]*student.ProjectedStudent, 0)
	for _, st := range sts {
		studentsByAggID[fmt.Sprintf("%d", st.ID)] = st
	}

	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=grades_report_%s.csv", time.Now().Format("2006-01-02")))
	cw := csv.NewWriter(w)
	defer cw.Flush()

	_ = cw.Write([]string{"Student ID", "Student LRN", "First Name", "Last Name", "School", "Test Date", "Grade", "School Year", "Grading Period"})
	for _, rec := range recs {
		sid, _ := strconv.ParseUint(rec.SchoolID, 10, 64)
		schoolName := schoolMap[sid]
		st := studentsByAggID[rec.GetStudentAggID()]
		lrn := ""
		firstName := ""
		lastName := ""
		if st != nil {
			lrn = st.StudentID
			firstName = st.FirstName
			lastName = st.LastName
		}
		row := []string{
			rec.StudentID,
			lrn,
			firstName,
			lastName,
			schoolName,
			rec.TestDate.Format("2006-01-02"),
			fmt.Sprintf("%d", rec.Grade),
			rec.SchoolYear.String,
			rec.GradingPeriod.String,
		}
		_ = cw.Write(row)
	}
}

// adminGradeCompletenessCSV streams a CSV of grade report completeness by student and school year
func (s *Server) adminGradeCompletenessCSV(w http.ResponseWriter, r *http.Request) {
	schoolID := r.URL.Query().Get("school_id")

	data, schoolYears, err := s.Services.StudentSvc.GetGradeCompletenessReport(r.Context(), schoolID)
	if err != nil {
		s.errorPage(w, r, "Error fetching grade completeness report", err)
		return
	}

	// Get ALL students (not just those with grade reports)
	var students []*student.ProjectedStudent
	if schoolID != "" {
		students, err = s.Services.StudentSvc.ListForSchool(r.Context(), schoolID)
	} else {
		// Get all students across all schools
		res, err := s.Services.StudentSvc.ListStudents(r.Context(), 0, 1)
		if err != nil {
			s.errorPage(w, r, "Error fetching students", err)
			return
		}
		students = res.Students
	}
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	studentsByID := make(map[string]*student.ProjectedStudent)
	for _, st := range students {
		studentsByID[fmt.Sprintf("%d", st.ID)] = st
	}

	// Get school names
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=grade_completeness_%s.csv", time.Now().Format("2006-01-02")))
	cw := csv.NewWriter(w)
	defer cw.Flush()

	// Build header
	header := []string{"Student ID", "Student LRN", "First Name", "Last Name", "School", "Grade Level", "Status", "Created Date"}
	header = append(header, schoolYears...)
	header = append(header, "Total")
	_ = cw.Write(header)

	// Write rows for ALL students
	for _, st := range students {
		studentID := fmt.Sprintf("%d", st.ID)
		yearCounts := data[studentID] // Will be nil/empty if student has no records

		lrn := st.StudentID
		firstName := st.FirstName
		lastName := st.LastName
		schoolName := ""
		gradeLevel := fmt.Sprintf("%d", st.Grade)
		status := "Inactive"
		if st.Active {
			status = "Active"
		}
		createdDate := ""

		if sid, err := strconv.ParseUint(st.SchoolID, 10, 64); err == nil {
			schoolName = schoolMap[sid]
		}
		if !st.CreatedAt.IsZero() {
			createdDate = st.CreatedAt.Format("2006-01-02")
		}

		row := []string{studentID, lrn, firstName, lastName, schoolName, gradeLevel, status, createdDate}
		total := 0
		for _, schoolYear := range schoolYears {
			count := yearCounts[schoolYear]
			total += count
			if count > 0 {
				row = append(row, fmt.Sprintf("%d", count))
			} else {
				row = append(row, "")
			}
		}
		row = append(row, fmt.Sprintf("%d", total))
		_ = cw.Write(row)
	}
}

// adminHealthCompletenessCSV streams a CSV of health assessment completeness by student and quarter/year
func (s *Server) adminHealthCompletenessCSV(w http.ResponseWriter, r *http.Request) {
	schoolID := r.URL.Query().Get("school_id")

	data, quarterYears, err := s.Services.StudentSvc.GetHealthAssessmentCompletenessReport(r.Context(), schoolID)
	if err != nil {
		s.errorPage(w, r, "Error fetching health assessment completeness report", err)
		return
	}

	// Get ALL students (not just those with health assessments)
	var students []*student.ProjectedStudent
	if schoolID != "" {
		students, err = s.Services.StudentSvc.ListForSchool(r.Context(), schoolID)
	} else {
		// Get all students across all schools
		res, err := s.Services.StudentSvc.ListStudents(r.Context(), 0, 1)
		if err != nil {
			s.errorPage(w, r, "Error fetching students", err)
			return
		}
		students = res.Students
	}
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	studentsByID := make(map[string]*student.ProjectedStudent)
	for _, st := range students {
		studentsByID[fmt.Sprintf("%d", st.ID)] = st
	}

	// Get school names
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=health_completeness_%s.csv", time.Now().Format("2006-01-02")))
	cw := csv.NewWriter(w)
	defer cw.Flush()

	// Build header with quarter/year columns (e.g., "2024-Q1", "2024-Q2")
	header := []string{"Student ID", "Student LRN", "First Name", "Last Name", "School", "Grade Level", "Status", "Created Date"}
	header = append(header, quarterYears...)
	header = append(header, "Total")
	_ = cw.Write(header)

	// Write rows for ALL students
	for _, st := range students {
		studentID := fmt.Sprintf("%d", st.ID)
		quarterYearCounts := data[studentID] // Will be nil/empty if student has no records

		lrn := st.StudentID
		firstName := st.FirstName
		lastName := st.LastName
		schoolName := ""
		gradeLevel := fmt.Sprintf("%d", st.Grade)
		status := "Inactive"
		if st.Active {
			status = "Active"
		}
		createdDate := ""

		if sid, err := strconv.ParseUint(st.SchoolID, 10, 64); err == nil {
			schoolName = schoolMap[sid]
		}
		if !st.CreatedAt.IsZero() {
			createdDate = st.CreatedAt.Format("2006-01-02")
		}

		row := []string{studentID, lrn, firstName, lastName, schoolName, gradeLevel, status, createdDate}
		total := 0
		for _, quarterYear := range quarterYears {
			count := quarterYearCounts[quarterYear]
			total += count
			if count > 0 {
				row = append(row, fmt.Sprintf("%d", count))
			} else {
				row = append(row, "")
			}
		}
		row = append(row, fmt.Sprintf("%d", total))
		_ = cw.Write(row)
	}
}

// adminFeedingCompletenessCSV streams a CSV of feeding completeness by student and quarter/year
func (s *Server) adminFeedingCompletenessCSV(w http.ResponseWriter, r *http.Request) {
	schoolID := r.URL.Query().Get("school_id")

	data, quarterYears, err := s.Services.StudentSvc.GetFeedingCompletenessReport(r.Context(), schoolID)
	if err != nil {
		s.errorPage(w, r, "Error fetching feeding completeness report", err)
		return
	}

	// Get ALL students (not just those with feedings)
	var students []*student.ProjectedStudent
	if schoolID != "" {
		students, err = s.Services.StudentSvc.ListForSchool(r.Context(), schoolID)
	} else {
		// Get all students across all schools
		res, err := s.Services.StudentSvc.ListStudents(r.Context(), 0, 1)
		if err != nil {
			s.errorPage(w, r, "Error fetching students", err)
			return
		}
		students = res.Students
	}
	if err != nil {
		s.errorPage(w, r, "Error fetching students", err)
		return
	}

	studentsByID := make(map[string]*student.ProjectedStudent)
	for _, st := range students {
		studentsByID[fmt.Sprintf("%d", st.ID)] = st
	}

	// Get school names
	schoolMap, err := s.Services.SchoolSvc.MapSchoolsByID(r.Context())
	if err != nil {
		s.errorPage(w, r, "Error fetching schools", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=feeding_completeness_%s.csv", time.Now().Format("2006-01-02")))
	cw := csv.NewWriter(w)
	defer cw.Flush()

	// Build header with quarter/year columns (e.g., "2024-Q1", "2024-Q2")
	header := []string{"Student ID", "Student LRN", "First Name", "Last Name", "School", "Grade Level", "Status", "Created Date"}
	header = append(header, quarterYears...)
	header = append(header, "Total")
	_ = cw.Write(header)

	// Write rows for ALL students
	for _, st := range students {
		studentID := fmt.Sprintf("%d", st.ID)
		quarterYearCounts := data[studentID] // Will be nil/empty if student has no records

		lrn := st.StudentID
		firstName := st.FirstName
		lastName := st.LastName
		schoolName := ""
		gradeLevel := fmt.Sprintf("%d", st.Grade)
		status := "Inactive"
		if st.Active {
			status = "Active"
		}
		createdDate := ""

		if sid, err := strconv.ParseUint(st.SchoolID, 10, 64); err == nil {
			schoolName = schoolMap[sid]
		}
		if !st.CreatedAt.IsZero() {
			createdDate = st.CreatedAt.Format("2006-01-02")
		}

		row := []string{studentID, lrn, firstName, lastName, schoolName, gradeLevel, status, createdDate}
		total := 0
		for _, quarterYear := range quarterYears {
			count := quarterYearCounts[quarterYear]
			total += count
			if count > 0 {
				row = append(row, fmt.Sprintf("%d", count))
			} else {
				row = append(row, "")
			}
		}
		row = append(row, fmt.Sprintf("%d", total))
		_ = cw.Write(row)
	}
}
