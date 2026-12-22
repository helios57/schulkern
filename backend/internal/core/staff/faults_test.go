package staff_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// failing is a real transaction that the database aborts at its nth statement: before it, a division by zero runs, so
// the statement fails in PostgreSQL itself. No statement is faked.
type failing struct {
	pgx.Tx
	n, calls int
}

func (f *failing) trip(ctx context.Context) {
	f.calls++
	if f.calls == f.n {
		_, _ = f.Tx.Exec(ctx, `SELECT 1/0`)
	}
}

func (f *failing) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.trip(ctx)
	return f.Tx.Exec(ctx, sql, args...)
}

func (f *failing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	f.trip(ctx)
	return f.Tx.Query(ctx, sql, args...)
}

func (f *failing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.trip(ctx)
	return f.Tx.QueryRow(ctx, sql, args...)
}

// everyStatementFails runs do on a transaction that fails at its 1st, 2nd, … statement until do runs through: every
// failure reaches the caller, so nothing is half done.
func (f *fixture) everyStatementFails(t *testing.T, name string, do func(*failing) error) {
	t.Helper()
	ctx := context.Background()
	for n := 1; ; n++ {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		x := &failing{Tx: tx, n: n}
		err = do(x)
		_ = tx.Rollback(ctx)
		if x.calls < n {
			if err != nil {
				t.Fatalf("%s: %v without a failed statement", name, err)
			}
			return
		}
		if err == nil {
			t.Fatalf("%s: statement %d failed and the run went on", name, n)
		}
		if n > 2000 {
			t.Fatalf("%s: too many statements", name)
		}
	}
}

func notifyBatch(now time.Time) *notify.Batch { return notify.NewBatch("", now) }

func TestRecovery_everyFailedStatementStopsIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	now := f.clock.Now()
	_, karin, _ := f.signIn(t, seed.Karin.Email)
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $1`, now)
	admin := people.Actor{UserID: karin.UserID, Roles: karin.Roles}
	office := people.Actor{UserID: f.id(t, seed.Andrea.Email), Roles: authz.RoleSecretary}
	petraEmail := f.secondAdmin(t)
	_, petraID, _ := f.signIn(t, petraEmail)
	_, andreaID, _ := f.signIn(t, seed.Andrea.Email)
	petra := people.Actor{UserID: petraID.UserID, Roles: petraID.Roles}
	lukas := f.id(t, seed.Lukas.Email)
	var id string
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r, err := staff.OpenRecovery(ctx, tx, now, office, andreaID.SessionID, lukas, true, "Telefon verloren", notify.NewBatch("", now))
	if err != nil {
		t.Fatal(err)
	}
	id = r.ID
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// Somebody else opens it again: the open one is replaced, its opener is told.
	f.everyStatementFails(t, "open", func(tx *failing) error {
		_, err := staff.OpenRecovery(ctx, tx, now, petra, petraID.SessionID, lukas, true, "Neu geprüft", notify.NewBatch(petra.UserID, now))
		return err
	})
	f.everyStatementFails(t, "approve", func(tx *failing) error {
		_, _, err := staff.ApproveRecovery(ctx, tx, now, admin, karin.SessionID, id, notify.NewBatch(admin.UserID, now))
		return err
	})
	f.everyStatementFails(t, "decline", func(tx *failing) error {
		_, err := staff.DeclineRecovery(ctx, tx, now, admin, id, "Codes im Safe", notify.NewBatch(admin.UserID, now))
		return err
	})
	f.everyStatementFails(t, "withdraw", func(tx *failing) error {
		_, err := staff.WithdrawRecovery(ctx, tx, now, office, id, notify.NewBatch(office.UserID, now))
		return err
	})
	f.everyStatementFails(t, "expire", func(tx *failing) error { return staff.ExpireRecovery(ctx, tx, now.Add(staff.RecoveryTTL), id) })
	f.everyStatementFails(t, "read", func(tx *failing) error {
		if _, err := staff.CurrentRecovery(ctx, tx, now, lukas); err != nil {
			return err
		}
		_, err := staff.ToApprove(ctx, tx, admin.UserID)
		return err
	})
}
