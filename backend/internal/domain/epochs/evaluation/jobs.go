package evaluation

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The jobs after an epoch (slice 2F.10; UJ-16.S52, UJ-15.E32). Each runs once per epoch (epoch_reminders) on the day that
// catalog.CompletionJobs says today; a job for a day that moved since does nothing.

// The kinds of epoch_reminders.
var reminderKinds = map[string]string{
	catalog.JobCompletionReminder1: "COMPLETIONS_1",
	catalog.JobCompletionReminder2: "COMPLETIONS_2",
	catalog.JobCompletionReminder3: "COMPLETIONS_3",
	catalog.JobCompletionNotice:    "COMPLETION_NOTICE",
}

// remind tells each teacher of an offering with participants without a status, or on a feedback level without personal sentences, how many
// are open, one notice per offering and kind, and the coach of each approved self module without a completion. Nobody else is told, and a teacher with nothing open gets nothing. Two reminders
// whose days fall together are one.
func (s *Service) remind(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM epoch_reminders WHERE epoch_id = $1::uuid AND kind LIKE 'COMPLETIONS\__' AND sent_at >= $2`,
		e.ID, catalog.StartOf(catalog.Day(now), 0)).Scan(&today); err != nil {
		return err
	}
	if today > 1 {
		return nil
	}
	list, err := evaluatedModules(ctx, tx, now, e, "")
	if err != nil {
		return err
	}
	type offering struct {
		id, title string
		// open sheets and missing sentences: an offering with children of both kinds gets a notice for each.
		open, missing int
	}
	var offerings []*offering
	var selves []module
	byID := map[string]*offering{}
	for _, m := range list {
		if !m.pending() {
			continue
		}
		if m.selfModule != "" {
			selves = append(selves, m)
			continue
		}
		o := byID[m.offering]
		if o == nil {
			o = &offering{id: m.offering, title: m.title}
			byID[m.offering] = o
			offerings = append(offerings, o)
		}
		if m.feedback {
			o.missing++
		} else {
			o.open++
		}
	}
	slices.SortFunc(offerings, func(a, b *offering) int { return cmp.Or(cmp.Compare(a.title, b.title), cmp.Compare(a.id, b.id)) })
	b := notify.NewBatch("", now)
	number := strconv.Itoa(e.Number)
	for _, o := range offerings {
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, o.id)
		if err != nil {
			return err
		}
		teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, t := range teachers {
			for _, n := range []struct {
				kind  string
				count int
			}{{KindCompletionsOpen, o.open}, {KindFeedbackOpen, o.missing}} {
				if n.count == 0 {
					continue
				}
				if _, err := b.Add(ctx, tx, notify.Notice{Kind: n.kind, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: o.id,
					Params: notify.Params{Before: number, After: o.title, Message: strconv.Itoa(n.count)}}, t); err != nil {
					return err
				}
			}
		}
	}
	for _, m := range selves {
		coach, err := catalog.CoachFor(ctx, tx, catalog.Day(now), m.student)
		if err != nil {
			return err
		}
		if coach == "" {
			continue
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindSelfCompletionOpen, SubjectKind: notify.SubjectStudent, SubjectID: m.student, RelatedID: m.selfModule,
			Params: notify.Params{Before: number, After: m.title}}, coach); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// firstDay tells whoever was not told of the completions of the epoch, on the first day of the next one: the student and her coach, and her
// guardians, each with the state of now. The plans are locked in the order of their IDs first, so an entry that completes a set at
// the same moment either told them before or finds them told.
func (s *Service) firstDay(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM epoch_plans WHERE epoch_id = $1::uuid ORDER BY plan_id FOR UPDATE`, e.ID); err != nil {
		return err
	}
	list, err := completionsOf(ctx, tx, now, e, "")
	if err != nil {
		return err
	}
	b := notify.NewBatch("", now)
	told := false
	// The modules come ordered by student.
	for len(list) > 0 {
		student, n := list[0].student, 1
		for n < len(list) && list[n].student == student {
			n++
		}
		hers := list[:n]
		seen := heardOf(hers)
		list = list[n:]
		planID, before, err := s.lockPlan(ctx, tx, now, student, e.ID)
		if err != nil {
			return err
		}
		var knows []string
		if !before.student {
			if knows, err = tellStudentAndCoach(ctx, tx, b, now, planID, student, e, hers); err != nil {
				return err
			}
		}
		if !before.parents && len(seen) > 0 {
			if err := tellParents(ctx, tx, b, now, "", planID, student, e.ID, e.Number, openOf(seen), knows...); err != nil {
				return err
			}
		}
		told = told || !before.student || !before.parents
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	if !told {
		return nil
	}
	return progressChanged(ctx, tx, now, "", e.ID)
}
