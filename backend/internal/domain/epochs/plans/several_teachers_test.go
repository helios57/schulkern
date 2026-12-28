package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Teachers enrol several students (slice 2D.20; UJ-16.S36, S37, E30; REQ-CUST-ACAD-027, ADR-23) against a clone of the fixtures:
// Lukas Meier is the class teacher of *3./4. Klasse* (Leo Keller and Mael Wyss are his coachees, the other seven are Ruth
// Ammann's), Ruth Ammann teaches *Zeichnen* and *Töpfern*, Petra Lang is the class teacher of *OS 7/8*.

type classWorld struct {
	lukas, ruth, petra       string
	leo, anna, mael, rafael  string
	class                    []string
	zeichnen, toepfern, wood string
	sofia, lara, tim, noah   string
	secretary, student       string
}

func (s *site) studentNamed(name string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

// idleTeacher makes a teacher who is no class teacher, coaches nobody and teaches nothing.
func (s *site) idleTeacher() string {
	s.t.Helper()
	return s.id(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		VALUES ('idle.teacher@example.ch', 'Ida', 'Lehrer', $1, 'ACTIVE', 'de-CH', $2, $2) RETURNING user_id::text`, int32(authz.RoleTeacher), s.clock.Now())
}

func (s *site) classWorld() classWorld {
	s.t.Helper()
	w := classWorld{
		lukas: s.user("lukas.meier@example.ch"), ruth: s.user("ruth.ammann@example.ch"), petra: s.user("petra.lang@example.ch"),
		leo: s.studentNamed("Leo Keller"), anna: s.studentNamed("Anna Nussbaum"), mael: s.studentNamed("Mael Wyss"), rafael: s.studentNamed("Rafael Oberli"),
		sofia: s.studentNamed("Sofia Berisha"), lara: s.studentNamed("Lara Wenger"), tim: s.studentNamed("Tim Aebi"), noah: s.studentNamed("Noah Stucki"),
	}
	rows, err := s.pool.Query(context.Background(), `SELECT se.student_id::text FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE c.name = '3./4. Klasse' AND se.active_period @> $1::date ORDER BY se.student_id`, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		w.class = append(w.class, id)
	}
	rows.Close()
	if len(w.class) != 9 {
		s.t.Fatalf("the class has %d students", len(w.class))
	}
	w.zeichnen, w.toepfern = s.offer("Zeichnen", 3, 1, 1, 0, true), s.offer("Töpfern", 2, 4, 4, 0, true)
	w.wood = s.offer("Holzwerkstatt I", 4, 1, 1, 0, true)
	w.secretary = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary))
	w.student = s.students(1)[0]
	return w
}

// A pupil's enrolment in the offering: its state, the note and whether it carries the exception.
func (s *site) held(student, offering string) (state, note string, exception bool) {
	s.t.Helper()
	var n *string
	if err := s.pool.QueryRow(context.Background(), `SELECT en.status, en.student_note, en.override_reason IS NOT NULL FROM enrolments en JOIN epoch_plans pl USING (plan_id)
		WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, student, offering).Scan(&state, &n, &exception); err != nil {
		return "", "", false
	}
	if n != nil {
		note = *n
	}
	return state, note, exception
}

// UJ-16.S36 UJ-16.E30
func TestEnrolStudents_classTeacher(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	// Leo (his coachee) and Anna (Ruth Ammann's) each hold *Töpfern*, which overlaps *Zeichnen*... on another weekday: make them clash.
	s.exec(`UPDATE module_offerings SET weekday = 3, first_window = 1, last_window = 1 WHERE offering_id = $1::uuid`, w.toepfern)
	if r, err := admin.EnrolStudents(s.staff(authz.RoleSchoolAdmin), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern,
		StudentIds: []string{w.leo, w.anna, w.rafael}, OverrideReason: "r"}); err != nil || r.Enrolled != 3 {
		t.Fatalf("setup: %v %v", r, err)
	}
	lukas := s.as(w.lukas)
	run := func(ctx context.Context, offering string, ids []string, reason string, preview bool) (*epochsv1.EnrolStudentsResponse, error) {
		return admin.EnrolStudents(ctx, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: offering, StudentIds: ids, OverrideReason: reason, Preview: preview})
	}

	// The refusals first: the whole run is refused and nothing is written or told.
	before := s.count(`SELECT count(*)::integer FROM enrolments`)
	notices := s.count(`SELECT count(*)::integer FROM notifications`)
	for name, c := range map[string]struct {
		ctx context.Context
		ids []string
	}{
		"a student of another class":    {lukas, []string{w.leo, w.sofia}},
		"the same as a preview":         {lukas, []string{w.leo, w.sofia}},
		"another class teacher":         {s.as(w.petra), []string{w.leo}},
		"a student who is not enrolled": {lukas, []string{w.leo, key()}},
		"the secretary":                 {s.as(w.secretary), w.class[:1]},
		"a student":                     {s.as(w.student), []string{w.leo}},
	} {
		if _, err := run(c.ctx, w.zeichnen, c.ids, "r", name == "the same as a preview"); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.count(`SELECT count(*)::integer FROM enrolments`) != before || s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Fatal("a refused run changed something")
	}

	// Ruth Ammann is no class teacher and teaches no *Holzwerkstatt I*: she has no right to a student who is not her coachee (Leo is
	// Lukas Meier's, slice 2E.10).
	if _, err := run(s.as(w.ruth), w.wood, []string{w.leo}, "r", false); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher who is neither: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM enrolments`) != before || s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Fatal("a refused run changed something")
	}

	// The preview of the whole class names the clash of Leo and Anna and writes nothing.
	pre, err := run(lukas, w.zeichnen, w.class, "", true)
	if err != nil || pre.Enrolled != 9 {
		t.Fatalf("preview: %v %v", pre, err)
	}
	for _, r := range pre.Results {
		clash := r.StudentId == w.leo || r.StudentId == w.anna || r.StudentId == w.rafael
		if clash != slices.Contains(r.Warnings, plans.WarnClash) || (!clash && len(r.Warnings) != 0) {
			t.Errorf("%s: %v", r.Name, r.Warnings)
		}
	}
	if s.count(`SELECT count(*)::integer FROM enrolments`) != before {
		t.Fatal("a preview wrote")
	}
	// Leo's warning is hers: without a reason nothing is saved.
	if _, err := run(lukas, w.zeichnen, w.class, "", false); code(err) != codes.InvalidArgument {
		t.Fatalf("no reason: %v", err)
	}
	// Anna's alone is Ruth's: no reason needed, the entry waits.
	if r, err := run(lukas, w.zeichnen, []string{w.anna, w.rafael}, "", false); err != nil || r.Enrolled != 2 {
		t.Fatalf("anna alone: %v %v", r, err)
	}
	if st, note, ex := s.held(w.anna, w.zeichnen); st != "PENDING" || note != "" || ex {
		t.Fatalf("anna: %s %q %v", st, note, ex)
	}
	s.exec(`DELETE FROM enrolments WHERE offering_id = $1::uuid`, w.zeichnen)
	s.exec(`DELETE FROM notifications`)
	audited := s.auditRows("ENROLLED_ON_BEHALF")

	// The whole class with one reason: seven without a warning, Leo confirmed with the exception, Anna waiting with the note.
	got, err := run(lukas, w.zeichnen, w.class, "Zeichnen für die ganze Klasse", false)
	// The office's roster is not sent to a teacher.
	if err != nil || got.Enrolled != 9 || got.Offering != nil || s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, w.zeichnen) != 7 {
		t.Fatalf("the class: %v %v", got, err)
	}
	for _, id := range w.class {
		st, note, ex := s.held(id, w.zeichnen)
		switch id {
		case w.leo:
			if st != "CONFIRMED" || !ex || note != "" {
				t.Errorf("leo: %s %q %v", st, note, ex)
			}
		case w.anna, w.rafael:
			if st != "PENDING" || ex || note != "Zeichnen für die ganze Klasse" {
				t.Errorf("%s: %s %q %v", id, st, note, ex)
			}
		default:
			if st != "CONFIRMED" || ex {
				t.Errorf("%s: %s %v", id, st, ex)
			}
		}
	}
	if s.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND override AND before_value = 'CLASH' AND subject_id = $1::uuid`, w.leo) != 1 {
		t.Error("leo's audit row names the rule CLASH")
	}
	if s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND entered_by = $2::uuid`, w.zeichnen, w.lukas) != 9 ||
		s.auditRows("ENROLLED_ON_BEHALF")-audited != 9 ||
		s.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND override AND reason = 'Zeichnen für die ganze Klasse'`) != 1 {
		t.Fatal("entered by the class teacher, nine audit rows, one with the exception")
	}
	// The notices: every student's circle once (Anna's as waiting), Ruth Ammann the run and Anna's waiting entry, Lukas none.
	if s.notices(w.lukas, plans.KindStaffEnrolment)+s.notices(w.lukas, plans.KindStaffEnrolments) != 0 {
		t.Error("the actor was told")
	}
	// One notice for the run, which names the entry that waits (and no notice of its own for it).
	if s.notices(w.ruth, plans.KindStaffEnrolments) != 1 || s.notices(w.ruth, plans.KindStaffEnrolment) != 0 ||
		s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND convert_from(payload, 'UTF8') LIKE '%Anna Nussbaum%' AND convert_from(payload, 'UTF8') LIKE '%Rafael Oberli%'`,
			w.ruth, plans.KindStaffEnrolments) != 1 {
		t.Errorf("Ruth Ammann: the run %d, the waiting entry %d", s.notices(w.ruth, plans.KindStaffEnrolments), s.notices(w.ruth, plans.KindStaffEnrolment))
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1 AND related_id = $2::uuid AND convert_from(payload, 'UTF8') LIKE '%behalf_pending%'`,
		plans.KindStaffEnrolment, w.zeichnen) < 2 {
		t.Error("Anna's family is told that the entry waits")
	}

	// Ruth Ammann decides Anna's entry as the teacher; the roster counts her.
	pending, err := plans.NewTeacherService(s.svc).GetTeacherOffering(s.as(w.ruth), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.zeichnen})
	if err != nil || len(pending.Pending) != 2 || !pending.Pending[0].CanDecide || !pending.Pending[1].CanDecide {
		t.Fatalf("Ruth's list: %v %v", pending.GetPending(), err)
	}

	// The class teacher's own offering takes students of every class, and she owns all of its warnings.
	// An entry that waits is not overwritten by a second run; a rejected one is asked again.
	if r, err := run(lukas, w.zeichnen, []string{w.anna}, "", false); err != nil || r.Enrolled != 0 || r.Results[0].Skipped != plans.SkipEnrolled {
		t.Fatalf("a waiting entry: %v %v", r, err)
	}
	s.exec(`UPDATE enrolments SET status = 'REJECTED', decision_comment = 'nein' WHERE offering_id = $1::uuid AND plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, w.zeichnen, w.anna)
	if r, err := run(lukas, w.zeichnen, []string{w.anna}, "noch einmal", false); err != nil || r.Enrolled != 1 {
		t.Fatalf("a rejected entry: %v %v", r, err)
	}
	if st, note, _ := s.held(w.anna, w.zeichnen); st != "PENDING" || note != "noch einmal" {
		t.Fatalf("anna again: %s %q", st, note)
	}
	if r, err := run(lukas, w.wood, []string{w.sofia, w.lara, w.leo}, "", false); err != nil || r.Enrolled != 3 {
		t.Fatalf("own offering: %v %v", r, err)
	}
}

// UJ-16.S37
func TestEnrolStudents_offeringTeacher(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Hour))
	ruth := s.as(w.ruth)
	three := []string{w.lara, w.tim, w.noah}
	pre, err := admin.EnrolStudents(ruth, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern, StudentIds: three, Preview: true})
	if err != nil || pre.Enrolled != 3 {
		t.Fatalf("preview: %v %v", pre, err)
	}
	for _, r := range pre.Results {
		if !slices.Equal(r.Warnings, []string{plans.WarnWindowClosed}) {
			t.Errorf("%s: %v", r.Name, r.Warnings)
		}
	}
	if _, err := admin.EnrolStudents(ruth, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern, StudentIds: three}); code(err) != codes.InvalidArgument {
		t.Fatalf("no reason: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid`, w.toepfern) != 0 {
		t.Fatal("saved without a reason")
	}
	got, err := admin.EnrolStudents(ruth, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern, StudentIds: three, OverrideReason: "Gruppe aus OS 7/8 für Töpfern"})
	if err != nil || got.Enrolled != 3 {
		t.Fatalf("run: %v %v", got, err)
	}
	for _, id := range three {
		if st, _, ex := s.held(id, w.toepfern); st != "CONFIRMED" || !ex {
			t.Errorf("%s: %s %v", id, st, ex)
		}
	}
	if s.auditRows("ENROLLED_ON_BEHALF") != 3 || s.notices(w.ruth, plans.KindStaffEnrolment)+s.notices(w.ruth, plans.KindStaffEnrolments) != 0 {
		t.Error("three audit rows, nobody tells the actor")
	}
	// Lukas Meier is the coach of Lara and Tim, Petra Lang of Noah: told as coaches.
	if s.notices(w.lukas, plans.KindStaffEnrolment) != 2 || s.notices(w.petra, plans.KindStaffEnrolment) != 1 {
		t.Errorf("the coaches: %d %d", s.notices(w.lukas, plans.KindStaffEnrolment), s.notices(w.petra, plans.KindStaffEnrolment))
	}
	// A teacher of another offering and of another class (Simon Hunziker, OS 8/9) has no right here.
	if _, err := admin.EnrolStudents(s.as(s.user("simon.hunziker@example.ch")), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern, StudentIds: three, OverrideReason: "r"}); code(err) != codes.PermissionDenied {
		t.Fatalf("a stranger: %v", err)
	}
}

// The students a teacher may offer in TeacherModule: everyone for a teacher of the offering and the school admin, her own class
// for a class teacher, nothing for any other teacher.
// UJ-16.S36 UJ-16.S37 UJ-16.E30
func TestGetTeacherOffering_pool(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	teacher := plans.NewTeacherService(s.svc)
	read := func(user string) *epochsv1.GetTeacherOfferingResponse {
		r, err := teacher.GetTeacherOffering(s.as(user), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.zeichnen, WithPool: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// A plain read knows the right, but lists nobody: the students come only with with_pool.
	plain, err := teacher.GetTeacherOffering(s.as(w.lukas), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.zeichnen})
	if err != nil || !plain.CanEnrol || len(plain.Pool) != 0 {
		t.Errorf("a plain read: %v %v", plain, err)
	}
	all := s.count(`SELECT count(*)::integer FROM student_enrollments WHERE active_period @> $1::date`, s.clock.Now())
	if r := read(w.ruth); !r.CanEnrol || len(r.Pool) != all {
		t.Errorf("the offering's teacher: %v %d of %d", r.CanEnrol, len(r.Pool), all)
	}
	admin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	if r := read(admin); !r.CanEnrol || len(r.Pool) != all {
		t.Errorf("the school admin: %v %d", r.CanEnrol, len(r.Pool))
	}
	// Lukas Meier (class teacher of a class, not a teacher of the offering): his nine and his coachees of other classes (slice 2E.10).
	own := func(user string) int {
		return s.count(`SELECT count(DISTINCT se.student_id)::integer FROM student_enrollments se JOIN classes c USING (class_id)
			WHERE se.active_period @> $2::date AND (c.class_teacher_user_id = $1::uuid OR se.coach_user_id = $1::uuid)`, user, s.clock.Now())
	}
	if r := read(w.lukas); !r.CanEnrol || len(r.Pool) != own(w.lukas) || len(r.Pool) < 9 || !r.ReadOnly {
		t.Errorf("the class teacher: %v %d", r.CanEnrol, len(r.Pool))
	}
	for _, c := range read(w.lukas).Pool {
		if !slices.Contains(w.class, c.StudentId) && c.ClassName == "3./4. Klasse" {
			t.Errorf("%s is not in his class", c.Name)
		}
	}
	if r := read(w.petra); !r.CanEnrol || len(r.Pool) != own(w.petra) || len(r.Pool) < 14 {
		t.Errorf("another class teacher: %d", len(r.Pool))
	}
	if r, err := teacher.GetTeacherOffering(s.as(s.idleTeacher()), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.wood, WithPool: true}); err != nil || r.CanEnrol || len(r.Pool) != 0 || !r.ReadOnly {
		t.Errorf("a teacher who is neither: %v %v", r, err)
	}
	// The state each holds here shows in the pool.
	if _, err := plans.NewAdminService(s.svc).EnrolStudents(s.as(w.ruth), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.zeichnen, StudentIds: []string{w.leo}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range read(w.lukas).Pool {
		if (c.StudentId == w.leo) != (c.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED) {
			t.Errorf("%s: %v", c.Name, c.Status)
		}
	}
}

// A class teacher owns the warnings of her coachees, but not a place over the maximum: her coachee waits for the offering's
// teachers, as a coach's request does (EnrolOverMaximum).
// UJ-16.S42 UJ-16.E34
func TestEnrolStudents_classTeacherCapacity(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	// *Geografie: Alpen* is Petra Lang's, has one place and Mael Wyss holds it; Leo Keller is Lukas Meier's coachee.
	alpen := s.offer("Geografie: Alpen", 5, 2, 2, 1, true)
	if r, err := admin.EnrolStudents(s.staff(authz.RoleSchoolAdmin), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{w.mael}, OverrideReason: "r"}); err != nil || r.Enrolled != 1 {
		t.Fatalf("setup: %v %v", r, err)
	}
	// After the window (before it the entry would be a request for the draw).
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Hour))
	r, err := admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{w.leo}})
	if err != nil || r.Enrolled != 1 || !r.Results[0].Pending || !slices.Contains(r.Results[0].Warnings, plans.WarnCapacity) {
		t.Fatalf("over the maximum: %v %v", r, err)
	}
	if st, _, ex := s.held(w.leo, alpen); st != "PENDING" || ex {
		t.Fatalf("leo: %s %v", st, ex)
	}
	if got := s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, alpen); got != 1 {
		t.Fatalf("the place count changed: %d", got)
	}
}

// Before the draw of an offering with a maximum a class teacher's entries are requests that the draw decides, as a family's are
// (ADR-27); the school admin places at once. A request already made, drawn or waitlisted stays as it is.
// UJ-16.S42 UJ-16.E34
func TestEnrolStudents_classTeacherRequests(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	// *Geografie: Alpen* (Petra Lang's) has two places; the window of Epoch 2 is open.
	alpen := s.offer("Geografie: Alpen", 5, 2, 2, 2, true)
	three := []string{w.leo, w.mael, w.anna}
	r, err := admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: three})
	if err != nil || r.Enrolled != 3 {
		t.Fatalf("the run: %v %v", r, err)
	}
	for _, id := range three {
		if st, _, _ := s.held(id, alpen); st != "REQUESTED" {
			t.Errorf("%s: %s", id, st)
		}
	}
	if s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, alpen) != 0 {
		t.Fatal("a class teacher confirmed a place before the draw")
	}
	for _, x := range r.Results {
		if len(x.Warnings) != 0 || x.Pending {
			t.Errorf("%s: %v", x.Name, x.Warnings)
		}
	}
	// The families are told that a place was asked for, as for a request.
	if s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1 AND related_id = $2::uuid AND convert_from(payload, 'UTF8') LIKE '%behalf_requested%'`, plans.KindStaffEnrolment, alpen) < 3 {
		t.Error("the requested-place notice")
	}
	// A second run leaves the requests alone.
	again, err := admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: three})
	if err != nil || again.Enrolled != 0 || again.Results[0].Skipped != plans.SkipEnrolled {
		t.Fatalf("a second run: %v %v", again, err)
	}
	// The school admin places at once (the draw counts a place made by her).
	rafael := w.rafael
	if got, err := admin.EnrolStudents(s.staff(authz.RoleSchoolAdmin), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{rafael}}); err != nil || got.Enrolled != 1 {
		t.Fatalf("the admin: %v %v", got, err)
	}
	if st, _, _ := s.held(rafael, alpen); st != "CONFIRMED" {
		t.Fatalf("the admin's entry: %s", st)
	}
}

// After the window and before the draw the places are still the draw's: a class teacher's coachee, who carries only the warning
// WINDOW_CLOSED that she owns, is REQUESTED with the exception, not CONFIRMED over the requests (ADR-27).
// UJ-16.E34
func TestEnrolStudents_classTeacherAfterTheWindowBeforeTheDraw(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	alpen := s.offer("Geografie: Alpen", 5, 2, 2, 1, true)
	// Two students ask for the one place; the window closes, the draw has not run.
	for _, id := range []string{w.sofia, w.lara} {
		if r, err := admin.EnrolStudents(s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))),
			&epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{id}, OverrideReason: "r"}); err != nil || r.Enrolled != 1 {
			t.Fatalf("setup: %v %v", r, err)
		}
	}
	s.exec(`UPDATE enrolments SET status = 'REQUESTED' WHERE offering_id = $1::uuid`, alpen)
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	if s.count(`SELECT count(*)::integer FROM draw_runs WHERE offering_id = $1::uuid`, alpen) != 0 {
		t.Fatal("the draw has run")
	}
	r, err := admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{w.leo}, OverrideReason: "Wunsch von Leo"})
	if err != nil || r.Enrolled != 1 || !r.Results[0].Requested || r.Results[0].Pending || !slices.Equal(r.Results[0].Warnings, []string{plans.WarnWindowClosed}) {
		t.Fatalf("the run: %v %v", r, err)
	}
	if st, _, ex := s.held(w.leo, alpen); st != "REQUESTED" || !ex {
		t.Fatalf("leo: %s, exception %v", st, ex)
	}
	if s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, alpen) != 0 {
		t.Fatal("a place was taken from the draw")
	}
	// Anna is Ruth Ammann's coachee: after the window Lukas Meier does not enrol her, and nothing waits.
	if r, err := admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{w.anna}}); err != nil || r.Results[0].Skipped != plans.SkipClosed || r.Results[0].Pending || r.Enrolled != 0 {
		t.Fatalf("anna: %v %v", r, err)
	}
	// The teacher's one notice of the run names the request, never an enrolment: Leo is in the asked-for part, nobody is enrolled.
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND related_id = $3::uuid AND actor_user_id = $4::uuid ORDER BY created_at, notification_id LIMIT 1`,
		w.petra, plans.KindStaffEnrolments, alpen, w.lukas).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(payload)
	if err != nil || params.Before != "" || params.Subject != "Leo Keller" {
		t.Fatalf("the notice: %+v %v", params, err)
	}
	text := plans.DrawRenderers()[plans.KindStaffEnrolments].Render(i18n.DeCH, notify.View{Kind: plans.KindStaffEnrolments, Params: params}).What
	if !strings.Contains(text, "für Leo Keller einen Platz in «Geografie: Alpen» angefragt") || strings.Contains(text, "eingeschrieben") {
		t.Errorf("the text: %s", text)
	}
}
