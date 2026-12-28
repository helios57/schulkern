package special

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The states of special_enrolments.
const (
	pending    = "PENDING"
	requested  = "REQUESTED"
	confirmed  = "CONFIRMED"
	waitlisted = "WAITLISTED"
)

// entry is who enters what at a moment, for the one table of what an enrolment becomes (outcome).
type entry struct {
	// holds: a teacher of the offering or the school admin. family: the child or her parents.
	holds, family bool
	// before, inside: the window has not opened, or is open.
	before, inside bool
	// clash: she has another offering of the special day at the same time.
	clash bool
	// waits: requests of this offering still wait for the draw.
	waits     bool
	max, free int
}

// outcome is the state an enrolment gets, or the refusal (the table of REQ-CUST-ACAD-112).
func outcome(e entry) (string, error) {
	limited := e.max > 0
	switch {
	case e.holds && limited && e.free <= 0:
		return "", command.Refused("full")
	case e.holds:
		return confirmed, nil
	case e.family && e.before:
		return "", command.Refused("not_open")
	case e.family && (!e.inside || e.clash):
		return pending, nil
	case !limited:
		return confirmed, nil
	case e.before || e.inside || e.waits:
		return requested, nil
	case e.free > 0:
		return confirmed, nil
	}
	return waitlisted, nil
}

// SetSpecialEnrolment implements the RPC. See the contract in special_days.proto.
func (s *Service) SetSpecialEnrolment(ctx context.Context, req *epochsv1.SetSpecialEnrolmentRequest) (*epochsv1.SetSpecialEnrolmentResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SetSpecialEnrolmentResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetSpecialEnrolment", out, func(tx pgx.Tx, now time.Time) error {
		o, d, err := lockOffering(ctx, tx, req.GetOfferingId())
		if err != nil {
			return err
		}
		student := command.Canonical(req.GetStudentId())
		holds := o.changes(p)
		acts, onBehalf := holds, true
		if !holds || student == "" {
			if student, acts, onBehalf, err = plans.StudentFor(ctx, tx, now, p, req.GetStudentId()); err != nil {
				return err
			}
			if !acts {
				return command.Denied("student")
			}
			if !d.released || !o.released {
				return command.Missing("offering")
			}
		}
		if onBehalf {
			// For her own child she is the mother, in her view as one: neither the teacher, nor the coach, nor the office.
			own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
			if err != nil {
				return err
			}
			if own[student] {
				return command.Denied("student")
			}
		}
		if command.Today(now).After(o.days[len(o.days)-1]) {
			return command.Refused("over")
		}
		b := notify.NewBatch(p.UserID, now)
		// Whoever belongs no more, for a reason no service told of, gives her place back before anybody asks for one.
		if _, err := settle(ctx, tx, now, b, d, nil); err != nil {
			return err
		}
		if o, err = findOffering(ctx, tx, o.id); err != nil {
			return err
		}
		var held bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM special_offering_days x WHERE x.offering_id = $1::uuid AND special_day_rank($2::uuid, $3::uuid, x.day) IS NOT NULL)`,
			o.id, d.id, student).Scan(&held); err != nil {
			return err
		}
		if !held && req.GetEnrolled() {
			return command.Missing("student")
		}
		var is string
		if err := tx.QueryRow(ctx, `SELECT status FROM special_enrolments WHERE offering_id = $1::uuid AND student_id = $2::uuid`, o.id, student).Scan(&is); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		e := entry{holds: holds, family: !onBehalf, before: now.Before(d.opens), inside: d.open(now), max: o.max, free: o.max - int(o.enrolled)}
		if req.GetEnrolled() {
			if is, err = s.enter(ctx, tx, now, b, p.UserID, d, o, student, is, e); err != nil {
				return err
			}
		} else if is != "" {
			if e.family && is == confirmed && !e.inside {
				return command.Refused("closed")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM special_enrolments WHERE offering_id = $1::uuid AND student_id = $2::uuid`, o.id, student); err != nil {
				return err
			}
			if !e.family {
				if err := tellPlace(ctx, tx, now, b, d, o, student, placeRemoved, true); err != nil {
					return err
				}
			}
			is = ""
			fresh, err := findOffering(ctx, tx, o.id)
			if err != nil {
				return err
			}
			if err := promote(ctx, tx, now, b, d, fresh); err != nil {
				return err
			}
		}
		out.State = states[is]
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
}

// enter stores an enrolment. Whoever has a place keeps it; a family that asks again changes nothing.
func (s *Service) enter(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, actor string, d day, o offering, student, is string, e entry) (string, error) {
	if is == confirmed || is != "" && e.family {
		return is, nil
	}
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM special_enrolments en JOIN special_offerings x ON x.offering_id = en.offering_id AND x.special_day_id = $1::uuid AND x.offering_id <> $2::uuid
		               JOIN special_offering_days a ON a.offering_id = x.offering_id JOIN special_offering_days c ON c.offering_id = $2::uuid AND c.day = a.day
		               WHERE en.student_id = $3::uuid AND x.starts_at < $5::time AND $4::time < x.ends_at),
		       EXISTS (SELECT 1 FROM special_enrolments WHERE offering_id = $2::uuid AND status = 'REQUESTED')`,
		d.id, o.id, student, o.starts, o.ends).Scan(&e.clash, &e.waits); err != nil {
		return "", err
	}
	state, err := outcome(e)
	if err != nil || state == is {
		return state, err
	}
	if e.family {
		actor = "" // entered_by names a member of the staff
	}
	if err := put(ctx, tx, now, actor, o.id, student, state); err != nil {
		return "", err
	}
	if e.family {
		if state != pending {
			return state, nil
		}
		// It waits for the teachers of the offering or her coach.
		who, err := covers.Coaches(ctx, tx, command.Today(now), student)
		if err != nil {
			return "", err
		}
		_, err = b.Add(ctx, tx, notify.Notice{Kind: KindPending, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: d.id,
			Params: notify.Params{Subject: o.title, Before: d.name}}, unique(append(who, o.teachers...))...)
		return state, err
	}
	switch state {
	case confirmed:
		err = tellPlace(ctx, tx, now, b, d, o, student, placeConfirmed, true)
	case waitlisted:
		err = tellPlace(ctx, tx, now, b, d, o, student, placeWaitlisted, true)
	}
	return state, err
}

func put(ctx context.Context, tx pgx.Tx, now time.Time, actor, offering, student, state string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO special_enrolments AS en (offering_id, student_id, status, draw_position, entered_by, entered_at)
		SELECT $1::uuid, $2::uuid, $3, CASE WHEN $3 = 'WAITLISTED' THEN (SELECT coalesce(max(draw_position), 0) + 1 FROM special_enrolments WHERE offering_id = $1::uuid) END, NULLIF($4, '')::uuid, $5
		ON CONFLICT (offering_id, student_id) DO UPDATE SET status = EXCLUDED.status, draw_position = EXCLUDED.draw_position, entered_by = coalesce(EXCLUDED.entered_by, en.entered_by), entered_at = EXCLUDED.entered_at`,
		offering, student, state, actor, now)
	return err
}

// tellPlace tells a child and her parents what became of an enrolment, once both the special day and the offering are released. What the staff enter one by one
// (single) is not told on a level where only the coach enrols, as in her plan: she reads it in her week.
func tellPlace(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day, o offering, student, what string, single bool) error {
	if !d.released || !o.released {
		return nil
	}
	if single {
		if own, err := byFamily(ctx, tx, now, student); err != nil || !own {
			return err
		}
	}
	users, err := family(ctx, tx, now, student)
	if err != nil {
		return err
	}
	_, err = b.Add(ctx, tx, notify.Notice{Kind: KindPlace, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: d.id,
		Params: notify.Params{Subject: o.title, Before: o.when(), After: what}}, users...)
	return err
}

// promote gives free places to the children who wait for one, in the order of the draw; without a maximum to everybody who waits.
func promote(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day, o offering) error {
	list, err := ids(ctx, tx, `SELECT student_id::text FROM special_enrolments WHERE offering_id = $1::uuid AND (status = 'WAITLISTED' OR status = 'REQUESTED' AND $2)
		ORDER BY draw_position NULLS LAST, entered_at, student_id`, o.id, o.max == 0)
	if err != nil {
		return err
	}
	free := o.max - int(o.enrolled)
	for i, id := range list {
		if o.max > 0 && i >= free {
			break
		}
		if err := put(ctx, tx, now, "", o.id, id, confirmed); err != nil {
			return err
		}
		if err := tellPlace(ctx, tx, now, b, d, o, id, placeConfirmed, false); err != nil {
			return err
		}
	}
	return nil
}

// drawJob is the draw at the end of the window of a special day (REQ-CUST-ACAD-112): for every released offering with a maximum the requests that fit are
// confirmed, otherwise the lottery of the plans decides, the grades to which the school gives priority first. A job for a window that was moved, or a special
// day that is gone, does nothing.
func (s *Service) drawJob(ctx context.Context, job jobs.Job) error {
	id, closes, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.run.Log.Error("special: a draw job cannot be read", "class", "payload")
		return nil
	}
	now := s.run.Clock.Now()
	err := catalog.Retried(func() error {
		return pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
			d, err := lockDay(ctx, tx, id)
			if status.Code(err) == codes.NotFound {
				return nil
			}
			if err != nil || d.drawn || !d.released || !d.closes.Equal(closes) || now.Before(d.closes) {
				return err
			}
			return draw(ctx, tx, now, d)
		})
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

func draw(ctx context.Context, tx pgx.Tx, now time.Time, d day) error {
	b := notify.NewBatch("", now)
	if _, err := settle(ctx, tx, now, b, d, nil); err != nil {
		return err
	}
	list, err := offeringsOf(ctx, tx, d.id)
	if err != nil {
		return err
	}
	for _, o := range list {
		students, err := ids(ctx, tx, `SELECT student_id::text FROM special_enrolments WHERE offering_id = $1::uuid AND status = 'REQUESTED' ORDER BY 1`, o.id)
		if err != nil {
			return err
		}
		order := plans.Lottery(d.seed, o.id, students)
		behind, err := ids(ctx, tx, `
			SELECT se.student_id::text FROM student_enrollments se, LATERAL (SELECT school_priority_grades(student_week_grid_id(se.student_id, $2::date)) AS first) g
			WHERE se.student_id = ANY($1::uuid[]) AND se.active_period @> $2::date AND cardinality(g.first) > 0 AND NOT se.grade = ANY(g.first)`, students, command.ISO(o.days[0]))
		if err != nil {
			return err
		}
		slices.SortStableFunc(order, func(a, b string) int {
			switch x, y := slices.Contains(behind, a), slices.Contains(behind, b); {
			case x == y:
				return 0
			case x:
				return 1
			}
			return -1
		})
		free := o.max - int(o.enrolled)
		for i, id := range order {
			state, what := confirmed, placeConfirmed
			if i >= free {
				state, what = waitlisted, placeWaitlisted
			}
			if err := put(ctx, tx, now, "", o.id, id, state); err != nil {
				return err
			}
			if err := tellPlace(ctx, tx, now, b, d, o, id, what, false); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE special_days SET drawn_at = $2 WHERE special_day_id = $1::uuid`, d.id, now); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	return changed(ctx, tx, now, d)
}
