package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// Promote is promoteBy for a change of the offering itself (offerings.Places, slice 2D.3): a raised maximum, or
// none any more, gives the new places to the waitlist.
func (s *Service) Promote(ctx context.Context, tx pgx.Tx, now time.Time, actor, offeringID string) error {
	return s.promoteBy(ctx, tx, now, actor, offeringID)
}

// promoteBy gives the places a drawn offering has free to the first waitlisted students in lottery order (slice 2B.6; DATA-MODEL §4, "Places"): CONFIRMED in the transaction that freed the
// place. The family, the coach and the teachers of the offering are told, never actor, whose change freed the places ("" for none).
func (s *Service) promoteBy(ctx context.Context, tx pgx.Tx, now time.Time, actor, offeringID string) error {
	var max, taken int
	var title, module, epoch, personal string
	var version int64
	err := tx.QueryRow(ctx, `
		SELECT coalesce(o.max_participants, 0), places_taken(o.offering_id, NULL),
		       m.title || coalesce(' · ' || o.group_label, ''), o.module_id::text, o.epoch_id::text, coalesce(o.personal_for_student_id::text, ''), o.row_version
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED' FOR UPDATE OF o`, offeringID).Scan(&max, &taken, &title, &module, &epoch, &personal, &version)
	if err != nil {
		return err
	}
	if max == 0 {
		// Without a maximum (it was taken away) every waitlisted student has a place.
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, offeringID).Scan(&waiting); err != nil {
			return err
		}
		if waiting == 0 {
			return nil
		}
		max = taken + waiting
	}
	if ran, err := decided(ctx, tx, offeringID, now); err != nil || !ran {
		return err
	}
	for ; taken < max; taken++ {
		var enrolment, student string
		err := tx.QueryRow(ctx, `
			SELECT en.enrolment_id::text, pl.student_id::text
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.offering_id = $1::uuid AND en.status = 'WAITLISTED'
			ORDER BY coalesce(en.draw_position, 2147483647), en.enrolment_id LIMIT 1 FOR UPDATE OF en`, offeringID).Scan(&enrolment, &student)
		if err == pgx.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CONFIRMED', draw_position = NULL, updated_at = $2,
			       row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, enrolment, now); err != nil {
			return err
		}
		b := notify.NewBatch(actor, now)
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, offeringID)
		if err != nil {
			return err
		}
		teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		to, err := s.hearing(ctx, tx, now, student, offeringID, append(circle, teachers...))
		if err != nil {
			return err
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindPromoted, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offeringID,
			Params: notify.Params{After: title}}, to...); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
	}
	return offeringChanged(ctx, tx, now, offeringID, module, epoch, personal, version)
}
