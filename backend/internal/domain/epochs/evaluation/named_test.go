package evaluation_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// UJ-10.E50, REQ-CUST-SAFE-012: a feedback saved by somebody a pickup restriction names is saved, and what it answers with leaves the child out.
func TestSaveOfferingFeedback_leavesOutTheKeptChild(t *testing.T) {
	w := newTheatre(t)
	w.evaluate(w.ben, feedback)
	w.at(2026, 12, 15, 9)
	pool, guard := namedfx.Named(t, w.teacher, w.pool, w.clock, w.ben)
	svc := evaluation.NewService(pool, w.clock, quietLog(), plans.PlanFor, nil)
	general := "Wir haben ein kurzes Stück geprobt."
	req := &epochsv1.SaveOfferingFeedbackRequest{IdempotencyKey: key(), OfferingId: w.offering, GeneralText: &general}
	got, err := svc.SaveOfferingFeedback(guard(w.teacher, "/schulkern.epochs.v1.EvaluationService/SaveOfferingFeedback", req), req)
	if err != nil || got.Feedback.GeneralText != general || len(got.Feedback.Rows) != 1 || got.Feedback.Rows[0].StudentId != w.levin {
		t.Fatalf("the answer: %v %v", got, err)
	}
	if all, err := w.feedbackOf(w.teacher, w.offering); err != nil || len(all.Rows) != 2 {
		t.Fatalf("everybody else: %v %v", all, err)
	}
}
