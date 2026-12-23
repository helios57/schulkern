package settings

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SchoolStart is the rule by which a child enters the first school year of the canton: whoever has reached Age on the cut-off day enters 1H in August
// of that year (REQ-CUST-GOV-068). It is a hint for the school admin; the class of a child is what the school decides.
type SchoolStart struct{ Month, Day, Age int }

// Valid reports whether every year has the day and the age is one at which school begins.
func (s SchoolStart) Valid() bool {
	d := time.Date(2001, time.Month(s.Month), s.Day, 0, 0, 0, 0, time.UTC) // 2001 has no 29 February
	return int(d.Month()) == s.Month && d.Day() == s.Day && s.Age >= 3 && s.Age <= 7
}

// String is the rule in the audit trail: day.month and age.
func (s SchoolStart) String() string { return fmt.Sprintf("%02d.%02d.|%d", s.Day, s.Month, s.Age) }

// LastOfficialGrade is the last grade of the compulsory school, 11H.
const LastOfficialGrade = 11

// EntryYear is the year in whose August a child born on the day enters 1H.
func (s SchoolStart) EntryYear(birth time.Time) int {
	year := birth.Year() + s.Age
	if m := int(birth.Month()); m > s.Month || m == s.Month && birth.Day() > s.Day {
		year++
	}
	return year
}

// Grade is the grade the rule gives the child in the school year that begins in the year: 1 to 11, 0 before the first one, 12 after the last.
func (s SchoolStart) Grade(birth time.Time, schoolYear int) int {
	return min(max(schoolYear-s.EntryYear(birth)+1, 0), LastOfficialGrade+1)
}

// YearOf is the year in whose August the school year of the day began by the canton's rule.
func YearOf(day time.Time) int {
	if day.Month() < time.August {
		return day.Year() - 1
	}
	return day.Year()
}

// ReadSchoolStart returns the rule of the school.
func ReadSchoolStart(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (s SchoolStart, err error) {
	if err = db.QueryRow(ctx, `SELECT start_cutoff_month, start_cutoff_day, start_age FROM school_settings`).Scan(&s.Month, &s.Day, &s.Age); err != nil {
		return s, fmt.Errorf("settings: reading the start of school: %w", err)
	}
	return s, nil
}

// SaveSchoolStart writes the rule.
func SaveSchoolStart(ctx context.Context, tx DB, now time.Time, s SchoolStart) error {
	if !s.Valid() {
		return invalid("school_start")
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET start_cutoff_month = $1, start_cutoff_day = $2, start_age = $3, updated_at = $4`, s.Month, s.Day, s.Age, now); err != nil {
		return fmt.Errorf("settings: writing the start of school: %w", err)
	}
	return nil
}
