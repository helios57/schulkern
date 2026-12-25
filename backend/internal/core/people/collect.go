package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What somebody reads who collects a child and nothing more (slice 9B.2, UJ-10.S2; board Guardians): today and tomorrow, and the holidays.

// nextHolidays are the holidays of the school that are not over, the first of them; nil without any.
func nextHolidays(ctx context.Context, db Querier, today time.Time) (*corev1.NextHolidays, error) {
	var name string
	var first, last time.Time
	err := db.QueryRow(ctx, `SELECT name, first_day, last_day FROM school_holidays WHERE year_released(academic_year_id) AND last_day >= $1::date ORDER BY first_day, name LIMIT 1`,
		today.Format(time.DateOnly)).Scan(&name, &first, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("people: reading the holidays: %w", err)
	}
	return &corev1.NextHolidays{Name: name, First: dateProto(&first), Last: dateProto(&last)}, nil
}

// collectDays are today and tomorrow with the half-days on which the student is at school: none on a weekend, in the holidays and while she is
// not enrolled, and those of her timetable while a feature keeps them.
func (s *Service) collectDays(ctx context.Context, studentID string) ([]*corev1.SchoolDay, error) {
	today := s.today()
	end := today.AddDate(0, 0, 2)
	rows, err := s.pool.Query(ctx, `
		SELECT d::date, extract(isodow FROM d) < 6
		       AND EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = $1::uuid AND e.active_period @> d::date)
		       AND NOT EXISTS (SELECT 1 FROM school_holidays h WHERE d::date BETWEEN h.first_day AND h.last_day)
		FROM generate_series($2::date, $3::date, interval '1 day') d ORDER BY 1`, studentID, today.Format(time.DateOnly), end.AddDate(0, 0, -1).Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the school days: %w", err)
	}
	var out []*corev1.SchoolDay
	var day time.Time
	var school bool
	if _, err := pgx.ForEachRow(rows, []any{&day, &school}, func() error {
		x := &corev1.SchoolDay{Day: dateProto(&day), Morning: school, Afternoon: school}
		out = append(out, x)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the school days: %w", err)
	}
	for i, x := range out {
		if s.halfDays == nil || !x.Morning {
			continue
		}
		if x.Morning, x.Afternoon, err = s.halfDays.AtSchool(ctx, s.pool, studentID, today.AddDate(0, 0, i)); err != nil {
			return nil, fmt.Errorf("people: reading the half-days: %w", err)
		}
	}
	return out, nil
}
