package people_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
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
		_, err := people.SetRoles(bg, tx, now, admin, andrea, authz.Held(authz.RoleTeacher), "SECRETARY")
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
		_, err := people.SetRoles(bg, tx, now, admin, andrea, authz.Held(authz.RoleTeacher), "SECRETARY")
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
