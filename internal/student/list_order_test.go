package student

import "testing"

func TestListStudentsOrdersByLastFirstThenID(t *testing.T) {
	repo := setupProjectionTestDB(t)
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS student_events (
			type VARCHAR(255) NOT NULL,
			data BLOB NOT NULL,
			version INT NOT NULL,
			timestamp INT NOT NULL,
			aggregate_id INT NOT NULL,
			UNIQUE (aggregate_id, version)
		)`,
		`CREATE TABLE student_profile_photos (id TEXT PRIMARY KEY, file_id TEXT NOT NULL)`,
		`CREATE TABLE student_code_lookup (id TEXT PRIMARY KEY, code TEXT NOT NULL)`,
	} {
		if _, err := repo.db.Exec(stmt); err != nil {
			t.Fatalf("extra table: %v", err)
		}
	}

	// Insert out of order, including two students who share a last name and
	// two who share both names so only id can keep pages stable.
	rows := []struct {
		id    int
		first string
		last  string
	}{
		{3, "Zoe", "Cruz"},
		{10, "Bea", "Aquino"},
		{2, "Ana", "Cruz"},
		{1, "Ana", "Cruz"},
	}
	for _, row := range rows {
		_, err := repo.db.Exec(`
			INSERT INTO student_projections
				(id, first_name, last_name, school_id, date_of_birth, version, active, student_id)
			VALUES (?, ?, ?, '3', '2015-01-01', 1, 1, ?)
		`, row.id, row.first, row.last, row.id)
		if err != nil {
			t.Fatalf("insert %d: %v", row.id, err)
		}
	}

	page1, err := repo.ListStudents(t.Context(), 2, 1, StudentListFilters{ActiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	page2, err := repo.ListStudents(t.Context(), 2, 2, StudentListFilters{ActiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	got := append(idsOf(page1), idsOf(page2)...)
	want := []uint{10, 1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}

	// A range that starts mid-page must not skip or repeat.
	mid, err := repo.ListStudents(t.Context(), 2, 1, StudentListFilters{
		ActiveOnly:  true,
		UseRange:    true,
		RangeOffset: 1,
		RangeLimit:  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	midIDs := idsOf(mid)
	if len(midIDs) != 2 || midIDs[0] != 1 || midIDs[1] != 2 {
		t.Fatalf("mid range = %v, want [1 2]", midIDs)
	}
}

func idsOf(students []*ProjectedStudent) []uint {
	out := make([]uint, len(students))
	for i, s := range students {
		out[i] = s.ID
	}
	return out
}
