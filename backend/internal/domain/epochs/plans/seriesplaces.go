package plans

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
)

// The places of a whole-year series (slice 2D.24; REQ-CUST-ACAD-047; UJ-15.S43, UJ-14.S30, E27, E28; ADR-27): one maximum for every
// offering, one draw for the whole series, and from then on places that are free in every offering whose epoch has not ended or
// not at all, so nobody holds a place in only some epochs.

// The notices of a whole-year series (slice 2D.24): an offering of a later epoch joined it (KindSeriesAdded: Params.Before the
// module, After the epoch's number, Subject the time as "weekday start end"), staff removed a student from one epoch of it
// (KindSeriesEpochRemoved as KindSeriesRemoved, Before the epoch), and the mark was cleared, an offering left or the series was
// dissolved while students were enrolled (KindSeriesLoosened: Before the module, After the epochs the student stays in, Subject
// "left" for an offering that left; KindSeriesLoosenedStaff for the teachers: Before the module, After the number of students).
const (
	KindSeriesAdded         = "epochs.series_added"
	KindSeriesEpochRemoved  = "epochs.series_epoch_removed"
	KindSeriesLoosened      = "epochs.series_loosened"
	KindSeriesLoosenedStaff = "epochs.series_loosened_staff"
	subjectLeft             = "left"
	activeStates            = `('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')`
	maxPosition             = 2147483647
)

// stringsOf runs a query that returns one text per row.
func stringsOf(ctx context.Context, db querier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// limitedSeries is the whole-year series of an offering that has a maximum ("" for any other offering): its places are the
// series' places.
func limitedSeries(ctx context.Context, db querier, offeringID string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT o.series_id::text FROM module_offerings o JOIN offering_series s ON s.series_id = o.series_id
		WHERE o.offering_id = $1::uuid AND s.whole_year AND o.max_participants > 0`, offeringID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// seriesPlaces is what a new or accepted enrolment of a student needs to know of the places of her series.
type seriesPlaces struct {
	settled bool
	// free: every offering whose epoch has not ended has a place for her (her own confirmed enrolments do not count against her).
	free bool
	// last is the end of the series' waitlist without her; own is her place on it (0 for none).
	last, own int
}

// placesOf reads the places of the series for the student ("" for none).
func placesOf(ctx context.Context, db querier, now time.Time, seriesID, student string) (p seriesPlaces, err error) {
	err = db.QueryRow(ctx, `
		SELECT s.settled_at IS NOT NULL,
		       NOT EXISTS (SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		                   WHERE o.series_id = s.series_id AND o.status = 'RELEASED' AND o.max_participants > 0 AND upper(e.active_period) > $2::date
		                     AND (SELECT count(*) FROM enrolments c JOIN epoch_plans cp ON cp.plan_id = c.plan_id
		                          WHERE c.offering_id = o.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial
		                            AND cp.student_id <> $3::uuid) >= o.max_participants),
		       coalesce((SELECT max(w.draw_position) FROM enrolments w JOIN epoch_plans wp ON wp.plan_id = w.plan_id
		                 JOIN module_offerings wo ON wo.offering_id = w.offering_id
		                 WHERE wo.series_id = s.series_id AND w.status = 'WAITLISTED' AND wp.student_id <> $3::uuid), 0)::integer,
		       coalesce((SELECT min(w.draw_position) FROM enrolments w JOIN epoch_plans wp ON wp.plan_id = w.plan_id
		                 JOIN module_offerings wo ON wo.offering_id = w.offering_id
		                 WHERE wo.series_id = s.series_id AND w.status = 'WAITLISTED' AND wp.student_id = $3::uuid), 0)::integer
		FROM offering_series s WHERE s.series_id = $1::uuid`, seriesID, catalog.Day(now).Format(time.DateOnly), student).
		Scan(&p.settled, &p.free, &p.last, &p.own)
	return p, err
}

// afterDrawSeries is the state of a place asked for in a whole-year series with a maximum: REQUESTED until its one draw ran;
// after it CONFIRMED when every offering has a free place, else WAITLISTED at the end of the series' waitlist (the position
// is returned). The same answer for every offering of the series, whichever order they are saved in.
func afterDrawSeries(ctx context.Context, db querier, now time.Time, seriesID, student string) (string, int, error) {
	p, err := placesOf(ctx, db, now, seriesID, student)
	switch {
	case err != nil:
		return "", 0, err
	case !p.settled:
		return Requested, 0, nil
	case p.free:
		return Confirmed, 0, nil
	case p.own > 0:
		return Waitlisted, p.own, nil
	default:
		return Waitlisted, p.last + 1, nil
	}
}

// seriesOffering is an offering of a series that a command works on.
type seriesOffering struct {
	id, module, epoch, personal string
	number                      int
	max                         int
	version                     int64
}

// lockSeriesOfferings locks the released offerings of the series in offering_id order and reads them.
func lockSeriesOfferings(ctx context.Context, tx pgx.Tx, seriesID string) ([]seriesOffering, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.offering_id::text, o.module_id::text, o.epoch_id::text, coalesce(o.personal_for_student_id::text, ''), e.number::integer,
		       coalesce(o.max_participants, 0), o.row_version
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.series_id = $1::uuid AND o.status = 'RELEASED' ORDER BY o.offering_id FOR UPDATE OF o`, seriesID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o seriesOffering, err error) {
		err = r.Scan(&o.id, &o.module, &o.epoch, &o.personal, &o.number, &o.max, &o.version)
		return o, err
	})
}

// promoteSeries moves the waitlist of a whole-year series up (slice 2D.24): the first waitlisted student in the series' order
// (the grades with priority first, then her place in the lottery) is CONFIRMED in all its offerings when every offering whose epoch has not ended has a free place for
// her, one after the other until none does. A student whose enrolment in the series still waits as PENDING is skipped until it
// is decided, so no year is split; a place freed in one epoch only stays free for that epoch. A series without a maximum
// (it was taken away) confirms everyone. Before the draw nobody is promoted. The family, the coach and the teachers of the
// offerings are told, never actor.
func (s *Service) promoteSeries(ctx context.Context, tx pgx.Tx, now time.Time, actor, seriesID string) error {
	var whole, settled bool
	var max int
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(s.whole_year, false), s.settled_at IS NOT NULL, coalesce((SELECT max(o.max_participants) FROM module_offerings o WHERE o.series_id = s.series_id), 0)::integer
		FROM (SELECT 1) one LEFT JOIN offering_series s ON s.series_id = $1::uuid`, seriesID).Scan(&whole, &settled, &max); err != nil || !whole {
		return err
	}
	if max > 0 && !settled {
		return nil
	}
	members, err := lockSeriesOfferings(ctx, tx, seriesID)
	if err != nil {
		return err
	}
	day := catalog.Day(now).Format(time.DateOnly)
	touched := map[string]bool{}
	for {
		candidates, err := stringsOf(ctx, tx, `
			SELECT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
			WHERE o.series_id = $1::uuid AND upper(e.active_period) > $2::date AND en.status IN ('WAITLISTED', 'REQUESTED')
			  AND (NOT EXISTS (SELECT 1 FROM enrolments pe JOIN epoch_plans pp ON pp.plan_id = pe.plan_id
			                         JOIN module_offerings po ON po.offering_id = pe.offering_id
			                         WHERE po.series_id = $1::uuid AND pp.student_id = pl.student_id AND pe.status = 'PENDING'))
			GROUP BY pl.student_id ORDER BY bool_or(stands_behind(en.offering_id, en.plan_id)), min(coalesce(en.draw_position, `+fmt.Sprint(maxPosition)+`)), pl.student_id`, seriesID, day)
		if err != nil {
			return err
		}
		promoted := false
		for _, student := range candidates {
			if max > 0 {
				p, err := placesOf(ctx, tx, now, seriesID, student)
				if err != nil {
					return err
				}
				if !p.free {
					continue
				}
			}
			if err := s.promoteStudent(ctx, tx, now, actor, seriesID, student, touched); err != nil {
				return err
			}
			promoted = true
			break
		}
		if !promoted {
			break
		}
	}
	for _, o := range members {
		if touched[o.id] {
			if err := offeringChanged(ctx, tx, now, o.id, o.module, o.epoch, o.personal, o.version); err != nil {
				return err
			}
		}
	}
	return nil
}

// promoteStudent confirms the student's waiting enrolments in the series' offerings whose epoch has not ended and tells her people.
func (s *Service) promoteStudent(ctx context.Context, tx pgx.Tx, now time.Time, actor, seriesID, student string, touched map[string]bool) error {
	ids, err := stringsOf(ctx, tx, `
		UPDATE enrolments en SET status = 'CONFIRMED', draw_position = NULL, alternative_offering_id = NULL, updated_at = $3,
		       row_version = en.row_version + 1
		FROM epoch_plans pl, module_offerings o, epochs e
		WHERE pl.plan_id = en.plan_id AND pl.student_id = $2::uuid AND o.offering_id = en.offering_id AND o.series_id = $1::uuid
		  AND e.epoch_id = o.epoch_id AND upper(e.active_period) > $4::date AND en.status IN ('WAITLISTED', 'REQUESTED')
		RETURNING en.offering_id::text`, seriesID, student, now, catalog.Day(now).Format(time.DateOnly))
	if err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range ids {
		touched[id] = true
	}
	title, err := titleOf(ctx, tx, ids[0])
	if err != nil {
		return err
	}
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	teachers, err := stringsOf(ctx, tx, `SELECT DISTINCT user_id::text FROM module_offering_teachers WHERE offering_id = ANY($1::uuid[]) ORDER BY 1`, ids)
	if err != nil {
		return err
	}
	to, err := s.hearing(ctx, tx, now, student, ids[0], append(circle, teachers...))
	if err != nil {
		return err
	}
	b := notify.NewBatch(actor, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindPromoted, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: ids[0],
		Params: notify.Params{After: title}}, to...); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// drawSeries runs the one draw of every whole-year series with a maximum whose draw is due at the close of this epoch's window
// (slice 2D.24; REQ-CUST-ACAD-047; UJ-15.S43): the earliest enrolment window among the series' epochs that had not closed
// when it got the maximum. The requests (REQUESTED in any offering of it) are ordered by sha256(seed ‖ first offering ‖ student)
// with the seed of this epoch and the offering of the series' earliest epoch; the places are the fewest any offering has free
// for the series, the first students are CONFIRMED and the others WAITLISTED in that order, each in every offering at once.
// Requests that fit are confirmed without a lottery and a run. One result notice per student; a student left without a place also
// tells her coach.
func (s *Service) drawSeries(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	due, err := stringsOf(ctx, tx, `
		SELECT s.series_id::text FROM offering_series s
		WHERE s.whole_year AND s.max_set_at IS NOT NULL AND s.settled_at IS NULL
		  AND EXISTS (SELECT 1 FROM module_offerings o WHERE o.series_id = s.series_id AND o.epoch_id = $1::uuid)
		  AND $1::uuid = (SELECT x.epoch_id FROM module_offerings xo JOIN epochs x ON x.epoch_id = xo.epoch_id
		                  WHERE xo.series_id = s.series_id AND upper(x.enrolment_window) > s.max_set_at
		                  ORDER BY upper(x.enrolment_window), x.number LIMIT 1)
		ORDER BY s.series_id`, e.ID)
	if err != nil {
		return err
	}
	for _, id := range due {
		if err := s.drawOneSeries(ctx, tx, now, e, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) drawOneSeries(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch, seriesID string) error {
	members, err := lockSeriesOfferings(ctx, tx, seriesID)
	if err != nil {
		return err
	}
	// The offerings are locked before the series row, like every command that changes the series' maximum; due is read again under the lock.
	var due bool
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT max_set_at IS NOT NULL AND settled_at IS NULL FROM offering_series WHERE series_id = $1::uuid FOR UPDATE), false)`, seriesID).Scan(&due); err != nil || !due {
		return err
	}
	first := slices.MinFunc(members, func(a, b seriesOffering) int { return a.number - b.number })
	day := catalog.Day(now).Format(time.DateOnly)
	// The rule of the first offering holds for the whole series (REQ-CUST-ACAD-090).
	ids := []string{first.id}
	for _, m := range members {
		if m.id != first.id {
			ids = append(ids, m.id)
		}
	}
	priority, err := keepPriority(ctx, tx, ids...)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT en.enrolment_id::text, en.offering_id::text, pl.student_id::text, stands_behind(en.offering_id, en.plan_id)
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id
		WHERE o.series_id = $1::uuid AND en.status = 'REQUESTED' ORDER BY en.enrolment_id FOR UPDATE OF en`, seriesID)
	if err != nil {
		return err
	}
	type req struct {
		enrolment, offering, student string
		behind                       bool
	}
	reqs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (q req, err error) {
		err = r.Scan(&q.enrolment, &q.offering, &q.student, &q.behind)
		return q, err
	})
	if err != nil {
		return err
	}
	var students []string
	for _, q := range reqs {
		if !slices.Contains(students, q.student) {
			students = append(students, q.student)
		}
	}
	// The places: what the fullest offering whose epoch has not ended leaves free.
	var places int
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(min(o.max_participants - (SELECT count(*) FROM enrolments c WHERE c.offering_id = o.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial)), 0)::integer
		FROM module_offerings o JOIN epochs x ON x.epoch_id = o.epoch_id
		WHERE o.series_id = $1::uuid AND o.status = 'RELEASED' AND o.max_participants > 0 AND upper(x.active_period) > $2::date`, seriesID, day).Scan(&places); err != nil {
		return err
	}
	places = max(0, places)
	title, err := titleOf(ctx, tx, first.id)
	if err != nil {
		return err
	}
	order := students
	run := ""
	behind, wentTo := map[string]bool{}, ""
	if len(students) > places {
		for _, q := range reqs {
			behind[q.student] = q.behind
		}
		order = priorityFirst(Lottery(e.DrawSeed, first.id, students), behind)

		if wentTo, err = wentFirst(ctx, tx, order, places, behind, priority); err != nil {
			return err
		}
		sum := sha256.New()
		sum.Write([]byte(first.id))
		for i, st := range order {
			if i < places {
				sum.Write([]byte("\n" + st + ":C"))
			} else {
				sum.Write([]byte("\n" + st + ":W"))
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256, series_id)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::uuid) RETURNING draw_run_id::text`,
			e.ID, first.id, now, len(order), places, hex.EncodeToString(sum.Sum(nil)), seriesID).Scan(&run); err != nil {
			return err
		}
		won := min(places, len(order))
		counts, _ := json.Marshal(map[string]any{"offering": title, "requests": len(order), "confirmed": won, "waitlisted": len(order) - won})
		if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.DrawRun, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			RelatedID: first.id, Field: "draw", After: string(counts)}); err != nil {
			return err
		}
	}
	b := notify.NewBatch("", now)
	for i, st := range order {
		state, outcome := Confirmed, outcomeConfirmed
		if i >= places {
			state, outcome = Waitlisted, outcomeWaitlisted
		}
		for _, q := range reqs {
			if q.student != st {
				continue
			}
			if _, err := tx.Exec(ctx, `
				UPDATE enrolments SET status = $2, draw_run_id = NULLIF($3, '')::uuid, draw_position = NULLIF($4, 0), updated_at = $5, row_version = row_version + 1
				WHERE enrolment_id = $1::uuid`, q.enrolment, state, run, positionOf(run, i), now); err != nil {
				return err
			}
		}
		switch {
		case run == "":
			if err := s.tellFits(ctx, tx, b, now, st, first.id, title); err != nil {
				return err
			}
		case outcome == outcomeConfirmed:
			if err := s.tellFamily(ctx, tx, b, now, st, first.id, outcome, title, "", ""); err != nil {
				return err
			}
		default:
			hers := ""
			if behind[st] {
				hers = wentTo
			}
			if err := s.tellUnplaced(ctx, tx, b, now, st, first.id, title, hers); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE offering_series SET settled_at = $2, updated_at = $2 WHERE series_id = $1::uuid`, seriesID, now); err != nil {
		return err
	}
	for _, o := range members {
		if err := offeringChanged(ctx, tx, now, o.id, o.module, o.epoch, o.personal, o.version); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// positionOf is the lottery position written to an enrolment: the place in the order of a draw run, none without a lottery.
func positionOf(run string, i int) int {
	if run == "" {
		return 0
	}
	return i + 1
}

// JoinSeries enrols every student of a whole-year series in an offering that joined it (offerings.Places, slice 2D.24;
// REQ-CUST-ACAD-047; UJ-14.S30): in the state of her series enrolment (the latest epoch's one that is not pending; her place on
// the waitlist stays the same; a student whose series enrolments all wait as PENDING is skipped, and so is one whose enrolment in the
// series' last epoch is CANCELLED or REJECTED: she was removed from the series from an epoch on), entered by p; a clash it causes is only the warning CLASH. One audit row per enrolment; the
// student's family and coach are told, never p, and the plan reaches the people who read it live.
func (s *Service) JoinSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, seriesID, offeringID string) error {
	var epoch string
	var number int
	if err := tx.QueryRow(ctx, `SELECT o.epoch_id::text, e.number::integer FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.offering_id = $1::uuid`,
		offeringID).Scan(&epoch, &number); err != nil {
		return err
	}
	students, err := stringsOf(ctx, tx, `
		SELECT DISTINCT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		WHERE o.series_id = $1::uuid AND o.offering_id <> $2::uuid AND en.status IN `+activeStates+`
		AND student_sees_offering(pl.student_id, $2::uuid, $3::date)
		AND coalesce((SELECT en2.status FROM enrolments en2 JOIN epoch_plans pl2 ON pl2.plan_id = en2.plan_id
			JOIN module_offerings o2 ON o2.offering_id = en2.offering_id JOIN epochs e2 ON e2.epoch_id = o2.epoch_id
			WHERE o2.series_id = o.series_id AND o2.offering_id <> $2::uuid AND pl2.student_id = pl.student_id
			ORDER BY e2.number DESC LIMIT 1), '') NOT IN ('CANCELLED', 'REJECTED') ORDER BY 1`, seriesID, offeringID, catalog.Day(now).Format(time.DateOnly))
	if err != nil || len(students) == 0 {
		return err
	}
	off, err := offerings.Get(ctx, tx, now, p, offeringID)
	if err != nil {
		return err
	}
	title := off.ModuleTitle
	if g := off.Fields.GetGroupLabel(); g != "" {
		title += " · " + g
	}
	when := ""
	if f := off.Fields; !f.NoFixedTime && f.Weekday > 0 && off.StartsAt != "" {
		when = fmt.Sprintf("%d %s %s", f.Weekday, off.StartsAt, off.EndsAt)
	}
	b := notify.NewBatch(p.UserID, now)
	teachers, err := teachersOf(ctx, tx, offeringID)
	if err != nil {
		return err
	}
	for _, student := range students {
		state, position, err := seriesState(ctx, tx, now, seriesID, student)
		if err != nil {
			return err
		}
		if state == "" {
			continue // her series enrolments all wait as PENDING: she joins after the acceptance
		}
		planID, err := planFor(ctx, tx, now, student, epoch)
		if err != nil {
			return err
		}
		var warnings []string
		if clash, err := clashes(ctx, tx, planID, offeringID); err != nil {
			return err
		} else if clash {
			warnings = []string{WarnClash}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, warnings, draw_position, entered_by, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, 0), $6::uuid, $7, $7)
			ON CONFLICT (plan_id, offering_id) DO UPDATE SET status = EXCLUDED.status, warnings = EXCLUDED.warnings, trial = false,
			       student_note = NULL, alternative_offering_id = NULL, draw_position = EXCLUDED.draw_position, draw_run_id = NULL,
			       cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL, decision_comment = NULL,
			       entered_by = EXCLUDED.entered_by, updated_at = EXCLUDED.updated_at, row_version = enrolments.row_version + 1`,
			planID, offeringID, state, append([]string{}, warnings...), position, p.UserID, now); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolledOnBehalf,
			SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offeringID, Field: "offering", After: title}); err != nil {
			return err
		}
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
		if err != nil {
			return err
		}
		to, err := s.hearing(ctx, tx, now, student, offeringID, circle)
		if err != nil {
			return err
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindSeriesAdded, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offeringID,
			Params: notify.Params{Before: off.ModuleTitle, After: fmt.Sprint(number), Subject: when}}, to...); err != nil {
			return err
		}
		scopes := []string{events.ScopeOffice}
		for _, u := range append(slices.Clone(circle), teachers...) {
			if sc := events.UserScope(u); !contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
		if err := planChanged(ctx, tx, now, scopes, student); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// seriesState is the state a student's enrolment in an offering that joined her series takes: the one of her enrolment in the
// latest epoch of it that is not pending, with her place on the waitlist; "" when all of hers wait as PENDING (she joins after
// the acceptance).
func seriesState(ctx context.Context, tx pgx.Tx, now time.Time, seriesID, student string) (string, int, error) {
	var state string
	var position int
	err := tx.QueryRow(ctx, `
		SELECT en.status, coalesce(en.draw_position, 0) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.series_id = $1::uuid AND pl.student_id = $2::uuid AND en.status IN ('REQUESTED', 'CONFIRMED', 'WAITLISTED')
		ORDER BY e.number DESC LIMIT 1`, seriesID, student).Scan(&state, &position)
	if err == nil {
		return state, position, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", 0, err
	}
	return "", 0, nil
}

// SeriesLoosened tells the students enrolled in a whole-year series that their enrolments stay as plain ones (offerings.Places,
// slice 2D.24; REQ-CUST-ACAD-047; UJ-14.E27): the mark was cleared or the series dissolved (all), or offerings of the series
// left it. series are all the offerings of the series before the change, leaving the ones that leave it. Each student's family
// and coach get one notice naming the epochs she stays in, the teachers of the series one notice with the number of students,
// never p and nobody twice.
func (s *Service) SeriesLoosened(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, series, leaving []string, all bool) error {
	rows, err := tx.Query(ctx, `
		SELECT pl.student_id::text, array_agg(DISTINCT e.number::integer ORDER BY e.number::integer)
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE en.offering_id = ANY($1::uuid[]) AND en.status IN `+activeStates+` GROUP BY pl.student_id ORDER BY 1`, leaving)
	if err != nil {
		return err
	}
	type stays struct {
		student string
		numbers []int32
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x stays, err error) {
		err = r.Scan(&x.student, &x.numbers)
		return x, err
	})
	if err != nil || len(got) == 0 {
		return err
	}
	var module string
	if err := tx.QueryRow(ctx, `SELECT m.title FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`, series[0]).Scan(&module); err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	told := map[string]bool{p.UserID: true}
	subject := ""
	if !all {
		subject = subjectLeft
	}
	for _, x := range got {
		circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), x.student, leaving[0])
		if err != nil {
			return err
		}
		numbers := make([]string, len(x.numbers))
		for i, n := range x.numbers {
			numbers[i] = fmt.Sprint(n)
		}
		after := strings.Join(numbers, ", ")
		if n := len(x.numbers); all && n > 1 && x.numbers[n-1]-x.numbers[0] == int32(n-1) {
			after = fmt.Sprintf("%d–%d", x.numbers[0], x.numbers[n-1]) // contiguous epochs only; else they are listed
		}
		for _, u := range circle {
			told[u] = true
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindSeriesLoosened, SubjectKind: notify.SubjectStudent, SubjectID: x.student, RelatedID: leaving[0],
			Params: notify.Params{Before: module, After: after, Subject: subject}}, circle...); err != nil {
			return err
		}
	}
	teachers, err := stringsOf(ctx, tx, `SELECT DISTINCT user_id::text FROM module_offering_teachers WHERE offering_id = ANY($1::uuid[]) ORDER BY 1`, series)
	if err != nil {
		return err
	}
	for _, t := range teachers {
		if told[t] {
			continue
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindSeriesLoosenedStaff, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: leaving[0],
			Params: notify.Params{Before: module, After: fmt.Sprint(len(got))}}, t); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}
