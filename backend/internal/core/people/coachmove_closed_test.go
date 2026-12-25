package people_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What happens to a change that can still be undone when something else changes the coach, and what a child's page says of the coaches before
// (REQ-CUST-GOV-065).

// The undo of the second change leaves the first one with its own message and the person who made it, and says that it is still to be told.
func TestMoveCoach_undoKeepsTheEarlierMessage(t *testing.T) {
	s := newRowSite(t)
	s.move(s.office, s.miriam, "Ab heute bei Miriam.")
	last := s.move(s.admin, s.petra, "ein Versehen") // Karin's
	undo := func(move, coach string) bool {
		t.Helper()
		got, err := s.svc.UndoCoachMove(s.office, &corev1.UndoCoachMoveRequest{IdempotencyKey: newKey(), StudentId: s.leo, MoveId: move, CoachUserId: coach})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetPending()
	}
	if !undo(last.MoveId, s.petra) {
		t.Error("the answer says that nobody is told")
	}
	s.later(2 * people.CoachUndo)
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier → Miriam Hofer: Ab heute bei Miriam."}) {
		t.Errorf("told: %v", got)
	}
	andrea := s.user("Andrea", "Brunner")
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND actor_user_id IS DISTINCT FROM $2::uuid`, notify.KindCoachChanged, andrea); n != 0 {
		t.Errorf("%d notices do not name Andrea, who made the change that stands", n)
	}
	if only := s.move(s.office, s.petra, ""); undo(only.MoveId, s.petra) {
		t.Error("nothing is left to tell")
	}
}

// Another class teacher within the minute: one notice, from the coach the family knows of.
func TestMoveCoach_anotherClassTeacherWithinTheMinute(t *testing.T) {
	s := newRowSite(t)
	class := s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, s.leo)
	name := s.id(`SELECT name FROM classes WHERE class_id = $1::uuid`, class)
	site := s.id(`SELECT coalesce(site_id::text, '') FROM classes WHERE class_id = $1::uuid`, class)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, s.miriam)
	s.move(s.office, s.lukas, "Zurück zu Lukas.") // the class teacher: no assignment of her own
	s.mustSaveClass(s.admin, 1, &corev1.SaveClassRequest{ClassId: class, Name: name, SiteId: site, ClassTeacherId: s.petra})
	s.later(2 * people.CoachUndo)
	leo := s.leoTold()
	if !slices.Equal(leo, []string{"Miriam Hofer → Petra Lang: Zurück zu Lukas."}) || s.count(`SELECT count(*) FROM coach_moves`) != 0 {
		t.Errorf("told about Leo: %v", leo)
	}
}

// leoTold is what the notices about Leo say, each once: more than one means that somebody heard of a change twice.
func (s *rowSite) leoTold() []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT DISTINCT payload FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, notify.KindCoachChanged, s.leo)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			s.t.Fatal(err)
		}
		p, err := notify.ParseParams(payload)
		if err != nil {
			s.t.Fatal(err)
		}
		out = append(out, p.Before+" → "+p.After+": "+p.Message)
	}
	return out
}

// Whoever became Leo's coach a moment ago leaves the school: the family hears of one change, from the coach it knows of.
func TestMoveCoach_handedOverWithinTheMinute(t *testing.T) {
	x := newExit(t)
	s := &rowSite{site: x.site, leo: x.student("Leo", "Keller"), miriam: x.miriam, office: x.as("UP-12")}
	x.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, x.miriam)
	s.move(s.office, x.lukas, "")
	x.exec(`DELETE FROM notifications`)
	x.mustRun()
	if got := s.leoTold(); !slices.Equal(got, []string{"Miriam Hofer → Petra Lang: "}) || x.count(`SELECT count(*) FROM coach_moves`) != 0 {
		t.Errorf("told about Leo: %v", got)
	}
	if n := x.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND subject_id = $3::uuid`, x.miriam, notify.KindCoachChanged, s.leo); n != 1 {
		t.Errorf("Miriam, whose child he was, has %d notices", n)
	}
}

// A coach changed by the import stands on the child's page like every other change, and a new school year brings its coach without anybody changing one.
func TestCoachHistory_importAndNewYear(t *testing.T) {
	s := newRowSite(t)
	ctx := context.Background()
	before, err := people.CoachesOf(ctx, s.pool, today)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, s.miriam)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := people.AuditCoaches(ctx, tx, s.clock.Now(), today, people.Actor{UserID: s.user("Karin", "Tobler"), Roles: authz.RoleSchoolAdmin}, before); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED'`); n != 1 {
		t.Errorf("%d rows for one changed coach", n)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-01') WHERE student_id = $1::uuid`, s.leo)
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-01', '2028-08-01'), '2026-08-17') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Neu', $2::uuid FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, daterange('2027-08-01', NULL), 5, class_id FROM c`, s.leo, s.petra)
	history := func() []string {
		var out []string
		for _, h := range s.person(s.leo).GetCoachHistory() {
			from := "zuerst"
			if h.From != nil {
				from = time.Date(int(h.From.Year), time.Month(h.From.Month), int(h.From.Day), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
			}
			out = append(out, from+" "+h.Name+" ("+h.ActorName+")")
		}
		return out
	}
	want := []string{"2027-01-11 Miriam Hofer (Karin Tobler)", "zuerst Lukas Meier ()"}
	if got := history(); !slices.Equal(got, want) {
		t.Errorf("before the new year: %v", got)
	}
	s.clock.Set(time.Date(2027, 8, 20, 8, 0, 0, 0, time.UTC))
	if got := history(); !slices.Equal(got, append([]string{"2027-08-01 Petra Lang ()"}, want...)) {
		t.Errorf("in the new year: %v", got)
	}
}

// The choice of a coach for a new child asks the same setting as the coach list.
func TestListClasses_whoCanBeACoach(t *testing.T) {
	s := newRowSite(t)
	s.exec(`UPDATE coach_settings SET role_required = true`)
	s.exec(`INSERT INTO coach_roles (user_id, given_at) VALUES ($1::uuid, $2)`, s.petra, s.clock.Now())
	out, err := s.svc.ListClasses(s.office, &corev1.ListClassesRequest{})
	if err != nil || len(out.Teachers) < 2 {
		t.Fatalf("%v %v", out, err)
	}
	for _, x := range out.Teachers {
		if x.MayCoach != (x.Id == s.petra) {
			t.Errorf("%s may be a coach: %v", x.Name, x.MayCoach)
		}
	}
}
