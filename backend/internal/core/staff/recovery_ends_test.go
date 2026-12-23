package staff_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// A recovery stands on its opener: when she is locked or leaves the office, or the person is locked, it is closed in the
// same change, the opener and the person are told, and nobody can approve it any more.
func TestRecovery_closedWithTheAccountsItStandsOn(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(f *fixture, tx pgx.Tx, admin people.Actor, andrea, lukas string) error{
		"the opener is locked": func(f *fixture, tx pgx.Tx, admin people.Actor, andrea, _ string) error {
			_, _, err := people.Lock(ctx, tx, f.clock.Now(), admin, andrea)
			return err
		},
		"the opener leaves the office": func(f *fixture, tx pgx.Tx, admin people.Actor, andrea, _ string) error {
			_, err := people.SetRoles(ctx, tx, f.clock.Now(), admin, andrea, authz.Held(authz.RoleTeacher), "SECRETARY")
			return err
		},
		"the person is locked": func(f *fixture, tx pgx.Tx, admin people.Actor, _, lukas string) error {
			_, _, err := people.Lock(ctx, tx, f.clock.Now(), admin, lukas)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
			karin, karinID, _ := f.signIn(t, seed.Karin.Email)
			lukas := f.id(t, seed.Lukas.Email)
			r, err := f.open(andrea, 1, lukas, lost)
			if err != nil {
				t.Fatal(err)
			}
			f.run(t)
			if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
				return change(f, tx, people.Actor{UserID: karinID.UserID, Roles: karinID.Roles}, andreaID.UserID, lukas)
			}); err != nil {
				t.Fatal(err)
			}
			want(t, "approved afterwards", f.approve(karin, 2, r.GetId()), codes.FailedPrecondition, "not_open")
			got, err := f.svc.GetStaffStanding(karin, &corev1.GetStaffStandingRequest{UserId: lukas})
			if err != nil || got.GetRecovery().GetState() != corev1.StaffRecoveryState_STAFF_RECOVERY_STATE_CLOSED || got.GetRecovery().GetDecidedByName() != "" {
				t.Fatalf("the standing: %v, %v", got, err)
			}
			if n := f.newest(t, andreaID.UserID, andreaID.Roles); n.What != "Für Lukas Meier: beendet, weil sich ein Konto oder eine Rolle geändert hat" {
				t.Errorf("the opener's notice: %s", n.What)
			}
			f.run(t)
			subjects := []string{}
			for _, m := range f.box.To(t, seed.Lukas.Email) {
				subjects = append(subjects, m.Subject)
				if name == "the person is locked" && strings.Contains(m.Text, "nichts geändert") {
					t.Errorf("a locked person is told that nothing changed:\n%s", m.Text)
				}
			}
			if !slices.Contains(subjects, "Wiederherstellung deines Kontos bei "+seed.SchoolName+" beendet") {
				t.Errorf("Lukas' mails: %v", subjects)
			}
			if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE action = 'RECOVERY_ENDED' AND subject_id = $1::uuid AND after_value = 'CLOSED' AND actor_user_id IS NULL`, lukas); n != 1 {
				t.Errorf("%d rows of the end in the trail", n)
			}
		})
	}
}

// A role that keeps the opener in the office, or another person's lock, leaves the recovery as it is.
func TestRecovery_staysWithAnotherOfficeRole(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	r, err := f.open(andrea, 1, f.id(t, seed.Lukas.Email), lost)
	if err != nil {
		t.Fatal(err)
	}
	admin := people.Actor{UserID: karinID.UserID, Roles: karinID.Roles}
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := people.SetRoles(ctx, tx, f.clock.Now(), admin, andreaID.UserID, authz.Held(authz.RoleTeacher|authz.RoleSchoolAdmin), "SECRETARY"); err != nil {
			return err
		}
		_, _, err := people.Lock(ctx, tx, f.clock.Now(), admin, f.id(t, seed.Thomas.Email))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(karin, 2, r.GetId()); err != nil {
		t.Fatalf("approved: %v", err)
	}
}

// The opener is locked at the moment the recovery is approved: either the approval was first, or the recovery is closed and
// nothing was revoked. An opener who lost the office without the recovery being closed is refused at the approval too.
func TestRecovery_theOpenerIsLockedMeanwhile(t *testing.T) {
	ctx := context.Background()
	for range 4 {
		f := setup(t)
		petra := f.secondAdmin(t)
		andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
		karin, _, _ := f.signIn(t, seed.Karin.Email)
		_, petraID, _ := f.signIn(t, petra)
		lukas := f.id(t, seed.Lukas.Email)
		r, err := f.open(andrea, 1, lukas, lost)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var approved, locked error
		wg.Go(func() { approved = f.approve(karin, 2, r.GetId()) })
		wg.Go(func() {
			locked = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
				_, _, err := people.Lock(ctx, tx, f.clock.Now(), people.Actor{UserID: petraID.UserID, Roles: petraID.Roles}, andreaID.UserID)
				return err
			})
		})
		wg.Wait()
		if locked != nil {
			t.Fatal(locked)
		}
		state := f.text(t, `SELECT state FROM recovery_requests`)
		revoked := f.count(t, `SELECT count(*) FROM users WHERE user_id = $1::uuid AND recovering_since IS NOT NULL`, lukas)
		switch {
		case approved == nil && state == "APPROVED" && revoked == 1:
		case approved != nil && state == "CLOSED" && revoked == 0:
			want(t, "after the lock", approved, codes.FailedPrecondition, "not_open")
		default:
			t.Fatalf("approved %v, state %s, revoked %d", approved, state, revoked)
		}
	}
	f := setup(t)
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	r, err := f.open(andrea, 1, f.id(t, seed.Lukas.Email), lost)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, andreaID.UserID, int32(authz.RoleTeacher))
	want(t, "an opener outside the office", f.approve(karin, 2, r.GetId()), codes.FailedPrecondition, "not_open")
}

// Two school admins, one of them under recovery: she cannot act, so nobody could approve the other one's, and she is no
// reason to let the other one go.
func TestRecovery_anAdminUnderRecoveryApprovesNothing(t *testing.T) {
	f := setup(t)
	petraMail := f.secondAdmin(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	petra, petraID, _ := f.signIn(t, petraMail)
	karin, lukas := f.id(t, seed.Karin.Email), f.id(t, seed.Lukas.Email)
	r, err := f.open(andrea, 1, karin, lost)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.approve(petra, 2, r.GetId()); err != nil {
		t.Fatal(err)
	}
	_, err = f.open(andrea, 3, petraID.UserID, lost)
	want(t, "the only one who can act", err, codes.FailedPrecondition, "sole_admin")
	_, err = f.open(petra, 4, lukas, lost)
	want(t, "her own opening", err, codes.FailedPrecondition, "no_approver")
	if err := f.svcExit(petra, lukas, petraID.UserID); err != nil {
		t.Errorf("another person's exit: %v", err)
	}
}

// UJ-11.E48 (Go): nobody decides within 24 hours: it ends, both are told once, and it cannot be approved, not even in the
// moment before the job runs.
func TestRecovery_endsAfterADay(t *testing.T) {
	f := setup(t)
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas := f.id(t, seed.Lukas.Email)
	r, err := f.open(andrea, 1, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(staff.RecoveryTTL - time.Second)
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM recovery_requests WHERE state = 'OPEN'`); n != 1 {
		t.Fatal("it ended early")
	}
	f.clock.Advance(time.Second)
	want(t, "before the job", f.approve(karin, 2, r.GetId()), codes.FailedPrecondition, "not_open")
	f.run(t)
	got, err := f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas})
	if err != nil || got.GetRecovery().GetState() != corev1.StaffRecoveryState_STAFF_RECOVERY_STATE_EXPIRED {
		t.Fatalf("the standing: %v, %v", got, err)
	}
	if n := f.newest(t, andreaID.UserID, andreaID.Roles); n.What != "Für Lukas Meier: nach 24 Stunden ohne Entscheid beendet" {
		t.Errorf("Andrea's notice: %s", n.What)
	}
	if m := f.box.To(t, seed.Lukas.Email)[0]; m.Subject != "Wiederherstellung deines Kontos bei "+seed.SchoolName+" beendet" {
		t.Errorf("Lukas' newest mail: %s", m.Subject)
	}
	// One decided in time is not ended by its job; a job that names nothing ends quietly.
	again, err := f.open(andrea, 3, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.decline(karin, 4, again.GetId(), "nein"); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Enqueue(context.Background(), f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: staff.JobRecoveryExpiry, Payload: []byte{0x0a, 0x01, 'x'}}); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Enqueue(context.Background(), f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: staff.JobRecoveryExpiry, Payload: []byte{0xff}}); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(staff.RecoveryTTL)
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM recovery_requests WHERE state = 'EXPIRED'`); n != 1 {
		t.Errorf("%d expired", n)
	}
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status <> 'DONE'`, staff.JobRecoveryExpiry); n != 0 {
		t.Errorf("%d expiry jobs left", n)
	}
}

// UJ-11.E2 (Go): the opener takes hers back; nobody else can, and one that is decided stays.
func TestRecovery_withdrawn(t *testing.T) {
	f := setup(t)
	f.secondAdmin(t)
	andrea, _, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas := f.id(t, seed.Lukas.Email)
	r, err := f.open(karin, 1, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "by somebody else", f.withdraw(andrea, 2, r.GetId()), codes.FailedPrecondition, "not_opener")
	want(t, "an unknown one", f.withdraw(karin, 2, key(99)), codes.NotFound, "not found")
	want(t, "no ID", f.withdraw(karin, 2, "x"), codes.NotFound, "not found")
	if err := f.withdraw(karin, 3, r.GetId()); err != nil {
		t.Fatal(err)
	}
	want(t, "twice", f.withdraw(karin, 4, r.GetId()), codes.FailedPrecondition, "not_open")
	if got, err := f.svc.GetStaffStanding(andrea, &corev1.GetStaffStandingRequest{UserId: lukas}); err != nil || got.GetRecovery() != nil {
		t.Errorf("the page still shows it: %v, %v", got, err)
	}
	if todo, err := staff.OpenRecoveries(context.Background(), f.pool, f.id(t, "petra.lang@example.ch")); err != nil || len(todo) != 0 {
		t.Errorf("the other admin's to-do: %v, %v", todo, err)
	}
	f.run(t)
	if m := f.box.To(t, seed.Lukas.Email)[0]; m.Subject != "Wiederherstellung deines Kontos bei "+seed.SchoolName+" beendet" || !strings.Contains(m.Text, "An deinem Zugang hat sich nichts geändert.") {
		t.Errorf("Lukas' newest mail: %s\n%s", m.Subject, m.Text)
	}
	if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE action = 'RECOVERY_WITHDRAWN' AND actor_user_id = $1::uuid`, karinID.UserID); n != 1 {
		t.Errorf("%d rows in the trail", n)
	}
	// The secretary opens it, and now Karin decides.
	again, err := f.open(andrea, 5, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.approve(karin, 6, again.GetId()); err != nil {
		t.Fatal(err)
	}
}

// What stops an opening before anybody is told: a second factor older than 10 minutes, the only school admin who would
// have to approve her own, a role that is gone, and a demo visitor who names a tester's account.
func TestRecovery_openingIsGuarded(t *testing.T) {
	f := setup(t)
	andrea, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas := f.id(t, seed.Lukas.Email)
	_, err := f.open(karin, 1, lukas, lost)
	want(t, "nobody else could approve it", err, codes.FailedPrecondition, "no_approver")

	f.exec(t, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, andreaID.UserID, f.clock.Now())
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, andreaID.SessionID, f.clock.Now().Add(-11*time.Minute))
	_, err = f.open(andrea, 1, lukas, lost)
	want(t, "a stale factor", err, codes.FailedPrecondition, auth.StepUpRequired)
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, andreaID.SessionID, f.clock.Now())

	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, andreaID.UserID, int32(authz.RoleTeacher))
	_, err = f.open(andrea, 1, lukas, lost)
	want(t, "no longer of the office", err, codes.PermissionDenied, "not_office")
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, andreaID.UserID, int32(authz.RoleSecretary))

	// A tester signs in with a real address; the visitors of the demo share the personas.
	f.exec(t, `UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = ANY($1::uuid[])`, []string{andreaID.SessionID, karinID.SessionID})
	f.exec(t, `UPDATE users SET email = 'lehrperson@tester.example.org' WHERE user_id = $1::uuid`, lukas)
	_, err = f.open(andrea, 1, lukas, lost)
	want(t, "a tester's account from the demo", err, codes.FailedPrecondition, "demo")
	if n := f.count(t, `SELECT count(*) FROM recovery_requests`) + f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1`, people.JobRecoveryNotice); n != 0 {
		t.Fatalf("%d traces of refused openings", n)
	}
	f.exec(t, `UPDATE auth_sessions SET method = 'MAGIC_LINK' WHERE session_id = $1::uuid`, andreaID.SessionID)
	r, err := f.open(andrea, 2, lukas, lost)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "approved from the demo", f.approve(karin, 3, r.GetId()), codes.FailedPrecondition, "demo")
	f.exec(t, `UPDATE users SET email = 'lukas.meier@example.ch' WHERE user_id = $1::uuid`, lukas)
	if err := f.approve(karin, 4, r.GetId()); err != nil {
		t.Fatalf("a persona's account: %v", err)
	}
}
