package student

import (
	"context"
	"database/sql"
	"embed"
	_ "embed"
	"fmt"
	"geevly/gen/go/eda"
	"geevly/internal/infrastructure"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Howard3/gosignal"
	"github.com/Howard3/gosignal/drivers/snapshots"

	src "github.com/Howard3/gosignal/sourcing"
)

const MaxPageSize = 100

//go:embed migrations/*.sql
var migrations embed.FS

// ProjectedStudent - what information should be returned from a projected student
type ProjectedStudent struct {
	ID                     uint
	FirstName              string
	LastName               string
	SchoolID               string
	DateOfBirth            time.Time
	StudentID              string
	Grade                  uint
	Version                uint
	Active                 bool
	Age                    uint
	ProfilePhotoID         string
	EligibleForSponsorship bool
	QRCode                 string
	CreatedAt              time.Time
}

// Add this new struct for filter options
type StudentListFilters struct {
	ActiveOnly                 bool
	EligibleForSponsorshipOnly bool
	SchoolIDs                  []uint64
	StudentIDs                 []string
	MinBirthDate               *time.Time
	MaxBirthDate               *time.Time
	NameSearch                 string
	// UseRange selects LIMIT RangeLimit OFFSET RangeOffset instead of a page.
	UseRange    bool
	RangeOffset uint
	RangeLimit  uint
}

// Add these new types
type SponsorshipProjection struct {
	StudentID     string    `db:"student_id"`
	SponsorID     string    `db:"sponsor_id"`
	StartDate     time.Time `db:"start_date"`
	EndDate       time.Time `db:"end_date"`
	PaymentID     string    `db:"payment_id"`
	PaymentAmount float64   `db:"payment_amount"`
}

// Repository incorporates the methods for persisting and loading student aggregates and projections
type Repository interface {
	upsertStudent(student *Aggregate) error
	upsertStudentProfilePhoto(student *Aggregate) error
	upsertFeedingEventProjection(student *Aggregate) error
	saveEvents(ctx context.Context, evts []gosignal.Event) error
	loadStudent(ctx context.Context, id uint64) (*Aggregate, error)
	CountStudents(ctx context.Context, filters StudentListFilters) (uint, error)
	ListStudents(ctx context.Context, limit, page uint, filters StudentListFilters) ([]*ProjectedStudent, error)
	ListStudentsForSchool(ctx context.Context, schoolID string) ([]*ProjectedStudent, error)
	GetNewID(ctx context.Context) (uint64, error)
	getEventHistory(ctx context.Context, id uint64) ([]gosignal.Event, error)
	insertStudentCode(ctx context.Context, id uint64, code []byte) error
	getStudentIDByCode(ctx context.Context, code []byte) (uint64, error)
	getStudentIDByStudentSchoolID(ctx context.Context, studentSchoolID string) (uint64, error)
	getEvent(ctx context.Context, id, version uint64) (*gosignal.Event, error)
	QueryFeedingHistory(ctx context.Context, query FeedingHistoryQuery) (*StudentFeedingProjections, error)
	GetCurrentSponsorships(ctx context.Context, sponsorID string) ([]*SponsorshipProjection, error)
	upsertSponsorshipProjections(student *Aggregate) error
	GetAllSponsorshipsByID(ctx context.Context, sponsorID string) ([]*SponsorshipProjection, error)
	CountFeedingEventsInPeriod(ctx context.Context, studentID string, startDate, endDate time.Time) (int64, error)
	GetFeedingEventsForSponsorships(ctx context.Context, sponsorships []*SponsorshipProjection, limit, page uint) ([]*SponsorFeedingEvent, int64, error)
	GetAllCurrentSponsorships(ctx context.Context) ([]*SponsorshipProjection, error)
	GetAllFeedingEvents(ctx context.Context, limit, page uint) ([]*SponsorFeedingEvent, int64, error)
	getStudentByStudentAndSchoolID(ctx context.Context, studentSchoolID, schoolID string) (uint64, error)
	updateAllHealthProjectionsForStudent(*Aggregate) error
	updateAllGradeProjectionsForStudent(*Aggregate) error
	GetHealthAssessments(ctx context.Context, schoolID string, from, to time.Time) ([]*ProjectedStudentHealth, error)
	GetGrades(ctx context.Context, schoolID string, from, to time.Time) ([]*ProjectedStudentGrade, error)
	GetGradeCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error)
	GetHealthAssessmentCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error)
	GetFeedingCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error)
	GetDomainEvents(ctx context.Context, limit, offset uint, eventTypeFilter, aggregateIDFilter string, startDate, endDate *time.Time) ([]DomainEvent, uint, error)
	GetEventTypes(ctx context.Context) ([]string, error)
	GetEventStatistics(ctx context.Context) (*EventStatistics, error)
	CountAllFeedingEvents(ctx context.Context) (int64, error)
	RebuildStudentProjections(ctx context.Context) error
}

// source schema:
// CREATE TABLE IF NOT EXISTS student_feeding_projections (
//
//		student_id TEXT NOT NULL,
//	 feeding_id INT NOT NULL,
//		feeding_id INT NOT NULL,
//		school_id TEXT NOT NULL,
//		feeding_timestamp TIMESTAMPTZ NOT NULL,
//		PRIMARY KEY(student_id, feeding_id)
//
// );
type ProjectedFeedingEvent struct {
	StudentID       string
	FeedingID       uint64
	SchoolID        string
	FeedingDateTime time.Time
	FeedingImageID  string
}

// sqlRepository is the implementation of the Repository interface using SQL
type sqlRepository struct {
	db            *sql.DB
	eventSourcing *src.Repository
	queue         gosignal.Queue
}

// NewRepository creates a new instance of the sqlRepository
func NewRepository(conn infrastructure.SQLConnection, queue gosignal.Queue) Repository {
	db, err := conn.Open()
	if err != nil {
		panic(fmt.Errorf("failed to open database: %w", err))
	}

	repo := &sqlRepository{db: db}

	if err := infrastructure.MigrateSQLDatabase(`student`, string(conn.Type), db, migrations); err != nil {
		panic(fmt.Errorf("failed to migrate database: %w", err))
	}

	repo.queue = queue
	repo.setupEventSourcing(conn)
	repo.updateProjections(context.Background()) // TODO: consider bubbling up the context further

	return repo
}

func (r *sqlRepository) updateProjections(ctx context.Context) {
	slog.Info("updating projections")
	whatToUpdate := r.checkForProjectionUpdates()
	if len(whatToUpdate) == 0 {
		slog.Info("no projections to update")
		return
	}

	toClear := []string{}

	for _, v := range whatToUpdate {
		known := true
		switch v {
		case "student_projections":
			r.updateStudentProjections()
		case "student_feeding_projections":
			go r.rebuildStudentFeedingProjections(ctx)
		case "student_health_projections":
			go r.rebuildStudentHealthProjections(ctx)
		case "student_grade_projections":
			go r.rebuildStudentGradeProjections(ctx)
		default:
			slog.Error("unknown projection to update", "projection", v)
			known = false
		}

		if known {
			toClear = append(toClear, v)
		}
	}

	r.clearProjectionUpdates(toClear)
}

type ProjectedStudentGrade struct {
	StudentID              string
	SchoolID               string
	TestDate               time.Time
	Grade                  int
	SchoolYear             sql.NullString
	GradingPeriod          sql.NullString
	AssociatedBulkUploadID string
}

// DomainEvent represents a raw event from the event store
type DomainEvent struct {
	Type        string
	AggregateID string
	Version     int
	Timestamp   time.Time
	Data        []byte
}

// EventStatistics represents aggregate statistics about events
type EventStatistics struct {
	TotalEvents      uint
	EventsByType     map[string]uint
	OldestEventTime  time.Time
	NewestEventTime  time.Time
	UniqueAggregates uint
}

// GetGrades returns grades filtered by school and date range
func (r *sqlRepository) GetGrades(ctx context.Context, schoolID string, from, to time.Time) ([]*ProjectedStudentGrade, error) {
	args := []any{}
	wheres := []string{}
	if schoolID != "" {
		wheres = append(wheres, "school_id = ?")
		args = append(args, schoolID)
	}
	if !from.IsZero() {
		wheres = append(wheres, "date(test_date) >= date(?)")
		args = append(args, from.Format("2006-01-02"))
	}
	if !to.IsZero() {
		wheres = append(wheres, "date(test_date) <= date(?)")
		args = append(args, to.Format("2006-01-02"))
	}
	q := "SELECT student_id, school_id, test_date, grade, school_year, grading_period, associated_bulk_upload_id FROM student_grade_projections"
	if len(wheres) > 0 {
		q += " WHERE " + strings.Join(wheres, " AND ")
	}
	q += " ORDER BY test_date DESC"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query grades: %w", err)
	}
	defer rows.Close()
	var res []*ProjectedStudentGrade
	for rows.Next() {
		var p ProjectedStudentGrade
		var testDate sql.NullString
		if err := rows.Scan(&p.StudentID, &p.SchoolID, &testDate, &p.Grade, &p.SchoolYear, &p.GradingPeriod, &p.AssociatedBulkUploadID); err != nil {
			return nil, fmt.Errorf("scan grade: %w", err)
		}
		// parse test date
		dateStr := testDate.String
		parsed := time.Time{}
		if dateStr != "" {
			layouts := []string{
				"2006-01-02 15:04:05-07:00",
				time.RFC3339,
				"2006-01-02 15:04:05Z07:00",
				"2006-01-02",
			}
			for _, layout := range layouts {
				if t, err := time.Parse(layout, dateStr); err == nil {
					parsed = t
					break
				}
			}
			if parsed.IsZero() {
				parsed = r.parseDate(dateStr)
			}
		}
		p.TestDate = parsed
		res = append(res, &p)
	}
	return res, nil
}

// convertGradesToProjections - converts all grades on a student aggregate to a slice of projections
func (r *sqlRepository) convertGradesToProjections(student *Aggregate) []ProjectedStudentGrade {
	projections := make([]ProjectedStudentGrade, 0)
	for _, grade := range student.data.GradeHistory {
		year := int(grade.TestDate.Year)
		month := int(grade.TestDate.Month)
		day := int(grade.TestDate.Day)
		testDate := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		projection := ProjectedStudentGrade{
			StudentID:              student.GetID(),
			SchoolID:               student.data.SchoolId,
			TestDate:               testDate,
			Grade:                  int(grade.Grade),
			SchoolYear:             sql.NullString{String: grade.SchoolYear, Valid: true},
			GradingPeriod:          sql.NullString{String: grade.GradingPeriod, Valid: true},
			AssociatedBulkUploadID: grade.AssociatedBulkUploadId,
		}
		projections = append(projections, projection)
	}
	return projections
}

func (r *sqlRepository) rebuildStudentGradeProjections(ctx context.Context) error {
	slog.Info("updating student grade projections")

	ids := r.getUniqueIDsForAggregates()
	projections := make([]ProjectedStudentGrade, 0)

	slog.Info("grade import: loading students ", "count", len(ids))

	for _, id := range ids {
		slog.Info("grade import: loading student", "id", id, "projection_count", len(projections))
		student, err := r.loadStudent(ctx, id)
		if err != nil {
			slog.Error("failed to get student by ID", "id", id, "error", err)
			continue
		}

		projections = append(projections, r.convertGradesToProjections(student)...)
	}

	slog.Info("grade import: projections", "count", len(projections))

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		panic(fmt.Errorf("failed to begin transaction: %w", err))
	}

	defer func() {
		slog.Info("cleaning up transaction", "error", err)

		if err != nil {
			slog.Error("rolling back transaction", "error", err)
			tx.Rollback()
			return
		} else {
			slog.Info("committing transaction")
			tx.Commit()
		}
	}()

	slog.Info("deleting student grade projections")
	query := `DELETE FROM student_grade_projections`
	if _, err = tx.Exec(query); err != nil {
		panic(fmt.Errorf("failed to delete student grade projections: %w", err))
	}

	slog.Info("Updating student grade projections", "count", len(projections))

	for _, projection := range projections {
		slog.Info("Updating student grade projection", "student_id", projection.StudentID)
		if err = r.insertStudentGradeProjection(tx, projection); err != nil {
			slog.Error("failed to insert student grade projection", "student_id", projection.StudentID, "error", err)
			continue
		}
	}

	if err = tx.Commit(); err != nil {
		panic(fmt.Errorf("failed to commit transaction: %w", err))
	}

	return nil
}

func (r *sqlRepository) insertStudentGradeProjection(tx *sql.Tx, pge ProjectedStudentGrade) error {
	query := `INSERT INTO student_grade_projections
		(student_id, school_id, test_date, grade, school_year, grading_period, associated_bulk_upload_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (student_id, associated_bulk_upload_id) DO NOTHING;
	`

	slog.Info("inserting student grade projection", "student_id", pge.StudentID, "school_id", pge.SchoolID, "test_date", pge.TestDate, "grade", pge.Grade, "school_year", pge.SchoolYear, "grading_period", pge.GradingPeriod, "associated_bulk_upload_id", pge.AssociatedBulkUploadID)
	_, err := tx.Exec(query, pge.StudentID, pge.SchoolID, pge.TestDate, pge.Grade, pge.SchoolYear, pge.GradingPeriod, pge.AssociatedBulkUploadID)
	if err != nil {
		return fmt.Errorf("failed to insert student grade projection: %w", err)
	}

	return nil
}

func (r *sqlRepository) updateAllGradeProjectionsForStudent(student *Aggregate) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if err != nil {
			slog.Error("rolling back transaction", "error", err)
			tx.Rollback()
		} else {
			tx.Commit()
		}
	}()

	slog.Info("deleting student grade projections", "student_id", student.GetID())
	query := `DELETE FROM student_grade_projections WHERE student_id = ?`
	if _, err = tx.Exec(query, student.GetID()); err != nil {
		return fmt.Errorf("failed to delete student grade projections: %w", err)
	}

	slog.Info("inserting student grade projections", "student_id", student.GetID())
	projections := r.convertGradesToProjections(student)
	for _, projection := range projections {
		if err = r.insertStudentGradeProjection(tx, projection); err != nil {
			return fmt.Errorf("failed to insert student grade projection: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

type ProjectedStudentHealth struct {
	StudentID              string
	SchoolID               string
	AssessmentDate         time.Time
	HeightCM               float32
	WeightKG               float32
	BMI                    sql.NullFloat64
	NutritionalStatus      sql.NullString
	AssociatedBulkUploadID string
}

// GetHealthAssessments returns health assessments filtered by school and date range
func (r *sqlRepository) GetHealthAssessments(ctx context.Context, schoolID string, from, to time.Time) ([]*ProjectedStudentHealth, error) {
	var args []any
	var wheres []string
	if schoolID != "" {
		wheres = append(wheres, "school_id = ?")
		args = append(args, schoolID)
	}
	// Compare using SQLite's date() function to avoid timezone / type issues
	if !from.IsZero() {
		wheres = append(wheres, "date(assessment_date) >= date(?)")
		args = append(args, from.Format("2006-01-02"))
	}
	if !to.IsZero() {
		wheres = append(wheres, "date(assessment_date) <= date(?)")
		args = append(args, to.Format("2006-01-02"))
	}
	q := "SELECT student_id, school_id, assessment_date, height_cm, weight_kg, bmi, nutritional_status, associated_bulk_upload_id FROM student_health_projections"
	if len(wheres) > 0 {
		q += " WHERE " + strings.Join(wheres, " AND ")
	}
	q += " ORDER BY assessment_date DESC"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query health assessments: %w", err)
	}
	defer rows.Close()
	var res []*ProjectedStudentHealth
	for rows.Next() {
		var p ProjectedStudentHealth
		var assessmentDate sql.NullString
		var height, weight float64
		if err := rows.Scan(&p.StudentID, &p.SchoolID, &assessmentDate, &height, &weight, &p.BMI, &p.NutritionalStatus, &p.AssociatedBulkUploadID); err != nil {
			return nil, fmt.Errorf("scan health assessment: %w", err)
		}
		// Parse assessment date with multiple layouts
		parsed := time.Time{}
		dateStr := assessmentDate.String
		if dateStr != "" {
			layouts := []string{
				"2006-01-02 15:04:05-07:00",
				time.RFC3339,
				"2006-01-02 15:04:05Z07:00",
				"2006-01-02",
			}
			for _, layout := range layouts {
				if t, err := time.Parse(layout, dateStr); err == nil {
					parsed = t
					break
				}
			}
			if parsed.IsZero() {
				// Fallback to the existing simple date parser
				parsed = r.parseDate(dateStr)
			}
		}
		p.AssessmentDate = parsed
		p.HeightCM = float32(height)
		p.WeightKG = float32(weight)
		res = append(res, &p)
	}
	return res, nil
}

// convertHealthReportsToProjections - converts the health reports to a projection
func (r *sqlRepository) convertHealthReportsToProjections(student *Aggregate) []ProjectedStudentHealth {
	projections := make([]ProjectedStudentHealth, 0)
	for _, report := range student.GetHealthAssessments() {
		projection := ProjectedStudentHealth{
			StudentID:              student.GetID(),
			SchoolID:               student.data.SchoolId,
			AssessmentDate:         report.AssessmentDate,
			HeightCM:               report.HeightCm,
			WeightKG:               report.WeightKg,
			AssociatedBulkUploadID: report.AssociatedBulkUploadId,
			NutritionalStatus:      sql.NullString{String: report.NutritionalStatus().String()},
			BMI:                    sql.NullFloat64{Float64: float64(report.BMI()), Valid: true},
		}

		projections = append(projections, projection)
	}

	return projections
}

func (r *sqlRepository) rebuildStudentHealthProjections(ctx context.Context) (err error) {
	slog.Info("updating student health projections")

	ids := r.getUniqueIDsForAggregates()
	projections := make([]ProjectedStudentHealth, 0)

	slog.Info("loading student health reports", "count", len(ids))

	for _, id := range ids {
		student, err := r.loadStudent(ctx, id)
		if err != nil {
			return fmt.Errorf("failed to load student: %w", err)
		}

		newProjections := r.convertHealthReportsToProjections(student)
		projections = append(projections, newProjections...)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		panic(fmt.Errorf("failed to begin transaction: %w", err))
	}

	defer func() {
		slog.Info("cleaning up transaction", "error", err)

		if err != nil {
			slog.Error("rolling back transaction", "error", err)
			tx.Rollback()
			return
		} else {
			slog.Info("committing transaction")
			tx.Commit()
		}
	}()

	slog.Info("deleting student health projections")
	query := `DELETE FROM student_health_projections`
	if _, err = tx.Exec(query); err != nil {
		panic(fmt.Errorf("failed to delete student health projections: %w", err))
	}

	slog.Info("Updating student health projections", "count", len(projections))

	for _, projection := range projections {
		slog.Info("Updating student health projection", "student_id", projection.StudentID)

		if err = r.insertStudentHealthProjection(tx, projection); err != nil {
			slog.Error("failed to insert student health projection", "student_id", projection.StudentID, "error", err)
			return fmt.Errorf("failed to insert student health projection: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

func (r *sqlRepository) insertStudentHealthProjection(tx *sql.Tx, phe ProjectedStudentHealth) error {
	query := `INSERT INTO student_health_projections
		(student_id, school_id, assessment_date, height_cm, weight_kg, bmi, nutritional_status, associated_bulk_upload_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (student_id, associated_bulk_upload_id) DO NOTHING;
	`

	bmi := phe.BMI.Float64
	nutritionalStatus := phe.NutritionalStatus.String

	slog.Info("inserting student health projection", "student_id", phe.StudentID, "school_id", phe.SchoolID, "assessment_date", phe.AssessmentDate, "height_cm", phe.HeightCM, "weight_kg", phe.WeightKG, "bmi", bmi, "nutritional_status", nutritionalStatus, "associated_bulk_upload_id", phe.AssociatedBulkUploadID)

	_, err := tx.Exec(query, phe.StudentID, phe.SchoolID, phe.AssessmentDate, phe.HeightCM, phe.WeightKG, bmi, nutritionalStatus, phe.AssociatedBulkUploadID)
	if err != nil {
		return fmt.Errorf("failed to insert student health projection: %w", err)
	}

	return nil
}

func (r *sqlRepository) updateAllHealthProjectionsForStudent(student *Aggregate) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if err != nil {
			slog.Error("rolling back transaction", "error", err)
			tx.Rollback()
		} else {
			tx.Commit()
		}
	}()

	// first delete all health projections for the student
	slog.Info("deleting student health projections", "student_id", student.GetID())
	query := `DELETE FROM student_health_projections WHERE student_id = ?`
	if _, err = tx.Exec(query, student.GetID()); err != nil {
		return fmt.Errorf("failed to delete student health projections: %w", err)
	}

	slog.Info("inserting student health projections", "student_id", student.GetID())
	projections := r.convertHealthReportsToProjections(student)
	for _, projection := range projections {
		if err = r.insertStudentHealthProjection(tx, projection); err != nil {
			return fmt.Errorf("failed to insert student health projection: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// rebuildStudentFeedingProjections - completely rebuilds the student feeding projections
// NOTE: this is a very expensive operation and should only be used in exceptional circumstances
func (r *sqlRepository) rebuildStudentFeedingProjections(ctx context.Context) (err error) {
	slog.Info("updating student feeding projections")

	ids := r.getUniqueIDsForAggregates()
	projections := make([]ProjectedFeedingEvent, 0)

	slog.Info("loading student feeding reports", "count", len(ids))

	// populate the projections; this is necessary to do prior to starting the transaction because
	// the loadStudent method may make it's own inserts (snapshotting); transactions will be blocking.
	for _, id := range ids {
		student, err := r.loadStudent(ctx, id)
		if err != nil {
			return fmt.Errorf("failed to load student: %w", err)
		}

		for _, report := range student.data.FeedingReport {
			// BUG: doesn't consider the school at the time of feeding, just the current student state.
			timestamp := time.Unix(int64(report.UnixTimestamp), 0)
			projection := ProjectedFeedingEvent{
				StudentID:       student.GetID(),
				FeedingID:       report.GetUnixTimestamp(),
				SchoolID:        student.data.SchoolId,
				FeedingDateTime: timestamp,
				FeedingImageID:  report.FileId,
			}

			projections = append(projections, projection)
		}
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		panic(fmt.Errorf("failed to begin transaction: %w", err))
	}

	defer func() {
		if err != nil {
			slog.Error("rolling back transaction", "error", err)
			tx.Rollback()
		} else {
			tx.Commit()
		}
	}()

	slog.Info("deleting student feeding projections")

	// delete all feeding projections since we're doing a full update
	query := `DELETE FROM student_feeding_projections`
	if _, err := tx.Exec(query); err != nil {
		panic(fmt.Errorf("failed to delete student feeding projections: %w", err))
	}

	slog.Info("Updating student feeding projections", "count", len(ids))

	for _, projection := range projections {
		slog.Info("inserting feeding projection", "student_id", projection.StudentID, "feeding_id", projection.FeedingID, "feeding_image_id", projection.FeedingImageID)
		if err := r.insertFeedingProjection(tx, projection); err != nil {
			return fmt.Errorf("failed to insert feeding projection: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("failed to commit transaction: %w", err)
		}

		tx, err = r.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("failed to begin transaction: %w", err)
		}
	}

	return nil
}

// insertFeedingProjection - inserts a feeding projection into the database
func (r *sqlRepository) insertFeedingProjection(tx *sql.Tx, pfe ProjectedFeedingEvent) error {
	query := `INSERT INTO student_feeding_projections
		(student_id, feeding_id, school_id, feeding_timestamp, feeding_image_id)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (student_id, feeding_id) DO NOTHING;
	`

	_, err := tx.Exec(query, pfe.StudentID, pfe.FeedingID, pfe.SchoolID, pfe.FeedingDateTime, pfe.FeedingImageID)
	if err != nil {
		return fmt.Errorf("failed to insert student feeding projection: %w", err)
	}

	return nil
}

// upsertFeedingEventProjection - persists the feeding event projection to the database
func (r *sqlRepository) upsertFeedingEventProjection(student *Aggregate) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if err != nil {
			tx.Rollback()
		} else {
			tx.Commit()
		}
	}()

	// BUG: doesn't consider the school at the time of feeding, just the current student state.
	pfe := ProjectedFeedingEvent{
		StudentID:       student.GetID(),
		FeedingID:       student.data.FeedingReport[len(student.data.FeedingReport)-1].GetUnixTimestamp(),
		SchoolID:        student.data.SchoolId,
		FeedingDateTime: time.Unix(int64(student.data.FeedingReport[len(student.data.FeedingReport)-1].UnixTimestamp), 0),
		FeedingImageID:  student.data.FeedingReport[len(student.data.FeedingReport)-1].FileId,
	}

	if err := r.insertFeedingProjection(tx, pfe); err != nil {
		return fmt.Errorf("failed to insert feeding projection: %w", err)
	}

	return nil
}

func (r *sqlRepository) updateStudentProjections() {
	if err := r.RebuildStudentProjections(context.Background()); err != nil {
		panic(err)
	}
}

// RebuildStudentProjections reloads every student aggregate from the event store
// and force-upserts student_projections. Safe to run as maintenance after bulk
// import races or schema/projection logic changes.
func (r *sqlRepository) RebuildStudentProjections(ctx context.Context) error {
	slog.Info("rebuilding student projections")

	ids := r.getUniqueIDsForAggregates()
	slog.Info("rebuilding student projections", "count", len(ids))

	var firstErr error
	repaired := 0
	for _, id := range ids {
		student, err := r.loadStudent(ctx, id)
		if err != nil {
			slog.Error("failed to load student during projection rebuild", "id", id, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("failed to load student %d: %w", id, err)
			}
			continue
		}

		if err := r.upsertStudentForced(student); err != nil {
			slog.Error("failed to upsert student during projection rebuild", "id", id, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("failed to upsert student %d: %w", id, err)
			}
			continue
		}
		repaired++
	}

	slog.Info("finished rebuilding student projections", "repaired", repaired, "total", len(ids))
	return firstErr
}

func (r *sqlRepository) getUniqueIDsForAggregates() []uint64 {
	ids := []uint64{}
	query := `SELECT DISTINCT aggregate_id FROM student_events`

	rows, err := r.db.Query(query)
	if err != nil {
		panic(fmt.Errorf("get unique IDs for aggregates: %w", err))
	}
	defer rows.Close()

	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			panic(fmt.Errorf("scan unique ID: %w", err))
		}

		ids = append(ids, id)
	}

	return ids
}

func (r *sqlRepository) checkForProjectionUpdates() []string {
	whatToUpdate := []string{}
	query := `SELECT what from student_projection_updates`

	rows, err := r.db.Query(query)
	if err != nil {
		panic(fmt.Errorf("failed to check for projection updates: %w", err))
	}
	defer rows.Close()

	for rows.Next() {
		var what string
		if err := rows.Scan(&what); err != nil {
			panic(fmt.Errorf("failed to scan projection update: %w", err))
		}

		whatToUpdate = append(whatToUpdate, what)
	}

	return whatToUpdate
}

func (r *sqlRepository) clearProjectionUpdates(toClear []string) {
	slog.Info("clearing projection updates", "what", toClear)

	for _, what := range toClear {
		query := `DELETE FROM student_projection_updates WHERE what = ?`
		if _, err := r.db.Exec(query, what); err != nil {
		}
	}
}

// GetNewID - returns a new unique ID
// given the table structure
// get the next ID for the given type
func (r *sqlRepository) GetNewID(ctx context.Context) (uint64, error) {
	const typ = "student"
	query := `INSERT INTO aggregate_id_tracking (type, next_id)
		VALUES (?, 1)
		ON CONFLICT (type) DO UPDATE SET next_id = aggregate_id_tracking.next_id + 1
		RETURNING next_id;
	`

	var id uint64
	if err := r.db.QueryRowContext(ctx, query, typ).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to get new ID: %w", err)
	}

	return id, nil
}

func (r *sqlRepository) setupEventSourcing(conn infrastructure.SQLConnection) {
	repoOptions := []src.NewRepoOptions{
		src.WithEventStore(conn.GetSourcingConnection(r.db, "student_events")),
		src.WithQueue(r.queue),
		src.WithSnapshotStrategy(&snapshots.VersionIntervalStrategy{
			EveryNth: 10,
			Store: snapshots.SQLStore{
				DB:        r.db,
				TableName: "student_snapshots",
			},
		}),
	}

	r.eventSourcing = src.NewRepository(repoOptions...)
}

// SaveEvents - persists the generated events to the event store
func (r *sqlRepository) saveEvents(ctx context.Context, evts []gosignal.Event) error {
	return r.eventSourcing.Store(ctx, evts)
}

func (r *sqlRepository) CountStudents(ctx context.Context, filters StudentListFilters) (uint, error) {
	query := `SELECT COUNT(*) FROM student_projections`
	where := []string{}
	args := []interface{}{}

	if filters.ActiveOnly {
		where = append(where, "active = true")
	}

	if filters.EligibleForSponsorshipOnly {
		where = append(where, "eligible_for_sponsorship = true AND (max_sponsorship_date <= CURRENT_TIMESTAMP OR max_sponsorship_date IS NULL)")
	}

	if len(filters.SchoolIDs) > 0 {
		placeholders := make([]string, len(filters.SchoolIDs))
		for i, id := range filters.SchoolIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, fmt.Sprintf("school_id IN (%s)", strings.Join(placeholders, ",")))
	}

	if filters.MinBirthDate != nil {
		where = append(where, "date_of_birth <= ?")
		args = append(args, filters.MinBirthDate)
	}

	if filters.MaxBirthDate != nil {
		where = append(where, "date_of_birth >= ?")
		args = append(args, filters.MaxBirthDate)
	}

	if filters.NameSearch != "" {
		where = append(where, "(LOWER(first_name) LIKE ? OR LOWER(last_name) LIKE ? OR LOWER(student_id) LIKE ?)")
		searchTerm := "%" + strings.ToLower(filters.NameSearch) + "%"
		args = append(args, searchTerm, searchTerm, searchTerm)
	}

	if len(filters.StudentIDs) > 0 {
		placeholders := make([]string, len(filters.StudentIDs))
		for i, id := range filters.StudentIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, fmt.Sprintf("id IN (%s)", strings.Join(placeholders, ",")))
	}

	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}

	var count uint
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("failed to count students: %w", err)
	}

	return count, nil
}

func (r *sqlRepository) ListStudents(ctx context.Context, limit, page uint, filters StudentListFilters) ([]*ProjectedStudent, error) {
	baseQuery := `SELECT
		sp.id, sp.first_name, sp.last_name, sp.school_id, sp.date_of_birth, sp.student_id, sp.age, sp.grade, sp.version, sp.active,
		spp.file_id as profile_photo_id, sp.eligible_for_sponsorship, spl.code,
		se.timestamp as created_at
		FROM student_projections sp
		LEFT JOIN student_profile_photos spp ON sp.id = spp.id
        LEFT JOIN student_code_lookup spl on sp.id = spl.id
		LEFT JOIN student_events se ON sp.id = se.aggregate_id AND se.version = 1`

	where := []string{}
	args := []interface{}{}

	if filters.ActiveOnly {
		where = append(where, "sp.active = true")
	}

	if filters.EligibleForSponsorshipOnly {
		where = append(where, "sp.eligible_for_sponsorship = true AND (sp.max_sponsorship_date <= CURRENT_TIMESTAMP OR sp.max_sponsorship_date IS NULL)")
	}

	if len(filters.SchoolIDs) > 0 {
		placeholders := make([]string, len(filters.SchoolIDs))
		for i, id := range filters.SchoolIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, fmt.Sprintf("sp.school_id IN (%s)", strings.Join(placeholders, ",")))
	}

	if filters.MinBirthDate != nil {
		where = append(where, "sp.date_of_birth <= ?")
		args = append(args, filters.MinBirthDate)
	}

	if filters.MaxBirthDate != nil {
		where = append(where, "sp.date_of_birth >= ?")
		args = append(args, filters.MaxBirthDate)
	}

	if filters.NameSearch != "" {
		where = append(where, "(LOWER(sp.first_name) LIKE ? OR LOWER(sp.last_name) LIKE ? OR LOWER(sp.student_id) LIKE ?)")
		searchTerm := "%" + strings.ToLower(filters.NameSearch) + "%"
		args = append(args, searchTerm, searchTerm, searchTerm)
	}

	if len(filters.StudentIDs) > 0 {
		placeholders := make([]string, len(filters.StudentIDs))
		for i, id := range filters.StudentIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, fmt.Sprintf("sp.id IN (%s)", strings.Join(placeholders, ",")))
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
	}

	// last_name alone is not stable: students who share a surname would
	// move between pages. id is stored as text, so cast it for numeric order.
	baseQuery += " ORDER BY sp.last_name ASC, sp.first_name ASC, CAST(sp.id AS INTEGER) ASC"
	switch {
	case filters.UseRange:
		baseQuery += " LIMIT ? OFFSET ?"
		args = append(args, filters.RangeLimit, filters.RangeOffset)
	case limit > 0:
		var offset uint
		if page > 1 {
			offset = limit * (page - 1)
		}
		baseQuery += " LIMIT ? OFFSET ?"
		args = append(args, limit, offset)
	}

	rows, err := r.db.QueryContext(ctx, baseQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list students: %w", err)
	}
	defer rows.Close()

	students := []*ProjectedStudent{}
	for rows.Next() {
		student := &ProjectedStudent{}
		var dateOfBirth, studentID, profilePhotoID, qrCode sql.NullString
		var grade, age, createdAtUnix sql.NullInt64

		if err := rows.Scan(
			&student.ID,
			&student.FirstName,
			&student.LastName,
			&student.SchoolID,
			&dateOfBirth,
			&studentID,
			&age,
			&grade,
			&student.Version,
			&student.Active,
			&profilePhotoID,
			&student.EligibleForSponsorship,
			&qrCode,
			&createdAtUnix,
		); err != nil {
			return nil, fmt.Errorf("scan student: %w", err)
		}

		student.DateOfBirth = r.parseDate(dateOfBirth.String)
		student.StudentID = studentID.String
		student.Grade = uint(grade.Int64)
		student.Age = uint(age.Int64)
		student.ProfilePhotoID = profilePhotoID.String
		student.QRCode = qrCode.String
		if createdAtUnix.Valid {
			student.CreatedAt = time.Unix(createdAtUnix.Int64, 0)
		}

		students = append(students, student)
	}

	return students, nil
}

func (r *sqlRepository) parseDate(datestr string) time.Time {
	rx := regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})`)
	matches := rx.FindStringSubmatch(datestr)
	if len(matches) < 2 {
		return time.Time{}
	}

	t, err := time.Parse("2006-01-02", matches[1])
	if err != nil {
		return time.Time{}
	}

	return t
}

func (r *sqlRepository) deleteStudentProjection(id string) error {
	query := `DELETE FROM student_projections WHERE id = :id`
	_, err := r.db.Exec(query, sql.Named("id", id))
	if err != nil {
		return fmt.Errorf("when deleting student projection: %w", err)
	}
	return nil
}

// upsertStudent - persists the student projection to the database.
// Skips overwriting when an existing projection already has a newer version,
// so stale async handlers from bulk create/enroll cannot clobber a later SetStatus.
func (r *sqlRepository) upsertStudent(agg *Aggregate) error {
	return r.upsertStudentProjection(agg, false)
}

// upsertStudentForced overwrites the projection regardless of stored version.
// Used by full rebuilds/maintenance so corrupt same-version rows can be repaired.
func (r *sqlRepository) upsertStudentForced(agg *Aggregate) error {
	return r.upsertStudentProjection(agg, true)
}

func (r *sqlRepository) upsertStudentProjection(agg *Aggregate, force bool) error {
	if agg.data.IsDeleted {
		// ensure these projections are deleted
		return r.deleteStudentProjection(agg.GetID())
	}

	conflictClause := `ON CONFLICT (id) DO UPDATE SET
			first_name = excluded.first_name,
			last_name = excluded.last_name,
			school_id = excluded.school_id,
			date_of_birth = excluded.date_of_birth,
			version = excluded.version,
			active = excluded.active,
			student_id = excluded.student_id,
			age = excluded.age,
			grade = excluded.grade,
			eligible_for_sponsorship = excluded.eligible_for_sponsorship,
			max_sponsorship_date = excluded.max_sponsorship_date,
			updated_at = CURRENT_TIMESTAMP
		WHERE student_projections.version < excluded.version`

	if force {
		conflictClause = `ON CONFLICT (id) DO UPDATE SET
			first_name = excluded.first_name,
			last_name = excluded.last_name,
			school_id = excluded.school_id,
			date_of_birth = excluded.date_of_birth,
			version = excluded.version,
			active = excluded.active,
			student_id = excluded.student_id,
			age = excluded.age,
			grade = excluded.grade,
			eligible_for_sponsorship = excluded.eligible_for_sponsorship,
			max_sponsorship_date = excluded.max_sponsorship_date,
			updated_at = CURRENT_TIMESTAMP`
	}

	query := `INSERT INTO student_projections
		(id, first_name, last_name, school_id, date_of_birth, version, active, student_id, age, grade, eligible_for_sponsorship, max_sponsorship_date)
		VALUES (:id, :first_name, :last_name, :school_id, :date_of_birth, :version, :active, :student_id, :age, :grade, :eligible_for_sponsorship, :max_sponsorship_date)
		` + conflictClause + `;`

	active := agg.data.Status == eda.Student_ACTIVE
	dob := agg.data.DateOfBirth
	dateOfBirth := time.Date(int(dob.Year), time.Month(dob.Month), int(dob.Day), 0, 0, 0, 0, time.UTC)
	doe := agg.data.DateOfEnrollment
	age := agg.GetAge()
	var dateOfEnrollment sql.NullTime

	if doe != nil {
		dateOfEnrollment.Time = time.Date(int(doe.Year), time.Month(doe.Month), int(doe.Day), 0, 0, 0, 0, time.UTC)
		dateOfEnrollment.Valid = true
	}

	_, err := r.db.Exec(
		query,
		sql.Named("id", agg.ID),
		sql.Named("first_name", agg.data.FirstName),
		sql.Named("last_name", agg.data.LastName),
		sql.Named("school_id", agg.data.SchoolId),
		sql.Named("date_of_birth", dateOfBirth),
		sql.Named("version", agg.Version),
		sql.Named("active", active),
		sql.Named("student_id", agg.data.StudentSchoolId),
		sql.Named("age", age),
		sql.Named("grade", agg.data.GradeLevel),
		sql.Named("eligible_for_sponsorship", agg.data.EligibleForSponsorship),
		sql.Named("max_sponsorship_date", agg.MaxSponsorshipDate()),
	)

	if err != nil {
		return fmt.Errorf("failed to upsert student: %w", err)
	}

	return nil
}

// loadStudent - loads the student aggregate from the event store
func (r *sqlRepository) loadStudent(ctx context.Context, id uint64) (*Aggregate, error) {
	studentAgg := &Aggregate{}
	studentAgg.SetIDUint64(id)

	if err := r.eventSourcing.Load(ctx, studentAgg, nil); err != nil {
		return nil, fmt.Errorf("failed to load student events: %w", err)
	}

	return studentAgg, nil
}

// getEventHistory - returns the event history for a student aggregate
func (r *sqlRepository) getEventHistory(ctx context.Context, id uint64) ([]gosignal.Event, error) {
	cfg := src.NewRepoLoaderConfigurator().SkipSnapshot(true).Build()
	sID := fmt.Sprintf("%d", id)
	return r.eventSourcing.LoadEvents(ctx, sID, cfg)
}

// GetEvent returns a single event by ID and version
func (r *sqlRepository) getEvent(ctx context.Context, id, version uint64) (*gosignal.Event, error) {
	cfg := src.NewRepoLoaderConfigurator().SkipSnapshot(true).MinVersion(version).MaxVersion(version).Build()
	sID := fmt.Sprintf("%d", id)
	evts, err := r.eventSourcing.LoadEvents(ctx, sID, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to get event: %w", err)
	}

	if len(evts) == 0 {
		return nil, fmt.Errorf("event not found")
	}

	return &evts[0], nil
}

// insert code into lookup table
func (r *sqlRepository) insertStudentCode(ctx context.Context, id uint64, code []byte) error {
	query := `INSERT INTO student_code_lookup (id, code)
		VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET code = excluded.code;
	`

	_, err := r.db.Exec(query, id, code)
	if err != nil {
		return fmt.Errorf("failed to insert student code: %w", err)
	}

	return nil
}

// getStudentIDByStudentSchoolID - returns the student ID by the given student school ID
func (r *sqlRepository) getStudentIDByStudentSchoolID(ctx context.Context, studentSchoolID string) (uint64, error) {
	if studentSchoolID == "" {
		return 0, fmt.Errorf("student school ID is required")
	}

	query := `SELECT id FROM student_projections WHERE student_id = ?`
	var id uint64

	if err := r.db.QueryRow(query, studentSchoolID).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to get student ID by student school ID: %w", err)
	}

	return id, nil
}

// getStudentIDByCode - returns the student ID by the given code
func (r *sqlRepository) getStudentIDByCode(ctx context.Context, code []byte) (uint64, error) {
	query := `SELECT id FROM student_code_lookup WHERE code = ?`
	var id uint64

	if err := r.db.QueryRow(query, code).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to get student ID by code: %w", err)
	}

	return id, nil
}

// getStudentByStudentAndSchoolID - returns the student aggregate ID by student school ID and school ID
func (r *sqlRepository) getStudentByStudentAndSchoolID(ctx context.Context, studentSchoolID, schoolID string) (uint64, error) {
	if studentSchoolID == "" {
		return 0, fmt.Errorf("student school ID is required")
	}

	if schoolID == "" {
		return 0, fmt.Errorf("school ID is required")
	}

	query := `SELECT id FROM student_projections WHERE student_id = ? AND school_id = ?`
	var id uint64

	if err := r.db.QueryRowContext(ctx, query, studentSchoolID, schoolID).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to get student ID by student school ID and school ID: %w", err)
	}

	return id, nil
}

// upsertStudentProfilePhoto - persists the student profile photo to the database
func (r *sqlRepository) upsertStudentProfilePhoto(agg *Aggregate) error {
	query := `INSERT INTO student_profile_photos
		(id, file_id)
		VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET file_id = excluded.file_id;
	`

	_, err := r.db.Exec(query, agg.ID, agg.data.ProfilePhotoId)
	if err != nil {
		return fmt.Errorf("failed to upsert student profile photo: %w", err)
	}

	return nil
}

// ListStudentsForSchool - returns all ACTIVE students for a school
func (r *sqlRepository) ListStudentsForSchool(ctx context.Context, schoolID string) ([]*ProjectedStudent, error) {
	query := `SELECT
		id, first_name, last_name, school_id, date_of_birth, student_id, age, grade, version, active
		FROM student_projections
		WHERE school_id = ? AND active = TRUE;
	`

	rows, err := r.db.Query(query, schoolID)
	if err != nil {
		return nil, fmt.Errorf("failed to get students for school: %w", err)
	}
	defer rows.Close()

	students := []*ProjectedStudent{}
	for rows.Next() {
		student := &ProjectedStudent{}
		var dateOfBirth, studentID sql.NullString
		var grade, age sql.NullInt64

		if err := rows.Scan(
			&student.ID,
			&student.FirstName,
			&student.LastName,
			&student.SchoolID,
			&dateOfBirth,
			&studentID,
			&age,
			&grade,
			&student.Version,
			&student.Active,
		); err != nil {
			return nil, fmt.Errorf("scan student: %w", err)
		}

		student.DateOfBirth = r.parseDate(dateOfBirth.String)
		student.StudentID = studentID.String
		student.Grade = uint(grade.Int64)
		student.Age = uint(age.Int64)

		students = append(students, student)
	}

	return students, nil
}

type FeedingHistoryQuery struct {
	SchoolID string
	From     time.Time
	To       time.Time
}

func (fhq FeedingHistoryQuery) Validate() error {
	if fhq.SchoolID == "" {
		return fmt.Errorf("school ID is required")
	}

	if fhq.From.IsZero() {
		return fmt.Errorf("from date is required")
	}

	if fhq.To.IsZero() {
		return fmt.Errorf("to date is required")
	}

	if fhq.From.After(fhq.To) {
		return fmt.Errorf("from date must be before to date")
	}

	return nil
}

type JoinedFeedingProjection struct {
	Student      ProjectedStudent
	FeedingEvent ProjectedFeedingEvent
}

type StudentFeedingProjections struct {
	projections []JoinedFeedingProjection
}

// GetAll - returns all feeding projections
func (sfp *StudentFeedingProjections) GetAll() []JoinedFeedingProjection {
	return sfp.projections
}

// GroupedByStudentReturn - represents a grouping of feeding projections by student
type GroupedByStudentReturn struct {
	Student       ProjectedStudent
	FeedingEvents []ProjectedFeedingEvent
}

func (gbsr *GroupedByStudentReturn) WasFedOnDay(t time.Time) bool {
	loc := FeedingLocation()
	day := t.In(loc)
	for _, evt := range gbsr.FeedingEvents {
		evtDay := evt.FeedingDateTime.In(loc)
		if evtDay.Year() == day.Year() && evtDay.Month() == day.Month() && evtDay.Day() == day.Day() {
			return true
		}
	}

	return false
}

// GroupByStudent - groups the feeding projections by student ID
func (sfp *StudentFeedingProjections) GroupByStudent() []*GroupedByStudentReturn {
	grouped := []*GroupedByStudentReturn{}
	indexTracker := map[string]int{}

	for _, projection := range sfp.projections {
		key := projection.Student.StudentID
		if _, ok := indexTracker[key]; !ok {
			groupedRet := &GroupedByStudentReturn{
				Student:       projection.Student,
				FeedingEvents: []ProjectedFeedingEvent{},
			}

			grouped = append(grouped, groupedRet)
			indexTracker[key] = len(grouped) - 1
		}

		idx := indexTracker[key]
		grouped[idx].FeedingEvents = append(grouped[idx].FeedingEvents, projection.FeedingEvent)
	}

	return grouped
}

// QueryFeedingHistory - returns the feeding history for students
func (r *sqlRepository) QueryFeedingHistory(ctx context.Context, query FeedingHistoryQuery) (*StudentFeedingProjections, error) {
	if err := query.Validate(); err != nil {
		return nil, fmt.Errorf("invalid query: %w", err)
	}

	// query for feeding events
	q := `SELECT
		sp.id, sp.first_name, sp.last_name, sp.school_id, sp.date_of_birth, sp.student_id, sp.age, sp.grade, sp.version, sp.active,
		sfp.feeding_id, sfp.school_id, sfp.feeding_timestamp
		FROM student_feeding_projections sfp
		JOIN student_projections sp ON sp.id = sfp.student_id
		WHERE sfp.school_id = ? AND sfp.feeding_timestamp >= ? AND sfp.feeding_timestamp <= ?
		ORDER BY sp.last_name ASC, sfp.feeding_timestamp ASC;
	`

	var projections *StudentFeedingProjections
	err := infrastructure.RetryTransient(ctx, 4, func() error {
		rows, err := r.db.QueryContext(ctx, q, query.SchoolID, query.From, query.To)
		if err != nil {
			return fmt.Errorf("failed to query feeding history: %w", err)
		}
		defer rows.Close()

		out := &StudentFeedingProjections{}
		for rows.Next() {
			var projection JoinedFeedingProjection
			var dateOfBirth, studentID, feedingTimestamp sql.NullString
			var grade, age sql.NullInt64

			if err := rows.Scan(
				&projection.Student.ID,
				&projection.Student.FirstName,
				&projection.Student.LastName,
				&projection.Student.SchoolID,
				&dateOfBirth,
				&studentID,
				&age,
				&grade,
				&projection.Student.Version,
				&projection.Student.Active,
				&projection.FeedingEvent.FeedingID,
				&projection.FeedingEvent.SchoolID,
				&feedingTimestamp,
			); err != nil {
				return fmt.Errorf("scan feeding projection: %w", err)
			}

			projection.Student.DateOfBirth = r.parseDate(dateOfBirth.String)
			projection.Student.StudentID = studentID.String
			projection.Student.Grade = uint(grade.Int64)
			projection.Student.Age = uint(age.Int64)

			// parse feeding timestamp — handle both SQLite and ISO 8601 formats
			var t time.Time
			for _, layout := range []string{
				"2006-01-02 15:04:05-07:00",
				time.RFC3339,
				"2006-01-02 15:04:05Z07:00",
				"2006-01-02",
			} {
				if parsed, err := time.Parse(layout, feedingTimestamp.String); err == nil {
					t = parsed
					break
				}
			}
			if t.IsZero() && feedingTimestamp.String != "" {
				return fmt.Errorf("failed to parse feeding timestamp: %s", feedingTimestamp.String)
			}

			projection.FeedingEvent.FeedingDateTime = t

			out.projections = append(out.projections, projection)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		projections = out
		return nil
	})
	if err != nil {
		return nil, err
	}

	return projections, nil
}

// GetCurrentSponsorships - returns the current sponsorships for a student
func (r *sqlRepository) GetCurrentSponsorships(ctx context.Context, sponsorID string) ([]*SponsorshipProjection, error) {
	query := `
		SELECT student_id, sponsor_id, start_date, end_date
		FROM student_sponsorship_projections
		WHERE sponsor_id = ?
		AND start_date <= CURRENT_TIMESTAMP
		AND end_date >= CURRENT_TIMESTAMP
	`

	rows, err := r.db.QueryContext(ctx, query, sponsorID)
	if err != nil {
		return nil, fmt.Errorf("failed to query sponsorships: %w", err)
	}
	defer rows.Close()

	sponsorships := []*SponsorshipProjection{}
	for rows.Next() {
		sp := &SponsorshipProjection{}
		var startDate, endDate sql.NullString
		if err := rows.Scan(&sp.StudentID, &sp.SponsorID, &startDate, &endDate); err != nil {
			return nil, fmt.Errorf("failed to scan sponsorship: %w", err)
		}

		sp.StartDate = r.parseDate(startDate.String)
		sp.EndDate = r.parseDate(endDate.String)

		sponsorships = append(sponsorships, sp)
	}

	return sponsorships, nil
}

// upsertSponsorshipProjections - persists the sponsorship projections to the database
func (r *sqlRepository) upsertSponsorshipProjections(student *Aggregate) error {
	// Start a transaction
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	// Delete existing sponsorships for this student
	_, err = tx.Exec("DELETE FROM student_sponsorship_projections WHERE student_id = ?", student.GetID())
	if err != nil {
		return fmt.Errorf("failed to delete existing sponsorships: %w", err)
	}

	// Insert all sponsorships from history
	for _, sponsorship := range student.GetStudent().GetSponsorshipHistory() {
		startDate := time.Date(
			int(sponsorship.StartDate.Year),
			time.Month(sponsorship.StartDate.Month),
			int(sponsorship.StartDate.Day),
			0, 0, 0, 0,
			time.UTC,
		)
		endDate := time.Date(
			int(sponsorship.EndDate.Year),
			time.Month(sponsorship.EndDate.Month),
			int(sponsorship.EndDate.Day),
			0, 0, 0, 0,
			time.UTC,
		)

		_, err = tx.Exec(`
			INSERT INTO student_sponsorship_projections
			(student_id, sponsor_id, start_date, end_date)
			VALUES (?, ?, ?, ?)
		`, student.GetID(), sponsorship.SponsorId, startDate, endDate)

		if err != nil {
			return fmt.Errorf("failed to insert sponsorship: %w", err)
		}
	}

	if maxSponsorshipDate := student.MaxSponsorshipDate(); maxSponsorshipDate != nil {
		_, err = tx.Exec("UPDATE student_projections SET max_sponsorship_date = ? WHERE id = ?", maxSponsorshipDate, student.GetID())
		if err != nil {
			return fmt.Errorf("failed to update max sponsorship date: %w", err)
		}
	}

	return tx.Commit()
}

func (r *sqlRepository) GetAllSponsorshipsByID(ctx context.Context, sponsorID string) ([]*SponsorshipProjection, error) {
	query := `
		SELECT student_id, sponsor_id, start_date, end_date
		FROM student_sponsorship_projections
		WHERE sponsor_id = ?
	`

	rows, err := r.db.QueryContext(ctx, query, sponsorID)
	if err != nil {
		return nil, fmt.Errorf("failed to query sponsorships: %w", err)
	}
	defer rows.Close()

	var sponsorships []*SponsorshipProjection
	for rows.Next() {
		sp := &SponsorshipProjection{}
		var startDate, endDate sql.NullString
		if err := rows.Scan(
			&sp.StudentID,
			&sp.SponsorID,
			&startDate,
			&endDate,
		); err != nil {
			return nil, fmt.Errorf("failed to scan sponsorship: %w", err)
		}

		sp.StartDate = r.parseDate(startDate.String)
		sp.EndDate = r.parseDate(endDate.String)
		sponsorships = append(sponsorships, sp)
	}

	return sponsorships, nil
}

func (r *sqlRepository) CountFeedingEventsInPeriod(ctx context.Context, studentID string, startDate, endDate time.Time) (int64, error) {
	query := `
		SELECT COUNT(*)
		FROM student_feeding_projections
		WHERE student_id = ?
		AND feeding_timestamp >= ?
		AND feeding_timestamp <= ?
	`

	var count int64
	err := r.db.QueryRowContext(ctx, query, studentID, startDate, endDate).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count feeding events: %w", err)
	}

	return count, nil
}

func (r *sqlRepository) CountAllFeedingEvents(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_feeding_projections`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count all feeding events: %w", err)
	}
	return count, nil
}

func (r *sqlRepository) GetAllFeedingEvents(ctx context.Context, limit, page uint) ([]*SponsorFeedingEvent, int64, error) {
	// Get total count first
	countQuery := `
		SELECT COUNT(*)
		FROM student_feeding_projections sfp
		JOIN student_projections sp ON sp.id = sfp.student_id
	`
	var total int64
	if err := r.db.QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to get total count: %w", err)
	}

	query := `
		SELECT DISTINCT
			sp.id,
			sp.first_name || ' ' || sp.last_name as student_name,
			sfp.feeding_timestamp,
			sfp.school_id,
			sfp.feeding_image_id
		FROM student_feeding_projections sfp
		JOIN student_projections sp ON sp.id = sfp.student_id
		ORDER BY sfp.feeding_timestamp DESC
		LIMIT ? OFFSET ?
	`

	args := []interface{}{limit, (page - 1) * limit}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query feeding events: %w", err)
	}
	defer rows.Close()

	var events []*SponsorFeedingEvent
	for rows.Next() {
		event := &SponsorFeedingEvent{}
		var timestamp sql.NullString
		var feedingImageID sql.NullString

		if err := rows.Scan(
			&event.StudentID,
			&event.StudentName,
			&timestamp,
			&event.SchoolID,
			&feedingImageID,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan feeding event: %w", err)
		}

		if !timestamp.Valid {
			continue
		}

		event.FeedingImageID = feedingImageID.String
		event.FeedingTime = r.parseDate(timestamp.String)
		events = append(events, event)
	}

	return events, total, nil
}

func (r *sqlRepository) GetFeedingEventsForSponsorships(ctx context.Context, sponsorships []*SponsorshipProjection, limit, page uint) ([]*SponsorFeedingEvent, int64, error) {
	if len(sponsorships) == 0 {
		return []*SponsorFeedingEvent{}, 0, nil
	}

	// Build query for multiple sponsorship periods
	queryParts := make([]string, len(sponsorships))
	args := []interface{}{}

	for i, sp := range sponsorships {
		queryParts[i] = "(sfp.student_id = ? AND sfp.feeding_timestamp BETWEEN ? AND ?)"
		args = append(args, sp.StudentID, sp.StartDate, sp.EndDate)
	}

	// Base query for both count and data
	baseQuery := `
		FROM student_feeding_projections sfp
		JOIN student_projections sp ON sp.id = sfp.student_id
		WHERE ` + strings.Join(queryParts, " OR ")

	// Get total count
	countQuery := "SELECT COUNT(*) " + baseQuery
	var total int64
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count feeding events: %w", err)
	}

	// Get paginated results
	query := `
		SELECT DISTINCT
			sp.id,
			sp.first_name || ' ' || sp.last_name as student_name,
			sfp.feeding_timestamp,
			sfp.school_id,
			sfp.feeding_image_id
		` + baseQuery + `
		ORDER BY sfp.feeding_timestamp DESC
		LIMIT ? OFFSET ?
	`

	args = append(args, limit, (page-1)*limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query feeding events: %w", err)
	}
	defer rows.Close()

	var events []*SponsorFeedingEvent
	for rows.Next() {
		event := &SponsorFeedingEvent{}
		var timestamp sql.NullString
		var feedingImageID sql.NullString

		if err := rows.Scan(
			&event.StudentID,
			&event.StudentName,
			&timestamp,
			&event.SchoolID,
			&feedingImageID,
		); err != nil {
			return nil, 0, fmt.Errorf("failed to scan feeding event: %w", err)
		}

		if !timestamp.Valid {
			continue
		}

		event.FeedingImageID = feedingImageID.String

		event.FeedingTime = r.parseDate(timestamp.String)
		events = append(events, event)
	}

	return events, total, nil
}

func (r *sqlRepository) GetAllCurrentSponsorships(ctx context.Context) ([]*SponsorshipProjection, error) {
	query := `
		SELECT sp.student_id, sp.sponsor_id, sp.start_date, sp.end_date,
			   sp.payment_id, sp.payment_amount
		FROM student_sponsorship_projections sp
		WHERE sp.start_date <= CURRENT_DATE
		AND sp.end_date >= CURRENT_DATE
		ORDER BY sp.start_date DESC
	`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query sponsorships: %w", err)
	}
	defer rows.Close()

	var sponsorships []*SponsorshipProjection
	for rows.Next() {
		sp := &SponsorshipProjection{}
		var startDate, endDate, paymentID sql.NullString
		var paymentAmount sql.NullFloat64

		if err := rows.Scan(
			&sp.StudentID,
			&sp.SponsorID,
			&startDate,
			&endDate,
			&paymentID,
			&paymentAmount,
		); err != nil {
			return nil, fmt.Errorf("failed to scan sponsorship: %w", err)
		}

		sp.StartDate = r.parseDate(startDate.String)
		sp.EndDate = r.parseDate(endDate.String)

		// Only set payment fields if they are not null
		if paymentID.Valid {
			sp.PaymentID = paymentID.String
		}
		if paymentAmount.Valid {
			sp.PaymentAmount = paymentAmount.Float64
		}

		sponsorships = append(sponsorships, sp)
	}

	return sponsorships, nil
}

// GetGradeCompletenessReport returns a report of grade counts by student and school year.
// Returns: data map[studentID]map[schoolYear]count, sorted school years, error
func (r *sqlRepository) GetGradeCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error) {
	args := []any{}
	query := `
		SELECT 
			sgp.student_id,
			sgp.school_year,
			COUNT(*) as count
		FROM student_grade_projections sgp
	`

	if schoolID != "" {
		query += " WHERE sgp.school_id = ?"
		args = append(args, schoolID)
	}

	query += `
		GROUP BY sgp.student_id, sgp.school_year
		ORDER BY sgp.student_id, sgp.school_year
	`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query grade completeness: %w", err)
	}
	defer rows.Close()

	data := make(map[string]map[string]int)
	schoolYearsSet := make(map[string]struct{})

	for rows.Next() {
		var studentID string
		var schoolYear sql.NullString
		var count int

		if err := rows.Scan(&studentID, &schoolYear, &count); err != nil {
			return nil, nil, fmt.Errorf("scan grade completeness: %w", err)
		}

		sy := schoolYear.String
		if sy == "" {
			sy = "Unknown"
		}

		if _, ok := data[studentID]; !ok {
			data[studentID] = make(map[string]int)
		}
		data[studentID][sy] = count
		schoolYearsSet[sy] = struct{}{}
	}

	// Convert set to sorted slice
	schoolYears := make([]string, 0, len(schoolYearsSet))
	for sy := range schoolYearsSet {
		schoolYears = append(schoolYears, sy)
	}
	sort.Strings(schoolYears)

	return data, schoolYears, nil
}

// GetHealthAssessmentCompletenessReport returns a report of health assessment counts by student and quarter/year.
// Uses assessment_date (not event timestamp) to determine the quarter/year.
// Returns: data map[studentID]map[quarterYear]count, sorted quarter/years, error
// quarterYear format: "YYYY-Q#" (e.g., "2024-Q1", "2024-Q2")
func (r *sqlRepository) GetHealthAssessmentCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error) {
	args := []any{}
	query := `
		SELECT 
			shp.student_id,
			CAST(strftime('%Y', shp.assessment_date) AS INTEGER) as year,
			CASE 
				WHEN CAST(strftime('%m', shp.assessment_date) AS INTEGER) BETWEEN 1 AND 3 THEN 1
				WHEN CAST(strftime('%m', shp.assessment_date) AS INTEGER) BETWEEN 4 AND 6 THEN 2
				WHEN CAST(strftime('%m', shp.assessment_date) AS INTEGER) BETWEEN 7 AND 9 THEN 3
				ELSE 4
			END as quarter,
			COUNT(*) as count
		FROM student_health_projections shp
	`

	if schoolID != "" {
		query += " WHERE shp.school_id = ?"
		args = append(args, schoolID)
	}

	query += `
		GROUP BY shp.student_id, year, quarter
		ORDER BY shp.student_id, year, quarter
	`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query health assessment completeness: %w", err)
	}
	defer rows.Close()

	data := make(map[string]map[string]int)
	quarterYearsSet := make(map[string]struct{})

	for rows.Next() {
		var studentID string
		var year int
		var quarter int
		var count int

		if err := rows.Scan(&studentID, &year, &quarter, &count); err != nil {
			return nil, nil, fmt.Errorf("scan health assessment completeness: %w", err)
		}

		quarterYear := fmt.Sprintf("%d-Q%d", year, quarter)

		if _, ok := data[studentID]; !ok {
			data[studentID] = make(map[string]int)
		}
		data[studentID][quarterYear] = count
		quarterYearsSet[quarterYear] = struct{}{}
	}

	// Convert set to sorted slice
	quarterYears := make([]string, 0, len(quarterYearsSet))
	for qy := range quarterYearsSet {
		quarterYears = append(quarterYears, qy)
	}
	sort.Strings(quarterYears)

	return data, quarterYears, nil
}

// GetFeedingCompletenessReport returns a report of feeding counts by student and quarter/year.
// Uses feeding_timestamp to determine the quarter/year.
// Returns: data map[studentID]map[quarterYear]count, sorted quarter/years, error
// quarterYear format: "YYYY-Q#" (e.g., "2024-Q1", "2024-Q2")
func (r *sqlRepository) GetFeedingCompletenessReport(ctx context.Context, schoolID string) (map[string]map[string]int, []string, error) {
	args := []any{}
	query := `
		SELECT 
			sfp.student_id,
			CAST(strftime('%Y', sfp.feeding_timestamp) AS INTEGER) as year,
			CASE 
				WHEN CAST(strftime('%m', sfp.feeding_timestamp) AS INTEGER) BETWEEN 1 AND 3 THEN 1
				WHEN CAST(strftime('%m', sfp.feeding_timestamp) AS INTEGER) BETWEEN 4 AND 6 THEN 2
				WHEN CAST(strftime('%m', sfp.feeding_timestamp) AS INTEGER) BETWEEN 7 AND 9 THEN 3
				ELSE 4
			END as quarter,
			COUNT(*) as count
		FROM student_feeding_projections sfp
	`

	if schoolID != "" {
		query += " WHERE sfp.school_id = ?"
		args = append(args, schoolID)
	}

	query += `
		GROUP BY sfp.student_id, year, quarter
		ORDER BY sfp.student_id, year, quarter
	`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query feeding completeness: %w", err)
	}
	defer rows.Close()

	data := make(map[string]map[string]int)
	quarterYearsSet := make(map[string]struct{})

	for rows.Next() {
		var studentID string
		var year int
		var quarter int
		var count int

		if err := rows.Scan(&studentID, &year, &quarter, &count); err != nil {
			return nil, nil, fmt.Errorf("scan feeding completeness: %w", err)
		}

		quarterYear := fmt.Sprintf("%d-Q%d", year, quarter)

		if _, ok := data[studentID]; !ok {
			data[studentID] = make(map[string]int)
		}
		data[studentID][quarterYear] = count
		quarterYearsSet[quarterYear] = struct{}{}
	}

	// Convert set to sorted slice
	quarterYears := make([]string, 0, len(quarterYearsSet))
	for qy := range quarterYearsSet {
		quarterYears = append(quarterYears, qy)
	}
	sort.Strings(quarterYears)

	return data, quarterYears, nil
}

// GetDomainEvents retrieves domain events with pagination and optional filtering
func (r *sqlRepository) GetDomainEvents(ctx context.Context, limit, offset uint, eventTypeFilter, aggregateIDFilter string, startDate, endDate *time.Time) ([]DomainEvent, uint, error) {
	var whereClauses []string
	var countArgs []interface{}
	var queryArgs []interface{}

	if eventTypeFilter != "" {
		whereClauses = append(whereClauses, "type = ?")
		countArgs = append(countArgs, eventTypeFilter)
	}

	if aggregateIDFilter != "" {
		whereClauses = append(whereClauses, "aggregate_id = ?")
		countArgs = append(countArgs, aggregateIDFilter)
	}

	if startDate != nil {
		whereClauses = append(whereClauses, "timestamp >= ?")
		countArgs = append(countArgs, startDate.Unix())
	}

	if endDate != nil {
		whereClauses = append(whereClauses, "timestamp <= ?")
		countArgs = append(countArgs, endDate.Unix())
	}

	whereClause := ""
	if len(whereClauses) > 0 {
		whereClause = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	// Get total count
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM student_events%s", whereClause)
	var total uint
	if err := r.db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count events: %w", err)
	}

	// Get paginated events with data column
	query := fmt.Sprintf(`
		SELECT type, aggregate_id, version, timestamp, data
		FROM student_events%s
		ORDER BY timestamp DESC, aggregate_id DESC, version DESC
		LIMIT ? OFFSET ?
	`, whereClause)

	queryArgs = append(queryArgs, countArgs...)
	queryArgs = append(queryArgs, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query events: %w", err)
	}
	defer rows.Close()

	var events []DomainEvent
	for rows.Next() {
		var evt DomainEvent
		var timestamp int64
		var aggregateID uint64

		if err := rows.Scan(&evt.Type, &aggregateID, &evt.Version, &timestamp, &evt.Data); err != nil {
			return nil, 0, fmt.Errorf("failed to scan event: %w", err)
		}

		evt.Timestamp = time.Unix(timestamp, 0)
		evt.AggregateID = fmt.Sprintf("%d", aggregateID)

		events = append(events, evt)
	}

	return events, total, nil
}

// GetEventTypes retrieves all distinct event types for this domain
func (r *sqlRepository) GetEventTypes(ctx context.Context) ([]string, error) {
	query := "SELECT DISTINCT type FROM student_events ORDER BY type"
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query event types: %w", err)
	}
	defer rows.Close()

	var eventTypes []string
	for rows.Next() {
		var eventType string
		if err := rows.Scan(&eventType); err != nil {
			return nil, fmt.Errorf("failed to scan event type: %w", err)
		}
		eventTypes = append(eventTypes, eventType)
	}

	return eventTypes, nil
}

// GetEventStatistics retrieves aggregate statistics about events
func (r *sqlRepository) GetEventStatistics(ctx context.Context) (*EventStatistics, error) {
	stats := &EventStatistics{
		EventsByType: make(map[string]uint),
	}

	// Get total count and unique aggregates
	query := `
		SELECT 
			COUNT(*) as total_events,
			COUNT(DISTINCT aggregate_id) as unique_aggregates,
			MIN(timestamp) as oldest_timestamp,
			MAX(timestamp) as newest_timestamp
		FROM student_events
	`
	var oldestTS, newestTS sql.NullInt64
	if err := r.db.QueryRowContext(ctx, query).Scan(&stats.TotalEvents, &stats.UniqueAggregates, &oldestTS, &newestTS); err != nil {
		return nil, fmt.Errorf("failed to get event statistics: %w", err)
	}

	if oldestTS.Valid {
		stats.OldestEventTime = time.Unix(oldestTS.Int64, 0)
	}
	if newestTS.Valid {
		stats.NewestEventTime = time.Unix(newestTS.Int64, 0)
	}

	// Get events by type
	typeQuery := `SELECT type, COUNT(*) as count FROM student_events GROUP BY type ORDER BY count DESC`
	rows, err := r.db.QueryContext(ctx, typeQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to query events by type: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var eventType string
		var count uint
		if err := rows.Scan(&eventType, &count); err != nil {
			return nil, fmt.Errorf("failed to scan event type count: %w", err)
		}
		stats.EventsByType[eventType] = count
	}

	return stats, nil
}
