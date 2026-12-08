package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// contactFailing is a real transaction that the database aborts at its nth statement: before it, a
// division by zero runs, so the statement fails in PostgreSQL itself. No statement is faked.
type contactFailing struct {
	pgx.Tx
	n, calls int
}

func (f *contactFailing) trip(ctx context.Context) {
	f.calls++
	if f.calls == f.n {
		_, _ = f.Tx.Exec(ctx, `SELECT 1/0`)
	}
}

func (f *contactFailing) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.trip(ctx)
	return f.Tx.Exec(ctx, sql, args...)
}

func (f *contactFailing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	f.trip(ctx)
	return f.Tx.Query(ctx, sql, args...)
}

func (f *contactFailing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.trip(ctx)
	return f.Tx.QueryRow(ctx, sql, args...)
}

// everyContactStatementFails runs do on a transaction that fails at its 1st, 2nd, … statement until do
// runs through: every failure reaches the caller (none is swallowed).
func everyContactStatementFails(t *testing.T, name string, pool interface {
	Begin(context.Context) (pgx.Tx, error)
}, do func(*contactFailing) error) {
	t.Helper()
	ctx := context.Background()
	for n := 1; ; n++ {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f := &contactFailing{Tx: tx, n: n}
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
		if n > 500 {
			t.Fatalf("%s: too many statements", name)
		}
	}
}

// A failure of any statement of the contact and statistics data (slice 1A.10) reaches the caller:
// nothing is half stored, and no read answers with what it could not read.
func TestContact_everyFailedStatementStopsIt(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	var nora, mirjam string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE external_id = 'S-1042'`).Scan(&nora); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'mirjam@example.ch'`).
		Scan(&mirjam); err != nil {
		t.Fatal(err)
	}
	stats := people.Statistics{Sex: "F", Nationality: "CH", FirstLanguage: "de", CurriculumStatus: "REGULAR", AHV: "7561234567897"}
	contact := people.Contact{Address: people.Address{Street: "Seefeldstrasse", BuildingNumber: "42", PostalCode: "8008", Town: "Zürich", CountryCode: "CH"},
		Phones: []people.Phone{{Kind: people.PhoneMobile, Number: "079 000 11 22"}}}
	checked := people.Contact{Address: contact.Address, Phones: []people.Phone{{Kind: people.PhoneMobile, Number: "+41790001122"}}}

	everyContactStatementFails(t, "SetStatistics", pool, func(f *contactFailing) error {
		_, _, _, err := people.SetStatistics(ctx, f, keys, nora, stats)
		return err
	})
	everyContactStatementFails(t, "FillStatistics", pool, func(f *contactFailing) error {
		_, err := people.FillStatistics(ctx, f, keys, nora, stats)
		return err
	})
	everyContactStatementFails(t, "EmptyStatistics", pool, func(f *contactFailing) error {
		_, err := people.EmptyStatistics(ctx, f, nora, stats)
		return err
	})
	everyContactStatementFails(t, "people.SetGuardianContact new household", pool, func(f *contactFailing) error {
		_, _, _, err := people.SetGuardianContact(ctx, f, mirjam, contact)
		return err
	})
	everyContactStatementFails(t, "FillGuardianContact", pool, func(f *contactFailing) error {
		_, err := people.FillGuardianContact(ctx, f, "mirjam@example.ch", checked, map[string]string{})
		return err
	})
	everyContactStatementFails(t, "EmptyGuardianContact", pool, func(f *contactFailing) error {
		_, err := people.EmptyGuardianContact(ctx, f, "mirjam@example.ch", people.Contact{Phones: checked.Phones})
		return err
	})
	everyContactStatementFails(t, "class list", pool, func(f *contactFailing) error {
		rows, _, err := people.ListStudents(ctx, f, today, people.Filter{Kind: people.KindStudent, Limit: people.ClassListLimit})
		if err != nil {
			return err
		}
		_, err = people.ClassList(ctx, f, today, rows)
		return err
	})
	everyContactStatementFails(t, "a student's page", pool, func(f *contactFailing) error {
		_, err := people.Get(ctx, f, today, nora)
		return err
	})
	everyContactStatementFails(t, "a guardian's page", pool, func(f *contactFailing) error {
		_, err := people.Get(ctx, f, today, mirjam)
		return err
	})

	// With a household and numbers stored: the change of the household and the removal.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, _, _, err := people.SetGuardianContact(ctx, tx, mirjam, contact)
		if err != nil {
			return err
		}
		_, _, _, err = people.SetStatistics(ctx, tx, keys, nora, stats)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	moved := contact
	moved.Address.Town = "Zürich-Riesbach"
	everyContactStatementFails(t, "people.SetGuardianContact household", pool, func(f *contactFailing) error {
		_, _, _, err := people.SetGuardianContact(ctx, f, mirjam, moved)
		return err
	})
	everyContactStatementFails(t, "people.SetGuardianContact none", pool, func(f *contactFailing) error {
		_, _, _, err := people.SetGuardianContact(ctx, f, mirjam, people.Contact{})
		return err
	})
	everyContactStatementFails(t, "people.SetStatistics stored", pool, func(f *contactFailing) error {
		_, _, _, err := people.SetStatistics(ctx, f, keys, nora, people.Statistics{})
		return err
	})
	// Refusals that need no statement, and the ones the stored data decides.
	if filled, err := people.FillStatistics(ctx, pool, nil, nora, people.Statistics{}); err != nil || len(filled) != 0 {
		t.Fatalf("nothing to fill: %v, %v", filled, err)
	}
	if _, err := people.OpenAHV(nil, nora, []byte("sealed")); err != people.ErrNoFieldKeys {
		t.Fatalf("people.OpenAHV without keys: %v", err)
	}
	if _, _, _, err := people.SetGuardianContact(ctx, pool, "nope", contact); err != people.ErrNotFound {
		t.Fatalf("a bad ID: %v", err)
	}
	if _, _, _, err := people.SetGuardianContact(ctx, pool, "0190a3c4-0000-7000-8000-000000000000", contact); err != people.ErrNotFound {
		t.Fatalf("an unknown guardian: %v", err)
	}
	if _, _, _, err := people.SetStatistics(ctx, pool, keys, "0190a3c4-0000-7000-8000-000000000000", stats); err != people.ErrNotFound {
		t.Fatalf("an unknown student: %v", err)
	}
	for _, s := range []people.Statistics{{Nationality: "Schweiz"}, {FirstLanguage: "Deutsch"}, {CurriculumStatus: "OTHER"}} {
		if _, err := people.CheckStatistics(s); err == nil {
			t.Fatalf("%+v passed", s)
		}
	}
}
