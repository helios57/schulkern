package safety

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// missingCase is a row of missing_child_cases with the names around it.
type missingCase struct {
	id, student, first, last, class string
	event, site                     string
	drill                           bool
	opened                          time.Time
	openedBy, openedByName, told    string
	office                          bool
	waitSince, parentsTold          *time.Time
	parentsToldBy                   string
	parentsTried                    *time.Time
	parentsMissed                   []string
	police, policeOff               *time.Time
	policeBy, policeByID            string
	seenState, seenBy               string
	seenAt, seenReceived            *time.Time
	closed                          *time.Time
	closedBy, outcome, outcomeName  string
	version                         int64
	// Of a case from the check-in: its list, the half-day and the level, where the child was seen last, and until when the guardians may answer.
	source, roll, level, lastSeen string
	half                          int
	// since is when somebody missed her first; found is the tick that ended the case, nil when none did.
	since                 time.Time
	found                 *time.Time
	knew                  *time.Time // when somebody knew where she was, for a closing by what was said before it; not stored
	windowEnds, escalated *time.Time
	taken                 *time.Time
	takenBy, outcomeNote  string
	outcomeUser           string // the guardian with whom she is
	// coachID and coachName are the coach of the child on the day of the case, by her last class up to it: whoever stands on the list of an alarm is at the
	// school, also while the classes of a new year are not entered yet (attending.At).
	coachID, coachName string
	// unseen is the time of a sighting that was just taken back, for its notice.
	unseen string
	// seenHere: the sighting is one of the check-in, not one at the assembly point.
	seenHere bool
}

// wasHere: a tick from before she was missed ended the case.
func (c *missingCase) wasHere() bool { return c.found != nil && !c.found.After(c.since) }

// waits: the parents do not know, and nobody has closed the case.
func (c *missingCase) waits() bool { return c.parentsTold == nil && c.closed == nil }

// undecided: somebody has yet to decide whether the parents are told.
func (c *missingCase) undecided() bool { return c.waits() && c.parentsTried == nil }

// unreached: the parents should have heard, and nobody could be reached.
func (c *missingCase) unreached() bool { return c.waits() && c.parentsTried != nil }

// policeKnows: the police was informed, and nobody has called her off.
func (c *missingCase) policeKnows() bool { return c.police != nil && c.policeOff == nil }

const cases = `
	SELECT m.case_id::text, m.student_id::text, s.first_name, s.last_name, m.class_name, coalesce(m.event_id::text, ''), m.site_name, m.drill, m.opened_at,
	       coalesce(m.opened_by::text, ''), coalesce(o.first_name || ' ' || o.last_name, ''), m.told, m.tells_office, m.parents_wait_since, m.parents_told_at,
	       coalesce(t.first_name || ' ' || t.last_name, ''), m.parents_tried_at, m.parents_missed, m.police_at, m.police_off_at, coalesce(p.first_name || ' ' || p.last_name, ''), coalesce(m.seen_state, ''),
	       coalesce(z.first_name || ' ' || z.last_name, ''), m.seen_at, m.seen_received_at, m.closed_at, coalesce(c.first_name || ' ' || c.last_name, ''),
	       coalesce(m.outcome, ''), coalesce(w.first_name || ' ' || w.last_name, ''), m.row_version, coalesce(h.user_id::text, ''), coalesce(h.first_name || ' ' || h.last_name, ''),
	       m.source, coalesce(m.roll_call_id::text, ''), m.level_name, m.last_seen, coalesce(m.half, 0)::int, m.window_ends, m.escalated_at, m.taken_at, coalesce(b.first_name || ' ' || b.last_name, ''), m.outcome_note, coalesce(m.police_by::text, ''),
	       coalesce(m.since_at, m.opened_at), m.found_at, coalesce(m.outcome_user_id::text, ''), m.seen_here
	FROM missing_child_cases m JOIN students s USING (student_id) LEFT JOIN users o ON o.user_id = m.opened_by LEFT JOIN users t ON t.user_id = m.parents_told_by
	LEFT JOIN users p ON p.user_id = m.police_by LEFT JOIN users z ON z.user_id = m.seen_by LEFT JOIN users c ON c.user_id = m.closed_by LEFT JOIN users w ON w.user_id = m.outcome_user_id
	LEFT JOIN users b ON b.user_id = m.taken_by
	LEFT JOIN LATERAL (SELECT n.class_id, n.coach_user_id FROM student_enrollments n WHERE n.student_id = m.student_id AND lower(n.active_period) <= (m.opened_at AT TIME ZONE 'Europe/Zurich')::date
		ORDER BY lower(n.active_period) DESC LIMIT 1) e ON true LEFT JOIN classes k ON k.class_id = e.class_id
	LEFT JOIN users h ON h.user_id = coalesce(e.coach_user_id, k.class_teacher_user_id) `

func readCases(ctx context.Context, db command.Querier, where string, args ...any) ([]*missingCase, error) {
	rows, err := db.Query(ctx, cases+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*missingCase, error) {
		c := &missingCase{}
		return c, r.Scan(&c.id, &c.student, &c.first, &c.last, &c.class, &c.event, &c.site, &c.drill, &c.opened, &c.openedBy, &c.openedByName, &c.told, &c.office, &c.waitSince,
			&c.parentsTold, &c.parentsToldBy, &c.parentsTried, &c.parentsMissed, &c.police, &c.policeOff, &c.policeBy, &c.seenState, &c.seenBy, &c.seenAt, &c.seenReceived, &c.closed, &c.closedBy, &c.outcome, &c.outcomeName,
			&c.version, &c.coachID, &c.coachName, &c.source, &c.roll, &c.level, &c.lastSeen, &c.half, &c.windowEnds, &c.escalated, &c.taken, &c.takenBy, &c.outcomeNote, &c.policeByID,
			&c.since, &c.found, &c.outcomeUser, &c.seenHere)
	})
}

func caseByID(ctx context.Context, tx pgx.Tx, id string) (*missingCase, error) {
	if !command.IsUUID(id) {
		return nil, command.Missing("case")
	}
	list, err := readCases(ctx, tx, `WHERE m.case_id = $1::uuid`, id)
	if err == nil && len(list) == 0 {
		err = command.Missing("case")
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// relation is what somebody is to a case. staff: she reads it as the office, because she was told of it, or because she ended the alarm; parent: she was
// told of it as a guardian, and reads what a guardian reads, also when she works at the school: the question to her is whether the child is with her.
type relation struct{ staff, admin, office, parent, known bool }

// mayTell: a school admin decides about the parents, and in a case of the check-in the team that was told of it too.
func (r relation) mayTell(c *missingCase) bool {
	return r.admin || c.source != sourceEvacuation && r.staff && r.known && !r.office
}

func relationTo(ctx context.Context, tx pgx.Tx, p session.Principal, c *missingCase) (relation, error) {
	out := relation{admin: p.Roles.Has(authz.RoleSchoolAdmin), office: p.Roles&authz.Office != 0}
	var known, parent bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(NOT parent), false), coalesce(bool_or(parent), false) FROM missing_child_told WHERE case_id = $1::uuid AND user_id = $2::uuid`,
		c.id, p.UserID).Scan(&known, &parent); err != nil {
		return out, err
	}
	out.staff = out.office || p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0 && (known || c.openedBy == p.UserID)
	out.known = known
	// A guardian who knows of her case of a day before finds the one that took its place when it is decided that she is told, or when it is closed.
	out.parent = parent && p.Roles.Has(authz.RoleGuardian) && !c.undecided()
	return out, nil
}

func clockAt(t *time.Time) string {
	if t == nil {
		return ""
	}
	return clockOf(*t)
}

// wire is a case as the reader sees it.
func (c *missingCase) wire(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, who relation) (*safetyv1.MissingCase, error) {
	out := &safetyv1.MissingCase{Id: c.id, StudentId: c.student, FirstName: c.first, FullName: c.first + " " + c.last, ClassName: c.class, Drill: c.drill, Site: c.site,
		Day: command.WireDay(command.Today(c.opened)), Since: clockOf(c.since), AsParent: !who.staff, Closed: clockAt(c.closed)}
	if c.policeKnows() {
		out.Police = clockOf(*c.police)
	}
	if c.seenAt != nil {
		out.Seen, out.SeenReceived = &safetyv1.EvacuationTick{State: states[c.seenState], By: c.seenBy, Clock: clockAt(c.seenAt)}, clockAt(c.seenReceived)
		out.SeenHere = c.seenHere
	}
	switch c.outcome {
	case outcomeFound:
		out.Outcome, out.ClosedBy = safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND, c.closedBy
		if c.wasHere() {
			out.WasHere = clockOf(*c.found)
		}
	case outcomeWithParent:
		out.Outcome, out.ClosedBy = safetyv1.MissingOutcome_MISSING_OUTCOME_WITH_PARENT, c.outcomeName
	case outcomeLate:
		out.Outcome, out.ClosedBy, out.Closed = safetyv1.MissingOutcome_MISSING_OUTCOME_LATE, c.closedBy, c.outcomeNote
	case outcomeExcused:
		out.Outcome, out.ClosedBy = safetyv1.MissingOutcome_MISSING_OUTCOME_EXCUSED, c.closedBy
	case outcomeReported:
		out.Outcome = safetyv1.MissingOutcome_MISSING_OUTCOME_REPORTED
	case outcomeReplaced:
		out.Outcome = safetyv1.MissingOutcome_MISSING_OUTCOME_REPLACED
	case outcomeLeft:
		out.Outcome = safetyv1.MissingOutcome_MISSING_OUTCOME_LEFT
	}
	out.Source, out.Part, out.LevelName, out.LastSeen = wireSource[c.source], corev1.DayPart(c.half), c.level, c.lastSeen
	if out.GroupId = c.event; c.source != sourceEvacuation {
		out.GroupId = c.roll
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT phone FROM school_settings), '')`).Scan(&out.SchoolPhone); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT u.first_name || ' ' || u.last_name, a.answered_at, a.with_me, a.hint FROM missing_child_answers a JOIN users u USING (user_id)
		WHERE a.case_id = $1::uuid AND ($3 OR a.user_id = $2::uuid) ORDER BY a.answered_at, a.user_id`, c.id, p.UserID, who.staff)
	if err != nil {
		return nil, err
	}
	var name string
	var at time.Time
	var with, hint bool
	if _, err := pgx.ForEachRow(rows, []any{&name, &at, &with, &hint}, func() error {
		out.Answers = append(out.Answers, &safetyv1.MissingAnswer{Name: name, Clock: clockOf(at), WithMe: with, Hint: hint})
		return nil
	}); err != nil || !who.staff {
		return out, err
	}
	out.EvacuationId, out.ParentsWait, out.ParentsTold, out.ParentsToldBy, out.MayTell = c.event, c.waits(), clockAt(c.parentsTold), c.parentsToldBy, who.mayTell(c) && c.waits()
	out.Office, out.Told, out.OpenedBy = c.office, c.told, c.openedByName
	out.NobodyReached, out.NotReached = c.unreached(), c.parentsMissed
	if out.Police != "" {
		out.PoliceBy = c.policeBy
	}
	out.WindowEnds, out.Escalated, out.TakenBy, out.Taken, out.Team = clockAt(c.windowEnds), clockAt(c.escalated), c.takenBy, clockAt(c.taken), c.source != sourceEvacuation && c.waitSince != nil
	if c.outcome == outcomeFound || c.outcome == outcomeExcused {
		out.OutcomeNote = c.outcomeNote
	}
	if out.Calls, err = callsOf(ctx, tx, c.id); err != nil {
		return nil, err
	}
	if err := saidOf(ctx, tx, now, c, out); err != nil {
		return nil, err
	}
	var coachKnows bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM missing_child_told WHERE case_id = $1::uuid AND user_id = NULLIF($2, '')::uuid AND NOT parent)`, c.id, c.coachID).Scan(&coachKnows); err != nil {
		return nil, err
	}
	if coachKnows {
		out.Coach = c.coachName
	}
	today := command.Today(now)
	notTo, err := people.NotToEach(ctx, tx, people.On(today), []string{c.student})
	if err != nil {
		return nil, err
	}
	for _, x := range notTo[c.student] {
		out.NotTo = append(out.NotTo, x.Name)
	}
	if c.closed != nil {
		return out, nil
	}
	// Whoever nobody could reach by a notice is called at once, by everybody who reads the case.
	if c.source == sourceEvacuation && !who.office && !c.unreached() {
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return nil, err
		}
		// Whoever cannot decide has the numbers from the first take-over time on, as long as the case is open, also once the parents know.
		if now.Before(c.opened.Add(r.takeOver)) {
			out.NumbersLater = c.waits()
			return out, nil
		}
	}
	if out.Numbers, err = numbersOf(ctx, tx, today, c.student); err != nil || c.source == sourceEvacuation {
		return out, err
	}
	more, err := contactsOf(ctx, tx, today, c.student)
	out.Numbers = append(out.Numbers, more...)
	return out, err
}

var wireSource = map[string]safetyv1.MissingSource{sourceEvacuation: safetyv1.MissingSource_MISSING_SOURCE_EVACUATION, sourceRollCall: safetyv1.MissingSource_MISSING_SOURCE_ROLL_CALL,
	sourceGone: safetyv1.MissingSource_MISSING_SOURCE_GONE}

func callsOf(ctx context.Context, tx pgx.Tx, id string) ([]*safetyv1.MissingCall, error) {
	rows, err := tx.Query(ctx, `SELECT c.name, c.reached, c.note, coalesce(u.first_name || ' ' || u.last_name, ''), c.called_at FROM missing_child_calls c LEFT JOIN users u USING (user_id)
		WHERE c.case_id = $1::uuid ORDER BY c.called_at, c.call_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*safetyv1.MissingCall, error) {
		x := &safetyv1.MissingCall{}
		var at time.Time
		err := r.Scan(&x.Name, &x.Reached, &x.Note, &x.By, &at)
		x.Clock = clockOf(at)
		return x, err
	})
}

// saidOf puts on a case of the check-in everything that was said of the child on its day, and whether two people contradict each other.
func saidOf(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, out *safetyv1.MissingCase) error {
	if c.source == sourceEvacuation {
		return nil
	}
	times, err := settings.ReadDay(ctx, tx)
	if err != nil {
		return err
	}
	all, err := wordsOf(ctx, tx, command.Today(c.opened), times, []string{c.student})
	if err != nil {
		return err
	}
	words := inOrder(all[c.student].words)
	for _, w := range words {
		if w.is(statePresent) || w.is(stateMissing) {
			out.Said = append(out.Said, &safetyv1.EvacuationTick{Id: w.id, State: w.state, By: w.tick.by, Clock: clockOf(w.tapped)})
		}
	}
	_, day := replay(facts{words: words})
	if c.closed == nil && day.lacks != nil && command.Today(c.opened).Equal(command.Today(now)) {
		out.DecidePart = corev1.DayPart(day.lacks.half)
	}
	return nil
}

// ListOpenCases are the open cases of the caller.
func (s *Missing) ListOpenCases(ctx context.Context, _ *safetyv1.ListOpenCasesRequest) (*safetyv1.ListOpenCasesResponse, error) {
	p, err := missingReader(ctx, authz.ActionMissingCase)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.ListOpenCasesResponse{}
	err = s.run.Read(ctx, "reading the open cases", func(tx pgx.Tx, now time.Time) error {
		list, err := readCases(ctx, tx, `WHERE m.closed_at IS NULL ORDER BY m.opened_at, s.first_name, m.case_id`)
		if err != nil {
			return err
		}
		for _, c := range list {
			who, err := relationTo(ctx, tx, p, c)
			if err != nil {
				return err
			}
			if !who.staff && !who.parent {
				continue
			}
			if who.parent {
				quiet, err := s.asleep(ctx, tx, now, c)
				if err != nil {
					return err
				}
				quiet = quiet && !c.policeKnows() // while the police looks for her nobody hides that from her parents
				if quiet && !who.staff {
					continue
				}
				who.parent = !quiet
			}
			who.staff = who.staff && !who.parent
			w, err := c.wire(ctx, tx, now, p, who)
			if err != nil {
				return err
			}
			out.Cases = append(out.Cases, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetMissingCase is one case.
func (s *Missing) GetMissingCase(ctx context.Context, req *safetyv1.GetMissingCaseRequest) (*safetyv1.GetMissingCaseResponse, error) {
	p, err := missingReader(ctx, authz.ActionMissingCase)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetMissingCaseResponse{}
	err = s.run.Read(ctx, "reading a case", func(tx pgx.Tx, now time.Time) error {
		c, err := caseByID(ctx, tx, req.GetCaseId())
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
		who.staff = who.staff && !who.parent
		out.Case, err = c.wire(ctx, tx, now, p, who)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
