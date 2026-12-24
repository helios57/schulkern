package completions_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// UJ-10.E50, REQ-CUST-SAFE-012: a sheet saved by somebody a pickup restriction names is saved, and the rows it answers with leave the child out.
func TestRecordCompletions_leavesOutTheKeptChild(t *testing.T) {
	s := newSite(t)
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben)
	s.at(2026, 12, 15)
	ctx := s.staff(authz.RoleSchoolAdmin)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, lara)
	svc := completions.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: off, Entries: []*epochsv1.CompletionEntry{entry(ben, done, "", nil, nil)}}
	got, err := svc.RecordCompletions(guard(ctx, "/schulkern.epochs.v1.CompletionService/RecordCompletions", req), req)
	if err != nil || got.Saved != 1 || len(got.Completions.Rows) != 1 || got.Completions.Rows[0].StudentId != ben {
		t.Fatalf("the answer: %v %v", got, err)
	}
	if all, err := s.svc.GetCompletions(ctx, &epochsv1.GetCompletionsRequest{OfferingId: off}); err != nil || len(all.Rows) != 2 {
		t.Fatalf("everybody else: %v %v", all, err)
	}
}
