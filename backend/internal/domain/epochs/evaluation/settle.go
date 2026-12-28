package evaluation

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// ProgressEventType is the live event when the notices of an epoch went out (the office and every teacher; IDs only).
const ProgressEventType = "schulkern.epochs.v1.CompletionProgressChanged"

// Settle tells the student and her coach, once per plan, that the completions of the epoch are recorded: when every module of the epoch
// has a status other than *Bitte abmelden* and they were not told before; a student on a feedback level has no completions and gets no
// notice. An entry and a removal that may complete the set call it in
// their transaction, after they wrote; the plan row is locked, so of two entries at the same moment the second one sees the first.
// The batch carries the actor, who is never told.
func Settle(ctx context.Context, tx pgx.Tx, batch *notify.Batch, now time.Time, planID string) error {
	var student, epoch string
	var told bool
	if err := tx.QueryRow(ctx, `
		SELECT student_id::text, epoch_id::text, completions_notified_at IS NOT NULL FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID).
		Scan(&student, &epoch, &told); err != nil {
		return err
	}
	if told {
		return nil
	}
	e, err := catalog.Find(ctx, tx, epoch)
	if err != nil {
		return err
	}
	list, err := completionsOf(ctx, tx, now, e, student)
	if err != nil {
		return err
	}
	if len(list) == 0 || openOf(list) > 0 {
		return nil
	}
	if _, err := tellStudentAndCoach(ctx, tx, batch, now, planID, student, e, list); err != nil {
		return err
	}
	return progressChanged(ctx, tx, now, student, epoch)
}

// SettleAlone is Settle with a batch of its own, for a change that has none at hand.
func SettleAlone(ctx context.Context, tx pgx.Tx, actor string, now time.Time, planID string) error {
	b := notify.NewBatch(actor, now)
	if err := Settle(ctx, tx, b, now, planID); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// doneNotice is the notice that the completions of an epoch are recorded, with the number of those still open ("" for none).
func doneNotice(student, epoch string, number, open int) notify.Notice {
	n := notify.Notice{Kind: KindCompletionsDone, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: epoch,
		Params: notify.Params{Before: strconv.Itoa(number)}}
	if open > 0 {
		n.Params.After = strconv.Itoa(open)
	}
	return n
}

// tellStudentAndCoach writes the notice to the student and her coach (catalog.CoachFor), marks the plan and returns whom it told. The student
// hears of the modules she knows (seenOf): how many of those are open, and nothing while she knows none.
func tellStudentAndCoach(ctx context.Context, tx pgx.Tx, batch *notify.Batch, now time.Time, planID, student string, e catalog.Epoch, list []module) ([]string, error) {
	coach, err := catalog.CoachFor(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return nil, err
	}
	var herself string
	if err := tx.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, student).Scan(&herself); err != nil {
		return nil, err
	}
	var to []string
	seen := seenOf(list)
	for _, n := range []struct {
		user string
		open int
		skip bool
	}{{herself, openOf(seen), len(seen) == 0}, {coach, openOf(list), false}} {
		if n.user == "" || n.skip {
			continue
		}
		if _, err := batch.Add(ctx, tx, doneNotice(student, e.ID, e.Number, n.open), n.user); err != nil {
			return nil, err
		}
		to = append(to, n.user)
	}
	_, err = tx.Exec(ctx, `UPDATE epoch_plans SET completions_notified_at = $2 WHERE plan_id = $1::uuid`, planID, now)
	return to, err
}

// guardian is a guardian *Eltern benachrichtigen* tells.
type guardian struct{ user, name string }

// guardiansOf reads the guardians of a student with custody or academic view, never an information-only one, who have an account.
func guardiansOf(ctx context.Context, db catalog.DB, now time.Time, student string) ([]guardian, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name
		FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view) AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		  AND u.status <> 'NOT_INVITED'
		ORDER BY u.last_name, u.first_name, u.user_id`, student, dayText(catalog.Day(now)))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g guardian, err error) { err = r.Scan(&g.user, &g.name); return })
}

// tellParents writes the notice to the guardians and marks the plan with who told them ("" for the server). skip are people who have
// the notice already (a coach who is a guardian of her coachee).
func tellParents(ctx context.Context, tx pgx.Tx, batch *notify.Batch, now time.Time, by, planID, student, epoch string, number, open int, skip ...string) error {
	list, err := guardiansOf(ctx, tx, now, student)
	if err != nil {
		return err
	}
	var to []string
	for _, g := range list {
		if !slices.Contains(skip, g.user) {
			to = append(to, g.user)
		}
	}
	if _, err := batch.Add(ctx, tx, doneNotice(student, epoch, number, open), to...); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE epoch_plans SET parents_notified_at = $2, parents_notified_by = NULLIF($3, '')::uuid WHERE plan_id = $1::uuid`, planID, now, by)
	return err
}

// progressChanged sends the live event; an empty student stands for every student of the epoch.
func progressChanged(ctx context.Context, tx pgx.Tx, now time.Time, student, epoch string) error {
	payload, err := proto.Marshal(&epochsv1.CompletionProgressChanged{StudentId: student, EpochId: epoch})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: ProgressEventType,
		EntityID: epoch, RowVersion: now.UnixMicro(), Payload: payload})
}
