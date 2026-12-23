package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func term(r corev1.Role, from, until *commonv1.LocalDate) *corev1.RoleTerm {
	return &corev1.RoleTerm{Role: r, From: from, Until: until}
}

// feb and the other days of UJ-11.S61; the fixture stands on Monday, 11 January 2027.
var (
	feb1  = &commonv1.LocalDate{Year: 2027, Month: 2, Day: 1}
	mar31 = &commonv1.LocalDate{Year: 2027, Month: 3, Day: 31}
)

func testDay(m, d int32) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: 2027, Month: m, Day: d}
}

// UJ-11.S61 (Go): the secretary gives a second role from one day until another. Nothing changes before the first day; the job begins and ends it, and each
// time her sessions end, she is told and the trail has a row.
func TestSetRoles_fromAndUntilADay(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	box := testfx.NewMailbox(t, s.clock)
	runner := jobs.NewRunner(s.pool, s.clock, quietLog())
	var ended []string
	s.svc.Attach(box, runner, func(ids []string) { ended = append(ended, ids...) })
	run := func() {
		t.Helper()
		if _, err := runner.RunDue(bg); err != nil {
			t.Fatal(err)
		}
	}
	petra := s.user("Petra", "Lang")
	session := openSession(t, s.pool, s.clock.Now(), petra)
	if _, err := s.setRoles(s.as("UP-12"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Seen: "TEACHER",
		Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_CARE_STAFF, feb1, mar31), term(corev1.Role_ROLE_TEACHER, nil, nil)}}); err != nil {
		t.Fatal(err)
	}
	run()
	const planned = "TEACHER,CARE_STAFF@2027-02-01/2027-03-31"
	p := s.person(petra)
	if len(ended) != 0 || !slices.Equal(p.GetRoles(), []corev1.Role{corev1.Role_ROLE_TEACHER}) || p.GetRolesState() != planned || len(p.GetRoleTerms()) != 2 ||
		p.GetRoleTerms()[1].GetFrom().GetMonth() != 2 || p.GetRoleTerms()[1].GetUntil().GetDay() != 31 {
		t.Fatalf("before the first day: ended %v, %v", ended, p)
	}
	mail := box.To(t, "petra.lang@example.ch")[0]
	for _, want := range []string{"Rollen: Lehrperson → Lehrperson, Betreuung (ab 01.02.2027 bis 31.03.2027)", "Geändert von Andrea Brunner.", "Heute ändert sich für dich nichts."} {
		if !strings.Contains(mail.Text, want) {
			t.Errorf("the mail lacks %q:\n%s", want, mail.Text)
		}
	}
	mask := func() int { return s.count(`SELECT roles FROM users WHERE user_id = $1::uuid`, petra) }
	step := func(at time.Time, want authz.Role, state string) {
		t.Helper()
		s.clock.Set(at)
		run()
		if got := s.person(petra).GetRolesState(); mask() != int(want) || got != state {
			t.Fatalf("%s: roles %d, state %q", at, mask(), got)
		}
	}
	midnight := func(m time.Month, d int) time.Time {
		return time.Date(2027, m, d, 0, 0, 0, 0, s.clock.Now().Location())
	}
	step(midnight(2, 1).Add(-time.Minute), authz.RoleTeacher, planned)
	if len(ended) != 0 {
		t.Fatal("a session ended before the day")
	}
	step(midnight(2, 1), authz.RoleTeacher|authz.RoleCareStaff, "TEACHER,CARE_STAFF@/2027-03-31")
	if !slices.Equal(ended, []string{session}) {
		t.Fatalf("ended %v", ended)
	}
	session = openSession(t, s.pool, s.clock.Now(), petra)
	step(midnight(4, 1).Add(-time.Minute), authz.RoleTeacher|authz.RoleCareStaff, "TEACHER,CARE_STAFF@/2027-03-31")
	step(midnight(4, 1), authz.RoleTeacher, "TEACHER")
	if !slices.Contains(ended, session) || s.count(`SELECT count(*) FROM role_terms`) != 0 {
		t.Fatalf("after the last day: ended %v", ended)
	}
	rows := s.ids(`SELECT before_value || ' > ' || after_value FROM admin_audit_log WHERE action = 'ROLES_CHANGED' ORDER BY at, entry_id`)
	if want := []string{"TEACHER > " + planned, planned + " > TEACHER,CARE_STAFF@/2027-03-31", "TEACHER,CARE_STAFF@/2027-03-31 > TEACHER"}; !slices.Equal(rows, want) {
		t.Fatalf("the trail: %q", rows)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.roles_changed'`, petra); n != 3 || len(box.To(t, "petra.lang@example.ch")) != 3 {
		t.Fatalf("%d notices", n)
	}
	// A second run finds nothing.
	step(midnight(4, 1).Add(time.Hour), authz.RoleTeacher, "TEACHER")
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ROLES_CHANGED'`); n != 3 {
		t.Fatalf("%d rows after a second run", n)
	}
}

// The job after an outage over the whole period: the role never begins, the days go, and the person is told once.
func TestRoleTerms_theWholePeriodWasMissed(t *testing.T) {
	s := newSite(t)
	runner := jobs.NewRunner(s.pool, s.clock, quietLog())
	s.svc.Attach(testfx.NewMailbox(t, s.clock), runner, nil)
	petra := s.user("Petra", "Lang")
	if _, err := s.setRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER},
		Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_FINANCE_ADMIN, feb1, mar31)}}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 4, 5, 9, 0, 0, 0, s.clock.Now().Location()))
	if _, err := runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.person(petra).GetRolesState() != "TEACHER" || s.count(`SELECT count(*) FROM role_terms`) != 0 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.roles_changed'`) != 2 {
		t.Fatalf("after the outage: %s", s.person(petra).GetRolesState())
	}
}

// UJ-11.E60, E61 (Go): what is refused writes nothing.
func TestSetRoles_refusals(t *testing.T) {
	s := newSite(t)
	admin, office := s.as("UP-09"), s.as("UP-12")
	petra, karin, andrea := s.user("Petra", "Lang"), s.user("Karin", "Tobler"), s.user("Andrea", "Brunner")
	teacher, care, boss := corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_CARE_STAFF, corev1.Role_ROLE_SCHOOL_ADMIN
	day := func(m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: 2027, Month: m, Day: d} }
	left := s.user("Ruth", "Ammann")
	s.exec(`UPDATE users SET roles = 0, status = 'LOCKED' WHERE user_id = $1::uuid`, left)
	s.exec(`INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version) VALUES ($1::uuid, '2027-01-08', 'DONE', $2, $2, 1)`, left, s.clock.Now())
	all := func(t ...*corev1.RoleTerm) []*corev1.RoleTerm { return t }
	before := s.count(`SELECT count(*) FROM admin_audit_log`)
	for i, c := range []struct {
		name  string
		ctx   context.Context
		id    string
		terms []*corev1.RoleTerm
		seen  string
		code  codes.Code
		msg   string
	}{
		{"a role of admins", office, petra, all(term(teacher, nil, nil), term(boss, nil, nil)), "", codes.PermissionDenied, "admin_role"},
		{"finance", office, petra, all(term(teacher, nil, nil), term(corev1.Role_ROLE_FINANCE_ADMIN, feb1, nil)), "", codes.PermissionDenied, "admin_role"},
		{"data protection", office, petra, all(term(teacher, nil, nil), term(corev1.Role_ROLE_DPO_AUDITOR, nil, nil)), "", codes.PermissionDenied, "admin_role"},
		{"takes the admin's", office, karin, all(term(teacher, nil, nil)), "", codes.PermissionDenied, "admin_role"},
		{"dates the admin's", office, karin, all(term(teacher, nil, nil), term(boss, nil, mar31)), "", codes.PermissionDenied, "admin_role"},
		{"her own", office, andrea, all(term(teacher, nil, nil)), "", codes.FailedPrecondition, "self"},
		{"hires again", office, left, all(term(teacher, nil, nil)), "", codes.PermissionDenied, "not_admin"},
		{"a teacher asks", s.as("UP-04"), petra, all(term(care, nil, nil)), "", codes.PermissionDenied, ""},
		{"nothing", admin, petra, nil, "", codes.InvalidArgument, "roles"},
		{"twice", admin, petra, all(term(teacher, nil, nil), term(teacher, feb1, nil)), "", codes.InvalidArgument, "roles"},
		{"a guardian", admin, petra, all(term(corev1.Role_ROLE_GUARDIAN, nil, nil)), "", codes.InvalidArgument, "roles"},
		{"begins yesterday", admin, petra, all(term(teacher, nil, nil), term(care, day(1, 10), nil)), "", codes.InvalidArgument, "from"},
		{"no day", admin, petra, all(term(teacher, nil, nil), term(care, day(2, 30), nil)), "", codes.InvalidArgument, "from"},
		{"far ahead", admin, petra, all(term(teacher, nil, nil), term(care, &commonv1.LocalDate{Year: 2040, Month: 1, Day: 1}, nil)), "", codes.InvalidArgument, "from"},
		{"ends yesterday", admin, petra, all(term(teacher, nil, nil), term(care, nil, day(1, 10))), "", codes.InvalidArgument, "until"},
		{"no last day", admin, petra, all(term(teacher, nil, nil), term(care, nil, day(2, 30))), "", codes.InvalidArgument, "until"},
		{"ends before it begins", admin, petra, all(term(teacher, nil, nil), term(care, mar31, feb1)), "", codes.InvalidArgument, "until"},
		{"a gap", admin, petra, all(term(teacher, nil, day(1, 30)), term(care, feb1, nil)), "", codes.InvalidArgument, "roles_gap"},
		{"none today", admin, petra, all(term(care, feb1, nil)), "TEACHER", codes.InvalidArgument, "roles_gap"},
		{"another state", admin, petra, all(term(care, nil, nil)), "TEACHER,SECRETARY", codes.Aborted, "stale"},
	} {
		if c.seen == "" {
			c.seen = s.rolesState(c.id)
		}
		_, err := s.svc.SetRoles(c.ctx, &corev1.SetRolesRequest{IdempotencyKey: key(20 + i), Id: c.id, Terms: c.terms, Seen: c.seen})
		if code(err) != c.code || c.msg != "" && status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != before || s.count(`SELECT count(*) FROM role_terms`) != 0 {
		t.Fatalf("%d rows written", n-before)
	}
	// What the secretary may beside a role of the admins that stays: Karin gets another one.
	if _, err := s.setRoles(office, &corev1.SetRolesRequest{IdempotencyKey: key(60), Id: karin,
		Terms: all(term(boss, nil, nil), term(teacher, nil, nil), term(care, nil, day(1, 11)))}); err != nil {
		t.Fatal(err)
	}
	admin = s.as("UP-09") // her roles changed, so she signed in again
	// A role that follows without a gap, and the school admin hires again from a day on: until then the account stays closed.
	if _, err := s.setRoles(admin, &corev1.SetRolesRequest{IdempotencyKey: key(61), Id: petra,
		Terms: all(term(teacher, nil, day(1, 31)), term(care, feb1, nil))}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setRoles(admin, &corev1.SetRolesRequest{IdempotencyKey: key(62), Id: left, Terms: all(term(teacher, feb1, nil))}); err != nil {
		t.Fatal(err)
	}
	if got := s.id(`SELECT status || roles FROM users WHERE user_id = $1::uuid`, left); got != "LOCKED0" {
		t.Fatalf("hired from a day on: %s", got)
	}
}

// A job of the roles that fails at any statement leaves the person as she was.
func TestRoleTerms_everyFailedStatementStopsIt(t *testing.T) {
	s := newSite(t)
	petra := s.user("Petra", "Lang")
	ctx := context.Background()
	if _, err := s.setRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra,
		Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_TEACHER, nil, &commonv1.LocalDate{Year: 2027, Month: 1, Day: 31}), term(corev1.Role_ROLE_SCHOOL_ADMIN, feb1, nil)}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2027, 2, 1, 0, 0, 0, 0, s.clock.Now().Location())
	everyContactStatementFails(t, "the day", s.pool, func(tx *contactFailing) error { return s.svc.ApplyTerms(ctx, tx, at, petra) })
	everyContactStatementFails(t, "the change", s.pool, func(tx *contactFailing) error {
		_, err := people.SetRoles(ctx, tx, at, people.Actor{UserID: s.user("Karin", "Tobler"), Roles: authz.RoleSchoolAdmin}, petra,
			[]authz.RoleTerm{{Role: authz.RoleSecretary, Until: at.AddDate(0, 1, 0).UTC().Truncate(24 * time.Hour)}, {Role: authz.RoleCareStaff}}, "SCHOOL_ADMIN")
		return err
	})
	// Somebody whose account is gone, or whose days were changed since the job looked: nothing.
	for _, id := range []string{key(77), s.user("Lukas", "Meier")} {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.svc.ApplyTerms(ctx, tx, at, id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		_ = tx.Rollback(ctx)
	}
}
