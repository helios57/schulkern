package plans_test

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// A coach enrols several coachees at once, also when she is no class teacher (slice 2E.10; UJ-16.S45, E37; REQ-CUST-ACAD-027,
// REQ-CUST-GOV-030): Ruth Ammann coaches seven students of *3./4. Klasse* (class teacher Lukas Meier, who coaches Leo Keller and
// Mael Wyss), and teaches neither *Holzwerkstatt I* nor is a class teacher.

// UJ-16.S45 UJ-16.E37
func TestEnrolStudents_coach(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	mine := slices.DeleteFunc(slices.Clone(w.class), func(id string) bool { return id == w.leo || id == w.mael })
	if len(mine) != 7 {
		t.Fatalf("Ruth coaches %d students of the class", len(mine))
	}
	run := func(user string, offering string, ids []string, reason string, preview bool) (*epochsv1.EnrolStudentsResponse, error) {
		return admin.EnrolStudents(s.as(user), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: offering, StudentIds: ids, OverrideReason: reason, Preview: preview})
	}
	// Anna holds *Töpfern*; moving it makes it clash with *Holzwerkstatt I*.
	choir := s.offer("Geografie: Alpen", 5, 2, 2, 0, true)
	s.exec(`UPDATE module_offerings SET weekday = 5, first_window = 2, last_window = 2 WHERE offering_id = $1::uuid`, w.toepfern)
	if r, err := admin.EnrolStudents(s.staff(authz.RoleSchoolAdmin), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern,
		StudentIds: []string{w.anna}, OverrideReason: "r"}); err != nil || r.Enrolled != 1 {
		t.Fatalf("setup: %v %v", r, err)
	}

	// The refusals first: a student who is not her coachee refuses the whole run; nothing is written or told.
	before := s.count(`SELECT count(*)::integer FROM enrolments`)
	notices := s.count(`SELECT count(*)::integer FROM notifications`)
	for name, ids := range map[string][]string{
		"a coachee of the class teacher": {mine[0], w.leo},
		"a student of another class":     {mine[0], w.sofia},
		"the same as a preview":          {w.leo},
	} {
		if _, err := run(w.ruth, choir, ids, "r", name == "the same as a preview"); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.count(`SELECT count(*)::integer FROM enrolments`) != before || s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Fatal("a refused run changed something")
	}

	audits := s.auditRows("ENROLLED_ON_BEHALF")
	told := func(user string) int {
		return s.notices(user, plans.KindStaffEnrolment) + s.notices(user, plans.KindStaffEnrolments)
	}
	ruthTold, lukasTold := told(w.ruth), told(w.lukas)

	// Three coachees, one with a clash that her coach owns: all CONFIRMED, the clash with the exception and the run's reason.
	three := []string{w.anna, mine[0], mine[1]}
	if three[1] == w.anna {
		three[1] = mine[2]
	}
	pre, err := run(w.ruth, choir, three, "", true)
	if err != nil || pre.Enrolled != 3 || pre.Offering != nil {
		t.Fatalf("preview: %v %v", pre, err)
	}
	if s.count(`SELECT count(*)::integer FROM enrolments`) != before {
		t.Fatal("the preview wrote")
	}
	if _, err := run(w.ruth, choir, three, "", false); code(err) != codes.InvalidArgument {
		t.Fatalf("a warning needs the reason: %v", err)
	}
	r, err := run(w.ruth, choir, three, "Chor für meine Coachees", false)
	if err != nil || r.Enrolled != 3 {
		t.Fatalf("the run: %v %v", r, err)
	}
	for _, id := range three {
		st, note, ex := s.held(id, choir)
		if st != "CONFIRMED" || note != "" || ex != (id == w.anna) {
			t.Errorf("%s: %s %q %v", id, st, note, ex)
		}
	}
	if s.auditRows("ENROLLED_ON_BEHALF")-audits != 3 {
		t.Errorf("audit rows: %d", s.auditRows("ENROLLED_ON_BEHALF"))
	}
	// Nobody tells the actor; Lukas Meier coaches none of them.
	if told(w.ruth) != ruthTold || told(w.lukas) != lukasTold {
		t.Error("the coach was told, or the class teacher who is no coach of them")
	}

	// A teacher who coaches nobody and is no class teacher is refused for everyone.
	if _, err := run(s.idleTeacher(), choir, mine[3:4], "r", false); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher with no coachee: %v", err)
	}
}

// The panel of a coach: only her coachees, and no whole-class action unless she is a class teacher too.
// UJ-16.S45
func TestGetTeacherOffering_coachPool(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	choir := s.offer("Geografie: Alpen", 5, 2, 2, 0, true)
	teacher := plans.NewTeacherService(s.svc)
	read := func(user string) *epochsv1.GetTeacherOfferingResponse {
		r, err := teacher.GetTeacherOffering(s.as(user), &epochsv1.GetTeacherOfferingRequest{OfferingId: choir, WithPool: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := read(w.ruth)
	if !r.CanEnrol || r.CanEnrolClass || !r.ReadOnly || len(r.Pool) != 7 {
		t.Fatalf("the coach: %v %v %d", r.CanEnrol, r.CanEnrolClass, len(r.Pool))
	}
	for _, c := range r.Pool {
		if c.StudentId == w.leo || c.StudentId == w.mael || !slices.Contains(w.class, c.StudentId) || c.WholeClass {
			t.Errorf("%s is not her coachee, or is offered as a whole class", c.Name)
		}
	}
	// Lukas Meier is the class teacher: his class, whole-class action included.
	l := read(w.lukas)
	if !l.CanEnrol || !l.CanEnrolClass || len(l.Pool) <= 9 {
		t.Errorf("the class teacher: %v %v %d", l.CanEnrol, l.CanEnrolClass, len(l.Pool))
	}
	// His coachees of other classes are offered one by one, only his class as a whole.
	for _, c := range l.Pool {
		if c.WholeClass != slices.Contains(w.class, c.StudentId) {
			t.Errorf("%s (%s): whole class %v", c.Name, c.ClassName, c.WholeClass)
		}
	}
	// A teacher of the offering and the school admin keep both.
	if o := read(s.id(`SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = $1::uuid LIMIT 1`, choir)); !o.CanEnrol || !o.CanEnrolClass {
		t.Errorf("the offering's teacher: %v %v", o.CanEnrol, o.CanEnrolClass)
	}
}

// A deputy holds the right for the coach's coachees from the first to the last day of her period (REQ-CUST-GOV-030).
// UJ-16.S45
func TestEnrolStudents_coachDeputy(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	choir := s.offer("Geografie: Alpen", 5, 2, 2, 0, true)
	admin := plans.NewAdminService(s.svc)
	deputyUser := s.user("simon.hunziker@example.ch")
	mine := slices.DeleteFunc(slices.Clone(w.class), func(id string) bool { return id == w.leo || id == w.mael })
	ask := func() error {
		_, err := admin.EnrolStudents(s.as(deputyUser), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: choir, StudentIds: mine[:1]})
		return err
	}
	d := &deputy{s: s, coach: w.ruth, user: deputyUser}
	d.period("before")
	if code(ask()) != codes.PermissionDenied {
		t.Fatal("before the period")
	}
	d.period("in")
	if err := ask(); err != nil {
		t.Fatalf("in the period: %v", err)
	}
	d.period("after")
	if _, err := admin.EnrolStudents(s.as(deputyUser), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: choir, StudentIds: mine[1:2]}); code(err) != codes.PermissionDenied {
		t.Fatalf("after the period: %v", err)
	}
}

// A coach owns the warnings of her coachees, not a place over the maximum: it waits for the offering's teachers.
// UJ-16.S45
func TestEnrolStudents_coachCapacity(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	mine := slices.DeleteFunc(slices.Clone(w.class), func(id string) bool { return id == w.leo || id == w.mael })
	alpen := s.offer("Geografie: Alpen", 5, 2, 2, 1, true)
	if r, err := admin.EnrolStudents(s.staff(authz.RoleSchoolAdmin), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: []string{w.mael}, OverrideReason: "r"}); err != nil || r.Enrolled != 1 {
		t.Fatalf("setup: %v %v", r, err)
	}
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Hour))
	r, err := admin.EnrolStudents(s.as(w.ruth), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: alpen, StudentIds: mine[:1]})
	if err != nil || r.Enrolled != 1 || !r.Results[0].Pending || !slices.Contains(r.Results[0].Warnings, plans.WarnCapacity) {
		t.Fatalf("over the maximum: %v %v", r, err)
	}
	if st, _, ex := s.held(mine[0], alpen); st != "PENDING" || ex {
		t.Fatalf("%s %v", st, ex)
	}
}

// A coach opens the panel in a school whose classes have no class teacher: the pool lists her coachees, none as a whole class.
// UJ-16.S45
func TestGetTeacherOffering_coachWithoutClassTeacher(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL`)
	choir := s.offer("Geografie: Alpen", 5, 2, 2, 0, true)
	r, err := plans.NewTeacherService(s.svc).GetTeacherOffering(s.as(w.ruth), &epochsv1.GetTeacherOfferingRequest{OfferingId: choir, WithPool: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.CanEnrol || r.CanEnrolClass || len(r.Pool) == 0 {
		t.Fatalf("the coach: %v %v %d", r.CanEnrol, r.CanEnrolClass, len(r.Pool))
	}
	for _, c := range r.Pool {
		if c.WholeClass {
			t.Errorf("%s is offered as a whole class", c.Name)
		}
	}
	if res, err := plans.NewAdminService(s.svc).EnrolStudents(s.as(w.ruth), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: choir,
		StudentIds: []string{r.Pool[0].StudentId}, OverrideReason: "r"}); err != nil || res.Enrolled != 1 {
		t.Fatalf("enrol: %v %v", res, err)
	}
}
