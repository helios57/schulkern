package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S127 (Go), through the whole wiring: the school admin makes the running school year longer and shorter in the settings, twice; the enrolments, the
// timetables and the lunch of the year follow, whether their features are on (schedules) or off (meals). A day that would cut off that Lara left in March
// is refused with her name, and nothing is saved.
func TestStart_theSchoolYearMoves(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	for _, sql := range []string{
		`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-01') WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Lara')`,
		`INSERT INTO student_weekly_schedules (student_id, valid_period, halfdays_mask, min_halfdays, decided_at)
			SELECT student_id, p::daterange, '1111101010', 5, '2027-01-01' FROM students, unnest(ARRAY['[2026-08-17,2027-06-01)', '[2027-06-01,2027-07-03)']) p WHERE first_name = 'Leo'`,
		`INSERT INTO meal_subscriptions (student_id, weekdays, menu, first_day, last_day, created_at)
			SELECT student_id, 10, 'STANDARD', '2026-08-17', '2027-07-02', '2027-01-01' FROM students WHERE first_name = 'Leo'`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	karin := startInstallation(t, pool, []string{"schedules"}, nil).staffSocket(seed.Karin)
	const settingsRPC = "/schulkern.core.v1.SettingsService/"
	save := func(first, last time.Time) (int, string) {
		t.Helper()
		var now corev1.GetSchoolSettingsResponse
		if code, msg := karin.Unary(settingsRPC+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now); code != 0 {
			t.Fatalf("the settings: %d %s", code, msg)
		}
		c := now.GetSettings().GetCalendar()
		c.FirstDay = &commonv1.LocalDate{Year: int32(first.Year()), Month: int32(first.Month()), Day: int32(first.Day())}
		c.LastDay = &commonv1.LocalDate{Year: int32(last.Year()), Month: int32(last.Month()), Day: int32(last.Day())}
		return karin.Unary(settingsRPC+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: newKey(), ExpectedVersion: now.GetSettings().GetVersion(),
			Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: c}}, &corev1.SaveSchoolSettingsResponse{})
	}
	state := func() (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `
			SELECT (SELECT period::text FROM academic_years) || ' ' || (SELECT string_agg(DISTINCT upper(active_period)::text, ',') FROM student_enrollments) || ' ' ||
			       (SELECT string_agg(valid_period::text, ',' ORDER BY valid_period) FROM student_weekly_schedules) || ' ' || (SELECT first_day::text FROM meal_subscriptions)`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, time.UTC) }
	august := func(d int) time.Time { return time.Date(2026, 8, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		first, last time.Time
		want        string
	}{
		{august(24), day(7, 9), "[2026-08-24,2027-07-10) 2027-04-01,2027-07-10 [2026-08-24,2027-06-01),[2027-06-01,2027-07-10) 2026-08-24"},
		{august(17), day(5, 28), "[2026-08-17,2027-05-29) 2027-04-01,2027-05-29 [2026-08-17,2027-05-29) 2026-08-17"},
		{august(17), day(7, 2), "[2026-08-17,2027-07-03) 2027-04-01,2027-07-03 [2026-08-17,2027-07-03) 2026-08-17"},
	} {
		if code, msg := save(c.first, c.last); code != 0 || state() != c.want {
			t.Errorf("to %s: %d %s\n got %s\nwant %s", c.last.Format(time.DateOnly), code, msg, state(), c.want)
		}
	}
	before := state()
	if code, msg := save(august(17), day(3, 5)); code != int(codes.FailedPrecondition) || !strings.HasPrefix(msg, "year_in_use:Lara Wenger") || state() != before {
		t.Errorf("a mistyped day: %d %s, %s", code, msg, state())
	}
}

// Through the whole wiring: a day off that the school admin saves in the settings brings the reminder of a visit after it forward (REQ-CUST-GOV-056).
func TestStart_aDayOffMovesTheReminderOfAVisit(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO visits (day, parts, first_name, last_name, eats, updated_at) VALUES ('2027-01-21', B'100', 'Sara', 'Wenger', false, '2027-01-01')`); err != nil {
		t.Fatal(err)
	}
	karin := startInstallation(t, pool, nil, nil).staffSocket(seed.Karin)
	const settingsRPC = "/schulkern.core.v1.SettingsService/"
	var now corev1.GetSchoolSettingsResponse
	if code, msg := karin.Unary(settingsRPC+"GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &now); code != 0 {
		t.Fatalf("the settings: %d %s", code, msg)
	}
	c, wednesday := now.GetSettings().GetCalendar(), &commonv1.LocalDate{Year: 2027, Month: 1, Day: 20}
	c.Holidays = append(c.Holidays, &corev1.Holiday{Name: "Frei", FirstDay: wednesday, LastDay: wednesday})
	if code, msg := karin.Unary(settingsRPC+"SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{IdempotencyKey: newKey(), ExpectedVersion: now.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: c}}, &corev1.SaveSchoolSettingsResponse{}); code != 0 {
		t.Fatalf("the day off: %d %s", code, msg)
	}
	var at string
	if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(to_char(run_at AT TIME ZONE 'Europe/Zurich', 'YYYY-MM-DD HH24:MI'), ','), '') FROM background_jobs WHERE kind = 'visits.remind'`).Scan(&at); err != nil || at != "2027-01-19 15:00" {
		t.Errorf("reminded at %q, %v", at, err)
	}
}
