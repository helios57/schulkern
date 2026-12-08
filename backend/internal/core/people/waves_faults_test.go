package people_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// failing is a real transaction that the database aborts at its nth statement: before it, a
// division by zero runs, so the statement fails in PostgreSQL itself. No statement is faked (the
// helper of internal/core/adapters/faults_test.go).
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

// everyStatementFails runs do on a transaction that fails at its 1st, 2nd, … statement until do
// runs through: every failure must reach the caller, none is swallowed.
func everyStatementFails(t *testing.T, name string, s *site, do func(people.TxDB) error) {
	t.Helper()
	ctx := context.Background()
	for n := 1; n < 500; n++ {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f := &failing{Tx: tx, n: n}
		err = do(f)
		_ = tx.Rollback(ctx)
		if f.calls < n {
			if err != nil {
				t.Fatalf("%s: %v without a failed statement", name, err)
			}
			return
		}
		if err == nil {
			t.Fatalf("%s: statement %d failed and the run went on", name, n)
		}
	}
	t.Fatalf("%s: too many statements", name)
}

// Every statement of the waves can fail, and the failure reaches the command (slice 1A.7).
func TestWaves_everyStatementFails(t *testing.T) {
	s := newSite(t)
	bg, now := context.Background(), s.clock.Now()
	karin := people.Actor{UserID: s.id(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email), Roles: seed.Karin.Roles}
	helene, _ := s.guardian("helene.favre@example.ch")
	besim, besimUser := s.guardian("besim.berisha@example.ch")
	luca := s.student("Luca", "Bianchi")
	lucaUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, luca)
	wave1 := s.id(`SELECT wave_id::text FROM invitation_waves WHERE number = 1`)

	everyStatementFails(t, "Invite", s, func(db people.TxDB) error {
		_, _, err := people.Invite(bg, db, now, today, karin, []string{helene, besim})
		return err
	})
	everyStatementFails(t, "ResendWave", s, func(db people.TxDB) error {
		_, err := people.ResendWave(bg, db, now, karin, wave1)
		return err
	})
	for _, c := range []struct{ id, user, email string }{{besim, besimUser, "b.berisha@example.ch"}, {luca, lucaUser, "luca.b@example.ch"}} {
		everyStatementFails(t, "CorrectEmail", s, func(db people.TxDB) error {
			if err := people.MarkUndeliverable(bg, db, now, c.user); err != nil {
				return err
			}
			_, err := people.CorrectEmail(bg, db, now, karin, c.id, c.email)
			return err
		})
	}
	everyStatementFails(t, "InvitationAccepted", s, func(db people.TxDB) error {
		return people.InvitationAccepted(bg, db, now, besimUser)
	})
	everyStatementFails(t, "SeedWave", s, func(db people.TxDB) error {
		_, err := people.SeedWave(bg, db, now, now, karin.UserID, []people.Group{people.GroupGuardians}, []string{besimUser})
		return err
	})
}
