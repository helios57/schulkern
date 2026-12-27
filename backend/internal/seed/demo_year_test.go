package seed_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// yearCounts is what the demo's school year holds, for the comparison of two resets.
type yearCounts struct {
	students, modules int
	released          []int // per epoch number
	study             []int
	plans, enrolments int
	sheets, feedbacks int
}

// testBuild is the checksum of this build of the tests.
var testBuild = sync.OnceValues(func() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	build, err := os.ReadFile(path)
	return fmt.Sprintf("%x", sha256.Sum256(build)), err
})

// demoPool is a clone of a database that a first reset at townsDay has filled. The tests of what a second reset does to it share that first
// one, which takes seconds; the template belongs to this build of the tests.
func demoPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	build, err := testBuild()
	if err != nil {
		t.Fatal(err)
	}
	return testfx.DerivedTemplate{
		Variant: "seed tests, the demo at townsDay, build " + build,
		Fill: func(ctx context.Context, db *pgx.ConnConfig) error {
			conn, err := pgx.ConnectConfig(ctx, db)
			if err != nil {
				return err
			}
			defer conn.Close(ctx)
			dir, err := os.MkdirTemp("", "demo-blobs")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			blobs, err := blob.Open(dir)
			if err != nil {
				return err
			}
			defer blobs.Close()
			if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, townsDay); err != nil {
				return err
			}
			return seed.Reset(ctx, conn, blobs, townsDay, nil, "")
		},
	}.NewPool(t)
}

func resetAt(t *testing.T, pool *pgxpool.Pool, now time.Time) time.Duration {
	t.Helper()
	return resetWith(t, pool, now, nil)
}

func resetWith(t *testing.T, pool *pgxpool.Pool, now time.Time, testers seed.Testers) time.Duration {
	t.Helper()
	ctx := context.Background()
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, now); err != nil {
		t.Fatal(err)
	}
	start := time.Now() //nolint: measuring the reset, not business time
	if err := seed.Reset(ctx, conn, blobs, now, testers, ""); err != nil {
		t.Fatal(err)
	}
	return time.Since(start)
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
		WHERE year_released(e.academic_year_id)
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
		WHERE year_released(e.academic_year_id)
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

func one[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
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
				t.Logf("the reset took %s", resetAt(t, pool, tc.now))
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

// checkPastEpochs: in every epoch that is over each student with a login had a confirmed plan of 12 to 14 offerings, every one but the
// study time has a completion sheet with one of the statuses that settle it, study time has none, and the statistics of the school have
// figures; an epoch that is not over has no sheet and no feedback (UJ-13.S8).
func checkPastEpochs(t *testing.T, pool *pgxpool.Pool, now time.Time, logins int) {
	t.Helper()
	if n := one[int](t, pool, `SELECT (SELECT count(*) FROM module_completions) + (SELECT count(*) FROM offering_feedback_entries) - (SELECT count(*) FROM enrolments en
		JOIN epoch_plans p ON p.plan_id = en.plan_id JOIN epochs e ON e.epoch_id = p.epoch_id JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id AND m.kind <> 'STUDY_TIME' WHERE upper(e.active_period) <= $1::date)`, catalog.Day(now).Format(time.DateOnly)); n != 0 {
		t.Errorf("%d more sheets and personal feedbacks than evaluated modules of the epochs that are over", n)
	}
	from, to, _ := seed.SchoolYear(now)
	eps := seed.Epochs(from, to)
	for i, e := range eps {
		if !catalog.Day(now).After(e.Last) {
			continue
		}
		const mine = ` FROM epoch_plans p JOIN epochs e ON e.epoch_id = p.epoch_id JOIN students st ON st.student_id = p.student_id AND st.user_id IS NOT NULL
			JOIN enrolments en ON en.plan_id = p.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id WHERE e.number = $1`
		if n := one[int](t, pool, `SELECT count(*) FROM (SELECT p.plan_id`+mine+` AND p.state = 'CONFIRMED' AND en.status = 'CONFIRMED'
			GROUP BY p.plan_id HAVING count(*) BETWEEN 12 AND 14 AND bool_and((mc.status IS NULL) = (m.kind = 'STUDY_TIME'))) x`, e.Number); n != logins {
			t.Errorf("epoch %d: %d confirmed plans of 12 to 14 offerings, each but the study time with its sheet, for %d students with a login", e.Number, n, logins)
		}
		if n := one[int](t, pool, `SELECT count(DISTINCT mc.status)`+mine, e.Number); n != 5 {
			t.Errorf("epoch %d: %d statuses, want the five that settle a module", e.Number, n)
		}
		for what, cond := range map[string]string{"an upgrade": "mc.upgrades IS NOT NULL AND mc.upgrades <> ''", "a comment": "mc.comment <> ''",
			"a test result": "mc.tests_percent IS NOT NULL", "a completed prerequisite": "EXISTS (SELECT 1 FROM module_rules r WHERE r.module_id = m.module_id AND r.kind = 'PREREQUISITE')"} {
			if e.Number == 1 && what == "a completed prerequisite" {
				continue // no epoch before it
			}
			if one[int](t, pool, `SELECT count(*)`+mine+` AND `+cond, e.Number) == 0 {
				t.Errorf("epoch %d: no sheet with %s", e.Number, what)
			}
		}
		if rated := ratedGoals(t, pool, e.Number); rated == 0 {
			t.Errorf("epoch %d: no sheet rates a goal", e.Number)
		}
		// The places of an offering with a maximum were taken, never more than there are.
		if n := one[int](t, pool, `SELECT count(*) FROM (SELECT o.offering_id`+mine+` AND o.max_participants IS NOT NULL GROUP BY o.offering_id, o.max_participants
			HAVING count(*) <= o.max_participants) x`, e.Number); n < 3 || n != one[int](t, pool, `SELECT count(DISTINCT o.offering_id)`+mine+` AND o.max_participants IS NOT NULL`, e.Number) {
			t.Errorf("epoch %d: %d offerings with a maximum have participants within it", e.Number, n)
		}
		// Whoever takes completions was told on the last day, her family on the first day of the next epoch, when that has come.
		told, families := one[int](t, pool, `SELECT count(DISTINCT p.plan_id)`+mine+` AND p.completions_notified_at < upper(e.closing_week)::timestamp AT TIME ZONE 'Europe/Zurich'`, e.Number), 0
		if i+1 < len(eps) && !catalog.Day(now).Before(eps[i+1].First) {
			families = logins
		}
		if n := one[int](t, pool, `SELECT count(DISTINCT p.plan_id)`+mine+` AND p.parents_notified_by IS NULL
			AND (p.parents_notified_at AT TIME ZONE 'Europe/Zurich')::date = $2::date`, e.Number, eps[min(i+1, len(eps)-1)].First.Format(time.DateOnly)); n != families || told != logins {
			t.Errorf("epoch %d: %d students and %d families were told, want %d and %d", e.Number, told, n, logins, families)
		}
		checkFeedback(t, pool, e.Number)
		admin := one[string](t, pool, `SELECT user_id::text FROM demo_personas WHERE persona = '`+seed.Karin.Persona+`'`)
		svc := reports.NewServiceOn(pool, clocktest.NewFakeClock(now), slog.New(slog.DiscardHandler))
		res, err := svc.GetSchoolStatistics(session.WithPrincipal(context.Background(), session.Principal{UserID: admin, SessionID: "s", Roles: authz.RoleSchoolAdmin}),
			&epochsv1.GetSchoolStatisticsRequest{EpochId: one[string](t, pool, `SELECT epoch_id::text FROM epochs WHERE year_released(academic_year_id) AND number = $1`, e.Number)})
		if err != nil {
			t.Fatal(err)
		}
		stats := res.GetStatistics().GetStatistics()
		if rows := stats.GetRows(); len(rows) != logins {
			t.Errorf("epoch %d: the statistics list %d students, %d have a login", e.Number, len(rows), logins)
		}
		for _, r := range stats.GetRows() {
			if f := r.GetFigures(); f.GetEnrolledTenths() < 150 || f.GetCompletedTenths() == 0 || f.GetOpenModules() != 0 {
				t.Errorf("epoch %d, %s: %v", e.Number, r.GetName(), f)
			}
		}
		for _, r := range stats.GetFeedback() {
			if r.GetOfferings() < 3 || r.GetWritten() != r.GetOfferings() {
				t.Errorf("epoch %d, %s: %d of %d feedbacks are written", e.Number, r.GetName(), r.GetWritten(), r.GetOfferings())
			}
		}
	}
	// Nothing the seed wrote lies after the reset: the last plans are made and submitted at its instant.
	if n := one[int](t, pool, `SELECT count(*) FROM (SELECT greatest(created_at, updated_at, submitted_at, confirmed_at, completions_notified_at, parents_notified_at) AS at FROM epoch_plans
		UNION ALL SELECT greatest(created_at, updated_at, override_at) FROM enrolments UNION ALL SELECT recorded_at FROM module_completions
		UNION ALL SELECT updated_at FROM offering_feedback UNION ALL SELECT updated_at FROM offering_feedback_entries UNION ALL SELECT updated_at FROM year_summaries) x
		WHERE at > $1`, now); n != 0 {
		t.Errorf("%d rows of plans, enrolments and what followed lie in the future", n)
	}
	checkNoRepetition(t, pool)
	checkSummaries(t, pool, now, eps[len(eps)-1].First)
}

// ratedGoals counts the learning goals that the sheets of an epoch rate; a stored list of unrated goals counts none.
func ratedGoals(t *testing.T, pool *pgxpool.Pool, epoch int) (n int) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT mc.goal_ratings FROM module_completions mc JOIN enrolments en ON en.enrolment_id = mc.enrolment_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id AND year_released(e.academic_year_id) WHERE e.number = $1 AND mc.goal_ratings IS NOT NULL`, epoch)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if _, err := pgx.ForEachRow(rows, []any{&raw}, func() error {
		var s epochsv1.StoredGoalRatings
		if err := proto.Unmarshal(raw, &s); err != nil {
			return err
		}
		for _, g := range s.Goals {
			if g.GetLevel() > 0 {
				n++
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// checkFeedback: in an epoch that is over every child without a login attended some modules, each with a general part and two or three
// sentences of its own, and the texts vary.
func checkFeedback(t *testing.T, pool *pgxpool.Pool, epoch int) {
	t.Helper()
	const mine = ` FROM students st JOIN epoch_plans p ON p.student_id = st.student_id JOIN epochs e ON e.epoch_id = p.epoch_id JOIN enrolments en ON en.plan_id = p.plan_id
		LEFT JOIN offering_feedback f ON f.offering_id = en.offering_id LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = en.enrolment_id
		WHERE st.user_id IS NULL AND e.number = $1`
	children := one[int](t, pool, `SELECT count(DISTINCT student_id) FROM students JOIN student_enrollments USING (student_id) WHERE user_id IS NULL`)
	if n := one[int](t, pool, `SELECT count(*) FROM (SELECT st.student_id`+mine+` AND p.state = 'CONFIRMED' AND en.status = 'CONFIRMED' GROUP BY st.student_id
		HAVING count(*) BETWEEN 3 AND 5 AND bool_and(f.general_text <> '' AND fe.text <> '')) x`, epoch); n != children || children == 0 {
		t.Errorf("epoch %d: %d children have 3 to 5 modules with a feedback, want all %d", epoch, n, children)
	}
	if n := one[int](t, pool, `SELECT count(*)`+mine+` AND (length(regexp_replace(fe.text, '[^.]', '', 'g')) NOT BETWEEN 2 AND 3 OR position(st.first_name in fe.text) = 0
		OR fe.text LIKE '%\%%' OR f.general_text LIKE '%\%%')`, epoch); n != 0 {
		t.Errorf("epoch %d: %d texts are not two or three sentences about the child", epoch, n)
	}
	if all, distinct := one[int](t, pool, `SELECT count(*)`+mine, epoch), one[int](t, pool, `SELECT count(DISTINCT fe.text)`+mine, epoch); distinct < all*9/10 {
		t.Errorf("epoch %d: %d of %d texts differ", epoch, distinct, all)
	}
}

// checkNoRepetition: nobody takes a module a second time, except study time and the epochs of a series, and a module that requires
// another comes in a later epoch than that one, which was completed when its epoch is over.
func checkNoRepetition(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	const taken = `WITH taken AS (SELECT p.student_id, o.module_id, o.series_id, e.number, e.epoch_id, mc.status FROM enrolments en JOIN epoch_plans p ON p.plan_id = en.plan_id
		JOIN epochs e ON e.epoch_id = p.epoch_id JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id AND m.kind <> 'STUDY_TIME'
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id) `
	if n := one[int](t, pool, taken+`SELECT count(*) FROM taken a JOIN taken b USING (student_id, module_id) WHERE a.number < b.number
		AND (a.series_id IS NULL OR a.series_id IS DISTINCT FROM b.series_id)`); n != 0 {
		t.Errorf("%d modules are taken a second time", n)
	}
	if n := one[int](t, pool, taken+`SELECT count(*) FROM taken a JOIN module_rules r ON r.module_id = a.module_id AND r.kind = 'PREREQUISITE' WHERE NOT EXISTS (
		SELECT 1 FROM taken b WHERE b.student_id = a.student_id AND b.module_id = r.requires_module_id AND b.number < a.number
		AND coalesce(b.status, '') NOT IN ('NOT_COMPLETED', 'WORK_MISSING'))`); n != 0 {
		t.Errorf("%d modules are taken before the module they require is completed", n)
	}
}

// ofThisYear is the class of each child in the running school year; the demo has the one before as well.
const ofThisYear = `(SELECT DISTINCT ON (student_id) * FROM student_enrollments ORDER BY student_id, active_period DESC)`

// checkSummaries: from the first day of the last epoch on, when a school can write them, each child whose level prints the year summary
// has one; before it there is none. The summaries of a child whose year report is finished were confirmed there.
func checkSummaries(t *testing.T, pool *pgxpool.Pool, now, from time.Time) {
	t.Helper()
	const unreported = ` AND NOT EXISTS (SELECT 1 FROM year_reports r WHERE r.student_id = se.student_id AND r.state = 'FINISHED')`
	want := 0
	if !catalog.Day(now).Before(from) {
		want = one[int](t, pool, `SELECT count(*) FROM `+ofThisYear+` se JOIN school_levels l ON se.grade BETWEEN l.grade_from AND l.grade_to
			JOIN level_evaluations ev ON ev.level_id = l.level_id WHERE ev.mode = 'FEEDBACK_YEAR_REPORT'`+unreported)
	}
	if n := one[int](t, pool, `SELECT count(*) FROM year_summaries se WHERE length(text) > 50`+unreported); n != want {
		t.Errorf("%d year summaries, want %d", n, want)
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

// checkOpenPlans checks the plans of the open epoch (12 to 14 enrolments, the demo student's a draft)
// and returns the number of students with a login.
func checkOpenPlans(t *testing.T, pool *pgxpool.Pool, now time.Time) int {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT s.last_name || ' ' || s.first_name, u.email, p.state, count(en.*) FILTER (WHERE en.status <> 'CANCELLED')
		FROM students s JOIN users u ON u.user_id = s.user_id
		JOIN epochs e ON e.enrolment_window @> $1::timestamptz AND year_released(e.academic_year_id)
		LEFT JOIN epoch_plans p ON p.student_id = s.student_id AND p.epoch_id = e.epoch_id
		LEFT JOIN enrolments en ON en.plan_id = p.plan_id
		GROUP BY s.student_id, u.email, p.state, s.last_name, s.first_name`, now)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	logins := 0
	for rows.Next() {
		var name, email string
		var state *string
		var n int
		if err := rows.Scan(&name, &email, &state, &n); err != nil {
			t.Fatal(err)
		}
		logins++
		if email == seed.Nora.Email {
			if state == nil || *state != "DRAFT" || n < 1 || n > 6 {
				t.Errorf("the demo student has a %v plan with %d enrolments", state, n)
			}
		} else if n < 12 || n > 14 {
			t.Errorf("%s has %d enrolments", name, n)
		}
	}
	return logins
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
				took := resetAt(t, pool, tc.now)
				t.Logf("the reset took %s", took)
				want := 0
				if tc.open {
					want = 1
				}
				if n := one[int](t, pool, `SELECT count(*) FROM epochs WHERE year_released(academic_year_id) AND enrolment_window @> $1::timestamptz`, tc.now); n != want {
					t.Fatalf("%d windows are open, want %d", n, want)
				}
				if tc.open {
					checkOpenPlans(t, pool, tc.now)
				}
				// Whoever is at the school has a confirmed plan of the epoch that runs, except on the first two days of the first one.
				plans := one[int](t, pool, `SELECT count(*) FROM epoch_plans p JOIN epochs e ON e.epoch_id = p.epoch_id
					WHERE e.active_period @> $1::date AND p.state = 'CONFIRMED'`, catalog.Day(tc.now).Format(time.DateOnly))
				if started := !tc.now.Before(at(eps[0].First, 2)) && !tc.now.Before(at(e.First, 0)); (plans > 0) != started && name != "in the window" {
					t.Errorf("%d confirmed plans of the running epoch", plans)
				}
				checkPastEpochs(t, pool, tc.now, one[int](t, pool, `SELECT count(*) FROM students WHERE user_id IS NOT NULL`))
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
	pool := demoPool(t)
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
	resetAt(t, pool, now)
	// The same lunch as on a demo nobody used: the families, the kitchen's weeks, the staff and what is billed.
	for table, seeded := range map[string]bool{"meal_subscriptions": true, "meal_day_overrides": true, "billable_lines": true, "staff_meals": true, "staff_subscriptions": true, "meal_billing": true, "meal_flat_rates": true, "menus": true, "menu_dishes": true,
		"meal_weekdays": false, "export_runs": false, "sync_runs": false, "sync_issues": false} {
		count := `SELECT count(*)::int FROM ` + table
		if n, want := one[int](t, pool, count), one[int](t, fresh, count); n != want || (want > 0) != seeded {
			t.Errorf("%s has %d rows, on a fresh demo %d", table, n, want)
		}
	}
	// The parent persona has a child who eats, with a day signed off; the reset tells nobody.
	if n := one[int](t, pool, `SELECT count(DISTINCT s.student_id)::int FROM meal_subscriptions s JOIN student_guardians USING (student_id) JOIN guardians g USING (guardian_id)
		JOIN demo_personas p ON p.user_id = g.user_id AND p.persona = 'UP-01' JOIN meal_day_overrides o ON o.student_id = s.student_id AND o.cancelled_at IS NOT NULL`); n == 0 {
		t.Error("no child of the parent persona has a day signed off")
	}
	if n := one[int](t, pool, `SELECT count(*)::int FROM notifications WHERE kind LIKE 'meals.%'`); n != 0 {
		t.Errorf("%d notices of the lunch", n)
	}
	if got := one[string](t, pool, `SELECT (SELECT string_agg(price_rappen || ' ' || staff_price_rappen, ',') FROM meal_prices) || ' ' || to_char(cutoff, 'HH24:MI') || ' ' || cardinality(periods) || ' ' || cost_centre || ' ' || weekdays_by FROM meal_settings`); got != "950 475 08:00 3 Verpflegung OFFICE" {
		t.Errorf("the settings of the lunch: %s", got)
	}
}
