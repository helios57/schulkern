package schedules_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

func week(halfDays, middays string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: halfDays, Middays: middays}}}
}

// REQ-CUST-GOV-074: the week in the directory is the one decided last; a change is a request of the guardian that the office approves at once, with the rules
// of the school and the notices of any other.
func TestChildData(t *testing.T) {
	s := newSite(t)
	ctx, f, leo := s.as("Karin Tobler"), s.svc.ChildData(&people.Hooks{}), s.student("Leo", "Keller")
	karin, _ := session.PrincipalFrom(ctx)
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(context.Background(), s.pool, do) }
	read := func() (v *corev1.ChildValue) {
		t.Helper()
		if err := in(func(tx pgx.Tx) (err error) { v, err = f.Read(ctx, tx, s.clock.Now(), "", leo); return err }); err != nil {
			t.Fatal(err)
		}
		return v
	}
	take := func(v *corev1.ChildValue, from time.Time, reason string) error {
		return in(func(tx pgx.Tx) error {
			v, err := f.Clean(ctx, tx, s.clock.Now(), leo, v)
			if err != nil {
				return err
			}
			return f.Take(ctx, tx, childdata.Taking{Now: s.clock.Now(), Actor: karin, Asker: s.user("Mirjam Keller"), AskedAt: s.clock.Now().Add(-time.Hour), Student: leo, After: v, From: from, Reason: reason})
		})
	}
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	if got := read().GetWeek().HalfDays; got != leoWeek {
		t.Fatalf("Leo's week: %s", got)
	}
	want(t, take(week("0000000000", ""), day(2026, 11, 2), ""), codes.InvalidArgument, "half_days")
	want(t, take(week("1111110000", "10000"), day(2026, 11, 2), ""), codes.InvalidArgument, "midday")
	want(t, take(week(leoLow, ""), day(2026, 11, 2), ""), codes.FailedPrecondition, "reason_required")
	want(t, take(week(leoPlus, ""), day(2027, 9, 1), ""), codes.FailedPrecondition, "not_enrolled")
	if err := take(week(leoWeek, ""), day(2026, 11, 2), ""); err != nil || s.text(`SELECT count(*)::text FROM schedule_change_requests`) != "0" {
		t.Errorf("the same week: %v", err)
	}
	if err := take(week(leoPlus, ""), day(2026, 11, 2), ""); err != nil {
		t.Fatal(err)
	}
	if got := read().GetWeek().HalfDays; got != leoPlus {
		t.Errorf("the week that comes: %s", got)
	}
	if got := s.told(schedules.KindApproved); got == "" {
		t.Error("nobody is told")
	}
	if got := s.text(`SELECT state || ' ' || effective_from FROM schedule_change_requests`); got != "APPROVED 2026-11-02" {
		t.Errorf("the request: %s", got)
	}
	// Which rule is left aside only a school admin decides (PROFILES §3), also when the secretary gives a reason; a week that keeps them all she takes over.
	andrea, _ := session.PrincipalFrom(s.as("Andrea Brunner"))
	asSecretary := func(v *corev1.ChildValue, from time.Time) error {
		return in(func(tx pgx.Tx) error {
			return f.Take(s.as("Andrea Brunner"), tx, childdata.Taking{Now: s.clock.Now(), Actor: andrea, Asker: s.user("Mirjam Keller"), AskedAt: s.clock.Now().Add(-time.Hour), Student: leo, After: v, From: from, Reason: "So besprochen"})
		})
	}
	want(t, asSecretary(week(leoLow, ""), day(2027, 1, 11)), codes.FailedPrecondition, "admin_only")
	if got := s.text(`SELECT count(*)::text FROM schedule_change_requests`); got != "1" {
		t.Errorf("a refused week leaves a request: %s", got)
	}
	if err := asSecretary(week(leoWeek, ""), day(2026, 12, 14)); err != nil {
		t.Errorf("a week that keeps the rules: %v", err)
	}
	if err := take(week(leoPlus, ""), day(2026, 12, 14), ""); err != nil {
		t.Fatal(err)
	}
	if err := take(week(leoLow, ""), day(2027, 1, 11), "Nach Rücksprache"); err != nil {
		t.Errorf("with a reason: %v", err)
	}
	// The same week again from before: it changes only where another one holds.
	if err := take(week(leoPlus, ""), day(2026, 12, 7), ""); err != nil || s.text(`SELECT max(effective_from)::text FROM schedule_change_requests`) != "2027-01-11" {
		t.Errorf("the later week: %v", err)
	}
	s.mustAsk(s.as("Mirjam Keller"), leo, leoWeek, date(2027, 2, 1))
	want(t, take(week(leoLow, ""), day(2027, 2, 1), "x"), codes.FailedPrecondition, "open_request")
	// In the summer she keeps the week of the year that ended, until she is enrolled for a later one; a year in preparation has no day to begin on.
	now, last := s.clock.Now(), read().GetWeek().HalfDays
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	s.clock.Set(time.Date(2027, 7, 20, 8, 0, 0, 0, clock.Zurich))
	want(t, take(week(leoWeek, ""), day(2027, 8, 16), ""), codes.FailedPrecondition, "not_enrolled")
	if got := read().GetWeek().HalfDays; got != last || got == "1111111111" {
		t.Errorf("the summer: %s, before %s", got, last)
	}
	s.exec(`UPDATE academic_years SET released_at = '2027-07-01' WHERE name = '2027/28'`)
	s.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 5, '[2027-08-16,2028-07-08)' FROM c`, leo)
	if got := read().GetWeek().HalfDays; got != "1111111111" {
		t.Errorf("enrolled for the next year without a week: %s", got)
	}
	s.clock.Set(now)
	s.exec(`DELETE FROM student_weekly_schedules`)
	if got := read().GetWeek().HalfDays; got != "1111111111" {
		t.Errorf("without a week: %s", got)
	}
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	if got := read().GetWeek().Middays; got != "" {
		t.Errorf("a school without a midday: %s", got)
	}
}
