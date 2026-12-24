package command_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Several commands in one transaction are there together or not at all.
func TestInTx(t *testing.T) {
	r, _, _ := runner(t)
	pool, ctx := testfx.NewPool(t), context.Background()
	p, _ := command.Principal(testfx.As(t, pool, "karin.tobler@example.ch"))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r.Pool = command.InTx(tx)
	for range 2 {
		if err := r.Change(ctx, p, uuid.New().String(), "Save", &commonv1.LocalDate{}, func(tx pgx.Tx, _ time.Time) error {
			_, err := tx.Exec(ctx, `INSERT INTO rooms (name) SELECT 'Raum ' || count(*) FROM rooms`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	rooms := func(db command.Querier) (n int) {
		if err := db.QueryRow(ctx, `SELECT count(*) FROM rooms WHERE name LIKE 'Raum %'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var inside int
	if err := r.Read(ctx, "the rooms", func(tx pgx.Tx, _ time.Time) error { inside = rooms(tx); return nil }); err != nil || inside != 2 {
		t.Errorf("inside: %d, %v", inside, err)
	}
	if err := tx.Rollback(ctx); err != nil || rooms(pool) != 0 {
		t.Errorf("after the rollback: %d, %v", rooms(pool), err)
	}
}
