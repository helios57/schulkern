package plans_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
)

// UJ-15.S10 (slice 2E.1, 2F.4): the entry points other features use. PlanFor makes the student's draft plan once and
// finds it again; ReleasedOfferings lists the released offerings of the epoch (or the one asked for) and nothing else.
func TestPlanForAndReleasedOfferings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	student := s.studentOf(s.students(1)[0])
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)

	var first, again string
	for _, run := range []*string{&first, &again} {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id, err := plans.PlanFor(ctx, tx, s.clock.Now(), student, epoch)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		*run = id
	}
	if first == "" || first != again {
		t.Fatalf("one plan per student and epoch: %q then %q", first, again)
	}
	if n := s.count(`SELECT count(*) FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, epoch); n != 1 {
		t.Fatalf("plans after two calls: %d", n)
	}

	released := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, false) // a draft is not listed
	list, err := plans.ReleasedOfferings(ctx, s.pool, epoch, "")
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, o := range list {
		if o.Id == released {
			seen = true
		}
		if o.ModuleTitle == "Geschichte: Entdeckungen" {
			t.Error("a draft offering is listed")
		}
	}
	if !seen {
		t.Errorf("the released offering is missing from %d offerings", len(list))
	}
	one, err := plans.ReleasedOfferings(ctx, s.pool, epoch, released)
	if err != nil || len(one) != 1 || one[0].Id != released {
		t.Fatalf("the one offering: %v %v", one, err)
	}
}
