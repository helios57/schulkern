package special

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
)

// settle frees the places of the children a special day holds for on no day of their offering any more (another class or level, not at the school), and gives
// each to the first who waits. It tells whether anything changed. Once it is released, she and her parents hear that the place is gone; told are the children who
// hear of the change another way. The special day is locked.
func settle(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day, told []string) (bool, error) {
	type place struct{ offering, student string }
	lost, err := all(ctx, tx, func(r pgx.CollectableRow) (p place, err error) { return p, r.Scan(&p.offering, &p.student) }, `
		DELETE FROM special_enrolments en USING special_offerings o WHERE o.offering_id = en.offering_id AND o.special_day_id = $1::uuid
		AND NOT EXISTS (SELECT 1 FROM special_offering_days x WHERE x.offering_id = en.offering_id AND special_day_rank($1::uuid, en.student_id, x.day) IS NOT NULL)
		RETURNING en.offering_id::text, en.student_id::text`, d.id)
	if err != nil || len(lost) == 0 {
		return false, err
	}
	seen := map[string]bool{}
	for _, p := range lost {
		o, err := findOffering(ctx, tx, p.offering)
		if err != nil {
			return false, err
		}
		if !slices.Contains(told, p.student) {
			if err := tellPlace(ctx, tx, now, b, d, o, p.student, placeRemoved, false); err != nil {
				return false, err
			}
		}
		if !seen[o.id] {
			if err := promote(ctx, tx, now, b, d, o); err != nil {
				return false, err
			}
		}
		seen[o.id] = true
	}
	return true, nil
}

// PhonesChanged implements people.ContactObserver.
func (s *Service) PhonesChanged(context.Context, pgx.Tx, time.Time, string) error { return nil }

// PeopleChanged implements people.ContactObserver: the class or the level of a child changed, or her enrolment; or somebody who stands in may have left.
func (s *Service) PeopleChanged(ctx context.Context, tx pgx.Tx, now time.Time, who ...string) error {
	var child, standsIn bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = ANY($1::uuid[])), EXISTS (SELECT 1 FROM offering_covers WHERE substitute_id = ANY($1::uuid[]))
		OR EXISTS (SELECT 1 FROM day_substitutions s JOIN staff_members m USING (member_id) WHERE m.user_id = ANY($1::uuid[]))`, who).
		Scan(&child, &standsIn); err != nil {
		return err
	}
	switch {
	case child:
		return settleAll(ctx, tx, now, "")
	case standsIn:
		return covers.SettleNow(ctx, tx, now, "")
	}
	return nil
}

// YearMoved follows the changed days of a school year: a child whose enrolment ends before a special day gives her place back.
func YearMoved(ctx context.Context, tx pgx.Tx, m people.YearMove, _ bool) error {
	return settleAll(ctx, tx, m.At, m.ActorID)
}

// settleAll settles every special day that is not over. All are locked, in the order of their IDs: an enrolment that is entered at this moment holds the
// lock of its special day, so it is seen here, or it sees the change.
func settleAll(ctx context.Context, tx pgx.Tx, now time.Time, actor string) error {
	days, err := all(ctx, tx, scanDay, selectDay+`WHERE d.last_day >= $1::date ORDER BY d.special_day_id FOR UPDATE OF d`, command.ISO(command.Today(now)))
	if err != nil || len(days) == 0 {
		return err
	}
	b := notify.NewBatch(actor, now)
	for _, d := range days {
		moved, err := settle(ctx, tx, now, b, d, nil)
		if err != nil {
			return err
		}
		covered, err := covers.Settle(ctx, tx, now, b, d.covers())
		if err != nil {
			return err
		}
		if moved || covered {
			if err := changed(ctx, tx, now, d); err != nil {
				return err
			}
		}
	}
	return b.Close(ctx, tx)
}
