package people

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/kitchen"
)

// Days are the days from From on, up to To (exclusive).
type Days struct{ From, To time.Time }

// YearMove is a school year whose first or last day changed: the days it had and those it has (To is exclusive), when and by whom.
type YearMove struct {
	YearID  string
	Was, Is Days
	At      time.Time
	ActorID string
}

// YearHeldError: what children have of their own in the school year stands against its new days (an entry or an exit within the year, a booking that
// begins after its end); Names are the children, at most MaxYearNames.
type YearHeldError struct{ Names []string }

func (e *YearHeldError) Error() string {
	return "people: enrolments stand against the days of the school year"
}

// MaxYearNames is how many children a refusal names.
const MaxYearNames = 5

// FollowYear is the SQL of a period (column) that keeps to the days of a school year when they change: one that began or ended with the year goes on
// doing so, and any other end stays where it is. The arguments are the days as they were ($2, $3) and as they are ($4, $5).
func FollowYear(column string) string {
	return strings.ReplaceAll(`daterange(CASE WHEN lower(#) = $2::date THEN $4::date ELSE lower(#) END, CASE WHEN upper(#) = $3::date THEN $5::date ELSE upper(#) END)`,
		"#", column)
}

// Args are the days as FollowYear takes them, after $1, the year.
func (m YearMove) Args() []any {
	return []any{m.YearID, m.Was.From.Format(time.DateOnly), m.Was.To.Format(time.DateOnly), m.Is.From.Format(time.DateOnly), m.Is.To.Format(time.DateOnly)}
}

// MoveYear lets the enrolments of the classes of a school year follow its days, in the transaction that changes them: otherwise nobody would be at the
// school between the old and the new last day, and no list of that year would find anybody (REQ-CUST-GOV-049, -052). An enrolment that began before the
// school year (the roster of July) keeps its first day. An entry, an exit or a change of class of a child's own within the year is never moved or
// erased by it, also not by a day somebody mistyped: a year that would cut it off is refused with the child's name (YearHeldError). The levels set by hand
// from the first day follow too.
func MoveYear(ctx context.Context, tx TxDB, m YearMove) error {
	const ofYear = `student_enrollments e JOIN classes c ON c.class_id = e.class_id AND c.academic_year_id = $1::uuid`
	rows, err := tx.Query(ctx, `SELECT DISTINCT e.student_id::text FROM `+ofYear, m.YearID)
	if err != nil {
		return fmt.Errorf("people: reading the enrolments of a year: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("people: reading the enrolments of a year: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	if err := LockStudents(ctx, tx, ids); err != nil {
		return err
	}
	// A child's own days are those that are not the year's: the first day of an enrolment after the year's, the last one before it.
	rows, err = tx.Query(ctx, `
		SELECT DISTINCT s.first_name || ' ' || s.last_name, s.last_name, s.first_name FROM `+ofYear+` JOIN students s ON s.student_id = e.student_id
		WHERE lower(e.active_period) > $2::date AND (lower(e.active_period) < $4::date OR lower(e.active_period) >= $5::date)
		   OR upper(e.active_period) > $2::date AND upper(e.active_period) < $3::date AND (upper(e.active_period) <= $4::date OR upper(e.active_period) > $5::date)
		ORDER BY 2, 3 LIMIT $6`, append(m.Args(), MaxYearNames)...)
	if err != nil {
		return fmt.Errorf("people: reading the enrolments of a year: %w", err)
	}
	held := &YearHeldError{}
	var name, last, first string
	if _, err := pgx.ForEachRow(rows, []any{&name, &last, &first}, func() error { held.Names = append(held.Names, name); return nil }); err != nil {
		return fmt.Errorf("people: reading the enrolments of a year: %w", err)
	}
	if len(held.Names) > 0 {
		return held
	}
	seen, err := kitchen.See(ctx, tx, m.At, ids...)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE student_enrollments e SET active_period = `+FollowYear("e.active_period")+` FROM classes c
		WHERE c.class_id = e.class_id AND c.academic_year_id = $1::uuid AND (lower(e.active_period) = $2::date OR upper(e.active_period) = $3::date)`, m.Args()...); err != nil {
		return fmt.Errorf("people: moving the enrolments of a year: %w", err)
	}
	if !m.Was.From.Equal(m.Is.From) {
		days := []any{m.YearID, m.Was.From.Format(time.DateOnly), m.Is.From.Format(time.DateOnly)}
		for _, sql := range []string{
			`UPDATE student_levels SET from_day = $3::date WHERE academic_year_id = $1::uuid AND from_day = $2::date`,
			`UPDATE student_level_history SET period = daterange($3::date, upper(period)) WHERE academic_year_id = $1::uuid AND lower(period) = $2::date AND upper(period) > $3::date`,
		} {
			if _, err := tx.Exec(ctx, sql, days...); err != nil {
				return fmt.Errorf("people: moving the levels of a year: %w", err)
			}
		}
	}
	if err := seen.Tell(ctx, tx, m.At); err != nil {
		return err
	}
	return AnnounceLists(ctx, tx, m.At)
}
