package settingsrpc_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

type followed struct {
	seen []settings.CalendarChange
	err  error
	// locked are the holidays the save had written when the feature took its lock.
	locked []int
}

func (f *followed) LockCalendar(ctx context.Context, tx pgx.Tx) error {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*)::integer FROM school_holidays WHERE xmin::text = pg_current_xact_id_if_assigned()::xid::text`).Scan(&n)
	f.locked = append(f.locked, n)
	return err
}

func (f *followed) CalendarChanged(_ context.Context, _ pgx.Tx, c settings.CalendarChange, _ time.Time) error {
	f.seen = append(f.seen, c)
	return f.err
}

// A holiday that comes, goes or moves is told to the features with the school days that open and close, in the same transaction; one on a
// weekend or in the past is no change of a school day (REQ-CUST-OPS-002).
func TestSaveCalendar_tellsTheFeaturesWhichDaysChange(t *testing.T) {
	s := newSite(t, "")
	f := &followed{}
	u := &settings.Usages{}
	u.AddCalendar(f)
	t.Cleanup(func() {
		// The feature locks before the save writes a row (settings.CalendarEffects).
		if len(f.locked) < len(f.seen) || slices.ContainsFunc(f.locked, func(n int) bool { return n != 0 }) {
			t.Errorf("%d locks for %d changes, with so many days written before: %v", len(f.locked), len(f.seen), f.locked)
		}
	})
	s.svc.WithUsages(u)
	karin := s.as(seed.Karin.Persona)
	c := s.get().GetCalendar()
	var rest []*corev1.Holiday
	for _, h := range c.GetHolidays() {
		if h.GetName() != "Pfingstmontag" {
			rest = append(rest, h)
		}
	}
	save := func(more ...*corev1.Holiday) error {
		_, err := s.save(karin, calendar(c.GetYearId(), c.GetFirstDay(), c.GetLastDay(), append(more, rest...)...))
		return err
	}
	if err := save(&corev1.Holiday{Name: "Brücke", FirstDay: d(2027, 5, 14), LastDay: d(2027, 5, 16)}); err != nil {
		t.Fatal(err)
	}
	whit, bridge := time.Date(2027, 5, 17, 0, 0, 0, 0, time.UTC), time.Date(2027, 5, 14, 0, 0, 0, 0, time.UTC)
	if len(f.seen) != 1 || f.seen[0].ActorUserID == "" || len(f.seen[0].Opened) != 1 || !f.seen[0].Opened[0].Equal(whit) || len(f.seen[0].Closed) != 1 || !f.seen[0].Closed[0].Equal(bridge) {
		t.Fatalf("Whit Monday becomes a school day, the Friday before a holiday: %+v", f.seen)
	}
	if err := save(&corev1.Holiday{Name: "Brücke am Freitag", FirstDay: d(2027, 5, 14)}); err != nil || len(f.seen) != 1 {
		t.Errorf("another name and no weekend: %v, %+v", err, f.seen)
	}
	f.err = errors.New("the lunch does not answer")
	if err := save(); code(err) != codes.Internal || s.count(`SELECT count(*) FROM school_holidays WHERE name = 'Brücke am Freitag'`) != 1 {
		t.Errorf("a feature that fails stops the save: %v", err)
	}
}

// The school's noon is saved like every section: with one audit row, a refusal that names it, and nothing for the same time again.
func TestSaveNoon(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	save := func(at string) error {
		_, err := s.save(karin, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Noon{Noon: at}})
		return err
	}
	if s.get().GetNoon() != "12:00" {
		t.Errorf("at first: %q", s.get().GetNoon())
	}
	if err := save("20:00"); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "noon" {
		t.Errorf("the evening: %v", err)
	}
	rows := s.audits()
	if err := save("11:35"); err != nil || s.get().GetNoon() != "11:35" || s.audits() != rows+1 {
		t.Errorf("saved: %v, %q", err, s.get().GetNoon())
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'noon' AND before_value LIKE '%12:00%' AND after_value LIKE '%11:35%'`); n != 1 {
		t.Errorf("%d audit rows with both times", n)
	}
	if err := save("11:35"); err != nil || s.audits() != rows+1 {
		t.Errorf("the same again: %v", err)
	}
}
