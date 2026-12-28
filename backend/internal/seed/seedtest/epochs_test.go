package seedtest_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/seed/seedtest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every epoch is the running epoch and (from the second) the open-window epoch at some real reset
// instant; each combination (running 1 + open 2 up to running 4 + open 5) resets without an error and gives
// the plans of the open epoch (REQ-TECH-QA-011).
func TestReset_everyEpochCombination(t *testing.T) {
	t.Parallel()
	from, to, _ := seed.SchoolYear(seed.FixtureStart())
	eps := seed.Epochs(from, to)
	at := func(d time.Time, add int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day()+add, 10, 0, 0, 0, clock.Zurich)
	}
	for _, e := range eps {
		type combination struct {
			now   time.Time
			open  bool
			lunch bool // checkUsedLunch looks at it: a day in November
		}
		cases := map[string]combination{}
		// TestReset_theDemoHoldsASchoolYear has the window of epoch 2, epoch 3 while it runs, and the last one, during which no window is open.
		if e.Number < len(eps) {
			cases["the day it finished"] = combination{at(e.Last, 0), true, false}
			if e.Number != 3 {
				cases["while it runs"] = combination{at(e.First, 2), true, e.Number == 2}
			}
		}
		if e.Number == 1 {
			cases["the first day of school"] = combination{at(e.First, 0), true, false}
		}
		if e.Number > 2 { // the window of Epoch 1 lies in the school year before
			cases["in the window"] = combination{at(e.EnrolFirst, 1), true, false}
		}
		for name, tc := range cases {
			t.Run(fmt.Sprintf("epoch %d %s", e.Number, name), func(t *testing.T) {
				t.Parallel()
				pool := testfx.NewPool(t)
				start := time.Now()
				seedtest.ResetAt(t, pool, tc.now)
				took := time.Since(start)
				t.Logf("the reset took %s", took)
				want := 0
				if tc.open {
					want = 1
				}
				if n := seedtest.One[int](t, pool, `SELECT count(*) FROM epochs WHERE year_released(academic_year_id) AND enrolment_window @> $1::timestamptz`, tc.now); n != want {
					t.Fatalf("%d windows are open, want %d", n, want)
				}
				if tc.open {
					seedtest.CheckOpenPlans(t, pool, tc.now)
				}
				// Whoever is at the school has a confirmed plan of the epoch that runs, except on the first two days of the first one.
				plans := seedtest.One[int](t, pool, `SELECT count(*) FROM epoch_plans p JOIN epochs e ON e.epoch_id = p.epoch_id
					WHERE e.active_period @> $1::date AND p.state = 'CONFIRMED'`, catalog.Day(tc.now).Format(time.DateOnly))
				if started := !tc.now.Before(at(eps[0].First, 2)) && !tc.now.Before(at(e.First, 0)); (plans > 0) != started && name != "in the window" {
					t.Errorf("%d confirmed plans of the running epoch", plans)
				}
				seedtest.CheckPastEpochs(t, pool, tc.now, seedtest.One[int](t, pool, `SELECT count(*) FROM students WHERE user_id IS NOT NULL`))
				if tc.lunch {
					checkUsedLunch(t, pool, tc.now)
				}
			})
		}
	}
}

// checkUsedLunch: visitors who used the lunch do not stop the next reset, and leave nothing behind. fresh is a demo whose first reset was at now, a day in
// November (run by TestReset_everyEpochCombination).
func checkUsedLunch(t *testing.T, fresh *pgxpool.Pool, now time.Time) {
	t.Helper()
	pool := seedtest.Pool(t)
	for _, sql := range []string{
		`INSERT INTO meal_subscriptions (student_id, weekdays, menu, period_kind, first_day, created_at) SELECT student_id, 3, 'VEGAN', 'MONTH', '2026-11-03', '2026-11-02' FROM students LIMIT 1`,
		`INSERT INTO meal_day_overrides (student_id, meal_date, cancelled_at, waived_at) SELECT student_id, '2026-11-03', '2026-11-02', '2026-11-02' FROM students LIMIT 1`,
		`INSERT INTO billable_lines (kind, student_id, account_key, period_from, period_to, service_from, service_to, quantity, unit_rappen, amount_rappen, text, calculation, created_at)
		 SELECT 'meals.subscription', student_id, 'MONTH:2026-11', '2026-11-01', '2026-11-30', '2026-11-03', '2026-11-30', 8, 950, 7600, 'x', 'x', '2026-11-02' FROM students LIMIT 1`,
		`INSERT INTO staff_meals (kind, user_id, menu, meal_date, created_at) SELECT 'STAFF', user_id, 'VEGAN', '2026-11-03', '2026-11-02' FROM users u WHERE roles & 4 <> 0
		 AND NOT EXISTS (SELECT 1 FROM staff_meals m WHERE m.user_id = u.user_id AND m.meal_date = '2026-11-03') ORDER BY user_id LIMIT 1`,
		`INSERT INTO menus (week_start, updated_at) VALUES ('2027-01-11', '2026-11-02')`,
		`INSERT INTO meal_prices VALUES ('2026-12-01', 1200, 600)`,
		`INSERT INTO meal_weekdays (weekdays) VALUES (1)`,
		`UPDATE meal_settings SET cutoff = '07:00', periods = ARRAY['MONTH'], cost_centre = 'x'`,
		`WITH x AS (INSERT INTO export_runs (kind, subject_label, row_count, exported_at) VALUES ('MEAL_LINES_CSV', '2026-11', 1, '2026-11-02') RETURNING export_id)
		 UPDATE billable_lines SET consumed_at = '2026-11-02', export_id = x.export_id FROM x`,
		`WITH x AS (INSERT INTO sync_runs (kind, status, report, committable, created_at) VALUES ('meals', 'DRY_RUN', '\x00', false, '2026-11-02') RETURNING run_id)
		 INSERT INTO sync_issues (run_id, position, file, line, column_name, code, external_id, detail) SELECT run_id, 0, 'x', 1, 'x', 'x', 'x', 'x' FROM x`,
	} {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	seedtest.ResetAt(t, pool, now)
	// The same lunch as on a demo nobody used: the families, the kitchen's weeks, the staff and what is billed.
	for table, seeded := range map[string]bool{"meal_subscriptions": true, "meal_day_overrides": true, "billable_lines": true, "staff_meals": true, "staff_subscriptions": true, "meal_billing": true, "meal_flat_rates": true, "menus": true, "menu_dishes": true,
		"meal_weekdays": false, "export_runs": false, "sync_runs": false, "sync_issues": false} {
		count := `SELECT count(*)::int FROM ` + table
		if n, want := seedtest.One[int](t, pool, count), seedtest.One[int](t, fresh, count); n != want || (want > 0) != seeded {
			t.Errorf("%s has %d rows, on a fresh demo %d", table, n, want)
		}
	}
	// The parent persona has a child who eats, with a day signed off; the reset tells nobody.
	if n := seedtest.One[int](t, pool, `SELECT count(DISTINCT s.student_id)::int FROM meal_subscriptions s JOIN student_guardians USING (student_id) JOIN guardians g USING (guardian_id)
		JOIN demo_personas p ON p.user_id = g.user_id AND p.persona = 'UP-01' JOIN meal_day_overrides o ON o.student_id = s.student_id AND o.cancelled_at IS NOT NULL`); n == 0 {
		t.Error("no child of the parent persona has a day signed off")
	}
	if n := seedtest.One[int](t, pool, `SELECT count(*)::int FROM notifications WHERE kind LIKE 'meals.%'`); n != 0 {
		t.Errorf("%d notices of the lunch", n)
	}
	if got := seedtest.One[string](t, pool, `SELECT (SELECT string_agg(price_rappen || ' ' || staff_price_rappen, ',') FROM meal_prices) || ' ' || to_char(cutoff, 'HH24:MI') || ' ' || cardinality(periods) || ' ' || cost_centre || ' ' || weekdays_by FROM meal_settings`); got != "950 475 08:00 3 Verpflegung OFFICE" {
		t.Errorf("the settings of the lunch: %s", got)
	}
}
