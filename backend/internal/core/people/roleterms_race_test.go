package people_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// together lets both functions reach the lock of the roles while a third transaction holds it, and lets them go at once.
func (s *site) together(first, second func()) {
	s.t.Helper()
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := people.HoldAdmins(ctx, tx); err != nil {
		s.t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i, f := range []func(){first, second} {
		wg.Go(f)
		testfx.Eventually(s.t, "the call waits for the lock of the roles", func() bool {
			var n int
			if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'advisory'`).Scan(&n); err != nil {
				s.t.Fatal(err)
			}
			return n == i+1
		})
	}
	if err := tx.Commit(ctx); err != nil {
		s.t.Fatal(err)
	}
	wg.Wait()
}

// The job of a day beside a save from a form that was opened before it, in both orders: the role of the admins that begins today is never lost, and each
// change is in the trail once.
func TestRoleTerms_theJobBesideASave(t *testing.T) {
	for _, jobFirst := range []bool{true, false} {
		s := newSite(t)
		s.svc.Attach(testfx.NewMailbox(t, s.clock), jobs.NewRunner(s.pool, s.clock, quietLog()), nil)
		petra := s.user("Petra", "Lang")
		if _, err := s.setRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER},
			Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_FINANCE_ADMIN, feb1, nil)}}); err != nil {
			t.Fatal(err)
		}
		s.clock.Set(time.Date(2027, 2, 1, 0, 0, 0, 0, s.clock.Now().Location()))
		// The secretary's page of today, before the job: it shows the role as one that holds, and she adds another.
		office, seen := s.as("UP-12"), s.rolesState(petra)
		if seen != "TEACHER,FINANCE_ADMIN" {
			t.Fatalf("the form shows %q", seen)
		}
		var saved, ran error
		save := func() {
			_, saved = s.svc.SetRoles(office, &corev1.SetRolesRequest{IdempotencyKey: key(2), Id: petra, Seen: seen,
				Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_FINANCE_ADMIN, corev1.Role_ROLE_CARE_STAFF}})
		}
		job := func() { ran = s.svc.ApplyRoleTerms(context.Background()) }
		if jobFirst {
			s.together(job, save)
		} else {
			s.together(save, job)
		}
		if saved != nil || ran != nil {
			t.Fatalf("job first %t: %v, %v", jobFirst, saved, ran)
		}
		if got := s.rolesState(petra); got != "TEACHER,CARE_STAFF,FINANCE_ADMIN" || s.count(`SELECT count(*) FROM role_terms`) != 0 ||
			s.count(`SELECT roles FROM users WHERE user_id = $1::uuid`, petra) != 4|32|128 {
			t.Fatalf("job first %t: %s", jobFirst, got)
		}
		rows := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ROLES_CHANGED'`)
		if want := map[bool]int{true: 3, false: 2}[jobFirst]; rows != want {
			t.Errorf("job first %t: %d rows in the trail, want %d", jobFirst, rows, want)
		}
	}
}

// Two runs of the job at once: one carries the day out, the other finds nothing.
func TestRoleTerms_twoJobsAtOnce(t *testing.T) {
	s := newSite(t)
	var mu sync.Mutex
	var ended []string
	s.svc.Attach(testfx.NewMailbox(t, s.clock), jobs.NewRunner(s.pool, s.clock, quietLog()), func(ids []string) {
		mu.Lock()
		defer mu.Unlock()
		ended = append(ended, ids...)
	})
	petra := s.user("Petra", "Lang")
	if _, err := s.setRoles(s.as("UP-09"), &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER},
		Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_CARE_STAFF, feb1, mar31)}}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 2, 1, 0, 0, 0, 0, s.clock.Now().Location()))
	open := openSession(t, s.pool, s.clock.Now(), petra)
	var errs [2]error
	s.together(func() { errs[0] = s.svc.ApplyRoleTerms(context.Background()) }, func() { errs[1] = s.svc.ApplyRoleTerms(context.Background()) })
	if errs[0] != nil || errs[1] != nil || !slices.Equal(ended, []string{open}) || s.rolesState(petra) != "TEACHER,CARE_STAFF@/2027-03-31" {
		t.Fatalf("%v, ended %v, %s", errs, ended, s.rolesState(petra))
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.roles_changed'`); n != 2 {
		t.Fatalf("%d notices: the plan and the start", n)
	}
}

// Two people save the form they opened at the same state: one wins, the other is told that the roles changed.
func TestSetRoles_twoSavesAtOnce(t *testing.T) {
	s := newSite(t)
	petra := s.user("Petra", "Lang")
	seen := s.rolesState(petra)
	var errs [2]error
	call := func(i int, persona string, role corev1.Role) func() {
		ctx := s.as(persona)
		return func() {
			_, errs[i] = s.svc.SetRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(i + 1), Id: petra, Seen: seen, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, role}})
		}
	}
	s.together(call(0, "UP-09", corev1.Role_ROLE_SECRETARY), call(1, "UP-12", corev1.Role_ROLE_CARE_STAFF))
	won := slices.Index(errs[:], nil)
	if won < 0 || code(errs[1-won]) != codes.Aborted || status.Convert(errs[1-won]).Message() != "stale" {
		t.Fatalf("%v", errs)
	}
	if got, want := s.rolesState(petra), []string{"TEACHER,SECRETARY", "TEACHER,CARE_STAFF"}[won]; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

// Two school admins, set each other a last day at the same moment: the school keeps one on every day.
func TestSetRoles_twoAdminsDateEachOtherAtOnce(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	karin, petra := s.user("Karin", "Tobler"), s.user("Petra", "Lang")
	s.exec(`UPDATE users SET roles = 4 | 256 WHERE user_id = ANY($1::uuid[])`, []string{karin, petra})
	until := func(id string) *corev1.SetRolesRequest {
		return &corev1.SetRolesRequest{Id: id, Seen: "TEACHER,SCHOOL_ADMIN", Terms: []*corev1.RoleTerm{term(corev1.Role_ROLE_TEACHER, nil, nil), term(corev1.Role_ROLE_SCHOOL_ADMIN, nil, mar31)}}
	}
	var errs [2]error
	call := func(i int, actor, target string) func() {
		ctx := session.WithPrincipal(bg, session.Principal{UserID: actor, SessionID: openSession(t, s.pool, s.clock.Now(), actor), Roles: authz.RoleTeacher | authz.RoleSchoolAdmin})
		req := until(target)
		req.IdempotencyKey = key(i + 1)
		return func() { _, errs[i] = s.svc.SetRoles(ctx, req) }
	}
	s.together(call(0, karin, petra), call(1, petra, karin))
	won := slices.Index(errs[:], nil)
	if won < 0 || status.Convert(errs[1-won]).Message() != "last_admin" {
		t.Fatalf("%v", errs)
	}
	var spans []people.AdminSpan
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) (err error) { spans, err = people.AdminSpans(bg, tx); return err }); err != nil || !people.Covered(spans, today) {
		t.Fatalf("%v, %v", spans, err)
	}
}
