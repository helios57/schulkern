package plans_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// in is a call of the account in one of its views, as the server narrows it (session.WithView).
func (s *site) in(userID string, view corev1.Role) context.Context {
	p, _ := session.PrincipalFrom(s.as(userID))
	return session.WithPrincipal(context.Background(), p.InView(view))
}

// father makes the account a guardian of the student with custody.
func (s *site) father(userID, student string) {
	s.t.Helper()
	for _, sql := range []string{
		`UPDATE users SET roles = roles | 1 WHERE user_id = $1::uuid AND $2::uuid IS NOT NULL`,
		`INSERT INTO guardians (user_id, created_at, updated_at) SELECT $1::uuid, '2026-08-01T08:00:00Z', '2026-08-01T08:00:00Z' WHERE $2::uuid IS NOT NULL
		 AND NOT EXISTS (SELECT 1 FROM guardians WHERE user_id = $1::uuid)`,
		`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		 SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM guardians WHERE user_id = $1::uuid`,
	} {
		if _, err := s.pool.Exec(context.Background(), sql, userID, student); err != nil {
			s.t.Fatal(err)
		}
	}
}

// UJ-11.S5 (Go): whoever is staff and the guardian of a child acts for that child in the view she is in. As the coach (or the school
// admin) she changes a confirmed plan on its behalf; as a guardian the plan binds her, and of a child with a login she only reads it.
// Without a view the calls stay as they were for a guardian of a child without a login.
func TestViews_theOwnChild(t *testing.T) {
	t.Parallel()
	const teacher, guardian, admin = corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_GUARDIAN, corev1.Role_ROLE_SCHOOL_ADMIN
	s := newSite(t)
	coaching := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	theater := s.offer("Theater", 3, 1, 1, 0, true)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	coachOf := func(student string) string {
		return s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
	}
	coach := coachOf(leo)
	karin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	s.father(coach, leo)
	s.father(karin, leo)
	enrol := func(ctx context.Context, student, offering string) error {
		_, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: offering})
		return err
	}
	plan := func(ctx context.Context, student string) *epochsv1.GetPlanResponse {
		t.Helper()
		got, err := s.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: student})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// Leo has no login: the father builds the plan as a guardian, and as the coach he confirms it.
	if err := enrol(s.in(coach, guardian), leo, math); err != nil {
		t.Fatal(err)
	}
	if got := plan(s.in(coach, guardian), leo); got.OnBehalf || !got.CanAct || got.Decides {
		t.Errorf("as a guardian: on behalf %v, acts %v, decides %v", got.OnBehalf, got.CanAct, got.Decides)
	}
	if got := plan(s.in(coach, teacher), leo); !got.OnBehalf || !got.CanAct || !got.Decides {
		t.Errorf("as the coach: on behalf %v, acts %v, decides %v", got.OnBehalf, got.CanAct, got.Decides)
	}
	if got := plan(s.as(coach), leo); got.OnBehalf {
		t.Error("without a view: on behalf")
	}
	if _, err := s.svc.SubmitPlan(s.in(coach, guardian), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: leo}); err != nil {
		t.Fatal(err)
	}
	if _, err := coaching.ConfirmPlan(s.in(coach, teacher), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: leo, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	refused(t, "the father of a confirmed plan, a coach too", enrol(s.in(coach, guardian), leo, history))
	refused(t, "the father of a confirmed plan, a school admin too", enrol(s.in(karin, guardian), leo, history))
	if err := enrol(s.in(coach, teacher), leo, history); err != nil {
		t.Errorf("the coach: %v", err)
	}
	if err := enrol(s.in(karin, admin), leo, theater); err != nil {
		t.Errorf("the school admin: %v", err)
	}
	if got := plan(s.in(coach, teacher), leo); got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || len(got.Plan.Enrolments) != 3 {
		t.Errorf("Leo's plan: %v with %d", got.Plan.State, len(got.Plan.Enrolments))
	}
	if n := s.id(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND subject_id = $1::uuid`, leo); n != "2" {
		t.Errorf("%s changes on his behalf in the trail, want the coach's and the school admin's", n)
	}

	// Nora has a login: her father reads as a guardian and changes nothing; as her coach he enrols her.
	hers := coachOf(nora)
	s.father(hers, nora)
	if got := plan(s.in(hers, guardian), nora); got.OnBehalf || got.CanAct {
		t.Errorf("Nora's father: on behalf %v, acts %v", got.OnBehalf, got.CanAct)
	}
	if err := enrol(s.in(hers, guardian), nora, math); code(err) != codes.PermissionDenied {
		t.Errorf("Nora's father enrols her: %v", err)
	}
	if err := enrol(s.in(hers, teacher), nora, math); err != nil {
		t.Errorf("Nora's coach: %v", err)
	}
	// A teacher who is a guardian and no coach of the child changes nothing in her view as a teacher.
	other := s.id(`SELECT user_id::text FROM users WHERE roles = $1 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), coach, hers)
	s.father(other, leo)
	if err := enrol(s.in(other, teacher), leo, math); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher who is his guardian enrols him as a teacher: %v", err)
	}

	// The timetable of all offerings: with the participants for the teacher, the child's own for the guardian.
	table := plans.NewTimetableService(s.svc)
	if got, err := table.GetTimetable(s.in(coach, teacher), &epochsv1.GetTimetableRequest{}); err != nil || !got.Participants {
		t.Errorf("the teacher's timetable: %v, %v", got.GetParticipants(), err)
	}
	if got, err := table.GetTimetable(s.in(coach, guardian), &epochsv1.GetTimetableRequest{StudentId: leo}); err != nil || got.Participants {
		t.Errorf("the guardian's timetable: %v, %v", got.GetParticipants(), err)
	}
	if _, err := table.GetTimetable(s.in(coach, guardian), &epochsv1.GetTimetableRequest{}); status.Convert(err).Message() != "student" {
		t.Errorf("the guardian's timetable without a child: %v", err)
	}
	// The coaching appointments: a teacher reads every student's, a guardian only her child's.
	appointments := plans.NewCoachingService(s.svc)
	another := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Lara' AND last_name = 'Wenger'`)
	ask := func(view corev1.Role, student string) error {
		_, err := appointments.ListCoachingAppointments(s.in(coach, view), &epochsv1.ListCoachingAppointmentsRequest{StudentId: student})
		return err
	}
	if a, b, c, d := ask(guardian, leo), ask(teacher, leo), ask(teacher, another), ask(guardian, another); a != nil || b != nil || c != nil || code(d) != codes.PermissionDenied {
		t.Errorf("the appointments: %v, %v, %v, %v", a, b, c, d)
	}
}
