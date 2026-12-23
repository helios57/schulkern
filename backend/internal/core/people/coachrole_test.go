package people_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Who can be a coach (REQ-CUST-GOV-065; UJ-17.E128).

func (s *rowSite) require(ctx context.Context, required bool, version int64) error {
	_, err := s.svc.SaveCoachSettings(ctx, &corev1.SaveCoachSettingsRequest{IdempotencyKey: newKey(), RoleRequired: required, ExpectedVersion: version})
	return err
}

func (s *rowSite) role(id string, coach bool) error {
	_, err := s.svc.SetCoachRole(s.admin, &corev1.SetCoachRoleRequest{IdempotencyKey: newKey(), Id: id, Coach: coach})
	return err
}

func (s *rowSite) roles() int { return s.count(`SELECT count(*) FROM coach_roles`) }

// may is who can be chosen, by the answer the pages ask.
func (s *rowSite) may(id string) bool {
	s.t.Helper()
	got, err := s.svc.GetCoaching(s.office, &corev1.GetCoachingRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range got.Coaches {
		if c.UserId == id {
			return c.MayCoach
		}
	}
	return false
}

func TestCoachRole(t *testing.T) {
	s := newRowSite(t)
	ruth := s.user("Ruth", "Ammann")
	if !s.may(ruth) || s.person(ruth).GetCoachRoleRequired() {
		t.Fatal("at the start every teacher can be a coach")
	}
	// Ruth has nobody: she gets no role with the switch.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, ruth, s.petra)
	coaches := s.count(`SELECT count(DISTINCT coalesce(e.coach_user_id, c.class_teacher_user_id)) FROM student_enrollments e JOIN classes c USING (class_id)`)
	if err := s.require(s.admin, true, 1); err != nil {
		t.Fatal(err)
	}
	if s.roles() != coaches || s.may(ruth) || !s.may(s.lukas) || !s.person(s.lukas).GetCoachRole() || !s.person(ruth).GetCoachRoleRequired() {
		t.Errorf("%d of %d coaches have the role", s.roles(), coaches)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_ROLE_SET' AND after_value = 'coach'`); n != coaches ||
		s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'coaches' AND before_value = 'teachers' AND after_value = 'role'`) != 1 {
		t.Errorf("%d audit rows of the role", n)
	}
	// Lukas loses it and keeps his coachees; Ruth gets it.
	had := s.person(s.lukas).GetCoachees()
	if err := s.role(s.lukas, false); err != nil {
		t.Fatal(err)
	}
	if s.may(s.lukas) || had == 0 || s.person(s.lukas).GetCoachees() != had || s.coach() != s.lukasName {
		t.Errorf("without the role: %d coachees of %d", s.person(s.lukas).GetCoachees(), had)
	}
	for range 2 {
		if err := s.role(ruth, true); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_ROLE_SET' AND subject_id = $1::uuid`, ruth); n != 1 {
		t.Errorf("%d audit rows of the role given twice", n)
	}
	// Every way to choose a coach asks the same.
	simon := s.user("Simon", "Hunziker")
	if err := s.role(simon, false); err != nil {
		t.Fatal(err)
	}
	for _, undoable := range []bool{false, true} {
		_, err := s.svc.MoveCoachees(s.office, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: simon, Undoable: undoable})
		if code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "coach") {
			t.Errorf("a coach without the role: %v", err)
		}
	}
	// Whoever is no teacher any more has no role coach either.
	if _, err := people.SetRoles(context.Background(), s.pool, s.clock.Now(), people.Actor{UserID: s.user("Karin", "Tobler")}, ruth, authz.Held(authz.RoleSecretary), "TEACHER"); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM coach_roles WHERE user_id = $1::uuid`, ruth) != 0 {
		t.Error("the role coach stands alone")
	}
	// Off again: every teacher, and the roles stay for the next time.
	left := s.roles()
	if err := s.require(s.admin, false, 2); err != nil || !s.may(simon) || s.roles() != left {
		t.Errorf("switched off: %v, %d roles of %d", err, s.roles(), left)
	}
}

func TestCoachRole_refusals(t *testing.T) {
	s := newRowSite(t)
	if err := s.require(s.admin, true, 7); code(err) != codes.Aborted {
		t.Errorf("another version: %v", err)
	}
	if err := s.require(s.admin, false, 1); err != nil || s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'coaches'`) != 0 {
		t.Errorf("nothing to change: %v", err)
	}
	if err := s.require(s.office, true, 1); code(err) != codes.PermissionDenied {
		t.Errorf("the secretary: %v", err)
	}
	if err := s.require(context.Background(), true, 1); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, s.user("Karin", "Tobler"), s.clock.Now())
	s.exec(`UPDATE auth_sessions SET second_factor_at = $1::timestamptz - interval '11 minutes'`, s.clock.Now())
	if err := s.require(s.admin, true, 1); code(err) != codes.FailedPrecondition || s.roles() != 0 {
		t.Errorf("an old second factor: %v", err)
	}
	for _, c := range []struct {
		id   string
		code codes.Code
		says string
	}{{"x", codes.NotFound, "not found"}, {newKey(), codes.NotFound, "not found"}, {s.leo, codes.NotFound, "not found"},
		{s.user("Mirjam", "Keller"), codes.NotFound, "not found"}, {s.user("Andrea", "Brunner"), codes.InvalidArgument, "roles"}} {
		if err := s.role(c.id, true); code(err) != c.code || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.id, err)
		}
	}
	for _, ctx := range []context.Context{s.office, context.Background()} {
		if _, err := s.svc.SetCoachRole(ctx, &corev1.SetCoachRoleRequest{IdempotencyKey: newKey(), Id: s.lukas, Coach: true}); err == nil {
			t.Error("the role by somebody else")
		}
	}
}
