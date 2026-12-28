package seed_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/seed/seedtest"
)

// Wish #217 (run by checkTowns, with a window open): the grid of the *Oberstufe* and its rule, the Arten
// of every grid, the coaching settings and the appointments, which overlap nothing.
func checkDemoSettings(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for day := 1; day <= 5; day++ {
		got := scalar[string](t, pool, `
			SELECT string_agg(to_char(w.starts_at, 'HH24:MI') || '-' || to_char(w.ends_at, 'HH24:MI'), ' ' ORDER BY w.position)
			FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id WHERE g.name = $1 AND w.weekday = $2`, seed.UpperGrid.Name, day)
		want := ""
		for _, w := range seed.UpperWindows(day) {
			want += " " + w.Start + "-" + w.End
		}
		if got != strings.TrimSpace(want) {
			t.Errorf("%s, weekday %d: windows %q, want%s", seed.UpperGrid.Name, day, got, want)
		}
	}
	// The OS classes use it, and nobody the default grid.
	if n := scalar[int](t, pool, `SELECT count(*) FROM `+seedtest.OfThisYear+` se JOIN time_grids g ON g.time_grid_id = student_grid_id(se.student_id, $1::date)
		WHERE se.grade >= 9 AND g.name <> $2 OR g.is_default`, townsDay, seed.UpperGrid.Name); n != 0 {
		t.Errorf("%d students use another grid than their own", n)
	}
	// Every student of the 6. Klasse sees its released offerings (all of that grade are in the first town), and no other younger one does.
	const sees = `EXISTS (SELECT 1 FROM module_offerings o JOIN time_grids g ON g.time_grid_id = o.grid_id
		WHERE g.name = $2 AND o.status = 'RELEASED' AND student_sees_offering(se.student_id, o.offering_id, $1::date))`
	if n := scalar[int](t, pool, `SELECT count(*) FROM `+seedtest.OfThisYear+` se WHERE se.grade = $3 AND NOT `+sees, townsDay, seed.UpperGrid.Name, seed.UpperAlsoGrade); n != 0 {
		t.Errorf("%d students of grade %d see no offering of %s", n, seed.UpperAlsoGrade, seed.UpperGrid.Name)
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM `+seedtest.OfThisYear+` se WHERE se.grade < 9 AND se.grade <> $3 AND `+sees, townsDay, seed.UpperGrid.Name, seed.UpperAlsoGrade); n != 0 {
		t.Errorf("%d younger students of another grade see the offerings of %s", n, seed.UpperGrid.Name)
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM student_enrollments WHERE grade = $1`, seed.UpperAlsoGrade); n == 0 {
		t.Errorf("nobody is in grade %d", seed.UpperAlsoGrade)
	}
	// Every subject has a colour of its own.
	if n := scalar[int](t, pool, `SELECT count(*) FROM subjects`); n != len(seed.DemoSubjectColours) {
		t.Errorf("%d subjects, %d with a colour", n, len(seed.DemoSubjectColours))
	}
	if n := scalar[int](t, pool, `SELECT count(DISTINCT colour) FROM subjects`); n != len(seed.DemoSubjectColours) {
		t.Errorf("%d different colours of the subjects, want %d", n, len(seed.DemoSubjectColours))
	}
	types := ""
	for _, x := range seed.DemoTypes {
		types += fmt.Sprintf(" %s:%d", modules.Kinds[x.Kind], x.Colour)
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM time_grids g WHERE $1 IS DISTINCT FROM (SELECT string_agg(kind || ':' || colour, ' ' ORDER BY position)
		FROM offering_types t WHERE t.grid_id = g.time_grid_id AND t.label IS NULL)`, strings.TrimSpace(types)); n != 0 {
		t.Errorf("%d grids without the coloured Arten%s", n, types)
	}
	// The Angebote: OffersGrid has the Arten of its own, and every epoch holds one released offering of each module, with a fixed time and
	// the Art of its module.
	own := ""
	for _, x := range seed.DemoOfferTypes {
		own += fmt.Sprintf(" %s:%d", x.Label, x.Colour)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(g.name || ' ' || t.label || ':' || t.colour, ', ' ORDER BY t.position) FROM offering_types t
		JOIN time_grids g ON g.time_grid_id = t.grid_id WHERE t.label IS NOT NULL AND t.kind = 'OFFER'`); got != seed.OffersGrid+" "+strings.ReplaceAll(strings.TrimSpace(own), " ", ", "+seed.OffersGrid+" ") {
		t.Errorf("Arten with a label %q, want%s on %s", got, own, seed.OffersGrid)
	}
	for _, o := range seed.DemoOffers {
		if n := scalar[int](t, pool, `SELECT count(*) FROM epochs e WHERE year_released(e.academic_year_id) AND e.number <= 5 AND 1 <> (SELECT count(*) FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
			JOIN time_grids g ON g.time_grid_id = o.grid_id
			WHERE o.epoch_id = e.epoch_id AND o.status = 'RELEASED' AND o.weekday IS NOT NULL AND m.kind = 'OFFER' AND m.workload_ws IS NULL AND m.title = $1 AND g.name = $2
			  AND (o.starts_at IS NOT NULL) = ($3 <> '') AND EXISTS (SELECT 1 FROM offering_types t WHERE t.grid_id = o.grid_id AND t.kind = m.kind
			       AND (m.type_builtin AND t.label IS NULL OR t.label = m.type_label)))`, o.Title, seed.OffersGrid, o.Start); n != 0 {
			t.Errorf("%d epochs without a released Angebot %q", n, o.Title)
		}
	}
	// The overview of the week plans (wish #457).
	if got, want := scalar[string](t, pool, `SELECT coalesce(string_agg(l.name, ', ' ORDER BY l.name), '') FROM plan_overview_levels o JOIN school_levels l USING (level_id)
		WHERE o.enabled`), strings.Join(seed.DemoOverviews, ", "); got != want {
		t.Errorf("levels with the overview of the week plans: %q, want %q", got, want)
	}
	// Coaching: two windows and a maximum on the grid of the Oberstufe, any time on those of the Basisstufe and the Mittelstufe.
	got := scalar[string](t, pool, `
		SELECT string_agg(g.name || ' ' || coalesce(s.max_per_week, 0) || ' ' || (SELECT coalesce(string_agg(w.weekday || '/' || w.position, ' ' ORDER BY w.weekday), 'any')
		       FROM coaching_windows c JOIN time_windows w ON w.time_window_id = c.window_id WHERE w.grid_id = g.time_grid_id), ', ' ORDER BY g.name)
		FROM coaching_grid_settings s JOIN time_grids g ON g.time_grid_id = s.grid_id WHERE s.enabled AND s.notify_guardians`)
	want := ""
	for _, g := range seed.BlockGrids {
		want += g.Name + " 0 any, "
	}
	want += fmt.Sprintf("%s %d %d/%d %d/%d", seed.UpperGrid.Name, seed.UpperCoachingMax, seed.UpperCoachingDays[0], seed.UpperCoachingWindow,
		seed.UpperCoachingDays[1], seed.UpperCoachingWindow)
	if got != want {
		t.Errorf("coaching settings %q, want %q", got, want)
	}
	pupils := 0
	for _, a := range seed.DemoAppointments {
		pupils += len(a.Pupils)
	}
	if n, m := scalar[int](t, pool, `SELECT count(*) FROM coaching_appointments WHERE override_reason IS NULL`),
		scalar[int](t, pool, `SELECT count(*) FROM coaching_appointment_students`); n != len(seed.DemoAppointments) || m != pupils {
		t.Errorf("%d appointments without a warning with %d students, want %d with %d", n, m, len(seed.DemoAppointments), pupils)
	}
	// Each appointment belongs to the coach of its students.
	if n := scalar[int](t, pool, `SELECT count(*) FROM coaching_appointments a JOIN coaching_appointment_students s USING (appointment_id)
		JOIN `+seedtest.OfThisYear+` se ON se.student_id = s.student_id JOIN classes c ON c.class_id = se.class_id
		WHERE a.coach_user_id <> coalesce(se.coach_user_id, c.class_teacher_user_id)`); n != 0 {
		t.Errorf("%d students have coaching with someone who is not their coach", n)
	}
	const times = `
		appts AS (SELECT a.appointment_id, a.coach_user_id, a.weekday, coalesce(a.starts_at, w.starts_at) AS s, coalesce(a.ends_at, w.ends_at) AS e
		          FROM coaching_appointments a LEFT JOIN time_windows w ON w.time_window_id = a.window_id),
		offers AS (SELECT o.offering_id, o.weekday, coalesce(o.starts_at, fw.starts_at) AS s, coalesce(o.ends_at, lw.ends_at) AS e FROM module_offerings o
		          LEFT JOIN time_windows fw ON fw.grid_id = o.grid_id AND fw.weekday = o.weekday AND fw.position = o.first_window
		          LEFT JOIN time_windows lw ON lw.grid_id = o.grid_id AND lw.weekday = o.weekday AND lw.position = o.last_window WHERE o.weekday IS NOT NULL)`
	if n := scalar[int](t, pool, `WITH `+times+` SELECT count(*) FROM appts a JOIN module_offering_teachers mt ON mt.user_id = a.coach_user_id
		JOIN offers o ON o.offering_id = mt.offering_id AND o.weekday = a.weekday AND o.s < a.e AND a.s < o.e`); n != 0 {
		t.Errorf("%d offerings of a coach overlap an appointment of hers", n)
	}
	if n := scalar[int](t, pool, `WITH `+times+` SELECT count(*) FROM appts a JOIN coaching_appointment_students cs USING (appointment_id)
		JOIN epoch_plans p ON p.student_id = cs.student_id JOIN enrolments en ON en.plan_id = p.plan_id
		JOIN offers o ON o.offering_id = en.offering_id AND o.weekday = a.weekday AND o.s < a.e AND a.s < o.e`); n != 0 {
		t.Errorf("%d enrolments overlap the coaching of their student", n)
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM enrolments en JOIN epoch_plans p USING (plan_id) JOIN coaching_appointment_students cs ON cs.student_id = p.student_id`); n == 0 {
		t.Error("no student with coaching has a plan")
	}
	if n := scalar[int](t, pool, `SELECT (SELECT count(*) FROM notifications) + (SELECT count(*) FROM admin_audit_log) + (SELECT count(*) FROM domain_events WHERE type LIKE 'schulkern.epochs.%')
		+ (SELECT count(*) FROM background_jobs WHERE kind = 'notify.notice_email')`); n != 0 {
		t.Errorf("the reset left %d notices, audit rows, events or emails", n)
	}
}
