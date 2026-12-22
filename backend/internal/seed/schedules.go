package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
)

// HalfDays are the students with a half-day timetable of their own (UJ-02, preconditions): ten characters, Monday to Friday
// morning, then Monday to Friday afternoon. Everyone else attends all ten half-days. The fixture template holds none of them, because
// a timetable ties its student's enrolment: the test build and the tests of the feature write them where the feature is on (WriteHalfDays).
var HalfDays = []struct{ First, Last, Week string }{
	{"Leo", "Keller", "1111001010"},   // Monday to Thursday morning, Tuesday and Thursday afternoon
	{"Mael", "Wyss", "1111101010"},    // every morning, Tuesday and Thursday afternoon
	{"Norah", "Keller", "1111111010"}, // every morning, Monday, Tuesday and Thursday afternoon
}

// WriteHalfDays writes the timetables from the first day of the school year of now into a database that Fill has filled.
func WriteHalfDays(ctx context.Context, tx pgx.Tx, now time.Time) error {
	from, _, _ := SchoolYear(now)
	for _, h := range HalfDays {
		week, err := halfdays.Parse(h.Week)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, h.First, h.Last).Scan(&id); err != nil {
			return fmt.Errorf("half-days of %s: %w", h.First, err)
		}
		if err := schedules.Set(ctx, tx, now, id, from, week); err != nil {
			return fmt.Errorf("half-days of %s: %w", h.First, err)
		}
	}
	return nil
}
