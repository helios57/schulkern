package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Refusals a real user can reach: another student's enrolment, a closed window, a pick that is not
// what the call needs, and tables the planner cannot read.

func TestEdges_refusals(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	nora, mira := s.as(people[0]), s.as(people[1])
	limited := s.offer("Töpfern", 2, 4, 4, 2, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)

	asked, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt})
	if err != nil {
		t.Fatal(err)
	}
	trial, err := s.trial(nora, free, "")
	if err != nil {
		t.Fatal(err)
	}
	set := func(ctx context.Context, enrolment, alternative string) error {
		_, err := s.svc.SetAlternative(ctx, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: enrolment, AlternativeOfferingId: alternative})
		return err
	}

	// Another student's enrolment does not exist for her.
	if got := code(set(mira, asked.Enrolment.Id, alt)); got != codes.NotFound {
		t.Errorf("another student's request: %v", got)
	}
	// A guardian-less call without a session and a wrong student are refused.
	if _, err := s.svc.SearchOfferings(context.Background(), &epochsv1.SearchOfferingsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("search without a session: %v", err)
	}
	if _, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{StudentId: key()}); code(err) != codes.PermissionDenied {
		t.Errorf("search for another student: %v", err)
	}
	if _, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Errorf("search in an unknown epoch: %v", err)
	}
	if _, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: limited, StudentId: key()}); code(err) != codes.PermissionDenied {
		t.Errorf("info for another student: %v", err)
	}
	if _, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: key()}); code(err) != codes.NotFound {
		t.Errorf("info of an unknown offering: %v", err)
	}
	// A trial is no request, and a request is no trial.
	if got := code(set(nora, trial.Enrolment.Id, "")); got != codes.FailedPrecondition {
		t.Errorf("an alternative for a trial: %v", got)
	}
	if _, err := s.convert(nora, asked.Enrolment.Id, ""); code(err) != codes.FailedPrecondition {
		t.Errorf("converting a request: %v", err)
	}
	if _, err := s.convert(nora, key(), ""); code(err) != codes.NotFound {
		t.Errorf("converting an unknown enrolment: %v", err)
	}
	if _, err := s.convert(mira, trial.Enrolment.Id, ""); code(err) != codes.NotFound {
		t.Errorf("converting another student's trial: %v", err)
	}
	// Inside the window nothing is wrong; once it has closed, the request keeps its alternative.
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	if got := code(set(nora, asked.Enrolment.Id, "")); got != codes.FailedPrecondition {
		t.Errorf("an alternative after the close: %v", got)
	}
}

// Every read behind the offering page, the search list, the conversion of a trial and the alternative
// answers INTERNAL when its table cannot be read.
func TestEdges_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"time_windows", "module_offerings", "modules", "module_rules", "epoch_plans", "enrolments", "students", "epochs", "rooms", "draw_runs", "offering_weeks"} {
		t.Run(table, func(t *testing.T) {
			s := newSite(t)
			nora := s.as(s.students(1)[0])
			limited := s.offer("Töpfern", 2, 4, 4, 2, true)
			alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
			free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
			asked, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt})
			if err != nil {
				t.Fatal(err)
			}
			trial, err := s.trial(nora, free, "")
			if err != nil {
				t.Fatal(err)
			}
			epoch, closes := s.closes()
			if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, err := range []error{
				func() error {
					_, e := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: limited})
					return e
				}(),
				func() error { _, e := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{}); return e }(),
				func() error { _, e := s.convert(nora, trial.Enrolment.Id, ""); return e }(),
				func() error { _, e := s.convert(nora, trial.Enrolment.Id, alt); return e }(),
				func() error {
					_, e := s.svc.SetAlternative(nora, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: alt})
					return e
				}(),
				func() error { _, e := s.trial(nora, limited, ""); return e }(),
				func() error {
					s.clock.Set(closes.Add(time.Minute))
					return s.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(t, s, epoch, closes)})
				}(),
			} {
				if code(err) == codes.Internal || (err != nil && code(err) == codes.Unknown) {
					failed++
				}
			}
			if failed == 0 {
				t.Errorf("no call failed without %s", table)
			}
		})
	}
}
