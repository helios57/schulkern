package plans

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The draw (slice 2B.5; REQ-CUST-ACAD-009; UJ-15.S10, UJ-02.S16, E11; DATA-MODEL §4, "Places"): one job
// at the close of an epoch's enrolment window, in one transaction, with no RPC to start, preview or
// repeat it. Step 1, for every limited released offering without a draw_runs row, in the order of
// their ID: when the requests fit the free places they are all CONFIRMED without a lottery and without a
// draw_runs row; otherwise the REQUESTED enrolments are ordered by sha256(seed ‖ offering_id ‖ student_id), those of the grades with
// priority before the others (REQ-CUST-ACAD-090), the free
// places go to the first ones, the others are WAITLISTED in that order. Step 2, for the waitlisted
// enrolments in the order (offering ID, lottery position): the student moves to the alternative she
// named when it has a free place; otherwise her coach is told. The result is told to the family. An offering of a whole-year series is
// left out: the series has its own draw (drawSeries).

// The notices of the draw: the result to the student and her guardians, a student left without a place
// to her coach.
const (
	KindDrawResult   = "epochs.draw_result"
	KindDrawUnplaced = "epochs.draw_unplaced"
)

// The outcomes a result notice carries in Params.Before.
const (
	outcomeConfirmed  = "confirmed"
	outcomeWaitlisted = "waitlisted"
	outcomeMoved      = "moved"
)

// Lottery orders students for one offering: by sha256(seed ‖ offering ID ‖ student ID), the seed as
// eight bytes big-endian and the IDs as their 16 bytes. The same seed and input give the same order.
func Lottery(seed int64, offeringID string, studentIDs []string) []string {
	key := func(student string) [sha256.Size]byte {
		b := binary.BigEndian.AppendUint64(nil, uint64(seed))
		b = append(b, idBytes(offeringID)...)
		return sha256.Sum256(append(b, idBytes(student)...))
	}
	out := slices.Clone(studentIDs)
	slices.SortFunc(out, func(a, b string) int {
		ka, kb := key(a), key(b)
		return bytes.Compare(ka[:], kb[:])
	})
	return out
}

func idBytes(id string) []byte {
	b, _ := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	return b
}

// request is a REQUESTED enrolment in the draw of an offering.
type request struct {
	enrolment, student, alternative string
	// behind: other grades have priority here and hers has not.
	behind bool
}

// priorityFirst puts the students whose grade has priority first; the lottery's order holds among them and among the others. Without a
// priority nobody is behind, and the order is the lottery's.
func priorityFirst(order []string, behind map[string]bool) []string {
	out := slices.Clone(order)
	slices.SortStableFunc(out, func(a, b string) int {
		switch {
		case behind[a] == behind[b]:
			return 0
		case behind[a]:
			return 1
		}
		return -1
	})
	return out
}

// wentFirst are the grades (offerings.GradeSubjects) whose priority took places in a draw, "" when nobody with priority asked for one: what the
// notice names to a student without it who is on the waitlist.
func wentFirst(ctx context.Context, tx pgx.Tx, order []string, places int, behind map[string]bool, grades []int32) (string, error) {
	if len(grades) == 0 || places == 0 || behind[order[0]] {
		return "", nil
	}
	return offerings.GradeSubjects(ctx, tx, grades)
}

// keepPriority settles the priority of the offerings a draw decides, all with one read of the rules, and returns the grades that have it in
// the first one: from here on the draw and everything after it reads only what is kept.
func keepPriority(ctx context.Context, tx pgx.Tx, ids ...string) (grades []int32, err error) {
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET settled_priority = offering_priority_grades(offering_id)
		WHERE offering_id = ANY($1::uuid[]) AND settled_priority IS NULL`, ids); err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT settled_priority FROM module_offerings WHERE offering_id = $1::uuid`, ids[0]).Scan(&grades)
	return grades, err
}

// limited is a limited offering of the draw.
type limited struct {
	id, title, personal, module string
	max                         int
	version                     int64
}

// waitlisted is a student the draw left without a place, with the run that decided it.
type waitlisted struct {
	request
	offering, run string
	// first are the grades whose priority took the places before her, "" for none.
	first string
}

// DrawJob is the handler of catalog.JobDraw. A job for a window that was moved since, or one that has
// not closed yet, does nothing; an offering that has its draw_runs row is never drawn again.
func (s *Service) DrawJob(ctx context.Context, job jobs.Job) error {
	epochID, closes, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.log.Error("plans: a draw job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	// A transaction that PostgreSQL aborts for a deadlock with a plan command runs again from the start (catalog.Retried).
	err := catalog.Retried(func() error {
		return s.drawTx(ctx, job, epochID, closes, now)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// drawTx is one transaction of DrawJob.
func (s *Service) drawTx(ctx context.Context, job jobs.Job, epochID string, closes, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		e, err := catalog.Get(ctx, tx, epochID)
		if err != nil {
			return nil // the epoch is gone
		}
		if _, until := e.Window(); !until.Equal(closes) || now.Before(until) {
			return nil
		}
		// An epoch of the next school year has nothing to draw yet (slice 2D.26): the draw comes again on the day its year begins to
		// hold today, when the dates of the current year moved after the window was saved (slice 2D.27).
		if ahead, again, err := catalog.YearAheadUntil(ctx, tx, e.YearID, now); err != nil || ahead {
			if err == nil {
				err = catalog.Postpone(ctx, tx, now, catalog.JobDraw, job.Payload, again)
			}
			return err
		}
		return s.draw(ctx, tx, now, e)
	})
}

func (s *Service) draw(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	// A whole-year series with a maximum has one draw for all its epochs, which this window may close (slice 2D.24); the epoch's own
	// draw leaves its offerings out.
	if err := s.drawSeries(ctx, tx, now, e); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT o.offering_id::text, o.max_participants, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce(o.personal_for_student_id::text, ''), o.row_version, o.module_id::text
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED' AND o.max_participants > 0
		  AND NOT EXISTS (SELECT 1 FROM draw_runs d WHERE d.offering_id = o.offering_id)
		  AND NOT EXISTS (SELECT 1 FROM offering_series s WHERE s.series_id = o.series_id AND s.whole_year)
		ORDER BY o.offering_id FOR UPDATE OF o`, e.ID)
	if err != nil {
		return err
	}
	todo, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l limited, err error) {
		err = r.Scan(&l.id, &l.max, &l.title, &l.personal, &l.version, &l.module)
		return l, err
	})
	if err != nil {
		return err
	}
	titles := map[string]string{}
	var lost []waitlisted
	b := notify.NewBatch("", now)
	touched := map[string]limited{}
	for _, o := range todo {
		titles[o.id] = o.title
		priority, err := keepPriority(ctx, tx, o.id)
		if err != nil {
			return err
		}
		reqRows, err := tx.Query(ctx, `
			SELECT en.enrolment_id::text, pl.student_id::text, coalesce(en.alternative_offering_id::text, ''), stands_behind(en.offering_id, en.plan_id)
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.offering_id = $1::uuid AND en.status = 'REQUESTED' ORDER BY en.enrolment_id FOR UPDATE OF en`, o.id)
		if err != nil {
			return err
		}
		reqs, err := pgx.CollectRows(reqRows, func(r pgx.CollectableRow) (q request, err error) {
			err = r.Scan(&q.enrolment, &q.student, &q.alternative, &q.behind)
			return q, err
		})
		if err != nil {
			return err
		}
		var taken int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, o.id).Scan(&taken); err != nil {
			return err
		}
		places := max(0, o.max-taken)
		byStudent := map[string]request{}
		students := make([]string, 0, len(reqs))
		behind := map[string]bool{}
		for _, q := range reqs {
			byStudent[q.student], behind[q.student] = q, q.behind
			students = append(students, q.student)
		}
		if len(reqs) <= places {
			// Everyone fits: confirmed without a lottery, a draw run, a position or an audit row (ADR-27).
			for _, q := range reqs {
				if _, err := tx.Exec(ctx, `
					UPDATE enrolments SET status = 'CONFIRMED', updated_at = $2, row_version = row_version + 1
					WHERE enrolment_id = $1::uuid`, q.enrolment, now); err != nil {
					return err
				}
				if err := s.tellFits(ctx, tx, b, now, q.student, o.id, o.title); err != nil {
					return err
				}
			}
			if len(reqs) > 0 {
				touched[o.id] = o
			}
			continue
		}
		// The grades with priority first, the lottery's order among them and among the others (REQ-CUST-ACAD-090).
		order := priorityFirst(Lottery(e.DrawSeed, o.id, students), behind)
		first, err := wentFirst(ctx, tx, order, places, behind, priority)
		if err != nil {
			return err
		}

		// The checksum covers the offering and the order with each outcome, nothing else.
		sum := sha256.New()
		sum.Write([]byte(o.id))
		for i, st := range order {
			if i < places {
				sum.Write([]byte("\n" + st + ":C"))
			} else {
				sum.Write([]byte("\n" + st + ":W"))
			}
		}
		var run string
		if err := tx.QueryRow(ctx, `
			INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6) RETURNING draw_run_id::text`,
			e.ID, o.id, now, len(order), places, hex.EncodeToString(sum.Sum(nil))).Scan(&run); err != nil {
			return err
		}
		// One audit row per drawn offering: the offering and the counts, no names (UJ-02.S9).
		won := min(places, len(order))
		counts, _ := json.Marshal(map[string]any{"offering": o.title, "requests": len(order), "confirmed": won, "waitlisted": len(order) - won})
		if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.DrawRun, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			RelatedID: o.id, Field: "draw", After: string(counts)}); err != nil {
			return err
		}
		for i, st := range order {
			q := byStudent[st]
			state, outcome := Confirmed, outcomeConfirmed
			if i >= places {
				state, outcome = Waitlisted, outcomeWaitlisted
				w := waitlisted{request: q, offering: o.id, run: run}
				if q.behind {
					w.first = first
				}
				lost = append(lost, w)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE enrolments SET status = $2, draw_run_id = $3::uuid, draw_position = $4, updated_at = $5, row_version = row_version + 1
				WHERE enrolment_id = $1::uuid`, q.enrolment, state, run, i+1, now); err != nil {
				return err
			}
			if outcome == outcomeConfirmed {
				if err := s.tellFamily(ctx, tx, b, now, st, o.id, outcome, o.title, "", ""); err != nil {
					return err
				}
			}
		}
		touched[o.id] = o
	}

	// Step 2: the waitlisted move to the alternative they named, in the order of the offerings and the
	// lottery; a student without a place there is listed for her coach.
	slices.SortStableFunc(lost, func(a, c waitlisted) int { return strings.Compare(a.offering, c.offering) })
	movedTo := map[string][]string{}
	for _, w := range lost {
		title := titles[w.offering]
		moved, altTitle, err := s.moveToAlternative(ctx, tx, now, w)
		if err != nil {
			return err
		}
		if moved {
			movedTo[w.run] = append(movedTo[w.run], altTitle)
			if err := s.tellFamily(ctx, tx, b, now, w.student, w.offering, outcomeMoved, title, altTitle, w.first); err != nil {
				return err
			}
			continue
		}
		if err := s.tellUnplaced(ctx, tx, b, now, w.student, w.offering, title, w.first); err != nil {
			return err
		}
	}

	// The run keeps how many it moved and where to: the status line of the offering is this snapshot, whatever
	// happens to the moved enrolments later.
	for run, alts := range movedTo {
		slices.Sort(alts)
		if _, err := tx.Exec(ctx, `UPDATE draw_runs SET moved = $2, moved_to = $3 WHERE draw_run_id = $1::uuid`,
			run, len(alts), slices.Compact(slices.Clone(alts))); err != nil {
			return err
		}
	}

	// The planners and offering pages of everyone who can see an offering load again.
	for id, o := range touched {
		if err := offeringChanged(ctx, tx, now, id, o.module, e.ID, o.personal, o.version); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// moveToAlternative enrols the waitlisted student in the alternative she named when it is a released
// offering of the epoch she is not active in and has a free place (no maximum, or fewer confirmed than
// the maximum). The enrolment on the waitlist stays, and the one in the alternative takes its place for the family too: hers when she chose it, unseen when
// it came with a copy (REQ-CUST-ACAD-104), whatever a cancelled row of the alternative was. It reports the alternative's title.
func (s *Service) moveToAlternative(ctx context.Context, tx pgx.Tx, now time.Time, w waitlisted) (bool, string, error) {
	if w.alternative == "" {
		return false, "", nil
	}
	var title, plan string
	var max, taken int
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT m.title || coalesce(' · ' || a.group_label, ''), coalesce(a.max_participants, 0),
		       (SELECT count(*) FROM enrolments c WHERE c.offering_id = a.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial)::integer,
		       pl.plan_id::text,
		       EXISTS (SELECT 1 FROM enrolments x WHERE x.plan_id = pl.plan_id AND x.offering_id = a.offering_id AND x.status <> 'CANCELLED')
		FROM module_offerings a JOIN modules m ON m.module_id = a.module_id
		JOIN module_offerings o ON o.offering_id = $1::uuid
		JOIN enrolments en ON en.enrolment_id = $2::uuid JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE a.offering_id = $3::uuid AND a.status = 'RELEASED' AND a.epoch_id = o.epoch_id
		  AND (a.personal_for_student_id IS NULL OR a.personal_for_student_id = pl.student_id)
		  AND NOT EXISTS (SELECT 1 FROM offering_series s WHERE s.series_id = a.series_id AND s.whole_year)`,
		w.offering, w.enrolment, w.alternative).Scan(&title, &max, &taken, &plan, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	if active || (max > 0 && taken >= max) {
		return false, "", nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO enrolments (plan_id, offering_id, status, warnings, draw_run_id, created_at, updated_at, quiet)
		SELECT $1::uuid, $2::uuid, 'CONFIRMED', '{}', $3::uuid, $4, $4, en.quiet FROM enrolments en WHERE en.enrolment_id = $5::uuid
		ON CONFLICT (plan_id, offering_id) DO UPDATE SET status = 'CONFIRMED', warnings = '{}', student_note = NULL, trial = false,
		       quiet = EXCLUDED.quiet, cancelled_at = NULL, cancel_reason = NULL, draw_run_id = EXCLUDED.draw_run_id,
		       draw_position = NULL, alternative_offering_id = NULL, updated_at = EXCLUDED.updated_at,
		       row_version = enrolments.row_version + 1`, plan, w.alternative, w.run, now, w.enrolment); err != nil {
		return false, "", err
	}
	return true, title, nil
}

// tellUnplaced tells the family that the draw put the student on the waitlist, and her coach that she has no place: the coach hears it once,
// also when she hears the results in the place of the family. first are the grades whose priority took the places, "" for none.
func (s *Service) tellUnplaced(ctx context.Context, tx pgx.Tx, b *notify.Batch, now time.Time, student, offering, title, first string) error {
	hears, err := s.hearsResult(ctx, tx, now, student, offering)
	if err != nil {
		return err
	}
	coach, err := coachOf(ctx, tx, student, now)
	if err != nil {
		return err
	}
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindDrawResult, SubjectKind: notify.SubjectStudent, SubjectID: student,
		Params: notify.Params{Before: outcomeWaitlisted, After: title, Subject: first}}, without(hears, []string{coach})...); err != nil || coach == "" {
		return err
	}
	_, err = b.Add(ctx, tx, notify.Notice{Kind: KindDrawUnplaced, SubjectKind: notify.SubjectStudent, SubjectID: student,
		Params: notify.Params{After: title}}, coach)
	return err
}

// hearsResult are the people who hear what became of a request: the family, or the coach while only she enrols the student and has not
// confirmed the plan (quietFamily); the office for a student without a coach.
func (s *Service) hearsResult(ctx context.Context, tx pgx.Tx, now time.Time, student, offering string) ([]string, error) {
	alone, err := onlyCoach(ctx, tx, now, student)
	if err == nil && !alone {
		alone, err = isQuiet(ctx, tx, student, offering)
	}
	if err != nil {
		return nil, err
	}
	if alone {
		confirmed, err := confirmedFor(ctx, tx, student, offering)
		if err != nil {
			return nil, err
		}
		alone = !confirmed
	}
	if !alone {
		return s.family(ctx, tx, now, student)
	}
	coach, err := coachOf(ctx, tx, student, now)
	if err != nil {
		return nil, err
	}
	if coach == "" {
		return officeOf(ctx, tx, now)
	}
	return []string{coach}, nil
}

// tellFamily writes the result of the draw to the student (when she has an account) and her guardians
// (custody or academic view, not info-only), one notice each; the neutral email follows with the batch. first as for tellUnplaced.
func (s *Service) tellFamily(ctx context.Context, tx pgx.Tx, b *notify.Batch, now time.Time, student, offering, outcome, title, alt, first string) error {
	people, err := s.hearsResult(ctx, tx, now, student, offering)
	if err != nil {
		return err
	}
	_, err = b.Add(ctx, tx, notify.Notice{Kind: KindDrawResult, SubjectKind: notify.SubjectStudent, SubjectID: student,
		Params: notify.Params{Before: outcome, After: title, Message: alt, Subject: first}}, people...)
	return err
}

// tellFits tells the family that a request was confirmed without a draw: the plain confirmation notice of a
// decision (KindEnrolmentAccepted), not a draw result.
func (s *Service) tellFits(ctx context.Context, tx pgx.Tx, b *notify.Batch, now time.Time, student, offering, title string) error {
	people, err := s.hearsResult(ctx, tx, now, student, offering)
	if err != nil {
		return err
	}
	_, err = b.Add(ctx, tx, notify.Notice{Kind: KindEnrolmentAccepted, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offering,
		Params: notify.Params{Before: title}}, people...)
	return err
}

// family is the student's account and her guardians with custody or academic view (not info-only).
func (s *Service) family(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT u FROM (
		    SELECT user_id::text AS u FROM students WHERE student_id = $1::uuid
		    UNION SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		          WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		            AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))) x
		WHERE u IS NOT NULL ORDER BY u`, student, now.In(clock.Zurich).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// coachOf is the coach of the student today (catalog.CoachSQL), "" for none.
func coachOf(ctx context.Context, tx interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, student string, now time.Time) (string, error) {
	var coach *string
	err := tx.QueryRow(ctx, `SELECT `+catalog.CoachSQL("$1::uuid", "$2::date")+`::text`,
		student, catalog.Day(now).Format(time.DateOnly)).Scan(&coach)
	if err != nil || coach == nil {
		return "", err
	}
	return *coach, nil
}

// offeringChanged tells everyone who sees the offering that its places changed, and with them who teaches whom.
func offeringChanged(ctx context.Context, tx pgx.Tx, now time.Time, id, module, epoch, personal string, version int64) error {
	scopes, err := catalog.OfferingScopes(ctx, tx, now, id, false, personal)
	if err != nil {
		return err
	}
	// A place that came or went is a teacher who teaches a student or does not any more.
	if err := people.TeachingChanged(ctx, tx, now, scopes); err != nil {
		return err
	}
	payload, _ := proto.Marshal(&epochsv1.OfferingChanged{OfferingId: id, ModuleId: module, EpochId: epoch})
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: offerings.EventType, EntityID: id, RowVersion: version, Payload: payload})
}
