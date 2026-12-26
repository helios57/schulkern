package safety

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// EventMissing is the type of the live event of a case. It names nobody.
var EventMissing = string((&safetyv1.MissingCaseChanged{}).ProtoReflect().Descriptor().FullName())

// JobUndecided reminds the school admins of parents who do not know yet.
const JobUndecided = Name + ".parents_wait"

// How a case ends.
const (
	outcomeFound      = "FOUND"
	outcomeWithParent = "WITH_PARENT"
	// She came late, somebody told the school on the phone, or her absence was reported meanwhile: only a case of the check-in ends so.
	outcomeLate     = "LATE"
	outcomeExcused  = "EXCUSED"
	outcomeReported = "REPORTED"
	// outcomeReplaced: she was missing again later, and there is another case: on a later day, or since an alarm after somebody had seen her.
	outcomeReplaced = "REPLACED"
	// outcomeLeft: she is not at the school any more.
	outcomeLeft = "LEFT"
)

// Where a case comes from.
const (
	sourceEvacuation = "EVACUATION"
	sourceRollCall   = "ROLL_CALL"
	sourceGone       = "GONE"
)

// Missing implements MissingCaseService (slice 7B.5, REQ-CUST-SAFE-015): a child who is missing after an alarm, who is told of her at once, and the parents,
// who may wait until a school admin decides it. Reading a case is in missing_read.go, the setting in missing_settings.go, the notices in missing_notices.go.
type Missing struct {
	safetyv1.UnimplementedMissingCaseServiceServer
	run      command.Runner
	presence *presence.Hooks
}

// NewMissing returns the service.
func NewMissing(run command.Runner) *Missing { return &Missing{run: run, presence: &presence.Hooks{}} }

// WithPresence says of whom to ask who is absent.
func (s *Missing) WithPresence(h *presence.Hooks) *Missing {
	s.presence = h
	return s
}

// asleep reports whether a case of a day before asks nobody today: there is no school, or the child is reported absent at this moment. The staff still sees it.
func (s *Missing) asleep(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase) (bool, error) {
	today := command.Today(now)
	if command.Today(c.opened).Equal(today) {
		return false, nil
	}
	open, err := presence.SchoolDays(ctx, tx, today, today)
	if err != nil || len(open) == 0 {
		return true, err
	}
	at, err := s.presence.Now(ctx, tx, now, []string{c.student})
	return at[c.student].Why == presence.Absent, err
}

// lastCalls is how long somebody is reminded of a case that was opened at the end of the school day or after it.
const lastCalls = time.Hour

// nextMorning is the beginning of the next school day; the zero time when none is known.
func nextMorning(ctx context.Context, tx pgx.Tx, now time.Time, times settings.SchoolDay) (time.Time, error) {
	today := command.Today(now)
	days, err := presence.SchoolDays(ctx, tx, today.AddDate(0, 0, 1), today.AddDate(0, 4, 0))
	if err != nil || len(days) == 0 {
		return time.Time{}, err
	}
	return atClock(days[0], times.Begins)
}

func missingReader(ctx context.Context, action authz.Action) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), action) {
		err = command.Denied("case")
	}
	return p, err
}

// openCase opens the case of a child who is missing at the end of an alarm and tells whom the setting names, the parents too unless they wait. by is whoever
// ended the alarm, or the school admin who opened the case afterwards.
func openCase(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, p *somebody, by, told string) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	r, err := readRules(ctx, tx, "")
	if err != nil {
		return err
	}
	var since *time.Time
	if r.wait {
		since = &now
	}
	var id string
	seen := seenOf(p)
	if err := tx.QueryRow(ctx, `
		INSERT INTO missing_child_cases (student_id, source, event_id, drill, site_name, class_name, opened_at, opened_by, told, tells_office, parents_wait_since, seen_state, seen_at, seen_by, seen_received_at)
		VALUES ($1::uuid, 'EVACUATION', $2::uuid, $3, $4, $5, $6, $7::uuid, $8, $9, $10, $11, $12, $13::uuid, $14) RETURNING case_id::text`,
		p.student, a.id, a.kind == drill, a.site, p.class, now, by, told, r.office, since, seen.state, seen.at, seen.by, seen.received).Scan(&id); err != nil {
		return err
	}
	c, err := caseByID(ctx, tx, id)
	if err != nil {
		return err
	}
	// The coach is the child's of today, also when her class teacher coaches her.
	if _, err := tx.Exec(ctx, `
		INSERT INTO missing_child_told (case_id, user_id, parent)
		SELECT $1::uuid, u.user_id, false FROM users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $3) AS bits) x
		WHERE u.status = 'ACTIVE' AND NOT pickup_restricted($2::uuid, u.user_id, daterange($4::date, NULL))
		  AND (x.bits & $5 <> 0 OR $6 AND x.bits & $7 <> 0 OR $8 AND u.user_id::text = $9)`,
		c.id, c.student, now, command.Today(now), int32(authz.RoleSchoolAdmin), r.office, int32(authz.RoleSecretary), r.coach, c.coachID); err != nil {
		return err
	}
	if err := tellCase(ctx, tx, now, by, c, caseOpened, staffOf); err != nil {
		return err
	}
	if !r.wait {
		if err := tellParents(ctx, tx, now, "", by, c, false); err != nil {
			return err
		}
	}
	// As long as the parents do not know, because they wait or because nobody could be reached, every school admin is reminded.
	if c.waits() {
		if err := decideBy(ctx, tx, now, c.id, now.Add(r.takeOver)); err != nil {
			return err
		}
	}
	return changedCase(ctx, tx, now, c)
}

func decideBy(ctx context.Context, tx pgx.Tx, now time.Time, id string, at time.Time) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobUndecided, Payload: []byte(id), RunAt: at, IdempotencyKey: JobUndecided + ":" + id + ":" + at.UTC().Format(time.RFC3339Nano)})
}

// tellParents alerts the guardians with custody, once; decidedBy is "" when the setting did it. They know when the notice has really reached one of them, or
// when the one who decides is a parent herself; otherwise the case says that somebody has to call. Whom a pickup restriction names is never told, and never
// named as somebody who was not reached. With infoOnly the guardians who are linked for information only get the alert too; that they know is no answer to
// whether the parents do.
func tellParents(ctx context.Context, tx pgx.Tx, now time.Time, decidedBy, actor string, c *missingCase, infoOnly bool) error {
	if infoOnly {
		if err := tellInfoOnly(ctx, tx, now, actor, c); err != nil {
			return err
		}
	}
	parents, err := custodians(ctx, tx, command.Today(now), c.student)
	if err != nil {
		return err
	}
	ids := make([]string, len(parents))
	for i, g := range parents {
		ids[i] = g.UserID
	}
	// Whoever has not accepted her invitation gets the neutral email, and cannot open the case: nobody may think that she knows.
	rows, err := tx.Query(ctx, `SELECT user_id::text, status = 'ACTIVE' FROM users WHERE user_id = ANY($1::uuid[]) AND status <> 'LOCKED' ORDER BY 1`, ids)
	if err != nil {
		return err
	}
	active := map[string]bool{}
	var id string
	var is bool
	ids = nil
	if _, err := pgx.ForEachRow(rows, []any{&id, &is}, func() error { ids, active[id] = append(ids, id), is; return nil }); err != nil {
		return err
	}
	told, err := tellThem(ctx, tx, now, actor, c, caseParents, ids)
	if err != nil {
		return err
	}
	if slices.Contains(ids, actor) {
		told = append(told, actor)
	}
	reached := slices.DeleteFunc(slices.Clone(told), func(id string) bool { return !active[id] })
	missed := []string{}
	for _, g := range parents {
		if name := g.FirstName + " " + g.LastName; !slices.Contains(reached, g.UserID) && !slices.Contains(missed, name) {
			missed = append(missed, name)
		}
	}
	if len(reached) == 0 {
		if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET parents_tried_at = $2, parents_missed = $3, row_version = row_version + 1 WHERE case_id = $1::uuid
			RETURNING parents_tried_at, parents_missed, row_version`, c.id, now, missed).Scan(&c.parentsTried, &c.parentsMissed, &c.version); err != nil {
			return err
		}
		return tellCase(ctx, tx, now, actor, c, caseUnreached, staffOf)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO missing_child_told (case_id, user_id, parent) SELECT $1::uuid, u, true FROM unnest($2::uuid[]) u ON CONFLICT (case_id, user_id) DO UPDATE SET parent = true`, c.id, told); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `
		UPDATE missing_child_cases SET parents_told_at = $2, parents_told_by = NULLIF($3, '')::uuid, parents_missed = $4, row_version = row_version + 1 WHERE case_id = $1::uuid
		RETURNING parents_told_at, parents_missed, row_version`, c.id, now, decidedBy, missed).Scan(&c.parentsTold, &c.parentsMissed, &c.version)
}

// tellInfoOnly alerts the guardians who are linked for information only.
func tellInfoOnly(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase) error {
	rows, err := tx.Query(ctx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND sg.info_only AND u.status = 'ACTIVE'
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)) ORDER BY 1`, c.student, command.Today(now))
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	told, err := tellThem(ctx, tx, now, actor, c, caseParents, users)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO missing_child_told (case_id, user_id, parent) SELECT $1::uuid, u, true FROM unnest($2::uuid[]) u ON CONFLICT (case_id, user_id) DO UPDATE SET parent = true`, c.id, told)
	return err
}

// custodians are the guardians with custody of the day whom no pickup restriction names.
func custodians(ctx context.Context, tx pgx.Tx, today time.Time, student string) ([]people.ListedGuardian, error) {
	found, err := people.ListGuardians(ctx, tx, today, []string{student})
	if err != nil {
		return nil, err
	}
	var out []people.ListedGuardian
	for _, g := range found[student] {
		var kept bool
		if err := tx.QueryRow(ctx, `SELECT pickup_restricted($1::uuid, $2::uuid, daterange($3::date, NULL))`, student, g.UserID, today).Scan(&kept); err != nil {
			return nil, err
		}
		if g.Custody && !kept {
			out = append(out, g)
		}
	}
	return out, nil
}

// change runs a command on a case of the caller, one after the other, so two people never do the same twice. When it closes the case, the child is not missing any
// more, and every other case of hers ends with it, but one for which the police looks for her, and one that began after somebody saw her.
func (s *Missing) change(ctx context.Context, p session.Principal, key, method, id string, out proto.Message, do func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error) error {
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		c, err := caseByID(ctx, tx, id)
		if err != nil {
			return err
		}
		who, err := relationTo(ctx, tx, p, c)
		if err != nil {
			return err
		}
		if !who.staff && !who.parent {
			return command.Missing("case")
		}
		if err := do(tx, now, c, who); err != nil {
			return err
		}
		if c.closed != nil {
			if err := closeOthers(ctx, tx, now, c, p.UserID); err != nil {
				return err
			}
		}
		return changedCase(ctx, tx, now, c)
	})
}

func closeOthers(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, by string) error {
	list, err := readCases(ctx, tx, openOfChild, c.student)
	if err != nil {
		return err
	}
	knew := now
	if c.knew != nil {
		knew = *c.knew
	}
	ends, stays := over(list, knew, nil)
	for _, k := range ends {
		if k.policeKnows() {
			continue
		}
		if stays {
			if c.found != nil {
				err = endSeen(ctx, tx, now, k, word{tick: tick{tapped: *c.found}})
			} else {
				err = endQuietly(ctx, tx, now, k, outcomeReplaced)
			}
			if err != nil {
				return err
			}
			continue
		}
		if c.found != nil {
			if err := foundAt(ctx, tx, k, *c.found); err != nil {
				return err
			}
		}
		if err := closeCase(ctx, tx, now, k, by, c.outcome, c.outcomeUser, c.outcomeNote); err != nil {
			return err
		}
		if err := changedCase(ctx, tx, now, k); err != nil {
			return err
		}
	}
	return nil
}

// TellParents alerts the parents, because a school admin, or for a case of the check-in somebody of the team, has decided it.
func (s *Missing) TellParents(ctx context.Context, req *safetyv1.TellParentsRequest) (*safetyv1.TellParentsResponse, error) {
	p, err := missingReader(ctx, authz.ActionTellParents)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.TellParentsResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "TellParents", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		if !who.mayTell(c) {
			return command.Denied("case")
		}
		if c.closed != nil {
			return command.Refused("closed")
		}
		if c.parentsTold != nil {
			return nil // a second tap: they have been told
		}
		if c.source == sourceEvacuation {
			return tellParents(ctx, tx, now, p.UserID, p.UserID, c, false)
		}
		r, err := readRollRules(ctx, tx, "")
		if err != nil {
			return err
		}
		if err := tellParents(ctx, tx, now, p.UserID, p.UserID, c, r.infoOnly); err != nil {
			return err
		}
		return awaitAnswer(ctx, tx, now, p.UserID, c, r)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SetPoliceInformed says that the police is informed, or was called off.
func (s *Missing) SetPoliceInformed(ctx context.Context, req *safetyv1.SetPoliceInformedRequest) (*safetyv1.SetPoliceInformedResponse, error) {
	p, err := missingReader(ctx, authz.ActionActOnMissing)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.SetPoliceInformedResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "SetPoliceInformed", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		switch {
		case !who.staff:
			return command.Missing("case")
		case c.closed != nil:
			return command.Refused("closed")
		case req.GetInformed() && c.policeKnows():
			return nil
		case req.GetInformed():
			return informPolice(ctx, tx, now, c, p.UserID)
		case !c.policeKnows():
			return command.Refused("police")
		}
		return callOff(ctx, tx, now, c, p.UserID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func informPolice(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, by string) error {
	if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET police_at = $2, police_by = $3::uuid, police_off_at = NULL, police_off_by = NULL, row_version = row_version + 1
		WHERE case_id = $1::uuid RETURNING police_at, police_off_at, row_version`, c.id, now, by).Scan(&c.police, &c.policeOff, &c.version); err != nil {
		return err
	}
	if c.waits() && !c.unreached() {
		// It asks in the same breath whether the parents are told now.
		return tellCase(ctx, tx, now, by, c, casePoliceWait, adminsOf)
	}
	return tellCase(ctx, tx, now, by, c, casePolice, everybodyOf)
}

// callOff takes the police back; when a parent has said meanwhile that the child is with her, or the check-in that she is there, only the police kept the case open.
func callOff(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, by string) error {
	if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET police_off_at = $2, police_off_by = $3::uuid, row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING police_off_at, row_version`,
		c.id, now, by).Scan(&c.policeOff, &c.version); err != nil {
		return err
	}
	open, err := readCases(ctx, tx, openOfChild, c.student)
	if err != nil {
		return err
	}
	others := slices.DeleteFunc(slices.Clone(open), func(k *missingCase) bool { return k.id == c.id })
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return err
	}
	heard, err := wordsOf(ctx, tx, command.Today(now), times, []string{c.student})
	if err != nil {
		return err
	}
	_, day := replay(facts{words: heard[c.student].words, doubt: heard[c.student].doubt})
	// Who has said where she is, the last one first.
	type news struct {
		at                    time.Time
		outcome, parent, note string // no outcome for a tick
	}
	var known []news
	if day.found != nil {
		ends, _ := over(open, day.found.tapped, &day)
		if slices.ContainsFunc(ends, func(k *missingCase) bool { return k.id == c.id }) {
			known = append(known, news{at: day.found.tapped})
		}
	} else if c.source != sourceEvacuation && c.seenState == storedState[statePresent] { // on a day before
		known = append(known, news{at: *c.seenAt})
	}
	for _, w := range heard[c.student].words { // another case of hers was closed
		if w.kind == wordClosed && w.outcome != outcomeReported && w.outcome != outcomeLeft && !w.tapped.Before(c.since) {
			k, err := caseByID(ctx, tx, w.id)
			if err != nil {
				return err
			}
			known = append(known, news{at: w.tapped, outcome: k.outcome, parent: k.outcomeUser, note: k.outcomeNote})
		}
	}
	said := news{outcome: outcomeWithParent}
	err = tx.QueryRow(ctx, `SELECT user_id::text, answered_at FROM missing_child_answers WHERE case_id = $1::uuid AND with_me AND NOT hint ORDER BY answered_at DESC LIMIT 1`, c.id).Scan(&said.parent, &said.at)
	if err == nil {
		known = append(known, said)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	slices.SortStableFunc(known, func(a, b news) int { return b.at.Compare(a.at) })
	for _, n := range known {
		if _, stays := over(others, n.at, nil); stays {
			if n.outcome == "" {
				err = endSeen(ctx, tx, now, c, word{tick: tick{tapped: n.at}})
			} else {
				err = endQuietly(ctx, tx, now, c, outcomeReplaced)
				c.closed = &now
			}
			c.knew = &n.at
			return err
		}
		if day.said == saidMissing && day.last != nil && day.last.is(stateMissing) && day.last.tapped.After(n.at) {
			continue // somebody has missed her since
		}
		if n.outcome != "" {
			err = closeCase(ctx, tx, now, c, by, n.outcome, n.parent, n.note)
		} else if err = foundAt(ctx, tx, c, n.at); err == nil {
			err = closeCase(ctx, tx, now, c, by, outcomeFound, "", "")
		}
		c.knew = &n.at
		return err
	}
	return nil
}

// foundAt says that a tick ends the case, and when somebody saw the child: there is a tick of that time, and replay ends the case by it. What a guardian or the
// office says is no tick; that closing counts from when the case is closed.
func foundAt(ctx context.Context, tx pgx.Tx, c *missingCase, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE missing_child_cases SET found_at = $2 WHERE case_id = $1::uuid`, c.id, at)
	return err
}

// closeCase ends a case; everybody who knew of it hears it, and every school admin, but nobody twice that she is found. note is what was said, for a late child when she came.
func closeCase(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, by, outcome, parent, note string) error {
	if _, err := tx.Exec(ctx, `UPDATE missing_child_cases SET closed_at = $2, closed_by = NULLIF($3, '')::uuid, outcome = $4, outcome_user_id = NULLIF($5, '')::uuid, outcome_note = $6, row_version = row_version + 1
		WHERE case_id = $1::uuid`, c.id, now, by, outcome, parent, note); err != nil {
		return err
	}
	closed, err := caseByID(ctx, tx, c.id)
	if err != nil {
		return err
	}
	*c = *closed
	users, err := audience(ctx, tx, now, c.id, everybodyOf)
	if err != nil {
		return err
	}
	// Another case of hers was closed while this one was open: whoever knew of that one has heard it, or, when this one took its place, hears it now. What ended
	// before this one began is no news of it.
	rows, err := tx.Query(ctx, `
		SELECT case_id::text, outcome = 'REPLACED' FROM missing_child_cases WHERE student_id = $1::uuid AND case_id <> $2::uuid AND closed_at IS NOT NULL AND outcome NOT IN ('LEFT', 'REPORTED')
		  AND closed_at > $3 ORDER BY 2 DESC`, c.student, c.id, c.opened)
	if err != nil {
		return err
	}
	type other struct {
		ID       string
		Replaced bool
	}
	before, err := pgx.CollectRows(rows, pgx.RowToStructByPos[other])
	if err != nil {
		return err
	}
	for _, k := range before {
		heard, err := audience(ctx, tx, now, k.ID, everybodyOf)
		if err != nil {
			return err
		}
		if k.Replaced {
			users = append(users, heard...)
			slices.Sort(users)
			users = slices.Compact(users)
			continue
		}
		users = slices.DeleteFunc(users, func(u string) bool { return slices.Contains(heard, u) })
	}
	_, err = tellThem(ctx, tx, now, by, c, caseClosed, users)
	return err
}

// TakeMissingCase says who calls.
func (s *Missing) TakeMissingCase(ctx context.Context, req *safetyv1.TakeMissingCaseRequest) (*safetyv1.TakeMissingCaseResponse, error) {
	p, err := missingReader(ctx, authz.ActionActOnMissing)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.TakeMissingCaseResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "TakeMissingCase", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		switch {
		case !who.staff:
			return command.Missing("case")
		case c.closed != nil:
			return command.Refused("closed")
		}
		return tx.QueryRow(ctx, `UPDATE missing_child_cases SET taken_at = $2, taken_by = $3::uuid, row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING row_version`, c.id, now, p.UserID).Scan(&c.version)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// maxCallee and maxNote are the longest name and the longest note of a call.
const (
	maxCallee = 160
	maxNote   = 200
)

// AddMissingCall stores a call with its result.
func (s *Missing) AddMissingCall(ctx context.Context, req *safetyv1.AddMissingCallRequest) (*safetyv1.AddMissingCallResponse, error) {
	p, err := missingReader(ctx, authz.ActionActOnMissing)
	if err != nil {
		return nil, err
	}
	name, err := command.Name("name", req.GetName(), maxCallee)
	if err != nil {
		return nil, err
	}
	note, err := command.Text("note", req.GetNote(), maxNote)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.AddMissingCallResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "AddMissingCall", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		switch {
		case !who.staff:
			return command.Missing("case")
		case c.closed != nil:
			return command.Refused("closed")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO missing_child_calls (case_id, name, reached, note, user_id, called_at) VALUES ($1::uuid, $2, $3, $4, $5::uuid, $6)`, c.id, name, req.GetReached(), note, p.UserID, now); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE missing_child_cases SET row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING row_version`, c.id).Scan(&c.version)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CloseMissingCase closes a case: the child is found, or for one of the check-in she is excused.
func (s *Missing) CloseMissingCase(ctx context.Context, req *safetyv1.CloseMissingCaseRequest) (*safetyv1.CloseMissingCaseResponse, error) {
	p, err := missingReader(ctx, authz.ActionActOnMissing)
	if err != nil {
		return nil, err
	}
	outcome := outcomeFound
	switch req.GetOutcome() {
	case safetyv1.MissingOutcome_MISSING_OUTCOME_UNSPECIFIED, safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND:
	case safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED:
		outcome = outcomeExcused
	default:
		return nil, command.Invalid("outcome")
	}
	note, err := command.Text("note", req.GetNote(), maxNote)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.CloseMissingCaseResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "CloseMissingCase", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		switch {
		case !who.staff:
			return command.Missing("case")
		case c.closed != nil:
			return command.Refused("closed")
		case c.policeKnows():
			return command.Refused("police")
		case outcome == outcomeExcused && c.source == sourceEvacuation:
			return command.Invalid("outcome")
		}
		return closeCase(ctx, tx, now, c, p.UserID, outcome, "", note)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AnswerMissingCase is what a guardian says who was told.
func (s *Missing) AnswerMissingCase(ctx context.Context, req *safetyv1.AnswerMissingCaseRequest) (*safetyv1.AnswerMissingCaseResponse, error) {
	p, err := missingReader(ctx, authz.ActionAnswerMissing)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.AnswerMissingCaseResponse{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "AnswerMissingCase", req.GetCaseId(), out, func(tx pgx.Tx, now time.Time, c *missingCase, who relation) error {
		if !who.parent {
			return command.Missing("case")
		}
		if c.closed != nil {
			return command.Refused("closed")
		}
		parents, err := custodians(ctx, tx, command.Today(now), c.student)
		if err != nil {
			return err
		}
		hint := !slices.ContainsFunc(parents, func(g people.ListedGuardian) bool { return g.UserID == p.UserID })
		if _, err := tx.Exec(ctx, `INSERT INTO missing_child_answers (case_id, user_id, with_me, answered_at, hint) VALUES ($1::uuid, $2::uuid, $3, $4, $5)
			ON CONFLICT (case_id, user_id) DO UPDATE SET with_me = EXCLUDED.with_me, answered_at = EXCLUDED.answered_at, hint = EXCLUDED.hint`, c.id, p.UserID, req.GetWithMe(), now, hint); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING row_version`, c.id).Scan(&c.version); err != nil {
			return err
		}
		switch {
		case hint:
			// She is linked for information only: somebody asks a parent with custody, and nothing else changes.
			return tellCase(ctx, tx, now, p.UserID, c, caseHint, officeOf)
		case !req.GetWithMe():
			if c.source == sourceEvacuation {
				return nil
			}
			return escalate(ctx, tx, now, p.UserID, c)
		case c.policeKnows():
			if err := tellCase(ctx, tx, now, p.UserID, c, caseWithParent, staffOf); err != nil {
				return err
			}
			answered := *c // only the police keeps this one open
			answered.outcome, answered.outcomeUser = outcomeWithParent, p.UserID
			return closeOthers(ctx, tx, now, &answered, p.UserID)
		}
		return closeCase(ctx, tx, now, c, p.UserID, outcomeWithParent, p.UserID, "")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// late is what a case says of the ticks that arrived after the end, as its row holds it.
type late struct {
	state, by    *string
	at, received *time.Time
}

func seenOf(p *somebody) late {
	t := p.sight
	if t == nil {
		return late{}
	}
	said := storedState[t.state]
	out := late{state: &said, at: &t.tapped, received: &t.received}
	if t.userID != "" {
		out.by = &t.userID
	}
	return out
}

// seenLate writes what the late ticks say together on the open case of the child, and tells everybody who knows of it when that is something else than before,
// also that a sighting was taken back.
func seenLate(ctx context.Context, tx pgx.Tx, now time.Time, event string, p *somebody, by string) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	list, err := readCases(ctx, tx, `WHERE m.event_id = $1::uuid AND m.student_id = NULLIF($2, '')::uuid AND m.closed_at IS NULL FOR UPDATE OF m`, event, p.student)
	if err != nil || len(list) == 0 {
		return err
	}
	c, seen := list[0], seenOf(p)
	was, said := c.seenState, ""
	if seen.state != nil {
		said = *seen.state
	}
	if was == said && (said == "" || c.seenAt.Equal(*seen.at)) {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE missing_child_cases SET seen_state = $2, seen_at = $3, seen_by = $4::uuid, seen_received_at = $5, row_version = row_version + 1 WHERE case_id = $1::uuid`,
		c.id, seen.state, seen.at, seen.by, seen.received); err != nil {
		return err
	}
	before := clockAt(c.seenAt)
	if c, err = caseByID(ctx, tx, c.id); err != nil {
		return err
	}
	switch {
	case said == "":
		c.unseen = before
		err = tellCase(ctx, tx, now, by, c, caseUnseen, everybodyOf)
	case was != said:
		err = tellCase(ctx, tx, now, by, c, caseSeen, everybodyOf)
	}
	if err != nil {
		return err
	}
	return changedCase(ctx, tx, now, c)
}

// Undecided is the job of parents who wait: every school admin hears again, as long as nobody has decided.
func (s *Missing) Undecided(ctx context.Context, job jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		list, err := readCases(ctx, tx, `WHERE m.case_id = $1::uuid AND m.closed_at IS NULL AND m.parents_told_at IS NULL FOR UPDATE OF m`, string(job.Payload))
		if err != nil || len(list) == 0 {
			return err
		}
		c := list[0]
		times, err := settings.ReadDay(ctx, tx)
		if err != nil {
			return err
		}
		quiet, err := s.asleep(ctx, tx, now, c)
		if err != nil {
			return err
		}
		// Nobody is called at night; it goes on when the next school day begins.
		if at := clockOf(now); quiet || at >= times.Ends && !now.Before(c.opened.Add(lastCalls)) || at < times.Begins && !command.Today(c.opened).Equal(command.Today(now)) {
			next, err := nextMorning(ctx, tx, now, times)
			if err != nil || next.IsZero() {
				return err
			}
			return decideBy(ctx, tx, now, c.id, next)
		}
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		who := adminsOf
		if c.source != sourceEvacuation {
			who = staffOf // the team of the level may decide it too
		}
		if err := tellCase(ctx, tx, now, "", c, map[bool]string{false: caseUndecided, true: caseUnreached}[c.unreached()], who); err != nil {
			return err
		}
		if err := decideBy(ctx, tx, now, c.id, now.Add(r.takeOver)); err != nil {
			return err
		}
		// The numbers of the parents stand on the pages of the coach and of whoever ended the alarm from now on.
		if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING row_version`, c.id).Scan(&c.version); err != nil {
			return err
		}
		return changedCase(ctx, tx, now, c)
	}))
}

// changedCase tells the open pages of whoever knows of the case, naming nobody.
func changedCase(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase) error {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM missing_child_told WHERE case_id = $1::uuid UNION SELECT opened_by::text FROM missing_child_cases WHERE case_id = $1::uuid AND opened_by IS NOT NULL ORDER BY 1`, c.id)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, id := range users {
		scopes = append(scopes, events.UserScope(id))
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventMissing, EntityID: c.id, RowVersion: c.version})
}

// numbersOf are the numbers of the guardians with custody whom no pickup restriction names.
func numbersOf(ctx context.Context, tx pgx.Tx, today time.Time, student string) ([]*safetyv1.MissingNumber, error) {
	parents, err := custodians(ctx, tx, today, student)
	if err != nil {
		return nil, err
	}
	var out []*safetyv1.MissingNumber
	for _, g := range parents {
		for _, n := range g.Contact.Phones {
			out = append(out, &safetyv1.MissingNumber{Name: g.FirstName + " " + g.LastName, Role: g.Role, Phone: n.Number})
		}
	}
	return out, nil
}

// contactsOf are the emergency contacts of the child in the order of the family, after the parents: whom the office calls when no parent answers. Nobody stands
// there whom a pickup restriction names.
func contactsOf(ctx context.Context, tx pgx.Tx, today time.Time, student string) ([]*safetyv1.MissingNumber, error) {
	list, err := contacts.Of(ctx, tx, today, student)
	if err != nil {
		return nil, err
	}
	notTo, err := people.NotToEach(ctx, tx, people.On(today), []string{student})
	if err != nil {
		return nil, err
	}
	var out []*safetyv1.MissingNumber
	for _, c := range list.Contacts {
		if c.Guardian || slices.ContainsFunc(notTo[student], func(n people.NotTo) bool { return n.Is("", c.Name) }) {
			continue
		}
		for _, n := range c.Phones {
			out = append(out, &safetyv1.MissingNumber{Name: c.Name, Role: c.Relationship, Phone: n})
		}
	}
	return out, nil
}

var _ safetyv1.MissingCaseServiceServer = (*Missing)(nil)
