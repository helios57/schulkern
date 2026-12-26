package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012 (slice 9B.18): the demo has a form with a block of the school's own, one family that has filled in half of it, and one that has confirmed
// changes, in a yearly check that everybody else still owes an answer to; written again they are the same ones, and without keys there is the block alone.
func TestWriteDemoFamilyForm(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	const counts = `SELECT concat_ws(' ', (SELECT count(*) FROM family_form_blocks WHERE builtin IS NULL), (SELECT count(*) FROM family_form_options WHERE builtin IS NULL),
		(SELECT count(*) || ' ' || count(DISTINCT student_id) FROM family_form_answers), (SELECT count(*) || ' ' || count(DISTINCT student_id) FROM family_form_changes WHERE state = 'WAITING'),
		(SELECT count(*) FROM family_form_confirmations), (SELECT count(*) FROM family_form_checks), (SELECT count(*) FROM family_form_asks) - (SELECT count(*) FROM family_form_open))`
	for range 2 {
		if err := seed.WriteDemoFamilyForm(ctx, conn.Conn(), keys, townsDay); err != nil {
			t.Fatal(err)
		}
		if got := one[string](t, pool, counts); got != "1 3 4 1 5 1 1 1 1" {
			t.Errorf("the demo has %s", got)
		}
	}
	if err := seed.WriteDemoFamilyForm(ctx, conn.Conn(), nil, townsDay); err != nil {
		t.Fatal(err)
	}
	if got := one[string](t, pool, counts); got != "1 3 0 0 0 0 0 1 0" {
		t.Errorf("without keys the demo has %s", got)
	}
}
