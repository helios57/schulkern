package modules_test

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// on is the service on a day ("2026-10-26", ten o'clock).
func (s *site) on(day string) *modules.Service {
	s.t.Helper()
	d, err := time.ParseInLocation(time.DateOnly, day, clock.Zurich)
	if err != nil {
		s.t.Fatal(err)
	}
	return modules.NewService(s.pool, clocktest.NewFakeClock(d.Add(10*time.Hour)), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// timed puts a released offering of the module on Monday W1 of an epoch, with 1.5 weekly hours.
func (s *site) timed(module string, epoch int) string {
	return s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, weekday, first_window, last_window, workload_ws, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'RELEASED', '2026-10-06T10:00:00Z', 1, 1, 1, 1.5, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z'
		FROM epochs WHERE number = $2 RETURNING offering_id::text`, module, epoch)
}

// lived is the Modulform of an offering, its weekly hours and the Art it names, as "kind hours art".
func (s *site) lived(offering string) string {
	return s.id(`SELECT coalesce(o.kind, m.kind) || ' ' || coalesce(o.workload_ws::text, '-') || ' ' || coalesce(t.label, '-')
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id LEFT JOIN offering_types t ON t.type_id = o.type_id
		WHERE o.offering_id = $1::uuid`, offering)
}

// UJ-14.S33; REQ-CUST-ACAD-007, -039: an epoch that has ended stays as it was lived. A changed Modulform or Art leaves its
// offerings their Modulform, weekly hours and Art, and an offering there without a fixed time is no obstacle; on the last day of an
// epoch the change still reaches it.
func TestModules_anEndedEpochStaysAsItWas(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	s.exec(`INSERT INTO offering_types (grid_id, label, kind, position)
		SELECT time_grid_id, l.label, l.kind, l.position FROM time_grids, (VALUES ('Input', 'GUIDED', 1), ('Werkstatt', 'GUIDED', 2), ('Tanz', 'OFFER', 3)) l(label, kind, position)
		WHERE is_default`)
	s.exec(`UPDATE modules SET type_label = 'Werkstatt' WHERE title = 'Holzwerkstatt I'`)
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	first, second := s.timed(holz, 1), s.timed(holz, 2)
	untimed := s.timed(holz, 1)
	s.exec(`UPDATE module_offerings SET weekday = NULL, first_window = NULL, last_window = NULL WHERE offering_id = $1::uuid`, untimed)
	last := s.id(`SELECT (upper(active_period) - 1)::text FROM epochs WHERE number = 1`)
	after := s.id(`SELECT upper(active_period)::text FROM epochs WHERE number = 1`)
	update := func(day string, kind epochsv1.ModuleKind, tenths int32, label string) error {
		_, err := s.on(day).UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: holz,
			Fields: &epochsv1.ModuleFields{Title: "Holzwerkstatt I", Kind: kind, WorkloadTenths: tenths, Description: "Holz.", TypeLabel: label}})
		return err
	}
	offer, guided := epochsv1.ModuleKind_MODULE_KIND_OFFER, epochsv1.ModuleKind_MODULE_KIND_GUIDED
	if err := update(last, offer, 0, "Tanz"); code(err) != codes.FailedPrecondition || message(err) != "offer_needs_time:1" {
		t.Fatalf("the last day of epoch 1: %v", err)
	}
	if err := update(after, offer, 0, "Tanz"); err != nil {
		t.Fatalf("the day after epoch 1: %v", err)
	}
	if got := s.lived(first); got != "GUIDED 1.5 Werkstatt" {
		t.Errorf("epoch 1 after the change: %s", got)
	}
	if got := s.lived(second); got != "OFFER - -" {
		t.Errorf("epoch 2 after the change: %s", got)
	}
	// Back again, and another Art: epoch 1 keeps what it was held with, epoch 2 takes the module's hours.
	if err := update(after, guided, 20, "Input"); err != nil {
		t.Fatal(err)
	}
	if got := s.lived(first); got != "GUIDED 1.5 Werkstatt" {
		t.Errorf("epoch 1 after the way back: %s", got)
	}
	if got := s.lived(second); got != "GUIDED 2.0 -" {
		t.Errorf("epoch 2 after the way back: %s", got)
	}
}

// UJ-14.E36; REQ-CUST-ACAD-007, ADR-23: a Modulform without weekly hours takes them from confirmed plans of epochs that have not
// ended. The change is held back with the number of students, and with a reason it is saved, audited and told once to each student,
// her guardians and her coach. A draft plan, a trial and an ended epoch lose nothing.
func TestModules_confirmedPlansLoseHours(t *testing.T) {
	s := newSite(t)
	karinID := s.only(authz.RoleSchoolAdmin, 0)
	karin := s.as(karinID)
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	first, second, third := s.timed(holz, 1), s.timed(holz, 2), s.timed(holz, 3)
	student := func(n int) string {
		return s.id(`SELECT st.student_id::text FROM students st JOIN student_guardians sg ON sg.student_id = st.student_id
			JOIN guardians g ON g.guardian_id = sg.guardian_id AND g.user_id IS NOT NULL
			WHERE sg.custody AND NOT sg.info_only GROUP BY st.student_id ORDER BY st.student_id OFFSET $1 LIMIT 1`, n)
	}
	enrol := func(st, offering, plan, state string, trial bool) {
		t.Helper()
		s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, state, created_at, updated_at)
			SELECT $1::uuid, epoch_id, 22, 24, 'DRAFT', '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z' FROM module_offerings WHERE offering_id = $2::uuid
			ON CONFLICT DO NOTHING`, st, offering)
		s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, created_at, updated_at, cancel_reason, cancelled_at)
			SELECT p.plan_id, o.offering_id, $3::text, $4, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz,
			       CASE WHEN $3::text = 'CANCELLED' THEN 'REMOVED' END, CASE WHEN $3::text = 'CANCELLED' THEN timestamptz '2026-10-02T10:00:00Z' END
			FROM module_offerings o JOIN epoch_plans p ON p.epoch_id = o.epoch_id AND p.student_id = $1::uuid WHERE o.offering_id = $2::uuid`, st, offering, state, trial)
		s.exec(`UPDATE epoch_plans SET state = $3 WHERE student_id = $1::uuid AND epoch_id = (SELECT epoch_id FROM module_offerings WHERE offering_id = $2::uuid)`, st, offering, plan)
	}
	a, b := student(0), student(1)
	enrol(a, second, "CONFIRMED", "CONFIRMED", false)
	enrol(a, third, "CONFIRMED", "REQUESTED", false)
	enrol(b, third, "CONFIRMED", "CONFIRMED", false)
	enrol(student(2), first, "CONFIRMED", "CONFIRMED", false)
	enrol(student(3), second, "DRAFT", "CONFIRMED", false)
	enrol(student(4), second, "CONFIRMED", "CONFIRMED", true)
	enrol(student(5), second, "CONFIRMED", "CANCELLED", false)

	svc := s.on(s.id(`SELECT upper(active_period)::text FROM epochs WHERE number = 1`))
	update := func(k, reason string, kind epochsv1.ModuleKind, tenths int32) (*epochsv1.UpdateModuleResponse, error) {
		return svc.UpdateModule(karin, &epochsv1.UpdateModuleRequest{IdempotencyKey: k, ModuleId: holz, OverrideReason: reason,
			Fields: &epochsv1.ModuleFields{Title: "Holzwerkstatt neu", Kind: kind, WorkloadTenths: tenths, Description: "Holz."}})
	}
	offer, guided := epochsv1.ModuleKind_MODULE_KIND_OFFER, epochsv1.ModuleKind_MODULE_KIND_GUIDED
	k := key()
	held, err := update(k, "", offer, 0)
	if err != nil || len(held.Warnings) != 1 || held.Warnings[0] != modules.WarningWorkloadLoss || held.AffectedStudents != 2 || held.Module.Title != "Holzwerkstatt I" {
		t.Fatalf("held back: %v %v", held, err)
	}
	if got := s.lived(second); got != "GUIDED 1.5 -" || s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, modules.KindHoursGone) != 0 {
		t.Fatalf("a change held back wrote something: %s", got)
	}
	// An offering without a fixed time refuses the change before anyone is asked for a reason.
	s.exec(`UPDATE module_offerings SET weekday = NULL, first_window = NULL, last_window = NULL WHERE offering_id = $1::uuid`, second)
	if out, err := update(key(), "", offer, 0); code(err) != codes.FailedPrecondition || message(err) != "offer_needs_time:2" {
		t.Errorf("an offering without a fixed time comes before the warning: %v %v", out, err)
	}
	s.exec(`UPDATE module_offerings SET weekday = 1, first_window = 1, last_window = 1 WHERE offering_id = $1::uuid`, second)
	if _, err := update(k, strings.Repeat("ü", modules.MaxReason+1), offer, 0); code(err) != codes.InvalidArgument || message(err) != "override_reason" {
		t.Errorf("a reason too long: %v", err)
	}
	// A module that does not count is in no total: nothing is lost, nobody is asked for a reason and nobody is told.
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE module_id = $1::uuid`, holz)
	if free, err := update(key(), "", offer, 0); err != nil || len(free.Warnings) != 0 || free.Module.Kind != offer {
		t.Errorf("a module that does not count: %v %v", free, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, modules.KindHoursGone); n != 0 {
		t.Errorf("%d people told of nothing", n)
	}
	if _, err := update(key(), "", guided, 15); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE modules SET excluded_from_evaluation = false, title = 'Holzwerkstatt I' WHERE module_id = $1::uuid`, holz)
	saved, err := update(k, " Tanzen zählt nicht mehr. ", offer, 0)
	if err != nil || len(saved.Warnings) != 0 || saved.Module.Title != "Holzwerkstatt neu" || saved.Module.Kind != offer {
		t.Fatalf("with a reason: %v %v", saved, err)
	}
	if got := s.lived(first) + ", " + s.lived(second) + ", " + s.lived(third); got != "GUIDED 1.5 -, OFFER - -, OFFER - -" {
		t.Errorf("the offerings: %s", got)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND related_id = $1::uuid AND field = 'Holzwerkstatt I'
		AND before_value = 'hours=1.5' AND after_value = 'hours=' AND reason = 'Tanzen zählt nicht mehr.' AND override`, holz); n != 1 {
		t.Errorf("audit rows: %d", n)
	}
	// Exactly the circles of the two students, once each, and never the person who did it.
	want := `SELECT DISTINCT u FROM (
		SELECT user_id AS u FROM students WHERE student_id = ANY($2::uuid[])
		UNION SELECT g.user_id FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = ANY($2::uuid[]) AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		UNION SELECT se.coach_user_id FROM student_enrollments se WHERE se.student_id = ANY($2::uuid[]) AND se.active_period @> date '2026-10-12') x
		WHERE u IS NOT NULL AND u <> $3::uuid`
	ids := []string{a, b}
	if missing := s.count(`SELECT count(*) FROM (`+want+` EXCEPT SELECT user_id FROM notifications WHERE kind = $1) m`, modules.KindHoursGone, ids, karinID); missing != 0 {
		t.Errorf("%d people of the circles were not told", missing)
	}
	if n, people := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, modules.KindHoursGone), s.count(`SELECT count(DISTINCT user_id) FROM notifications WHERE kind = $1`, modules.KindHoursGone); n != people || n < 4 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, modules.KindHoursGone, karinID) != 0 {
		t.Errorf("%d notices for %d people", n, people)
	}
	if n := s.count(`SELECT count(*) FROM notifications n JOIN students st ON st.user_id = n.user_id WHERE n.kind = $1 AND st.student_id <> ALL($2::uuid[])`, modules.KindHoursGone, ids); n != 0 {
		t.Errorf("%d other students were told", n)
	}
	// Nothing is lost any more: the way back and a further change need no reason.
	if back, err := update(key(), "", guided, 10); err != nil || len(back.Warnings) != 0 {
		t.Errorf("the way back: %v %v", back, err)
	}
	s.exec(`UPDATE epoch_plans SET state = 'DRAFT'`)
	if free, err := update(key(), "", offer, 0); err != nil || len(free.Warnings) != 0 {
		t.Errorf("without a confirmed plan: %v %v", free, err)
	}
}

// UJ-14.E36: the notice in every language.
func TestModules_hoursGoneTexts(t *testing.T) {
	r := modules.Renderers()[modules.KindHoursGone]
	v := notify.View{Params: notify.Params{Before: "Tanzen", After: "2,3\x1f1.5,2.0"}}
	for l, want := range map[i18n.Locale]string{
		i18n.DeCH: "«Tanzen» zählt in Epoche 2, 3 keine Wochenstunden mehr (bisher 1,5 / 2 WS). Der bestätigte Plan bleibt gültig.",
		i18n.FrCH: "« Tanzen » ne compte plus d'heures hebdomadaires dans l'époque 2, 3 (jusqu'ici 1,5 / 2 HS). Le plan confirmé reste valable.",
		i18n.ItCH: "«Tanzen» non conta più ore settimanali nell'epoca 2, 3 (finora 1,5 / 2 OS). Il piano confermato resta valido.",
		i18n.En:   "“Tanzen” counts no weekly hours any more in epoch 2, 3 (so far 1.5 / 2 WH). The confirmed plan stays valid.",
	} {
		if got := r.Render(l, v); got.What != want || got.Topic == "" || got.Link != "/" {
			t.Errorf("%v: %+v", l, got)
		}
	}
}

// UJ-14.S36, UJ-16.S43; REQ-CUST-ACAD-007, -049: in the summer the module list shows the offerings of the next school year, like its
// epoch choice, and the new year's first day changes nothing.
func TestListAllModules_theSchoolYearOfTheList(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	last := s.id(`SELECT (upper(period) - 1)::text FROM academic_years ORDER BY period DESC LIMIT 1`)
	if last >= "2027-07-05" {
		s.exec(`UPDATE academic_years SET period = daterange(lower(period), '2027-07-03')`)
		last = "2027-07-02"
	}
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	now := s.timed(holz, 5)
	next := s.id(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-08'), '2026-08-17') RETURNING academic_year_id),
		e AS (INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
			SELECT academic_year_id, 1, daterange('2027-08-16', '2027-10-09'), tstzrange('2027-07-19T06:00:00Z', '2027-07-30T16:00:00Z'), daterange('2027-10-04', '2027-10-09'), 1 FROM y RETURNING epoch_id)
		INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'RELEASED', '2027-06-01T10:00:00Z', '2027-06-01T10:00:00Z', '2027-06-01T10:00:00Z' FROM e RETURNING offering_id::text`, holz)
	// Karin's scope is the default grid: her narrowed list holds the module through the same year.
	s.exec(`UPDATE modules SET owner_user_id = NULL WHERE module_id = $1::uuid`, holz)
	level := s.id(`SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1`)
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Stufe', $1::uuid) RETURNING time_grid_id::text`, level)
	s.exec(`UPDATE module_offerings SET grid_id = $1::uuid WHERE offering_id = ANY($2::uuid[])`, grid, []string{now, next})
	s.exec(`INSERT INTO catalog_scopes (user_id, level_id, updated_at) VALUES ($1::uuid, $2::uuid, '2026-10-06T10:00:00Z')`, s.only(authz.RoleSchoolAdmin, 0), level)
	for day, want := range map[string]string{last: now, "2027-07-05": next, "2027-08-15": next, "2027-08-16": next} {
		got, err := s.on(day).ListAllModules(karin, &epochsv1.ListAllModulesRequest{ApplyScope: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Offerings) != 1 || got.Offerings[0].OfferingId != want {
			t.Errorf("%s: offerings %v", day, got.Offerings)
		}
		if list := titles(got.Modules); len(list) != 1 || list[0] != "Holzwerkstatt I" {
			t.Errorf("%s: modules %v", day, list)
		}
	}
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, next)
	if got, err := s.on("2027-07-05").ListAllModules(karin, &epochsv1.ListAllModulesRequest{ApplyScope: true}); err != nil || len(got.Offerings) != 0 || len(got.Modules) != 0 {
		t.Errorf("a cancelled offering of the next year: %v %v", got, err)
	}
	// After the last school year the list still opens, without offerings.
	if got, err := s.on("2028-08-01").ListAllModules(karin, &epochsv1.ListAllModulesRequest{}); err != nil || len(got.Offerings) != 0 || len(got.Modules) == 0 {
		t.Errorf("no school year: %v %v", got.GetOfferings(), err)
	}
}
