package safety

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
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
	policeBy                        string
	seenState, seenBy               string
	seenAt, seenReceived            *time.Time
	closed                          *time.Time
	closedBy, outcome, outcomeName  string
	version                         int64
	// coachID and coachName are the coach of the child on the day of the case, by her last class up to it: whoever stands on the list of an alarm is at the
	// school, also while the classes of a new year are not entered yet (attending.At).
	coachID, coachName string
	// unseen is the time of a sighting that was just taken back, for its notice.
	unseen string
}

// waits: the parents do not know, and nobody has closed the case.
func (c *missingCase) waits() bool { return c.parentsTold == nil && c.closed == nil }

// unreached: the parents should have heard, and nobody could be reached.
func (c *missingCase) unreached() bool { return c.waits() && c.parentsTried != nil }

// policeKnows: the police was informed, and nobody has called her off.
func (c *missingCase) policeKnows() bool { return c.police != nil && c.policeOff == nil }

const cases = `
	SELECT m.case_id::text, m.student_id::text, s.first_name, s.last_name, m.class_name, coalesce(m.event_id::text, ''), m.site_name, m.drill, m.opened_at,
	       coalesce(m.opened_by::text, ''), coalesce(o.first_name || ' ' || o.last_name, ''), m.told, m.tells_office, m.parents_wait_since, m.parents_told_at,
	       coalesce(t.first_name || ' ' || t.last_name, ''), m.parents_tried_at, m.parents_missed, m.police_at, m.police_off_at, coalesce(p.first_name || ' ' || p.last_name, ''), coalesce(m.seen_state, ''),
	       coalesce(z.first_name || ' ' || z.last_name, ''), m.seen_at, m.seen_received_at, m.closed_at, coalesce(c.first_name || ' ' || c.last_name, ''),
	       coalesce(m.outcome, ''), coalesce(w.first_name || ' ' || w.last_name, ''), m.row_version, coalesce(h.user_id::text, ''), coalesce(h.first_name || ' ' || h.last_name, '')
	FROM missing_child_cases m JOIN students s USING (student_id) LEFT JOIN users o ON o.user_id = m.opened_by LEFT JOIN users t ON t.user_id = m.parents_told_by
	LEFT JOIN users p ON p.user_id = m.police_by LEFT JOIN users z ON z.user_id = m.seen_by LEFT JOIN users c ON c.user_id = m.closed_by LEFT JOIN users w ON w.user_id = m.outcome_user_id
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
			&c.version, &c.coachID, &c.coachName)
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
type relation struct{ staff, admin, office, parent bool }

func relationTo(ctx context.Context, tx pgx.Tx, p session.Principal, c *missingCase) (relation, error) {
	out := relation{admin: p.Roles.Has(authz.RoleSchoolAdmin), office: p.Roles&authz.Office != 0}
	var known, parent bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(NOT parent), false), coalesce(bool_or(parent), false) FROM missing_child_told WHERE case_id = $1::uuid AND user_id = $2::uuid`,
		c.id, p.UserID).Scan(&known, &parent); err != nil {
		return out, err
	}
	out.staff = out.office || p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0 && (known || c.openedBy == p.UserID)
	out.parent = parent && p.Roles.Has(authz.RoleGuardian)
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
		Day: command.WireDay(command.Today(c.opened)), Since: clockOf(c.opened), AsParent: !who.staff, Closed: clockAt(c.closed)}
	if c.policeKnows() {
		out.Police = clockOf(*c.police)
	}
	if c.seenAt != nil {
		out.Seen, out.SeenReceived = &safetyv1.EvacuationTick{State: states[c.seenState], By: c.seenBy, Clock: clockAt(c.seenAt)}, clockAt(c.seenReceived)
	}
	switch c.outcome {
	case outcomeFound:
		out.Outcome, out.ClosedBy = safetyv1.MissingOutcome_MISSING_OUTCOME_FOUND, c.closedBy
	case outcomeWithParent:
		out.Outcome, out.ClosedBy = safetyv1.MissingOutcome_MISSING_OUTCOME_WITH_PARENT, c.outcomeName
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT phone FROM school_settings), '')`).Scan(&out.SchoolPhone); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT u.first_name || ' ' || u.last_name, a.answered_at, a.with_me FROM missing_child_answers a JOIN users u USING (user_id)
		WHERE a.case_id = $1::uuid AND ($3 OR a.user_id = $2::uuid) ORDER BY a.answered_at, a.user_id`, c.id, p.UserID, who.staff)
	if err != nil {
		return nil, err
	}
	var name string
	var at time.Time
	var with bool
	if _, err := pgx.ForEachRow(rows, []any{&name, &at, &with}, func() error {
		out.Answers = append(out.Answers, &safetyv1.MissingAnswer{Name: name, Clock: clockOf(at), WithMe: with})
		return nil
	}); err != nil || !who.staff {
		return out, err
	}
	out.EvacuationId, out.ParentsWait, out.ParentsTold, out.ParentsToldBy, out.MayTell = c.event, c.waits(), clockAt(c.parentsTold), c.parentsToldBy, who.admin && c.waits()
	out.Office, out.Told, out.OpenedBy = c.office, c.told, c.openedByName
	out.NobodyReached, out.NotReached = c.unreached(), c.parentsMissed
	if out.Police != "" {
		out.PoliceBy = c.policeBy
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
	if !who.office && !c.unreached() {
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
	out.Numbers, err = numbersOf(ctx, tx, today, c.student)
	return out, err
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
