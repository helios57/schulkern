package people_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// On a day whose job has not run yet the page and every save see what holds: a role of the admins that begins today is neither lost by a save nor given
// away by the secretary, and one that ended yesterday is not shown as held.
func TestSetRoles_onADayTheJobHasNotRun(t *testing.T) {
	s := newSite(t)
	s.svc.Attach(testfx.NewMailbox(t, s.clock), jobs.NewRunner(s.pool, s.clock, quietLog()), nil)
	petra := s.user("Petra", "Lang")
	teacher, care, kitchen, finance := corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_CARE_STAFF, corev1.Role_ROLE_KITCHEN_STAFF, corev1.Role_ROLE_FINANCE_ADMIN
	jan31 := testDay(1, 31)
	if _, err := s.setRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{teacher},
		Terms: []*corev1.RoleTerm{term(finance, feb1, mar31), term(kitchen, nil, jan31)}}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 2, 1, 6, 0, 0, 0, s.clock.Now().Location()))
	office := s.as("UP-12")
	p := s.person(petra)
	if p.GetRolesState() != "TEACHER,FINANCE_ADMIN@/2027-03-31" || len(p.GetRoles()) != 2 || p.GetRoles()[1] != finance || len(p.GetRoleTerms()) != 2 {
		t.Fatalf("the page: %s, %v", p.GetRolesState(), p.GetRoles())
	}
	save := func(n int, seen string, terms ...*corev1.RoleTerm) error {
		_, err := s.svc.SetRoles(office, &corev1.SetRolesRequest{IdempotencyKey: key(n), Id: petra, Seen: seen, Terms: terms})
		return err
	}
	const state = "TEACHER,FINANCE_ADMIN@/2027-03-31"
	if err := save(2, state, term(teacher, nil, nil), term(care, nil, nil)); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "admin_role" {
		t.Fatalf("the secretary drops it: %v", err)
	}
	if err := save(3, "TEACHER", term(teacher, nil, nil), term(care, nil, nil)); code(err) != codes.Aborted {
		t.Fatalf("a form that did not show it: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM role_terms WHERE user_id = $1::uuid`, petra); n != 2 {
		t.Fatalf("%d days after the refusals", n)
	}
	if err := save(4, state, term(teacher, nil, nil), term(care, nil, nil), term(finance, nil, mar31)); err != nil {
		t.Fatal(err)
	}
	want := int(authz.RoleTeacher | authz.RoleCareStaff | authz.RoleFinanceAdmin)
	if got := s.count(`SELECT roles FROM users WHERE user_id = $1::uuid`, petra); got != want || s.rolesState(petra) != "TEACHER,CARE_STAFF,FINANCE_ADMIN@/2027-03-31" {
		t.Fatalf("saved: %d, %s", got, s.rolesState(petra))
	}
}

// A page from before the days (it says no state) never takes a role away (REQ-CUST-GOV-066).
func TestSetRoles_withoutAStateIsStale(t *testing.T) {
	s := newSite(t)
	petra := s.user("Petra", "Lang")
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, petra, int32(authz.RoleKitchenStaff))
	_, err := s.svc.SetRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}})
	if code(err) != codes.Aborted || status.Convert(err).Message() != "stale" || s.rolesState(petra) != "TEACHER,KITCHEN_STAFF" {
		t.Fatalf("%v, %s", err, s.rolesState(petra))
	}
}

// When the secretary dates the last role, moves the day or takes it back, the school admins hear of it, and she does not (PROFILES §3).
func TestSetRoles_theLastRoleGetsADay(t *testing.T) {
	s := newSite(t)
	petra, karin := s.user("Petra", "Lang"), s.user("Karin", "Tobler")
	office := s.as("UP-12")
	newest := func() string {
		t.Helper()
		list, _, err := notify.NewReader(notify.NewRegistry()).List(context.Background(), s.pool, authz.Subject{UserID: karin, Roles: authz.RoleSchoolAdmin}, today, "de-CH", 1)
		if err != nil || len(list) != 1 {
			t.Fatalf("%v, %v", list, err)
		}
		if e := list[0]; e.Topic != "Rollen von Petra Lang" || e.Link != "/people/"+petra || e.By != "Andrea Brunner (Sekretariat)" {
			t.Fatalf("the notice: %+v", e)
		}
		return list[0].What
	}
	teacher, care := corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_CARE_STAFF
	for i, c := range []struct {
		terms []*corev1.RoleTerm
		want  string // "" for no further notice
	}{
		{[]*corev1.RoleTerm{term(teacher, nil, nil), term(care, nil, mar31)}, ""},
		{[]*corev1.RoleTerm{term(teacher, nil, testDay(2, 28)), term(care, nil, mar31)}, "Die letzte Rolle endet am 31.03.2027, danach endet der Zugang. Wer etwas übernimmt, legst du mit dem Austritt auf der Personenseite fest."},
		{[]*corev1.RoleTerm{term(teacher, nil, testDay(2, 28))}, "Die letzte Rolle endet am 28.02.2027 statt am 31.03.2027, danach endet der Zugang."},
		{[]*corev1.RoleTerm{term(teacher, nil, nil)}, "Der Zugang endet nicht mehr am 28.02.2027."},
	} {
		before := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.role_days'`)
		if _, err := s.setRoles(office, &corev1.SetRolesRequest{IdempotencyKey: key(i + 1), Id: petra, Terms: c.terms}); err != nil {
			t.Fatal(err)
		}
		more := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.role_days'`) - before
		if c.want == "" {
			if more != 0 {
				t.Fatalf("%d: %d notices", i, more)
			}
			continue
		}
		if got := newest(); more != 1 || got != c.want {
			t.Errorf("%d: %d notices, %q", i, more, got)
		}
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.role_days' AND user_id <> $1::uuid`, karin); n != 0 {
		t.Errorf("%d notices to others", n)
	}
}
