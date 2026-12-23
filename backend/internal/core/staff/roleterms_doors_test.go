package staff_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// keepSessions lets the sessions live over the days a test skips, with a fresh second factor.
func (f *fixture) keepSessions(t *testing.T) {
	t.Helper()
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $1, session_expires_at = $1::timestamptz + interval '1 day', refresh_expires_at = $1::timestamptz + interval '1 day'`, f.clock.Now())
}

// The last role of a person ends (REQ-CUST-GOV-066): her access ends in that transaction, whatever becomes of the handover. While the end itself fails, the
// doors stay closed and the school admins are told once; the next run ends it. An exit lifted before changes nothing, and none can be lifted after.
func TestLastRole_theAccessEndsWithIt(t *testing.T) {
	for _, c := range []struct {
		name, when string
		// ends is whether the access ends although the statement fails.
		ends bool
	}{
		{"the handover fails", "NEW.state = 'DONE'", true},
		{"the end of the access fails", "NEW.state = 'ENDED'", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t)
			ctx := context.Background()
			f.clock.Set(at(12, 8))
			karin, karinID, _ := f.signIn(t, seed.Karin.Email)
			_, lukasID, _ := f.signIn(t, seed.Lukas.Email)
			lukas := lukasID.UserID
			// An exit was planned and lifted: it takes no part.
			if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: f.id(t, petraEmail)}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(2), UserId: lukas, Version: f.standing(t, karin, lukas).GetVersion()}); err != nil {
				t.Fatal(err)
			}
			if err := f.roles(karin, 3, lukas, &corev1.RoleTerm{Role: corev1.Role_ROLE_TEACHER, Until: jan(12)}); err != nil {
				t.Fatal(err)
			}
			again := f.refuse(t, "staff_exits", "UPDATE", c.when)
			f.clock.Set(at(13, 0))
			f.keepSessions(t)
			f.run(t)
			roles := func() authz.Role {
				id, err := f.auth.SessionIdentity(ctx, lukasID.SessionID)
				if err != nil {
					return 0
				}
				return id.Roles
			}
			if r := roles(); r != 0 {
				t.Fatalf("his session has the roles %v", r)
			}
			const told = `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.role_days' AND created_at >= $2`
			if c.ends {
				if got := f.account(t, lukas); got != "LOCKED:0" || f.count(t, told, karinID.UserID, at(13, 0)) != 0 {
					t.Fatalf("his account: %s", got)
				}
			} else {
				if got := f.account(t, lukas); got != "ACTIVE:4" || f.count(t, `SELECT count(*) FROM role_terms`) != 1 || f.count(t, told, karinID.UserID, at(13, 0)) != 1 {
					t.Fatalf("the end that failed: %s", got)
				}
				if n := f.newest(t, karinID.UserID, authz.RoleSchoolAdmin); n.Topic != "Rollen von Lukas Meier" || !strings.HasPrefix(n.What, "Eine Rolle konnte am 13.01.2027 nicht beginnen oder enden.") || n.Link != "/people/"+lukas {
					t.Fatalf("the notice of the school admin: %+v", n)
				}
				// The job fails again: nobody is told twice.
				f.clock.Set(at(13, 1))
				f.run(t)
				if n := f.count(t, told, karinID.UserID, at(13, 0)); n != 1 {
					t.Fatalf("told %d times", n)
				}
			}
			again()
			f.clock.Set(at(13, 3))
			if err := f.people.ApplyRoleTerms(ctx); err != nil { // the nightly maintenance
				t.Fatal(err)
			}
			if got := f.account(t, lukas); got != "LOCKED:0" || roles() != 0 || f.count(t, `SELECT count(*) FROM role_terms`) != 0 {
				t.Fatalf("in the end: %s", got)
			}
			// There is no exit to lift: his access is over.
			f.keepSessions(t)
			if _, err := f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(4), UserId: lukas, Version: f.standing(t, karin, lukas).GetVersion()}); status.Convert(err).Message() != "no_exit" {
				t.Fatalf("lifting it: %v", err)
			}
			// He is told that day in his list, by an email and in the trail (REQ-CUST-GOV-066).
			f.run(t)
			if n := f.count(t, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.roles_changed' AND created_at >= $2`, lukas, at(13, 0)); n != 1 {
				t.Errorf("%d notices of the last day", n)
			}
			mail := f.box.To(t, seed.Lukas.Email)[0]
			if !strings.Contains(mail.Text, "Rollen: Lehrperson (bis 12.01.2027) → keine") || !strings.Contains(mail.Text, "ist zu Ende, und damit dein Zugang") {
				t.Errorf("the mail:\n%s", mail.Text)
			}
			if got := f.text(t, `SELECT before_value || ' > ' || coalesce(after_value, '') FROM admin_audit_log WHERE action = 'ROLES_CHANGED' AND at >= $1 AND subject_id = $2::uuid`, at(13, 0), lukas); got != "TEACHER@/2027-01-12 > " {
				t.Errorf("the trail: %q", got)
			}
		})
	}
}

// The school keeps a school admin on every day, by the days of the roles and of the exits alike, whichever comes first (people.AdminSpans).
func TestLastAdmin_onADateInBothDirections(t *testing.T) {
	admin, teacher := corev1.Role_ROLE_SCHOOL_ADMIN, corev1.Role_ROLE_TEACHER
	friday := func(id string) *corev1.PlanStaffExitRequest {
		return &corev1.PlanStaffExitRequest{UserId: id, OverrideReason: "geht so", LastDay: jan(15)}
	}
	world := func(t *testing.T) (f *fixture, karin, petra context.Context, karinID, petraID, miriam string) {
		f = setup(t)
		karin, k, _ := f.signIn(t, seed.Karin.Email)
		petraMail := f.secondAdmin(t)
		petra, p, _ := f.signIn(t, petraMail)
		return f, karin, petra, k.UserID, p.UserID, f.id(t, "miriam.hofer@example.ch")
	}
	refused := func(t *testing.T, what string, err error) {
		t.Helper()
		if status.Convert(err).Message() != "last_admin" {
			t.Fatalf("%s: %v", what, err)
		}
	}
	t.Run("a role ends, then an exit", func(t *testing.T) {
		f, karin, petra, karinID, petraID, miriam := world(t)
		if err := f.roles(karin, 1, petraID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(15)}); err != nil {
			t.Fatal(err)
		}
		req := friday(karinID)
		req.SuccessorUserId = miriam
		_, _, err := f.plan(petra, 2, req)
		refused(t, "Karin leaves on Petra's last day", err)
		req.LastDay = jan(14)
		_, _, err = f.plan(petra, 3, req)
		refused(t, "a day before her: nobody is left after Petra's day", err)
	})
	t.Run("an exit, then a role ends", func(t *testing.T) {
		f, karin, petra, karinID, petraID, miriam := world(t)
		req := friday(petraID)
		req.SuccessorUserId = miriam
		if _, _, err := f.plan(karin, 1, req); err != nil {
			t.Fatal(err)
		}
		refused(t, "Karin's role ends later", f.roles(petra, 2, karinID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(20)}))
		refused(t, "Karin's role goes now", f.roles(petra, 3, karinID, &corev1.RoleTerm{Role: teacher}))
		refused(t, "both leave", func() error {
			r := friday(karinID)
			r.SuccessorUserId = miriam
			_, _, err := f.plan(petra, 4, r)
			return err
		}())
	})
	t.Run("a new head follows the old one", func(t *testing.T) {
		f, karin, _, karinID, petraID, _ := world(t)
		// Petra is one from 16 January on; Karin until the 15th, not until the 14th.
		if err := f.roles(karin, 1, petraID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, From: jan(16)}); err != nil {
			t.Fatal(err)
		}
		andrea := f.id(t, seed.Andrea.Email)
		f.exec(t, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, andrea, int32(authz.RoleSchoolAdmin))
		actor, _, _ := f.signIn(t, seed.Andrea.Email)
		if err := f.roles(karin, 2, andrea, &corev1.RoleTerm{Role: corev1.Role_ROLE_SECRETARY}, &corev1.RoleTerm{Role: admin, Until: jan(12)}); err != nil {
			t.Fatal(err)
		}
		refused(t, "a day without one", f.roles(actor, 3, karinID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(14)}))
		if err := f.roles(actor, 4, karinID, &corev1.RoleTerm{Role: teacher}, &corev1.RoleTerm{Role: admin, Until: jan(15)}); err != nil {
			t.Fatal(err)
		}
		// Now nobody takes the day of the new head away.
		refused(t, "the new head", f.roles(actor, 5, petraID, &corev1.RoleTerm{Role: teacher}))
		for _, day := range []int{13, 16} {
			f.clock.Set(at(day, 0))
			f.run(t)
		}
		if k, p := f.account(t, karinID), f.account(t, petraID); k != "ACTIVE:4" || p != "ACTIVE:260" {
			t.Fatalf("after the change: %s, %s", k, p)
		}
	})
}

// A ticket issued in the last second of a role is redeemed without it a moment later, before the job has run (tickets.go).
func TestTicket_overMidnight(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	petra := f.id(t, petraEmail)
	if err := f.roles(karin, 1, petra, &corev1.RoleTerm{Role: corev1.Role_ROLE_TEACHER}, &corev1.RoleTerm{Role: corev1.Role_ROLE_FINANCE_ADMIN, Until: jan(12)}); err != nil {
		t.Fatal(err)
	}
	_, id, _ := f.signIn(t, petraEmail)
	f.clock.Set(at(13, 0).Add(-time.Second))
	f.keepSessions(t)
	now, err := f.auth.SessionIdentity(ctx, id.SessionID)
	if err != nil || now.Roles != authz.RoleTeacher|authz.RoleFinanceAdmin {
		t.Fatalf("on the last day: %v, %v", now.Roles, err)
	}
	issue := func() string {
		t.Helper()
		ticket, err := f.auth.Tickets().Issue(ctx, wsgrpc.TicketClaims{Subject: now.UserID, SessionID: now.SessionID, Roles: now.Roles.Names()}, auth.TicketTTL)
		if err != nil {
			t.Fatal(err)
		}
		return ticket
	}
	before, after := issue(), issue()
	if got, err := f.auth.Tickets().Redeem(ctx, before); err != nil || strings.Join(got.Roles, ",") != "TEACHER,FINANCE_ADMIN" {
		t.Fatalf("redeemed on the last day: %v, %v", got, err)
	}
	f.clock.Set(at(13, 0))
	if got, err := f.auth.Tickets().Redeem(ctx, after); err != nil || strings.Join(got.Roles, ",") != "TEACHER" {
		t.Fatalf("redeemed after it: %v, %v", got, err)
	}
}

// Whoever was a school admin until yesterday decides nothing today and hears nothing more, before the job has run (lockAccounts, otherAdmins, TellAdmins).
func TestExpiredAdmin_decidesNothing(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	petraMail := f.secondAdmin(t)
	petra, petraID, _ := f.signIn(t, petraMail)
	if err := f.roles(karin, 1, petraID.UserID, &corev1.RoleTerm{Role: corev1.Role_ROLE_TEACHER}, &corev1.RoleTerm{Role: corev1.Role_ROLE_SCHOOL_ADMIN, Until: jan(12)}); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(at(13, 0).Add(30 * time.Second))
	f.keepSessions(t)
	lukas := f.id(t, seed.Lukas.Email)
	r, err := f.open(andrea, 2, lukas, "Telefon verloren")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.approve(petra, 3, r.GetId()); status.Convert(err).Message() != "not_admin" {
		t.Fatalf("she approves a recovery: %v", err)
	}
	if _, _, err := f.plan(petra, 4, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: f.id(t, "miriam.hofer@example.ch"), LastDay: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 29}}); status.Convert(err).Message() != "not_admin" {
		t.Fatalf("she plans an exit: %v", err)
	}
	const asked = `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND created_at >= $2 AND kind <> 'core.roles_changed'`
	if k, p := f.count(t, asked, karinID.UserID, at(13, 0)), f.count(t, asked, petraID.UserID, at(13, 0)); k == 0 || p != 0 {
		t.Fatalf("notices of the opened recovery: Karin %d, Petra %d", k, p)
	}
	// The secretary gives Lukas a last day: Karin hears of it, Petra does not.
	if err := f.roles(andrea, 6, lukas, &corev1.RoleTerm{Role: corev1.Role_ROLE_TEACHER, Until: jan(29)}); err != nil {
		t.Fatal(err)
	}
	const days = `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND created_at >= $2 AND kind = 'core.role_days'`
	if k, p := f.count(t, days, karinID.UserID, at(13, 0)), f.count(t, days, petraID.UserID, at(13, 0)); k != 1 || p != 0 {
		t.Fatalf("notices of his last day: Karin %d, Petra %d", k, p)
	}
	if err := f.approve(karin, 5, r.GetId()); err != nil {
		t.Fatalf("Karin approves it: %v", err)
	}
}
