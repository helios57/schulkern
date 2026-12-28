package plans

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Moving a student into another group or another offering of the same window (slice 2D.3; UJ-17.S37;
// REQ-CUST-ACAD-012; PROFILES §3, "Enrolment … moved by staff"): the school admin alone, with a reason that
// the audit row keeps. The plan keeps its state (a confirmed plan stays confirmed); the place she leaves goes
// to the waitlist as any freed place does; everyone concerned is told once, in the same transaction.

// MaxMessage is the longest message of a move.
const MaxMessage = 200

// moveTargets lists the offerings a participant of offeringID can be moved to: the other released groups of
// its module and the released offerings that overlap it in real time on its weekday, in the same epoch (no
// personal offering), the module's groups first. Only offerings the student sees (student_seen_offerings, her grid);
// without a student (the list of an offering) those that at least one of its confirmed participants sees.
func moveTargets(ctx context.Context, db querier, today time.Time, offeringID, studentID string) ([]*epochsv1.MoveTarget, error) {
	rows, err := db.Query(ctx, `
		WITH me AS (
		    SELECT o.offering_id, o.module_id, o.epoch_id, o.weekday,
		           coalesce(o.starts_at, fw.starts_at) AS s, coalesce(o.ends_at, lw.ends_at) AS e
		    FROM module_offerings o
		    LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		    LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		    WHERE o.offering_id = $1::uuid),
		movers AS (
		    SELECT pp.student_id FROM enrolments pe JOIN epoch_plans pp ON pp.plan_id = pe.plan_id
		    WHERE $2::text = '' AND pe.offering_id = $1::uuid AND pe.status = 'CONFIRMED' AND NOT pe.trial
		    UNION ALL SELECT nullif($2::text, '')::uuid WHERE $2::text <> ''),
		seen AS MATERIALIZED (
		    SELECT v.offering_id FROM me CROSS JOIN movers CROSS JOIN LATERAL student_seen_offerings(movers.student_id, ARRAY[me.epoch_id], $3::date) AS v(offering_id))
		SELECT x.offering_id::text, m.title || coalesce(' · ' || x.group_label, ''), coalesce(x.weekday, 0),
		       coalesce(to_char(coalesce(x.starts_at, xf.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(x.ends_at, xl.ends_at), 'HH24:MI'), ''),
		       (SELECT count(*) FROM enrolments c WHERE c.offering_id = x.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial)::integer,
		       coalesce(x.max_participants, 0)
		FROM me JOIN module_offerings x ON x.epoch_id = me.epoch_id AND x.offering_id <> me.offering_id
		JOIN modules m ON m.module_id = x.module_id
		LEFT JOIN time_windows xf ON xf.weekday = x.weekday AND xf.grid_id = x.grid_id AND xf.position = x.first_window
		LEFT JOIN time_windows xl ON xl.weekday = x.weekday AND xl.grid_id = x.grid_id AND xl.position = x.last_window
		WHERE x.status = 'RELEASED' AND x.personal_for_student_id IS NULL
		  AND x.offering_id IN (SELECT seen.offering_id FROM seen)
		  AND (x.module_id = me.module_id
		       OR (x.weekday = me.weekday AND coalesce(x.starts_at, xf.starts_at) < me.e AND me.s < coalesce(x.ends_at, xl.ends_at)))
		ORDER BY x.module_id <> me.module_id, x.weekday NULLS LAST, coalesce(x.starts_at, xf.starts_at) NULLS LAST, lower(m.title), x.group_label NULLS FIRST, x.offering_id`,
		offeringID, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.MoveTarget, error) {
		var t epochsv1.MoveTarget
		return &t, r.Scan(&t.OfferingId, &t.Title, &t.Weekday, &t.StartsAt, &t.EndsAt, &t.Enrolled, &t.MaxParticipants)
	})
}

// MoveEnrolment moves a confirmed student into another offering with the school admin's reason.
func (a *AdminService) MoveEnrolment(ctx context.Context, req *epochsv1.MoveEnrolmentRequest) (*epochsv1.MoveEnrolmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	source, student, target := req.GetOfferingId(), req.GetStudentId(), req.GetTargetOfferingId()
	reason, message := strings.TrimSpace(req.GetReason()), strings.TrimSpace(req.GetMessage())
	switch {
	case !isUUID(source) || !isUUID(student):
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	case !isUUID(target) || target == source:
		return nil, status.Error(codes.InvalidArgument, "target_offering_id")
	case reason == "" || utf8.RuneCountInString(reason) > MaxReason:
		return nil, status.Error(codes.InvalidArgument, "reason")
	case utf8.RuneCountInString(message) > MaxMessage:
		return nil, status.Error(codes.InvalidArgument, "message")
	}
	out := &epochsv1.MoveEnrolmentResponse{}
	err = a.s.command(ctx, p, req.GetIdempotencyKey(), "MoveEnrolment", out, func(tx pgx.Tx, now time.Time) error {
		// The lock order (lock.go): the plan, then both offerings in ID order, then the enrolment rows.
		if _, err := tx.Exec(ctx, `
			SELECT 1 FROM epoch_plans WHERE student_id = $2::uuid
			  AND epoch_id = (SELECT epoch_id FROM module_offerings WHERE offering_id = $1::uuid) FOR UPDATE`, source, student); err != nil {
			return err
		}
		if err := lockOfferings(ctx, tx, source, target); err != nil {
			return err
		}
		var planID, enrolment, title, module, epoch, sourcePersonal string
		var version int64
		err := tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, en.enrolment_id::text, m.title || coalesce(' · ' || o.group_label, ''), o.module_id::text, o.epoch_id::text,
			       coalesce(o.personal_for_student_id::text, ''), o.row_version
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid AND en.status = 'CONFIRMED' AND NOT en.trial
			  AND o.status = 'RELEASED' FOR UPDATE OF en`, source, student).Scan(&planID, &enrolment, &title, &module, &epoch, &sourcePersonal, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		if err := refuseWholeYear(ctx, tx, source, target); err != nil {
			return err
		}
		targets, err := moveTargets(ctx, tx, catalog.Day(now), source, student)
		if err != nil {
			return err
		}
		var to *epochsv1.MoveTarget
		for _, t := range targets {
			if t.OfferingId == target {
				to = t
			}
		}
		if to == nil {
			return status.Error(codes.NotFound, "target")
		}
		if to.MaxParticipants > 0 && to.Enrolled >= to.MaxParticipants {
			return status.Error(codes.FailedPrecondition, "target_full")
		}
		existing, state, err := held(ctx, tx, planID, target)
		if err != nil {
			return err
		}
		if state != "" && state != Cancelled && state != Rejected {
			return status.Error(codes.AlreadyExists, "enrolled")
		}
		// A place the draw gave her as the alternative of a waitlisted offering stays that alternative at the target:
		// the waitlist row points to it and it carries the same draw run, so a promotion leaves it as it would the original.
		var run string
		var quiet bool // what came with a copy stays unseen by the family at the new place too
		if err := tx.QueryRow(ctx, `SELECT coalesce(draw_run_id::text, ''), quiet FROM enrolments WHERE enrolment_id = $1::uuid`, enrolment).Scan(&run, &quiet); err != nil {
			return err
		}
		if run != "" {
			moved, err := tx.Exec(ctx, `
				UPDATE enrolments SET alternative_offering_id = $3::uuid, updated_at = $4, row_version = row_version + 1
				WHERE plan_id = $1::uuid AND status = 'WAITLISTED' AND alternative_offering_id = $2::uuid`, planID, source, target, now)
			if err != nil {
				return err
			}
			if moved.RowsAffected() == 0 {
				run = ""
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'MOVED', updated_at = $2,
			       row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, enrolment, now); err != nil {
			return err
		}
		// The warnings of the new place stay as the badge (a rule, a clash); the school admin's move confirms it.
		var targetModule, targetEpoch, personal string
		var targetVersion int64
		if err := tx.QueryRow(ctx, `SELECT module_id::text, epoch_id::text, coalesce(personal_for_student_id::text, ''), row_version
			FROM module_offerings WHERE offering_id = $1::uuid`, target).Scan(&targetModule, &targetEpoch, &personal, &targetVersion); err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, epoch)
		if err != nil {
			return err
		}
		rules, err := rulesFor(ctx, tx, student, targetModule, e, catalog.Day(now))
		if err != nil {
			return err
		}
		clash, err := clashes(ctx, tx, planID, target)
		if err != nil {
			return err
		}
		warnings := warningsOf(rules, clash, false)
		if warnings == nil {
			warnings = []string{}
		}
		if existing == "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO enrolments (plan_id, offering_id, status, warnings, entered_by, created_at, updated_at, draw_run_id, quiet)
				VALUES ($1::uuid, $2::uuid, 'CONFIRMED', $3, $4::uuid, $5, $5, NULLIF($6, '')::uuid, $7)`, planID, target, warnings, p.UserID, now, run, quiet)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE enrolments SET status = 'CONFIRMED', warnings = $2, trial = false, student_note = NULL, alternative_offering_id = NULL,
				       draw_position = NULL, draw_run_id = NULLIF($5, '')::uuid, cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL,
				       decision_comment = NULL, override_reason = NULL, override_by = NULL, override_at = NULL,
				       entered_by = $3::uuid, updated_at = $4, quiet = $6, row_version = row_version + 1
				WHERE enrolment_id = $1::uuid`, existing, warnings, p.UserID, now, run, quiet)
		}
		if err != nil {
			return err
		}
		// What she wrote into her week plan goes with her (REQ-CUST-ACAD-086); a text of an earlier time in the target goes.
		if _, err := tx.Exec(ctx, `DELETE FROM plan_texts t USING enrolments en WHERE en.enrolment_id = t.enrolment_id AND en.plan_id = $1::uuid AND en.offering_id = $2::uuid`,
			planID, target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plan_texts SET enrolment_id = (SELECT enrolment_id FROM enrolments WHERE plan_id = $1::uuid AND offering_id = $2::uuid)
			WHERE enrolment_id = $3::uuid`, planID, target, enrolment); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolmentMoved,
			SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: target, Field: "offering",
			Before: title, After: to.Title, Reason: reason}); err != nil {
			return err
		}
		// The place she left goes to the waitlist in lottery order (its own notices).
		if err := a.s.promoteBy(ctx, tx, now, p.UserID, source); err != nil {
			return err
		}
		if err := a.tellMoved(ctx, tx, now, p.UserID, student, source, target, title, to.Title, message); err != nil {
			return err
		}
		if err := offeringChanged(ctx, tx, now, source, module, epoch, sourcePersonal, version); err != nil {
			return err
		}
		if err := offeringChanged(ctx, tx, now, target, targetModule, targetEpoch, personal, targetVersion); err != nil {
			return err
		}
		out.Offering, err = a.roster(ctx, tx, p, now, source)
		return err
	})
	if err != nil {
		return nil, a.s.done("moving an enrolment", err)
	}
	if out.Offering, err = a.again(ctx, p, req.GetOfferingId(), out.Offering); err != nil {
		return nil, a.s.done("moving an enrolment", err)
	}
	return out, nil
}

// tellMoved tells the student, her guardians with custody or academic view, her coach and the teachers of both
// offerings once each (never the actor; quietFamily), and sends the live event of her plan to them and the office.
func (a *AdminService) tellMoved(ctx context.Context, tx pgx.Tx, now time.Time, actor, student, source, target, from, to, message string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT user_id::text FROM module_offering_teachers WHERE offering_id IN ($1::uuid, $2::uuid) ORDER BY 1`, source, target)
	if err != nil {
		return err
	}
	teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	everyone := append(circle, teachers...)
	hears, err := a.s.hearing(ctx, tx, now, student, target, everyone)
	if err != nil {
		return err
	}
	b := notify.NewBatch(actor, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindMoved, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: target,
		Params: notify.Params{Before: from, After: to, Message: message}}, hears...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range everyone {
		if sc := events.UserScope(u); !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return planChanged(ctx, tx, now, scopes, student)
}
