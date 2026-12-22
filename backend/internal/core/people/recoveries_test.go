package people_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The open recovery of a staff member (slice 5C.2) stands on two accounts: a lock or a role that takes one of them away
// closes it in the same transaction, once, and the opener and the person are told; every failed statement stops the change.
func TestRecoveries_closeWithTheAccount(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	now := clk.Now()
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	s.svc.Attach(box, runner, nil)
	id := func(email string) (id string) {
		t.Helper()
		if err := s.pool.QueryRow(bg, `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	karin, andrea, lukas, petra := id("karin.tobler@example.ch"), id("andrea.brunner@example.ch"), id("lukas.meier@example.ch"), id("petra.lang@example.ch")
	admin := people.Actor{UserID: karin, Roles: authz.RoleSchoolAdmin}
	open := func(user, by string) {
		t.Helper()
		if _, err := s.pool.Exec(bg, `INSERT INTO recovery_requests (user_id, opened_by, opened_at, reason) VALUES ($1::uuid, $2::uuid, $3, 'Telefon weg')`, user, by, now); err != nil {
			t.Fatal(err)
		}
	}
	states := func() (out []string) {
		t.Helper()
		rows, err := s.pool.Query(bg, `SELECT state FROM recovery_requests ORDER BY recovery_id`)
		if err != nil {
			t.Fatal(err)
		}
		if out, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		return out
	}
	open(lukas, andrea)
	open(petra, andrea)
	everyContactStatementFails(t, "a lock", s.pool, func(tx *contactFailing) error {
		_, _, err := people.Lock(bg, tx, now, admin, lukas)
		return err
	})
	everyContactStatementFails(t, "a role", s.pool, func(tx *contactFailing) error {
		_, err := people.SetRoles(bg, tx, now, admin, andrea, authz.RoleTeacher)
		return err
	})
	if got := states(); !slices.Equal(got, []string{"OPEN", "OPEN"}) {
		t.Fatalf("after failed changes: %v", got)
	}
	// Lukas is locked: his closes, Petra's stays.
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		_, _, err := people.Lock(bg, tx, now, admin, lukas)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := states(); !slices.Equal(got, []string{"CLOSED", "OPEN"}) {
		t.Fatalf("after the lock: %v", got)
	}
	// Andrea leaves the office: Petra's closes too.
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		_, err := people.SetRoles(bg, tx, now, admin, andrea, authz.RoleTeacher)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := states(); !slices.Equal(got, []string{"CLOSED", "CLOSED"}) {
		t.Fatalf("after the role: %v", got)
	}
	// An opening is told in the same way; a job that names nobody ends quietly.
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		return people.TellRecovered(bg, tx, now, notify.NewBatch("", now), petra, false)
	}); err != nil {
		t.Fatal(err)
	}
	for _, payload := range [][]byte{{0xff}, append([]byte{0x0a, 36}, "0194a000-0000-7000-8000-000000000099"...)} {
		if err := jobs.Enqueue(bg, s.pool, now, jobs.New{Feature: jobs.FeatureCore, Kind: people.JobRecoveryNotice, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	subjects := func(email string) (out []string) {
		for _, m := range box.To(t, email) {
			if strings.Contains(m.Subject, "Wiederherstellung") {
				out = append(out, m.Subject)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := subjects("lukas.meier@example.ch"); len(got) != 1 || !strings.HasSuffix(got[0], "beendet") {
		t.Errorf("Lukas' mails: %v", got)
	}
	if got := subjects("petra.lang@example.ch"); len(got) != 2 || !strings.HasSuffix(got[0], "beendet") || !strings.HasSuffix(got[1], "eröffnet") {
		t.Errorf("Petra's mails: %v", got)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'people.recovery_notice' AND status <> 'DONE'`); n != 0 {
		t.Errorf("%d notice jobs left", n)
	}
	// Without the school's settings the mail waits for the next attempt.
	if err := jobs.Enqueue(bg, s.pool, now, jobs.New{Feature: jobs.FeatureCore, Kind: people.JobRecoveryNotice, Payload: append([]byte{0x0a, 36}, petra...)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(bg); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'people.recovery_notice' AND status = 'QUEUED'`); n != 1 {
		t.Errorf("%d notice jobs wait", n)
	}
}

// A handover (slice 5C.3) as core does it alone: the led class with its override, the coachees with and without an own
// assignment, the deputies, the end of the staff access; every failed statement stops it, and an account that has no role
// left opens again only once it is given one.
func TestHandOver(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	now := s.clock.Now()
	lukas, petra, miriam, karin := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer"), s.user("Karin", "Tobler")
	after := time.Date(2027, 1, 16, 0, 0, 0, 0, time.UTC)
	h := people.Handover{From: lukas, FromName: "Lukas Meier", To: petra, ToName: "Petra Lang", ToTeaches: true, After: after,
		Actor: people.Actor{UserID: karin, Roles: authz.RoleSchoolAdmin}}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(bg, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// He stands in for Miriam (who then gets Petra) and, later, for Petra herself (that period ends with him).
	exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES
		($1::uuid, $2::uuid, '[2027-01-13,2027-01-30)', $4), ($3::uuid, $2::uuid, '[2027-02-01,2027-02-10)', $4), ($2::uuid, $1::uuid, '[2027-02-01,2027-02-10)', $4)`,
		miriam, lukas, petra, now)
	run := func(tx pgx.Tx) error {
		if err := s.svc.LockHandover(bg, tx, lukas, after); err != nil {
			return err
		}
		batch := notify.NewBatch(karin, now)
		if _, err := s.svc.HandOver(bg, tx, now, h, batch); err != nil {
			return err
		}
		if _, err := people.EndStaffAccess(bg, tx, now, karin, lukas); err != nil {
			return err
		}
		return batch.Close(bg, tx)
	}
	everyContactStatementFails(t, "the handover", s.pool, func(tx *contactFailing) error { return run(tx) })
	items, err := s.svc.Holds(bg, s.pool, lukas, after)
	if err != nil || len(items) != 3 || items[0].Kind != people.HandoverClasses || items[1].Kind != people.HandoverCoachees || items[2].Count != 2 {
		t.Fatalf("he holds %+v, %v", items, err)
	}
	if err := pgx.BeginFunc(bg, s.pool, run); err != nil {
		t.Fatal(err)
	}
	if items, err := s.svc.Holds(bg, s.pool, lukas, after); err != nil || len(items) != 0 {
		t.Fatalf("he still holds %+v, %v", items, err)
	}
	if n := s.count(`SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.class_teacher_user_id = $1::uuid AND e.coach_user_id = $1::uuid`, petra); n != 0 {
		t.Errorf("%d coachees of her own class have an assignment of their own", n)
	}
	if n := s.count(`SELECT count(*) FROM coach_deputies WHERE deputy_user_id = $1::uuid AND upper(period) > '2027-01-16'`, lukas); n != 0 {
		t.Errorf("%d periods as a deputy left", n)
	}
	if n := s.count(`SELECT count(*) FROM coach_deputies WHERE coach_user_id = $1::uuid AND deputy_user_id = $2::uuid AND period = '[2027-01-16,2027-01-30)'`, miriam, petra); n != 1 {
		t.Error("Petra does not stand in for Miriam")
	}
	if n := s.count(`SELECT count(*) FROM coach_deputies WHERE coach_user_id = $1::uuid AND upper(period) > '2027-01-16'`, petra); n != 0 {
		t.Error("Petra has a deputy who left")
	}
	if n := s.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND status = 'LOCKED' AND roles = 0`, lukas); n != 1 {
		t.Fatal("his account is not locked")
	}
	ctx := s.as("UP-09")
	if _, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(1), Id: lukas}); status.Convert(err).Message() == "" || code(err) != codes.NotFound && code(err) != codes.FailedPrecondition {
		t.Errorf("unlocked without a role: %v", err)
	}
	// His page stays once the exit is recorded, and a role brings him back.
	exec(`INSERT INTO staff_exits (user_id, last_day, successor_id, state, planned_at, ended_at, row_version) VALUES ($1::uuid, '2027-01-15', $2::uuid, 'DONE', $3, $3, 1)`, lukas, petra, now)
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lukas}); err != nil || len(got.GetPerson().GetRoles()) != 0 || got.GetPerson().GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_LOCKED {
		t.Fatalf("his page: %v, %v", got, err)
	}
	if _, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(2), Id: lukas}); status.Convert(err).Message() != "left" {
		t.Errorf("unlocked without a role: %v", err)
	}
	if _, err := s.svc.SetRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(3), Id: lukas, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); err != nil {
		t.Fatalf("a role again: %v", err)
	}
	if _, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(4), Id: lukas}); err != nil {
		t.Fatalf("unlocked with a role: %v", err)
	}
	s.svc.Told(bg, people.HandedOver{Facts: []string{lukas, petra}})
}
