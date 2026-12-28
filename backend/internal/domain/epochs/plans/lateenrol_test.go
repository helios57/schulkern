package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// After the enrolment window (REQ-CUST-ACAD-008; UJ-02.E6): the student, a guardian and the secretary enrol nobody and nothing waits;
// the coach, the school admin and a teacher of the offering do.

func TestEnrol_afterTheWindowOnlyWhoDecides(t *testing.T) {
	t.Parallel()
	w := newSelfWorld(t)
	c := w.classWorld()
	reto := w.as(w.user("reto@example.ch"))
	open := w.offer("Theater", 3, 1, 1, 0, true)
	tried, err := w.trial(w.noraCtx, open, "")
	if err != nil {
		t.Fatal(err)
	}
	_, closes := w.closes()
	epoch, _ := w.closes()
	w.clock.Set(closes)
	enrolments, notices := w.count(`SELECT count(*) FROM enrolments`), w.count(`SELECT count(*) FROM notifications`)
	planRows, self := w.count(`SELECT count(*) FROM epoch_plans`), w.count(`SELECT count(*) FROM self_modules`)
	enrol := func(ctx context.Context, student string, trial bool) func() error {
		return func() error {
			_, err := w.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: c.toepfern, Trial: trial})
			return err
		}
	}
	propose := func(ctx context.Context, student string) func() error {
		return func() error {
			_, err := w.self.ProposeSelfModule(ctx, &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: student, EpochId: epoch, Fields: fields("Vogelhaus", 10, 0, 0)})
			return err
		}
	}
	for name, call := range map[string]func() error{
		"the student":                      enrol(w.noraCtx, "", false),
		"the student's trial":              enrol(w.noraCtx, "", true),
		"a guardian":                       enrol(reto, c.mael, false),
		"the secretary":                    enrol(w.as(c.secretary), c.mael, false),
		"the student's trial made regular": func() error { _, err := w.convert(w.noraCtx, tried.Enrolment.Id, ""); return err },
		"the student's self module":        propose(w.noraCtx, ""),
		"a guardian's self module":         propose(reto, c.mael),
	} {
		if err := call(); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != plans.ReasonEnrolmentClosed {
			t.Errorf("%s: %v", name, err)
		}
	}
	if w.count(`SELECT count(*) FROM enrolments`) != enrolments || w.count(`SELECT count(*) FROM notifications`) != notices ||
		w.count(`SELECT count(*) FROM epoch_plans`) != planRows || w.count(`SELECT count(*) FROM self_modules`) != self {
		t.Fatal("a refused call left something")
	}
	// The pages promise nothing: no warning a pick would be saved with, for the family.
	info := func(ctx context.Context, student string) []string {
		got, err := w.svc.GetOfferingInfo(ctx, &epochsv1.GetOfferingInfoRequest{StudentId: student, OfferingId: c.wood})
		if err != nil {
			t.Fatal(err)
		}
		return got.Warnings
	}
	if got := info(reto, c.mael); len(got) != 0 {
		t.Fatalf("the guardian reads the warning: %v", got)
	}
	if got := info(w.as(c.lukas), c.mael); len(got) != 1 || got[0] != plans.WarnWindowClosed {
		t.Fatalf("the coach's warning: %v", got)
	}

	// The coach enrols her coachee at once, the school admin anybody.
	for name, who := range map[string]struct {
		ctx      context.Context
		offering string
	}{"the coach": {w.as(c.lukas), c.toepfern}, "the school admin": {w.staff(authz.RoleSchoolAdmin), c.wood}} {
		got, err := w.svc.Enrol(who.ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: c.mael, OfferingId: who.offering})
		if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
			t.Fatalf("%s: %v %v", name, got, err)
		}
	}
	// The coach records the self module the family asks her for; it counts at once and the family hears of it.
	got, err := w.self.ProposeSelfModule(w.as(c.lukas), &epochsv1.ProposeSelfModuleRequest{IdempotencyKey: key(), StudentId: c.mael, EpochId: epoch, Fields: fields("Vogelhaus", 10, 0, 0)})
	if err != nil || got.SelfModule.State != epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED {
		t.Fatalf("the coach records: %v %v", got, err)
	}
	if w.notices(w.user("reto@example.ch"), plans.KindSelfApproved) != 1 {
		t.Fatal("the guardian is told of the self module")
	}
	if n := w.count(`SELECT count(*) FROM enrolments WHERE status = 'PENDING'`); n != 0 {
		t.Fatalf("%d enrolments wait", n)
	}
}

// UJ-16.S37: a teacher of the offering enrols a student after the window; her coach reads it in a notice. A class teacher who neither
// coaches her nor teaches the offering leaves her out.
func TestEnrolStudents_afterTheWindow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.classWorld()
	admin := plans.NewAdminService(s.svc)
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Hour))
	told := func(user string) int {
		return s.notices(user, plans.KindStaffEnrolment) + s.notices(user, plans.KindStaffEnrolments)
	}
	coach, teacher := told(w.lukas), told(w.ruth)
	got, err := admin.EnrolStudents(s.as(w.ruth), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.toepfern, StudentIds: []string{w.mael}, OverrideReason: "Platz frei"})
	if err != nil || got.Enrolled != 1 || got.Results[0].Pending {
		t.Fatalf("the offering's teacher: %v %v", got, err)
	}
	if st, _, exception := s.held(w.mael, w.toepfern); st != "CONFIRMED" || !exception {
		t.Fatalf("Mael: %s, exception %v", st, exception)
	}
	if told(w.lukas) != coach+1 || told(w.ruth) != teacher {
		t.Fatalf("the coach has %d new notices, the teacher %d", told(w.lukas)-coach, told(w.ruth)-teacher)
	}

	// Lukas Meier's class: his coachee Leo is enrolled, Anna (Ruth Ammann's) is left out, in the preview and in the run.
	for _, preview := range []bool{true, false} {
		got, err = admin.EnrolStudents(s.as(w.lukas), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: w.zeichnen, StudentIds: []string{w.leo, w.anna}, OverrideReason: "Nachtrag", Preview: preview})
		if err != nil || got.Enrolled != 1 {
			t.Fatalf("the class teacher, preview %v: %v %v", preview, got, err)
		}
		for _, r := range got.Results {
			if want := map[string]string{w.leo: "", w.anna: plans.SkipClosed}[r.StudentId]; r.Skipped != want {
				t.Errorf("%s, preview %v: skipped %q, want %q", r.Name, preview, r.Skipped, want)
			}
		}
	}
	if st, _, _ := s.held(w.anna, w.zeichnen); st != "" {
		t.Fatalf("Anna holds %s", st)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE status = 'PENDING'`); n != 0 {
		t.Fatalf("%d enrolments wait", n)
	}
}
