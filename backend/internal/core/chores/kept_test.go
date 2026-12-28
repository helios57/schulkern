package chores_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// REQ-CUST-SAFE-012: the answer to a removal does not say that a chore was given to the child kept from the caller; for everybody else a chore nobody had is
// deleted and says so.
func TestRemoveChore_saysNothingOfAKeptChild(t *testing.T) {
	t.Parallel()
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	karin := l.as(seed.Karin)
	remove := func(ctx context.Context, name string) bool {
		t.Helper()
		out, err := l.svc.RemoveChore(ctx, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: l.chores[name]})
		l.must(err)
		return out.Archived
	}
	for _, name := range []string{"hers", "nobody", "free"} {
		l.must(l.add(karin, &corev1.Chore{Name: name}))
	}
	l.gives(karin, "Norah Keller", "hers", day(2026, 11, 10))
	if remove(karin, "free") {
		t.Error("a chore nobody had is archived")
	}
	_, guard := namedfx.Named(t, karin, l.pool, l.clock, l.pupils["Norah Keller"])
	named := guard(karin, "/schulkern.core.v1.ChoreService/RemoveChore", &corev1.RemoveChoreRequest{})
	for range 2 { // asked again it says the same
		if hers, nobody := remove(named, "hers"), remove(named, "nobody"); !hers || !nobody {
			t.Errorf("archived: the chore of the child %t, the one of nobody %t", hers, nobody)
		}
	}
}

// REQ-CUST-SAFE-012: a level at a site where only the child kept from the caller is, is none for a command either, as it is for the page.
func TestAddChore_noListOfAKeptChildAlone(t *testing.T) {
	t.Parallel()
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	karin, norah := l.as(seed.Karin), l.pupils["Norah Keller"]
	if _, err := l.pool.Exec(context.Background(), `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-01')
		WHERE student_id <> $1::uuid AND active_period @> date '2026-11-09' AND student_level_id(student_id, '2026-11-09', '2026-11-09') = $2::uuid`, norah, l.level); err != nil {
		t.Fatal(err)
	}
	l.must(l.add(karin, &corev1.Chore{Name: "oben"}))
	_, guard := namedfx.Named(t, karin, l.pool, l.clock, norah)
	req := &corev1.AddChoreRequest{IdempotencyKey: key(), LevelId: l.level, Name: "unten"}
	if _, err := l.svc.AddChore(guard(karin, "/schulkern.core.v1.ChoreService/AddChore", req), req); code(err) != codes.NotFound {
		t.Errorf("a list with her alone: %v", err)
	}
}
