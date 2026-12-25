package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// The seeded school: the year of today with its holidays, the defaults of the sign-in.
func TestRead_theSeed(t *testing.T) {
	pool := testfx.NewPool(t)
	a, err := settings.Read(context.Background(), pool, day(2027, 1, 11))
	if err != nil {
		t.Fatal(err)
	}
	if !a.Calendar.First.Equal(day(2026, 8, 17)) || !a.Calendar.Last.Equal(day(2027, 7, 2)) || len(a.Calendar.Holidays) != 8 ||
		a.SignIn != (settings.SignIn{LoginGrade: settings.DefaultLoginGrade}) || a.Version < 1 {
		t.Fatalf("%+v", a)
	}
}

// The year of today, else the next; a year that has ended is not shown (in the summer the school
// enters the next one). A school without a year has none, and saving its calendar creates one.
func TestCalendar_whichYear(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		today time.Time
		first time.Time
	}{
		{day(2027, 1, 11), day(2026, 8, 17)}, // inside 2026/27
		{day(2027, 7, 20), day(2027, 8, 16)}, // summer: the next
		{day(2029, 1, 1), time.Time{}},       // after all: none, never an ended year
		{day(2020, 1, 1), day(2026, 8, 17)},  // before all: the next
	} {
		a, err := settings.Read(ctx, pool, c.today)
		if err != nil || !a.Calendar.First.Equal(c.first) {
			t.Errorf("on %s: %v (%v), want %s", c.today.Format(time.DateOnly), a.Calendar.First, err, c.first.Format(time.DateOnly))
		}
	}

	for _, table := range []string{"student_enrollments", "classes", "academic_years"} {
		if _, err := pool.Exec(ctx, `DELETE FROM `+table); err != nil {
			t.Fatal(err)
		}
	}
	a, err := settings.Read(ctx, pool, day(2027, 1, 11))
	if err != nil || !a.Calendar.First.IsZero() || len(a.Calendar.Holidays) != 0 {
		t.Fatalf("no year: %+v %v", a.Calendar, err)
	}
	err = settings.SaveCalendar(ctx, pool, day(2027, 1, 11), settings.Calendar{First: day(2026, 8, 17), Last: day(2027, 7, 2),
		Holidays: []settings.Holiday{{Name: "B", First: day(2026, 10, 12)}, {Name: "A", First: day(2026, 10, 12), Last: day(2026, 10, 12)}}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = settings.Read(ctx, pool, day(2027, 1, 11))
	if err != nil || !a.Calendar.Last.Equal(day(2027, 7, 2)) || len(a.Calendar.Holidays) != 2 || a.Calendar.Holidays[0].Name != "A" {
		t.Fatalf("created: %+v %v", a.Calendar, err)
	}
	var name string
	if err := pool.QueryRow(ctx, `SELECT name FROM academic_years`).Scan(&name); err != nil || name != "2026/27" {
		t.Fatalf("year %q %v", name, err)
	}
}

func TestCleanCalendar(t *testing.T) {
	if _, err := settings.CleanCalendar(settings.Calendar{Last: day(2027, 7, 2)}); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), "first_day") {
		t.Errorf("no first day: %v", err)
	}
	if _, err := settings.CleanCalendar(settings.Calendar{First: day(2026, 8, 17)}); !strings.HasSuffix(err.Error(), "last_day") {
		t.Errorf("no last day: %v", err)
	}
	many := settings.Calendar{First: day(2026, 8, 17), Last: day(2027, 7, 2)}
	for i := range 101 {
		many.Holidays = append(many.Holidays, settings.Holiday{Name: "Tag", First: day(2026, 9, 1).AddDate(0, 0, i)})
	}
	if _, err := settings.CleanCalendar(many); err == nil || !strings.HasSuffix(err.Error(), "holiday") {
		t.Errorf("101 holidays: %v", err)
	}
	c, err := settings.CleanCalendar(settings.Calendar{First: day(2026, 8, 17), Last: day(2027, 7, 2), Holidays: []settings.Holiday{
		{Name: "Lang", First: day(2026, 10, 12), Last: day(2026, 10, 23)},
		{Name: "Kurz", First: day(2026, 10, 12), Last: day(2026, 10, 13)},
	}})
	if err != nil || c.Holidays[0].Name != "Kurz" {
		t.Fatalf("same first day: the shorter first: %+v %v", c.Holidays, err)
	}
}

func TestCleanSchool(t *testing.T) {
	for _, ok := range []string{"", "https://www.example.ch/datenschutz", "https://example.ch:8443/a?b=c#d"} {
		if _, err := settings.CleanSchool(settings.School{Name: "S", ShortName: "S", PrivacyURL: ok}); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://example.ch", "https://", "https:// example.ch", "https://u:p@example.ch", "https://exa\tmple.ch", "https://%zz"} {
		if _, err := settings.CleanSchool(settings.School{Name: "S", ShortName: "S", PrivacyURL: bad}); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
	for phone, ok := range map[string]bool{"": true, "+41440123456": true, "044 012 34 56": false, "+41": false, "+0440123456": false} {
		if _, err := settings.CleanSchool(settings.School{Name: "S", ShortName: "S", Phone: phone}); (err == nil) != ok {
			t.Errorf("the phone %q: %v", phone, err)
		}
	}
}

func TestWrites_refusalsAndDatabaseErrors(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if err := settings.SaveSignIn(ctx, pool, now, settings.SignIn{LoginGrade: 0}); !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("grade 0: %v", err)
	}
	if err := settings.SaveSchool(ctx, pool, now, settings.School{Name: "S"}); !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("no short name: %v", err)
	}
	if err := settings.SaveCalendar(ctx, pool, day(2027, 1, 11), settings.Calendar{}); !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("no year: %v", err)
	}
	a, err := settings.Read(ctx, pool, day(2027, 1, 11))
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Lock(ctx, pool, a.Version); err != nil {
		t.Fatal(err)
	}
	if err := settings.Lock(ctx, pool, a.Version-1); !errors.Is(err, settings.ErrStale) {
		t.Fatalf("an older version: %v", err)
	}
	// A last school day before today would end the year at once.
	past := settings.Calendar{YearID: a.Calendar.YearID, First: day(2026, 8, 17), Last: day(2027, 1, 10)}
	if err := settings.SaveCalendar(ctx, pool, day(2027, 1, 11), past); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), "last_day") {
		t.Fatalf("a last day before today: %v", err)
	}
	// A year that has ended, or one that does not exist, is never written.
	ended := settings.Calendar{YearID: a.Calendar.YearID, First: day(2027, 8, 16), Last: day(2028, 6, 30)}
	if err := settings.SaveCalendar(ctx, pool, day(2027, 7, 10), ended); !errors.Is(err, settings.ErrStale) {
		t.Fatalf("an ended year: %v", err)
	}
	ended.YearID = "00000000-0000-4000-8000-000000000999"
	if err := settings.SaveCalendar(ctx, pool, day(2027, 1, 11), ended); !errors.Is(err, settings.ErrStale) {
		t.Fatalf("a missing year: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	good := settings.Calendar{YearID: a.Calendar.YearID, First: day(2026, 8, 17), Last: day(2027, 7, 2), Holidays: []settings.Holiday{{Name: "A", First: day(2026, 10, 12)}}}
	for what, err := range map[string]error{
		"lock":     settings.Lock(cancelled, pool, 1),
		"school":   settings.SaveSchool(cancelled, pool, now, settings.School{Name: "S", ShortName: "S"}),
		"calendar": settings.SaveCalendar(cancelled, pool, day(2027, 1, 11), good),
		"sign-in":  settings.SaveSignIn(cancelled, pool, now, settings.SignIn{LoginGrade: 9}),
	} {
		if err == nil || errors.Is(err, settings.ErrInvalid) {
			t.Errorf("%s on a cancelled context: %v", what, err)
		}
	}
	if _, err := settings.Bump(cancelled, pool, now); err == nil {
		t.Error("bump on a cancelled context")
	}
	if _, err := settings.Read(cancelled, pool, day(2027, 1, 11)); err == nil {
		t.Error("read on a cancelled context")
	}
	// The holidays of a year that a failing statement left half-written roll back with their transaction.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE school_holidays ADD CONSTRAINT probe CHECK (name <> 'A')`); err != nil {
		t.Fatal(err)
	}
	if err := settings.SaveCalendar(ctx, tx, day(2027, 1, 11), good); err == nil || errors.Is(err, settings.ErrInvalid) {
		t.Errorf("a refused holiday: %v", err)
	}
	_ = tx.Rollback(ctx)

	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Read(ctx, pool, day(2027, 1, 11)); !errors.Is(err, settings.ErrNotInitialised) {
		t.Errorf("read before init: %v", err)
	}
	if err := settings.Lock(ctx, pool, 1); !errors.Is(err, settings.ErrNotInitialised) {
		t.Errorf("lock before init: %v", err)
	}
}

// UJ-17.S84, UJ-17.E65: while a year holds today a next one can be created, with its holidays, once;
// it must begin after the last day of the current one.
func TestSaveCalendar_nextYearWhileTheCurrentRuns(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	today := day(2027, 1, 11)
	a, err := settings.Read(ctx, pool, today)
	if err != nil || !a.CanCreateNext || a.NextCalendar.YearID != "" {
		t.Fatalf("before: %+v %v", a, err)
	}
	next := settings.Calendar{First: day(2027, 8, 16), Last: day(2028, 7, 31), Holidays: []settings.Holiday{{Name: "Herbstferien", First: day(2027, 10, 11), Last: day(2027, 10, 22)}}}
	for _, bad := range []time.Time{day(2027, 7, 2), day(2027, 1, 1)} {
		c := next
		c.First = bad
		if err := settings.SaveCalendar(ctx, pool, today, c); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), "first_day") {
			t.Errorf("first day %s: %v", bad.Format(time.DateOnly), err)
		}
	}
	if err := settings.SaveCalendar(ctx, pool, today, next); err != nil {
		t.Fatal(err)
	}
	a, err = settings.Read(ctx, pool, today)
	if err != nil || a.CanCreateNext || a.NextCalendar.YearID == "" || !a.NextCalendar.First.Equal(next.First) ||
		!a.NextCalendar.Last.Equal(next.Last) || len(a.NextCalendar.Holidays) != 1 || !a.Calendar.Last.Equal(day(2027, 7, 2)) {
		t.Fatalf("after: %+v %v", a, err)
	}
	if err := settings.SaveCalendar(ctx, pool, today, settings.Calendar{First: day(2028, 8, 14), Last: day(2029, 7, 31)}); !errors.Is(err, settings.ErrInvalid) ||
		!strings.HasSuffix(err.Error(), "next_year_exists") {
		t.Errorf("a second year ahead: %v", err)
	}
	// The next year is read-only to nobody: it changes until it begins, then it is the year of today.
	next.YearID = a.NextCalendar.YearID
	next.Last = day(2028, 7, 28)
	if err := settings.SaveCalendar(ctx, pool, today, next); err != nil {
		t.Fatal(err)
	}
	if err := settings.SaveCalendar(ctx, pool, day(2027, 8, 16), next); err != nil {
		t.Fatalf("on its first day: %v", err)
	}
	a, err = settings.Read(ctx, pool, day(2027, 8, 16))
	if err != nil || a.Calendar.YearID != "" || a.NextCalendar.YearID != next.YearID || a.CanCreateNext {
		t.Fatalf("on the first day, not released: %+v %v", a, err)
	}
	release(t, pool)
	a, err = settings.Read(ctx, pool, day(2027, 8, 16))
	if err != nil || a.Calendar.YearID != next.YearID || a.NextCalendar.YearID != "" || !a.CanCreateNext {
		t.Fatalf("on the first day: %+v %v", a, err)
	}
}

// release releases the year in preparation (what the button *Schuljahr freigeben* does is slice 11A.2d).
func release(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE academic_years SET released_at = '2027-07-01' WHERE released_at IS NULL`); err != nil {
		t.Fatal(err)
	}
}

// REQ-CUST-GOV-062 (docs/architecture/SCHOOL-YEAR.md §2): a year in preparation is never the year of today, not in the summer and not after its
// first day; released, it is the next one from the summer on.
func TestRead_theYearOfToday(t *testing.T) {
	ctx := context.Background()
	const now, next, none = "2026/27", "2027/28", ""
	for _, c := range []struct {
		day              time.Time
		current, ahead   string // not released
		current2, ahead2 string // released
	}{
		{day(2027, 1, 11), now, next, now, next},
		{day(2027, 7, 2), now, next, now, next}, // the last school day
		{day(2027, 7, 3), none, next, next, none},
		{day(2027, 7, 20), none, next, next, none},
		{day(2027, 8, 15), none, next, next, none},
		{day(2027, 8, 16), none, next, next, none}, // the first school day
		{day(2027, 8, 25), none, next, next, none},
		{day(2028, 7, 8), none, none, none, none},
	} {
		t.Run(c.day.Format(time.DateOnly), func(t *testing.T) {
			pool := testfx.NewPool(t)
			if err := settings.SaveCalendar(ctx, pool, day(2027, 1, 11), settings.Calendar{First: day(2027, 8, 16), Last: day(2028, 7, 7)}); err != nil {
				t.Fatal(err)
			}
			names := map[string]string{}
			rows, err := pool.Query(ctx, `SELECT academic_year_id::text, name FROM academic_years`)
			if err != nil {
				t.Fatal(err)
			}
			var id, name string
			if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
				t.Fatal(err)
			}
			check := func(current, ahead string) {
				a, err := settings.Read(ctx, pool, c.day)
				if err != nil || names[a.Calendar.YearID] != current || names[a.NextCalendar.YearID] != ahead {
					t.Errorf("the year of today %q and the next %q, want %q and %q; %v", names[a.Calendar.YearID], names[a.NextCalendar.YearID], current, ahead, err)
				}
			}
			check(c.current, c.ahead)
			release(t, pool)
			check(c.current2, c.ahead2)
		})
	}
}
