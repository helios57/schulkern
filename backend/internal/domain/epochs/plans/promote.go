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

// promoteBy gives the places a drawn offering has free to the first waitlisted students in lottery order, those of the grades with
// priority before the others
// (slice 2B.6; DATA-MODEL §4, "Places"): CONFIRMED in the transaction that freed the place. A student the
// draw had enrolled in the alternative she named leaves it (cancel_reason PROMOTED), which frees a place
// there in turn. The family, the coach and the teachers of both offerings are told, never actor, whose change freed the
// places ("" for none).
func (s *Service) promoteBy(ctx context.Context, tx pgx.Tx, now time.Time, actor, offeringID string) error {
	// The places of a whole-year series are the series' places: its waitlist moves up as a whole (slice 2D.24).
	if seriesID, whole, err := seriesFlag(ctx, tx, offeringID); err != nil {
		return err
	} else if whole {
		return s.promoteSeries(ctx, tx, now, actor, seriesID)
	}
	var max, taken int
	var title, module, epoch, personal, run string
	var version int64
	err := tx.QueryRow(ctx, `
		SELECT coalesce(o.max_participants, 0), (SELECT count(*) FROM enrolments c WHERE c.offering_id = o.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial)::integer,
		       m.title || coalesce(' · ' || o.group_label, ''), o.module_id::text, o.epoch_id::text, coalesce(o.personal_for_student_id::text, ''),
		       o.row_version, coalesce((SELECT draw_run_id::text FROM draw_runs d WHERE d.offering_id = o.offering_id), '')
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED' FOR UPDATE OF o`, offeringID).Scan(&max, &taken, &title, &module, &epoch, &personal, &version, &run)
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
	for {
		// Counted again each round: the promotion of the place she leaves can fill this offering in turn.
		if err := tx.QueryRow(ctx, `SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, offeringID).Scan(&taken); err != nil {
			return err
		}
		if taken >= max {
			break
		}
		var enrolment, plan, student, alternative string
		err := tx.QueryRow(ctx, `
			SELECT en.enrolment_id::text, pl.plan_id::text, pl.student_id::text, coalesce(en.alternative_offering_id::text, '')
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.offering_id = $1::uuid AND en.status = 'WAITLISTED'
			ORDER BY stands_behind(en.offering_id, en.plan_id), coalesce(en.draw_position, 2147483647), en.enrolment_id LIMIT 1 FOR UPDATE OF en`, offeringID).Scan(&enrolment, &plan, &student, &alternative)
		if err == pgx.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CONFIRMED', draw_position = NULL, alternative_offering_id = NULL, updated_at = $2,
			       row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, enrolment, now); err != nil {
			return err
		}
		left := ""
		if alternative != "" {
			// The place the draw gave her in the alternative goes back.
			if err := tx.QueryRow(ctx, `
				UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $4, cancel_reason = 'PROMOTED', updated_at = $4, row_version = row_version + 1
				WHERE plan_id = $1::uuid AND offering_id = $2::uuid AND status = 'CONFIRMED' AND draw_run_id = NULLIF($3, '')::uuid
				RETURNING offering_id::text`, plan, alternative, run, now).Scan(&left); err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		b := notify.NewBatch(actor, now)
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
		if err != nil {
			return err
		}
		// The teachers of the offering she enters and of the alternative she leaves (UJ-17.S41).
		entered := []string{offeringID}
		if left != "" {
			entered = append(entered, left)
		}
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = ANY($1::uuid[]) ORDER BY user_id`, entered)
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
		if left != "" {
			if err := s.promoteBy(ctx, tx, now, actor, left); err != nil {
				return err
			}
		}
	}
	return offeringChanged(ctx, tx, now, offeringID, module, epoch, personal, version)
}
