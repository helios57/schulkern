package safety

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

const maxTold = 200

// JobQuiet reminds of an alarm that nobody has ended.
const JobQuiet = Name + ".evacuation_quiet"

// finish takes the numbers and ends the alarm: by is "" for one that nobody ended.
func finish(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, list []*somebody, by, told string) error {
	a.total, a.ended, a.told = count(list), &now, told
	a.unanswered, a.missed = 0, nil
	for _, p := range list {
		if p.missing() && p.answer == "" {
			a.unanswered++
		}
		if p.missing() && p.student != "" {
			a.missed = append(a.missed, p.student)
		}
	}
	return tx.QueryRow(ctx, `
		UPDATE evacuation_events SET ended_at = $2, not_ended = $3, ended_by = NULLIF($4, '')::uuid, told = NULLIF($5, ''), present = $6, not_here = $7, added = $8,
		       missing_children = $9, missing_adults = $10, missing_visits = $11, unanswered = $12, row_version = row_version + 1
		WHERE event_id = $1::uuid RETURNING row_version`,
		a.id, now, a.notEnded, by, told, a.total.present, a.total.notHere, a.total.added, a.total.children, a.total.adults, a.total.visits, a.unanswered).Scan(&a.version)
}

// sameIDs reports whether the request names exactly the people whom the filter finds.
func sameIDs(list []*somebody, asked []string, is func(*somebody) bool) bool {
	var ids []string
	for _, p := range list {
		if is(p) {
			ids = append(ids, p.id)
		}
	}
	asked = slices.Clone(asked)
	slices.Sort(ids)
	slices.Sort(asked)
	return slices.Equal(ids, slices.Compact(asked))
}

// EndEvacuation ends an alarm. Somebody may be missing: the page has named her, and says who was told.
func (s *Attendance) EndEvacuation(ctx context.Context, req *safetyv1.EndEvacuationRequest) (*safetyv1.EndEvacuationResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	told, err := command.Text("told", req.GetTold(), maxTold)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.EndEvacuationResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "EndEvacuation", out, func(tx pgx.Tx, now time.Time) error {
		a, err := byID(ctx, tx, req.GetEvacuationId(), true)
		if err != nil {
			return err
		}
		if no, err := withoutNumbers(ctx, tx, now, a.siteID); err != nil || no {
			if err == nil {
				err = command.Refused("ask_office")
			}
			return err
		}
		if a.ended != nil {
			return command.Refused("ended")
		}
		list, err := readPeople(ctx, tx, a)
		if err != nil {
			return err
		}
		// Somebody is open whom she cannot name: she asks whoever counts here, as at a site whose numbers she does not read, and learns no more than that.
		if hers := without(ctx, list); len(hers) < len(list) && sameIDs(hers, req.GetMissingIds(), (*somebody).missing) && sameIDs(hers, req.GetUnsettledIds(), (*somebody).unsettled) &&
			(!sameIDs(list, req.GetMissingIds(), (*somebody).missing) || !sameIDs(list, req.GetUnsettledIds(), (*somebody).unsettled)) {
			return command.Refused("ask_office")
		}
		// Somebody else may have ticked while the question stood there.
		if !sameIDs(list, req.GetMissingIds(), (*somebody).missing) || !sameIDs(list, req.GetUnsettledIds(), (*somebody).unsettled) {
			return command.Stale()
		}
		if len(req.GetMissingIds()) > 0 && told == "" {
			return command.Invalid("told")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE evacuation_people SET answer = CASE standing WHEN 'JUST_LEFT' THEN 'HOME' ELSE 'NOT_YET' END, answered_by = $2::uuid, answered_at = $3
			WHERE event_id = $1::uuid AND person_id = ANY($4::uuid[])`, a.id, p.UserID, now, append([]string{}, req.GetUnsettledIds()...)); err != nil {
			return err
		}
		if err := finish(ctx, tx, now, a, list, p.UserID, told); err != nil {
			return err
		}
		// Every missing child has a case, after a drill too; a missing adult or visitor has none (REQ-CUST-SAFE-015).
		for _, x := range list {
			if x.missing() && x.student != "" {
				if err := toACase(ctx, tx, now, a, x, p.UserID, told); err != nil {
					return err
				}
			}
		}
		if err := tellAlarm(ctx, tx, now, p.UserID, a, alarmEnded); err != nil {
			return err
		}
		return changedAlarm(ctx, tx, now, a)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AnswerOpenPerson says what was with somebody who was open when the alarm ended.
func (s *Attendance) AnswerOpenPerson(ctx context.Context, req *safetyv1.AnswerOpenPersonRequest) (*safetyv1.AnswerOpenPersonResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	what := map[safetyv1.EvacuationAnswer]string{safetyv1.EvacuationAnswer_EVACUATION_ANSWER_FOUND: found, safetyv1.EvacuationAnswer_EVACUATION_ANSWER_CASE: toCase}[req.GetAnswer()]
	if what == "" {
		return nil, command.Invalid("answer")
	}
	out := &safetyv1.AnswerOpenPersonResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "AnswerOpenPerson", out, func(tx pgx.Tx, now time.Time) error {
		a, err := byID(ctx, tx, req.GetEvacuationId(), true)
		if err != nil {
			return err
		}
		if a.ended == nil {
			return command.Refused("running")
		}
		if a.notEnded && !p.Roles.Has(authz.RoleSchoolAdmin) {
			return command.Denied("answer")
		}
		if no, err := withoutNumbers(ctx, tx, now, a.siteID); err != nil || no {
			if err == nil {
				err = command.Refused("ask_office")
			}
			return err
		}
		list, err := readPeople(ctx, tx, a)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(x *somebody) bool { return x.id == req.GetPersonId() && x.missing() })
		if i < 0 {
			return command.Missing("person")
		}
		if list[i].answer != "" {
			return command.Refused("answered")
		}
		if what == toCase {
			if list[i].student == "" {
				return command.Invalid("answer")
			}
			err = toACase(ctx, tx, now, a, list[i], p.UserID, "")
		} else {
			err = answer(ctx, tx, now, a, list[i], p.UserID, found)
		}
		if err != nil {
			return err
		}
		return changedAlarm(ctx, tx, now, a)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// toACase opens the case of a child who is missing.
func toACase(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, p *somebody, by, told string) error {
	if err := answer(ctx, tx, now, a, p, by, toCase); err != nil {
		return err
	}
	return openCase(ctx, tx, now, a, p, by, told)
}

// answer stores what was with somebody who was open.
func answer(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, p *somebody, by, what string) error {
	p.answer = what
	if _, err := tx.Exec(ctx, `UPDATE evacuation_people SET answer = $2, answered_by = NULLIF($3, '')::uuid, answered_at = $4 WHERE entry_id = $1::uuid`, p.entry, what, by, now); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `UPDATE evacuation_events SET unanswered = unanswered - 1, row_version = row_version + 1 WHERE event_id = $1::uuid RETURNING unanswered, row_version`, a.id).
		Scan(&a.unanswered, &a.version)
}

// remindAt queues the reminder of an alarm.
func remindAt(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, at time.Time) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobQuiet, Payload: []byte(a.id), RunAt: at, IdempotencyKey: JobQuiet + ":" + a.id + ":" + at.UTC().Format(time.RFC3339Nano)})
}

// Quiet is the job of an alarm that nobody has ended: half an hour after the last start or tick, and every half hour after that, whoever started it and every
// school admin hear of it. A tick meanwhile moves it.
func (s *Attendance) Quiet(ctx context.Context, job jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		a, err := byID(ctx, tx, string(job.Payload), true)
		if err != nil {
			if status.Code(err) == codes.NotFound {
				return nil
			}
			return err
		}
		if a.ended != nil {
			return nil
		}
		next := a.lastSign.Add(quietAfter)
		if !next.After(now) {
			if err := tellAlarm(ctx, tx, now, "", a, alarmOpen); err != nil {
				return err
			}
			for !next.After(now) {
				next = next.Add(quietAfter)
			}
		}
		return remindAt(ctx, tx, now, a, next)
	}))
}

// askingAgain asks for a restriction that was recorded meanwhile, as every command does.
func askingAgain(ctx context.Context, do func(tx pgx.Tx) error) func(tx pgx.Tx) error {
	return people.Asking(ctx, do)
}
