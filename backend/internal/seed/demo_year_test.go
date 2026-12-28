package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/seed/seedtest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The helpers of seedtest, under the names of this package.
var (
	townsDay        = seedtest.FirstDay
	demoPool        = seedtest.Pool
	resetAt         = seedtest.ResetAt
	resetWith       = seedtest.ResetWith
	checkOpenPlans  = seedtest.CheckOpenPlans
	checkPastEpochs = seedtest.CheckPastEpochs
)

func one[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	return seedtest.One[T](t, pool, sql, args...)
}

// yearCounts is what the demo's school year holds, for the comparison of two resets.
type yearCounts struct {
	students, modules int
	released          []int // per epoch number
	study             []int
	plans, enrolments int
	sheets, feedbacks int
}

// checkEpochJobs: the reminders of open completions, the notice after every epoch and the coach's two reminders are queued for the
// epochs of the reset, so asking for them again queues nothing (the feature's backfill ran before the reset and knows other epochs).
func checkEpochJobs(t *testing.T, pool *pgxpool.Pool, now time.Time, running bool) {
	t.Helper()
	const queued = `SELECT count(*) FROM background_jobs WHERE (kind LIKE 'epochs.completion\_%' OR kind IN ('epochs.trial_reminder', 'epochs.plan_reminder')) AND status = 'QUEUED'`
	n := one[int](t, pool, queued)
	if err := catalog.ScheduleCompletionJobs(context.Background(), pool, now, ""); err != nil {
		t.Fatal(err)
	}
	if err := catalog.ScheduleAllReminders(context.Background(), pool, now); err != nil {
		t.Fatal(err)
	}
	if after := one[int](t, pool, queued); after != n || (running && n == 0) {
		t.Errorf("%d jobs after the epochs are queued, %d are due", n, after)
	}
}

func countsOf(t *testing.T, pool *pgxpool.Pool) yearCounts {
	t.Helper()
	ctx := context.Background()
	var c yearCounts
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(DISTINCT student_id) FROM student_enrollments), (SELECT count(*) FROM modules),
		(SELECT count(*) FROM epoch_plans), (SELECT count(*) FROM enrolments), (SELECT count(*) FROM module_completions), (SELECT count(*) FROM offering_feedback_entries)`).
		Scan(&c.students, &c.modules, &c.plans, &c.enrolments, &c.sheets, &c.feedbacks); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `
		SELECT count(*) FILTER (WHERE o.status = 'RELEASED'), count(*) FILTER (WHERE o.status = 'RELEASED' AND m.kind = 'STUDY_TIME')
		FROM epochs e LEFT JOIN module_offerings o ON o.epoch_id = e.epoch_id LEFT JOIN modules m ON m.module_id = o.module_id
		WHERE year_released(e.academic_year_id) AND e.number <= 5
		GROUP BY e.number ORDER BY e.number`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var all, study int
		if err := rows.Scan(&all, &study); err != nil {
			t.Fatal(err)
		}
		c.released, c.study = append(c.released, all), append(c.study, study)
	}
	return c
}

// checkGrids asserts the size of the catalog per time grid and epoch (REQ-TECH-QA-011): 60 to 80 released offerings on the grid
// of the OS classes, each with one study-time offering in every module window; on a grid that a student uses besides it, some windowed
// offerings and BlockUntimed without a fixed time; on a grid nobody uses (the default grid is one), none.
func checkGrids(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT g.name = $1, e.number,
		       count(o.offering_id) FILTER (WHERE o.status = 'RELEASED' AND o.weekday IS NOT NULL),
		       count(o.offering_id) FILTER (WHERE o.status = 'RELEASED' AND o.weekday IS NULL),
		       count(o.offering_id) FILTER (WHERE o.status = 'RELEASED' AND m.kind = 'STUDY_TIME'),
		       (SELECT count(*) FROM time_windows w WHERE w.grid_id = g.time_grid_id AND w.kind = 'MODULE'),
		       EXISTS (SELECT 1 FROM student_enrollments se WHERE se.active_period @> lower(e.active_period) AND student_grid_id(se.student_id, lower(e.active_period)) = g.time_grid_id)
		FROM epochs e CROSS JOIN time_grids g
		LEFT JOIN module_offerings o ON o.epoch_id = e.epoch_id AND o.grid_id = g.time_grid_id
		LEFT JOIN modules m ON m.module_id = o.module_id
		WHERE year_released(e.academic_year_id) AND e.number <= 5
		GROUP BY g.time_grid_id, g.name, e.number, e.active_period ORDER BY g.name, e.number`, seed.UpperGrid.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	grids, unused := 0, 0
	for rows.Next() {
		var upper, used bool
		var epoch, windowed, untimed, study, windows int
		if err := rows.Scan(&upper, &epoch, &windowed, &untimed, &study, &windows, &used); err != nil {
			t.Fatal(err)
		}
		grids++
		switch {
		case upper:
			if all := windowed + untimed; all < 60 || all > 80 || windows != 25 || study != windows {
				t.Errorf("epoch %d, the grid of the OS classes: %d released offerings (want 60 to 80), %d of study time for %d module windows", epoch, all, study, windows)
			}
		case !used:
			unused++
			if windowed+untimed != 0 {
				t.Errorf("epoch %d: a grid no student uses holds %d offerings", epoch, windowed+untimed)
			}
		default:
			// A grid of the Basisstufe or the Mittelstufe (wish #166): windowed on Monday and Thursday where a teacher is free, and the rest
			// without a fixed time.
			if windowed < 3 || windowed > 12 || untimed != seed.BlockUntimed || study != 0 {
				t.Errorf("epoch %d, a grid a student uses: %d windowed (want 3 to 12), %d without a fixed time (want %d), %d of study time (want 0)", epoch, windowed, untimed, seed.BlockUntimed, study)
			}
		}
	}
	if grids != 35 || unused != 15 {
		t.Errorf("%d rows of grid and epoch, %d of them of grids nobody uses; want 7 grids in 5 epochs, three of the grids unused", grids, unused)
	}
}

// checkNextYear asserts that the demo has a school year in preparation (slice 11A.2a): with its epochs and holidays, without an offering or an
// enrolment. Four children stay without a class: in their towns no single class has their new grade, so somebody decides.
func checkNextYear(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if got := one[string](t, pool, `
		SELECT concat_ws(' ', (SELECT count(*) FROM epochs e WHERE e.academic_year_id = y.academic_year_id),
			(SELECT count(*) FROM module_offerings o JOIN epochs e USING (epoch_id) WHERE e.academic_year_id = y.academic_year_id),
			(SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.academic_year_id = y.academic_year_id),
			(SELECT count(*) FROM year_enrolments(y.academic_year_id, lower(y.period)) n WHERE n.state = 'STAYS' AND n.class_id IS NULL),
			(SELECT count(*) > 0 FROM school_holidays h WHERE h.academic_year_id = y.academic_year_id),
			(SELECT count(*) > 30 FROM year_enrolments(y.academic_year_id, lower(y.period)) n WHERE n.state = 'STAYS'),
			(SELECT string_agg(n.state || n.by_hand, ' ' ORDER BY n.by_hand, n.state) FROM year_enrolments(y.academic_year_id, lower(y.period)) n WHERE n.by_hand > 0 OR n.state = 'ENTERS'),
			(SELECT coach_on_level_change FROM school_settings))
		FROM academic_years y WHERE NOT year_released(y.academic_year_id)`); got != "5 0 0 5 t t ENTERS0 GOES1 STAYS2 STAYS4 STAYS16 OPEN" {
		t.Errorf("the school year in preparation: %s", got)
	}
}

// The demo seed holds a school year at the size of a real school (REQ-TECH-QA-011): about 50
// students, 60 to 80 released offerings per epoch with a study-time offering in every module window,
// an open enrolment window at the reset instant (an existing one, or the next epoch's moved to it),
// and the plans of the students with a login. A second reset gives the same. A reset takes many seconds, so what other files check of one
// runs here too: the towns and what a visitor changed (checkTowns, visit, pairTablets), and the locks of the longest one (checkLocks).
func TestReset_theDemoHoldsASchoolYear(t *testing.T) {
	t.Parallel()
	from, to, _ := seed.SchoolYear(seed.FixtureStart())
	eps := seed.Epochs(from, to)
	last := eps[len(eps)-1].First
	for name, tc := range map[string]struct {
		now     time.Time
		open    bool // a window is open after the reset
		moved   bool // no window is open by itself: the reset opens one
		running int  // the epoch that runs at the instant (0 for none)
		again   bool // reset a second time: once with the window as it was, once with a moved one
		visited bool // the towns are looked at, and visitors change everything before the second reset
		locks   bool // the locks of the reset are counted
		tablets bool // visitors paired a tablet before the second reset
	}{
		"inside the window of epoch 2": {townsDay, true, false, 1, true, true, false, false},
		"between two windows":          {seed.FixtureStart(), true, true, 3, true, false, false, true},
		"the summer break":             {time.Date(2027, 7, 20, 10, 0, 0, 0, clock.Zurich), false, false, 0, false, false, true, false},
		"while the last epoch runs":    {time.Date(last.Year(), last.Month(), last.Day()+2, 10, 0, 0, 0, clock.Zurich), false, false, 5, false, false, false, false},
		"the evening before an epoch":  {time.Date(eps[1].First.Year(), eps[1].First.Month(), eps[1].First.Day()-1, 19, 0, 0, 0, clock.Zurich), false, false, 0, false, false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var pool *pgxpool.Pool
			if tc.now.Equal(townsDay) {
				pool = demoPool(t) // its first reset was at this instant
			} else {
				pool = testfx.NewPool(t)
				if tc.locks {
					watchLocks(t, pool)
				}
				start := time.Now()
				resetAt(t, pool, tc.now)
				t.Logf("the reset took %s", time.Since(start))
			}
			if tc.locks {
				checkLocks(t, pool)
			}
			if tc.visited {
				checkTowns(t, pool)
				checkContacts(t, pool)
			}
			first := countsOf(t, pool)
			if first.students < 45 || first.students > 60 || len(first.released) != 5 {
				t.Fatalf("%d students, %d epochs", first.students, len(first.released))
			}
			checkGrids(t, pool)
			// An epoch to copy into, short and empty, while the last one has not begun, and Petra Lang prepares epochs (REQ-CUST-ACAD-105).
			spare := "0 Lang"
			if tc.now.Before(catalog.StartOf(last, 0)) {
				spare = "1 Lang"
			}
			if got := one[string](t, pool, `SELECT concat_ws(' ', (SELECT count(*) FROM epochs e WHERE year_released(e.academic_year_id) AND e.number = 6
				AND NOT EXISTS (SELECT 1 FROM module_offerings o WHERE o.epoch_id = e.epoch_id)), (SELECT string_agg(u.last_name, ' ') FROM epoch_preparers JOIN users u USING (user_id)))`); got != spare {
				t.Errorf("an epoch to copy into and who prepares epochs: %s, want %s", got, spare)
			}
			checkNextYear(t, pool)
			t.Logf("offerings per epoch %v, plans %d, enrolments %d", first.released, first.plans, first.enrolments)
			// Study time in every module window, and several offerings in each.
			if n := one[int](t, pool, `SELECT count(DISTINCT (o.weekday, o.first_window)) FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
				JOIN epochs e ON e.epoch_id = o.epoch_id AND year_released(e.academic_year_id) WHERE m.kind = 'STUDY_TIME' AND e.number = 2`); n != 25 {
				t.Errorf("study time in %d windows", n)
			}
			// The study time, and only it, does not count in the evaluation (the wish of the head of the partner school).
			if got := one[string](t, pool, `SELECT string_agg(title, ', ') FROM modules WHERE excluded_from_evaluation`); got != seed.StudyTimeTitle {
				t.Errorf("not counted: %s", got)
			}
			if n := one[int](t, pool, `SELECT min(c) FROM (SELECT count(*) c FROM time_windows w JOIN module_offerings o ON o.weekday = w.weekday
				AND w.position BETWEEN o.first_window AND o.last_window AND o.grid_id = w.grid_id
				JOIN time_grids g ON g.time_grid_id = w.grid_id AND g.name = $1 JOIN epochs e ON e.epoch_id = o.epoch_id AND year_released(e.academic_year_id) AND e.number = 2
				WHERE w.kind = 'MODULE' GROUP BY g.time_grid_id, w.weekday, w.position) x`, seed.UpperGrid.Name); n < 3 {
				t.Errorf("a module window of the grid of the OS classes has %d offerings", n)
			}
			// Variety: no fixed time, an own time, places, rules, topics.
			for what, sql := range map[string]string{
				"no fixed time": `weekday IS NULL`, "an own time": `starts_at IS NOT NULL`, "a maximum": `max_participants IS NOT NULL`,
				"a topic": `topic IS NOT NULL`, "a pass mark": `pass_percent IS NOT NULL`,
			} {
				if n := one[int](t, pool, `SELECT count(*) FROM module_offerings WHERE `+sql); n == 0 {
					t.Errorf("no offering with %s", what)
				}
			}
			for _, kind := range []string{"GRADE_RANGE", "PREREQUISITE", "AGREEMENT"} {
				if n := one[int](t, pool, `SELECT count(*) FROM module_rules WHERE kind = $1`, kind); n == 0 {
					t.Errorf("no %s rule", kind)
				}
			}
			// One window is open at the instant when one can be; it is the moved one when none was.
			wantOpen := 0
			if tc.open {
				wantOpen = 1
			}
			if n := one[int](t, pool, `SELECT count(*) FROM epochs WHERE year_released(academic_year_id) AND enrolment_window @> $1::timestamptz`, tc.now); n != wantOpen {
				t.Fatalf("%d windows are open, want %d", n, wantOpen)
			}
			if n := one[int](t, pool, `SELECT count(*) FROM epochs WHERE year_released(academic_year_id) AND lower(enrolment_window)::date = ($1::timestamptz AT TIME ZONE 'Europe/Zurich')::date`, tc.now); (n == 1) != tc.moved {
				t.Errorf("%d windows open on the day of the reset, moved is %v", n, tc.moved)
			}
			logins := one[int](t, pool, `SELECT count(*) FROM students WHERE user_id IS NOT NULL`)
			if tc.open {
				if n := one[int](t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'epochs.draw' AND payload IS NOT NULL
					AND run_at >= $1`, tc.now); n == 0 {
					t.Errorf("no draw job for the open window")
				}
				logins = checkOpenPlans(t, pool, tc.now)
			}
			if logins < 20 {
				t.Errorf("%d students with a login", logins)
			}
			if tc.running > 0 {
				if n := one[int](t, pool, `SELECT count(*) FROM epoch_plans p JOIN epochs e ON e.epoch_id = p.epoch_id AND year_released(e.academic_year_id) WHERE e.number = $1 AND p.state = 'CONFIRMED'`,
					tc.running); n != first.students {
					t.Errorf("%d confirmed plans of the running epoch for %d students", n, first.students)
				}
			}
			checkPastEpochs(t, pool, tc.now, logins)
			// The reset tells nobody: no notice and no email of the plans it wrote stays queued.
			if n := one[int](t, pool, `SELECT (SELECT count(*) FROM notifications WHERE kind LIKE 'epochs.%')
				+ (SELECT count(*) FROM background_jobs WHERE position('epochs.' in encode(payload, 'escape')) > 0 AND kind = 'notify.notice_email')`); n != 0 {
				t.Errorf("%d notices or emails of the seeded plans are left", n)
			}
			checkEpochJobs(t, pool, tc.now, tc.running > 0)
			if !tc.again {
				return
			}
			// No "enrolment open" job of the seed is left, and what the reset does not own survives it:
			// an unrelated job, an enrolment-open job queued before, a notice of a kept account.
			if n := one[int](t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'epochs.enrolment_open'`); n != 0 {
				t.Errorf("%d enrolment-open jobs queued by the seed are left", n)
			}
			ctx := context.Background()
			before := tc.now.Add(-time.Hour)
			for _, sql := range []string{
				`INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
					VALUES ('core', 'test.unrelated', '\x01', 'keep-unrelated', 'QUEUED', $1::timestamptz + interval '30 days', $2)`,
				`INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
					VALUES ('epochs', 'epochs.enrolment_open', '\x01', 'keep-open', 'QUEUED', $1::timestamptz + interval '30 days', $2)`,
				`INSERT INTO notifications (user_id, created_at, category, kind, subject_kind, subject_id, payload)
					SELECT user_id, $2, 'epochs', 'epochs.keep_me', 'ACCOUNT', user_id, '\x' FROM demo_personas WHERE persona = '` + seed.Nora.Persona + `' AND $1::timestamptz IS NOT NULL`,
			} {
				if _, err := pool.Exec(ctx, sql, tc.now, before); err != nil {
					t.Fatal(err)
				}
			}
			gone := func() {}
			if tc.visited {
				gone = visit(t, pool)
			}
			if tc.tablets {
				gone = pairTablets(t, pool, tc.now)
			}
			// A second reset gives the same.
			resetWith(t, pool, tc.now, seed.Testers{seed.Nora.Persona: "tester@example.ch"}) // Nora is a tester: her notices stay
			gone()
			for what, sql := range map[string]string{
				"the unrelated job":              `SELECT count(*) FROM background_jobs WHERE idempotency_key = 'keep-unrelated'`,
				"the earlier enrolment-open job": `SELECT count(*) FROM background_jobs WHERE idempotency_key = 'keep-open'`,
				"the earlier notice":             `SELECT count(*) FROM notifications WHERE kind = 'epochs.keep_me'`,
			} {
				if n := one[int](t, pool, sql); n != 1 {
					t.Errorf("%s: %d left after the reset, want 1", what, n)
				}
			}
			if n := one[int](t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'epochs.enrolment_open'`); n != 1 {
				t.Errorf("%d enrolment-open jobs after the second reset, want the one from before", n)
			}
			checkEpochJobs(t, pool, tc.now, tc.running > 0)
			if second := countsOf(t, pool); !sameCounts(first, second) {
				t.Errorf("the second reset gave %+v, the first %+v", second, first)
			}
		})
	}
}

func sameCounts(a, b yearCounts) bool {
	if a.students != b.students || a.modules != b.modules || a.plans != b.plans || a.enrolments != b.enrolments || a.sheets != b.sheets || a.feedbacks != b.feedbacks || len(a.released) != len(b.released) {
		return false
	}
	for i := range a.released {
		if a.released[i] != b.released[i] || a.study[i] != b.study[i] {
			return false
		}
	}
	return true
}

// pairTablets: a visitor's paired tablet is paired no more after a reset, and the times without use are the ones of the start (run by
// TestReset_theDemoHoldsASchoolYear, between its two resets).
func pairTablets(t *testing.T, pool *pgxpool.Pool, now time.Time) (gone func()) {
	t.Helper()
	for _, sql := range []string{
		`INSERT INTO device_codes (code_hash, refresh_hash, created_at, expires_at) VALUES ('c', 'r', $1::timestamptz, $1::timestamptz + interval '10 minutes')`,
		`INSERT INTO device_pairings (name, scope, paired_by, paired_at, last_seen_at, refresh_hash) SELECT 'Küche', 'kitchen', user_id, $1, $1, 'x' FROM users ORDER BY user_id LIMIT 1`,
		`UPDATE school_settings SET device_days = 7, device_person_minutes = 5 WHERE $1::timestamptz IS NOT NULL`,
	} {
		if _, err := pool.Exec(context.Background(), sql, now); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		if got := one[string](t, pool, `SELECT (SELECT count(*) FROM device_codes) || ' ' || (SELECT count(*) FROM device_pairings) || ' ' || device_days || ' ' || device_person_minutes FROM school_settings`); got != "0 0 90 15" {
			t.Errorf("after the reset: %s", got)
		}
	}
}
