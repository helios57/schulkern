// Package seedtest is what the tests of the example data share: a demo that was reset once, the reset itself, and the checks of the plans of a school
// year. The resets at every epoch of a year are tested here and not beside the others, because the two halves then run at the same time.
package seedtest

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

// FirstDay is the instant of the demo of Pool, inside the window of epoch 2.
var FirstDay = time.Date(2026, 10, 5, 10, 0, 0, 0, clock.Zurich)

// testBuild is the checksum of this build of the tests.
var testBuild = sync.OnceValues(func() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	build, err := os.ReadFile(path)
	return fmt.Sprintf("%x", sha256.Sum256(build)), err
})

// Pool is a clone of a database that a first reset at FirstDay has filled. The tests of what a second reset does to it share that first
// One, which takes seconds; the template belongs to this build of the tests.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	build, err := testBuild()
	if err != nil {
		t.Fatal(err)
	}
	return testfx.DerivedTemplate{
		Variant: "seed tests, the demo at FirstDay, build " + build,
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
			if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, FirstDay); err != nil {
				return err
			}
			return seed.Reset(ctx, conn, blobs, FirstDay, nil, "")
		},
	}.NewPool(t)
}

func ResetAt(t *testing.T, pool *pgxpool.Pool, now time.Time) {
	t.Helper()
	ResetWith(t, pool, now, nil)
}

func ResetWith(t *testing.T, pool *pgxpool.Pool, now time.Time, testers seed.Testers) {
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
	if err := seed.Reset(ctx, conn, blobs, now, testers, ""); err != nil {
		t.Fatal(err)
	}
}

func One[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// CheckOpenPlans checks the plans of the open epoch (12 to 14 enrolments, the demo student's a draft)
// and returns the number of students with a login.
func CheckOpenPlans(t *testing.T, pool *pgxpool.Pool, now time.Time) int {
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

// CheckPastEpochs: in every epoch that is over each student with a login had a confirmed plan of 12 to 14 offerings, every one but the
// study time has a completion sheet with one of the statuses that settle it, study time has none, and the statistics of the school have
// figures; an epoch that is not over has no sheet and no feedback (UJ-13.S8).
func CheckPastEpochs(t *testing.T, pool *pgxpool.Pool, now time.Time, logins int) {
	t.Helper()
	if n := One[int](t, pool, `SELECT (SELECT count(*) FROM module_completions) + (SELECT count(*) FROM offering_feedback_entries) - (SELECT count(*) FROM enrolments en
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
		if n := One[int](t, pool, `SELECT count(*) FROM (SELECT p.plan_id`+mine+` AND p.state = 'CONFIRMED' AND en.status = 'CONFIRMED'
			GROUP BY p.plan_id HAVING count(*) BETWEEN 12 AND 14 AND bool_and((mc.status IS NULL) = (m.kind = 'STUDY_TIME'))) x`, e.Number); n != logins {
			t.Errorf("epoch %d: %d confirmed plans of 12 to 14 offerings, each but the study time with its sheet, for %d students with a login", e.Number, n, logins)
		}
		if n := One[int](t, pool, `SELECT count(DISTINCT mc.status)`+mine, e.Number); n != 5 {
			t.Errorf("epoch %d: %d statuses, want the five that settle a module", e.Number, n)
		}
		for what, cond := range map[string]string{"an upgrade": "mc.upgrades IS NOT NULL AND mc.upgrades <> ''", "a comment": "mc.comment <> ''",
			"a test result": "mc.tests_percent IS NOT NULL", "a completed prerequisite": "EXISTS (SELECT 1 FROM module_rules r WHERE r.module_id = m.module_id AND r.kind = 'PREREQUISITE')"} {
			if e.Number == 1 && what == "a completed prerequisite" {
				continue // no epoch before it
			}
			if One[int](t, pool, `SELECT count(*)`+mine+` AND `+cond, e.Number) == 0 {
				t.Errorf("epoch %d: no sheet with %s", e.Number, what)
			}
		}
		if rated := ratedGoals(t, pool, e.Number); rated == 0 {
			t.Errorf("epoch %d: no sheet rates a goal", e.Number)
		}
		// The places of an offering with a maximum were taken, never more than there are.
		if n := One[int](t, pool, `SELECT count(*) FROM (SELECT o.offering_id`+mine+` AND o.max_participants IS NOT NULL GROUP BY o.offering_id, o.max_participants
			HAVING count(*) <= o.max_participants) x`, e.Number); n < 3 || n != One[int](t, pool, `SELECT count(DISTINCT o.offering_id)`+mine+` AND o.max_participants IS NOT NULL`, e.Number) {
			t.Errorf("epoch %d: %d offerings with a maximum have participants within it", e.Number, n)
		}
		// Whoever takes completions was told on the last day, her family on the first day of the next epoch, when that has come.
		told, families := One[int](t, pool, `SELECT count(DISTINCT p.plan_id)`+mine+` AND p.completions_notified_at < upper(e.closing_week)::timestamp AT TIME ZONE 'Europe/Zurich'`, e.Number), 0
		if i+1 < len(eps) && !catalog.Day(now).Before(eps[i+1].First) {
			families = logins
		}
		if n := One[int](t, pool, `SELECT count(DISTINCT p.plan_id)`+mine+` AND p.parents_notified_by IS NULL
			AND (p.parents_notified_at AT TIME ZONE 'Europe/Zurich')::date = $2::date`, e.Number, eps[min(i+1, len(eps)-1)].First.Format(time.DateOnly)); n != families || told != logins {
			t.Errorf("epoch %d: %d students and %d families were told, want %d and %d", e.Number, told, n, logins, families)
		}
		checkFeedback(t, pool, e.Number)
		admin := One[string](t, pool, `SELECT user_id::text FROM demo_personas WHERE persona = '`+seed.Karin.Persona+`'`)
		svc := reports.NewServiceOn(pool, clocktest.NewFakeClock(now), slog.New(slog.DiscardHandler))
		res, err := svc.GetSchoolStatistics(session.WithPrincipal(context.Background(), session.Principal{UserID: admin, SessionID: "s", Roles: authz.RoleSchoolAdmin}),
			&epochsv1.GetSchoolStatisticsRequest{EpochId: One[string](t, pool, `SELECT epoch_id::text FROM epochs WHERE year_released(academic_year_id) AND number = $1`, e.Number)})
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
	if n := One[int](t, pool, `SELECT count(*) FROM (SELECT greatest(created_at, updated_at, submitted_at, confirmed_at, completions_notified_at, parents_notified_at) AS at FROM epoch_plans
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
	children := One[int](t, pool, `SELECT count(DISTINCT student_id) FROM students JOIN student_enrollments USING (student_id) WHERE user_id IS NULL`)
	if n := One[int](t, pool, `SELECT count(*) FROM (SELECT st.student_id`+mine+` AND p.state = 'CONFIRMED' AND en.status = 'CONFIRMED' GROUP BY st.student_id
		HAVING count(*) BETWEEN 3 AND 5 AND bool_and(f.general_text <> '' AND fe.text <> '')) x`, epoch); n != children || children == 0 {
		t.Errorf("epoch %d: %d children have 3 to 5 modules with a feedback, want all %d", epoch, n, children)
	}
	if n := One[int](t, pool, `SELECT count(*)`+mine+` AND (length(regexp_replace(fe.text, '[^.]', '', 'g')) NOT BETWEEN 2 AND 3 OR position(st.first_name in fe.text) = 0
		OR fe.text LIKE '%\%%' OR f.general_text LIKE '%\%%')`, epoch); n != 0 {
		t.Errorf("epoch %d: %d texts are not two or three sentences about the child", epoch, n)
	}
	if all, distinct := One[int](t, pool, `SELECT count(*)`+mine, epoch), One[int](t, pool, `SELECT count(DISTINCT fe.text)`+mine, epoch); distinct < all*9/10 {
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
	if n := One[int](t, pool, taken+`SELECT count(*) FROM taken a JOIN taken b USING (student_id, module_id) WHERE a.number < b.number
		AND (a.series_id IS NULL OR a.series_id IS DISTINCT FROM b.series_id)`); n != 0 {
		t.Errorf("%d modules are taken a second time", n)
	}
	if n := One[int](t, pool, taken+`SELECT count(*) FROM taken a JOIN module_rules r ON r.module_id = a.module_id AND r.kind = 'PREREQUISITE' WHERE NOT EXISTS (
		SELECT 1 FROM taken b WHERE b.student_id = a.student_id AND b.module_id = r.requires_module_id AND b.number < a.number
		AND coalesce(b.status, '') NOT IN ('NOT_COMPLETED', 'WORK_MISSING'))`); n != 0 {
		t.Errorf("%d modules are taken before the module they require is completed", n)
	}
}

// checkSummaries: from the first day of the last epoch on, when a school can write them, each child whose level prints the year summary
// has one; before it there is none. The summaries of a child whose year report is finished were confirmed there.
func checkSummaries(t *testing.T, pool *pgxpool.Pool, now, from time.Time) {
	t.Helper()
	const unreported = ` AND NOT EXISTS (SELECT 1 FROM year_reports r WHERE r.student_id = se.student_id AND r.state = 'FINISHED')`
	want := 0
	if !catalog.Day(now).Before(from) {
		want = One[int](t, pool, `SELECT count(*) FROM `+OfThisYear+` se JOIN school_levels l ON se.grade BETWEEN l.grade_from AND l.grade_to
			JOIN level_evaluations ev ON ev.level_id = l.level_id WHERE ev.mode = 'FEEDBACK_YEAR_REPORT'`+unreported)
	}
	if n := One[int](t, pool, `SELECT count(*) FROM year_summaries se WHERE length(text) > 50`+unreported); n != want {
		t.Errorf("%d year summaries, want %d", n, want)
	}
}

// OfThisYear is the class of each child in the running school year; the demo has the one before as well.
const OfThisYear = `(SELECT DISTINCT ON (student_id) * FROM student_enrollments ORDER BY student_id, active_period DESC)`
