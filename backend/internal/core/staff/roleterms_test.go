package staff_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func (f *fixture) roles(ctx context.Context, n int, id string, terms ...*corev1.RoleTerm) error {
	_, err := f.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(n), Id: id, Terms: terms})
	return err
}

// setRoles is SetRoles from a form opened just now: it says which roles it showed.
func (f *fixture) setRoles(ctx context.Context, req *corev1.SetRolesRequest) (*corev1.SetRolesResponse, error) {
	reader := session.WithPrincipal(context.Background(), session.Principal{UserID: req.GetId(), SessionID: "a reader", Roles: authz.RoleSchoolAdmin})
	p, err := f.people.GetPerson(reader, &corev1.GetPersonRequest{Id: req.GetId()})
	if err != nil {
		return nil, err
	}
	req.Seen = p.GetPerson().GetRolesState()
	return f.people.SetRoles(ctx, req)
}

func jan(day int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: 2027, Month: 1, Day: day} }

func at(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 0, 0, 0, clock.Zurich) }

// Days of roles and their limits (REQ-CUST-GOV-066): the only school admin, the door after the last day, the last role of a person.
// @UJ-11.E61
func TestRoleTerms_theLimits(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	admin, teacher, office := corev1.Role_ROLE_SCHOOL_ADMIN, corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY
	lukas := f.id(t, seed.Lukas.Email)

	// Petra becomes a school admin until 15 January; she dates Karin, who is then the only one who stays: refused after that day, allowed before it.
	petraEmail := f.secondAdmin(t)
	petra := f.id(t, petraEmail)
	if err := f.roles(karin, 1, petra, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(15)}); err != nil {
		t.Fatal(err)
	}
	petraCtx, _, _ := f.signIn(t, petraEmail)
	for n, last := range []*commonv1.LocalDate{jan(15), jan(20)} {
		if err := f.roles(petraCtx, 2+n, karinID.UserID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: last}); status.Convert(err).Message() != "last_admin" {
			t.Fatalf("Karin until %v: %v", last, err)
		}
	}
	// With a third one who stays, Karin gets her day.
	miriam := f.id(t, "miriam.hofer@example.ch")
	f.exec(t, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, miriam, int32(authz.RoleSchoolAdmin))
	if err := f.roles(petraCtx, 4, karinID.UserID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(13)}); err != nil {
		t.Fatalf("Karin with Miriam: %v", err)
	}
	// Then the two others are locked: on Karin's day she is the only one who can act, so her day moves on by one, and she hears of it.
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id IN ($1::uuid, $2::uuid)`, petra, miriam)
	f.clock.Set(at(14, 0))
	f.run(t)
	until := func(id string) string {
		return f.text(t, `SELECT coalesce((SELECT valid_until::text FROM role_terms WHERE user_id = $1::uuid AND role = $2), '')`, id, int32(authz.RoleSchoolAdmin))
	}
	if got := until(karinID.UserID); got != "2027-01-14" || !strings.Contains(f.newest(t, karinID.UserID, authz.RoleSchoolAdmin).What, "Schulleitung (bis 14.01.2027)") {
		t.Fatalf("the only school admin: until %s", got)
	}
	f.exec(t, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, petra)
	f.exec(t, `UPDATE role_terms SET valid_until = '2027-12-31' WHERE user_id = $1::uuid`, petra)

	// The day after her last one the doors are closed before the job has run: her session and her API key carry the role no more, nor does a ticket issued
	// a moment before midnight.
	_, before, _ := f.signIn(t, seed.Karin.Email)
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, before.SessionID, f.clock.Now())
	f.exec(t, `UPDATE school_settings SET api_access = 'all'`)
	value, created, err := f.auth.CreateAPIKey(context.Background(), before.UserID, before.SessionID, key(50), auth.NewAPIKey{Name: "Test", Mode: "READ", Days: 30})
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Set(at(15, 0).Add(-time.Second))
	f.exec(t, `UPDATE auth_sessions SET refresh_expires_at = $2 WHERE session_id = $1::uuid`, before.SessionID, f.clock.Now().Add(24*time.Hour))
	if id, err := f.auth.SessionIdentity(context.Background(), before.SessionID); err != nil || !id.Roles.Has(authz.RoleSchoolAdmin) {
		t.Fatalf("on the last day: %v, %v", id.Roles, err)
	}
	f.clock.Set(at(15, 0))
	if id, err := f.auth.SessionIdentity(context.Background(), before.SessionID); err != nil || id.Roles != authz.RoleTeacher {
		t.Fatalf("the session after the last day: %v, %v", id.Roles, err)
	}
	if id, err := f.auth.AuthenticateAPIKey(context.Background(), value, "api"); err != nil || id.Roles != authz.RoleTeacher || id.KeyID != created.ID {
		t.Fatalf("the key after the last day: %v, %v", id.Roles, err)
	}
	// An open page still says who she was: a change she sends is refused by her roles of now.
	if err := f.roles(karin, 5, lukas, &corev1.RoleTerm{Role: office}); status.Code(err) != codes.Unauthenticated && status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a change after her last day: %v", err)
	}
	f.run(t)
	if got := f.account(t, before.UserID); got != "ACTIVE:4" || f.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, before.UserID) != 0 {
		t.Fatalf("after the job: %s", got)
	}

	// The last role of Lukas ends: his access ends, and what he holds stays a to-do, because whoever set the day takes nothing over.
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $1, refresh_expires_at = $1::timestamptz + interval '1 day'`, f.clock.Now())
	if err := f.roles(andrea, 6, lukas, &corev1.RoleTerm{Role: teacher, Until: jan(20)}, &corev1.RoleTerm{Role: office, Until: jan(18)}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, petra, int32(authz.RoleSchoolAdmin))
	held := f.count(t, coachees, lukas)
	f.clock.Set(at(19, 8))
	f.run(t)
	if got := f.account(t, lukas); got != "ACTIVE:4" {
		t.Fatalf("one of two roles ended: %s", got)
	}
	f.clock.Set(at(21, 0))
	f.run(t)
	if got := f.account(t, lukas); got != "LOCKED:0" || f.count(t, coachees, lukas) != held || held == 0 {
		t.Fatalf("the last role ended: %s, %d coachees of %d", got, f.count(t, coachees, lukas), held)
	}
	if open, err := f.svc.OpenHandovers(context.Background(), f.pool); err != nil || len(open) != 1 || kinds(open[0].GetOpen()) != "classes coachees" {
		t.Fatalf("the to-do: %v, %v", open, err)
	}
}

// Somebody with a planned exit whose last role ends earlier: the exit comes forward with its successor. And an exit takes along the days of roles to come.
func TestRoleTerms_andAnExit(t *testing.T) {
	f := setup(t)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if err := f.roles(karin, 1, lukas, &corev1.RoleTerm{Role: corev1.Role_ROLE_TEACHER, Until: jan(12)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.plan(karin, 2, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(at(13, 0))
	f.run(t)
	if x := f.standing(t, session.WithPrincipal(karin, mustPrincipal(t, karin)), lukas); f.account(t, lukas) != "LOCKED:0" || x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_DONE || x.GetLastDay().GetDay() != 12 {
		t.Fatalf("the exit that came forward: %s, %v", f.account(t, lukas), x)
	}
	andrea := f.id(t, seed.Andrea.Email)
	karin, _, _ = f.signIn(t, seed.Karin.Email)
	if err := f.roles(karin, 3, andrea, &corev1.RoleTerm{Role: corev1.Role_ROLE_SECRETARY}, &corev1.RoleTerm{Role: corev1.Role_ROLE_CARE_STAFF, From: jan(25)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.plan(karin, 4, &corev1.PlanStaffExitRequest{UserId: andrea, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(at(26, 0))
	f.run(t)
	if got := f.account(t, andrea); got != "LOCKED:0" || f.count(t, `SELECT count(*) FROM role_terms`) != 0 {
		t.Fatalf("a role that would begin after the exit: %s", got)
	}
}

func mustPrincipal(t *testing.T, ctx context.Context) session.Principal {
	t.Helper()
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		t.Fatal("no principal")
	}
	return p
}
