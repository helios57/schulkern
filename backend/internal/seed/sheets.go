package seed

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The end of an epoch in the demo (REQ-TECH-QA-011, UJ-13.S8): when an epoch is over, every participant of an offering has a completion
// sheet or, on a feedback level, personal sentences of the offering's teacher, and the families were told on the first day of the next
// epoch, so the completions and the reports of every past epoch look as they do at a school. Study time has neither.

// Comments of the teachers by status (UI German, no name, nothing of a real child).
var sheetComments = map[epochsv1.CompletionStatus][]string{
	epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED:         {"", "Sorgfältig und selbstständig gearbeitet.", "Gute Fortschritte, weiter so.", ""},
	epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE: {"Beim zweiten Mal deutlich besser.", "Die Lücken sind geschlossen."},
	epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED:          {"", "War immer dabei."},
	epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED:     {"Die Grundlagen sitzen noch nicht.", "Das Ziel ist noch nicht erreicht, ein zweiter Anlauf lohnt sich."},
	epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING:      {"Das Lernprodukt fehlt noch.", "Die Lernkontrolle ist noch offen."},
}

// sheetOf is the completion sheet of a participant: most modules are completed, some after an upgrade, and a few are not. The same
// student, module and epoch always give the same sheet.
func sheetOf(p pupil, s *spec, e catalog.Epoch) *epochsv1.CompletionEntry {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/%s/%d", p.name, s.e.Title, e.Number)
	rng := rand.New(rand.NewPCG(h.Sum64(), 21))
	out := &epochsv1.CompletionEntry{StudentId: p.studentID, Status: epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED}
	switch n := rng.IntN(100); {
	case n >= 92:
		out.Status = epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED
	case n >= 90:
		out.Status = epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING
	case n >= 87:
		out.Status = epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
	case n >= 77:
		out.Status = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE
	}
	comments := sheetComments[out.Status]
	out.Comment = comments[rng.IntN(len(comments))]
	percent := func(from, to int) *int32 {
		v := int32(from + rng.IntN(to-from+1))
		return &v
	}
	passed := out.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	if passed || out.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE || out.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED {
		required := int32(60)
		out.RequiredPercent, out.AssessedOn = &required, dateOf(e.ClosingFirst.AddDate(0, 0, -7))
		if out.TestsPercent = percent(35, 58); passed {
			out.TestsPercent = percent(60, 100)
		}
	}
	if out.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE {
		out.Upgrades = []*epochsv1.Upgrade{{On: dateOf(e.ClosingFirst.AddDate(0, 0, 1)), Percent: percent(62, 95)}}
	}
	if passed {
		for range s.e.Goals {
			out.GoalLevels = append(out.GoalLevels, epochsv1.GoalLevel(1+rng.IntN(3)))
		}
	}
	return out
}

// finish closes an epoch that is over: the teachers write what they owe on its last day, and the notice of the next epoch's first day
// went out when that day has come.
func (y *year) finish(e catalog.Epoch, specs []*spec, groups map[*spec][]pupil) error {
	at := y.at(catalog.StartOf(e.Last, 0).Add(15 * time.Hour))
	sheets := completions.NewServiceOn(alone{y.tx}, at, y.log)
	feedbacks := evaluation.NewServiceOn(alone{y.tx}, at, y.log, plans.PlanFor, nil)
	for _, s := range specs {
		if s.study || len(groups[s]) == 0 {
			continue
		}
		write := y.sheets
		if groups[s][0].child { // a grid holds the classes of one level, so of one evaluation
			write = func(_ *completions.Service, _ catalog.Epoch, s *spec, group []pupil) error {
				return y.feedback(feedbacks, e, s, group)
			}
		}
		if err := write(sheets, e, s, groups[s]); err != nil {
			return fmt.Errorf("%s: %w", s.e.Title, err)
		}
	}
	return y.tellFamilies(e)
}

// sheets records the completions of the participants of an offering, and what of it counts as completed.
func (y *year) sheets(svc *completions.Service, e catalog.Epoch, s *spec, group []pupil) error {
	req := &epochsv1.RecordCompletionsRequest{IdempotencyKey: y.key(), OfferingId: s.id}
	for _, p := range group {
		sheet := sheetOf(p, s, e)
		req.Entries = append(req.Entries, sheet)
		y.pastOf(p.studentID)[s.e.Title] = sheet.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED &&
			sheet.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING
	}
	res, err := svc.RecordCompletions(y.teacher(s.teacher), req)
	if err != nil {
		return err
	}
	if len(res.Errors) > 0 {
		return fmt.Errorf("%s %s", res.Errors[0].Field, res.Errors[0].Code)
	}
	return nil
}

// tellFamilies runs the job of the first day of the next epoch when that day has come: who was not told of the completions is told, and
// the plan says when. The notices go with the others of the reset (tidy); the reset queues the job of a day that is still to come.
func (y *year) tellFamilies(e catalog.Epoch) error {
	days, err := catalog.CompletionJobsOf(y.ctx, y.tx, e)
	if err != nil {
		return err
	}
	due, ok := days[catalog.JobCompletionNotice]
	if !ok || due.After(y.now) {
		return nil
	}
	run := evaluation.NewServiceOn(alone{y.tx}, y.at(due), y.log, plans.PlanFor, nil).Jobs()[catalog.JobCompletionNotice]
	return run(y.ctx, jobs.Job{Feature: "epochs", Kind: catalog.JobCompletionNotice, Payload: catalog.CompletionPayload(e.ID, due)})
}
