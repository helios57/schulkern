package logins

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// KeepDays is how long the logins of a child stay after she left the school (category LOGINS, DATA-MODEL §5): so long, from the day she counts as gone,
// the office still finds them to close the accounts at the services. After it nobody opens them any more, whether the nightly deletion has run or not.
const KeepDays = 30

// child is a student with what the caller may do with her logins now.
type child struct {
	id, first, last             string
	classID, class, site, level string
	// day is the day whose class and coach count for her: today, else the first day of her next enrolment, else the last day of her last one.
	day time.Time
	// leftOn is the last day of a child who left, goesOn the day her logins are deleted; nil for everybody else, also in the summer.
	leftOn, goesOn *time.Time
	birth          *time.Time
	mobile, email  string
	locale         string
	// why is what gives the caller the right; it goes into the log.
	why why
	// read opens her logins, write changes them. staff is somebody who does so for the school: she sees what identifies the child, and prints.
	read, write, staff bool
}

func (c child) name() string { return c.first + " " + c.last }

// prints reports whether the caller gets the slip of this child: whoever opens her for the school, and her guardian with custody (issue #398, head of the
// partner school, 2026-12-25); a student only looks.
func (c child) prints() bool { return c.staff || c.read && c.why.reason == reasonCustody }

// The reasons of a right, as login_log.reason and the enum LoginReason name them.
const (
	reasonOffice    = "OFFICE"
	reasonCoach     = "COACH"
	reasonDeputy    = "DEPUTY"
	reasonTeaches   = "TEACHES"
	reasonOwn       = "OWN"
	reasonCustody   = "CUSTODY"
	reasonRetention = "RETENTION"
)

// why is a reason; for a teacher since when she teaches the child, and which member of the staff entered the child into her lesson.
type why struct {
	reason    string
	since     *time.Time
	enteredBy string
}

// childrenSQL reads the children whose logins still exist on the day $1, all or those of $2; $3 to $5 are who has left,
// her last day and the day since when that is certain (attending.At).
var childrenSQL = `
	SELECT s.student_id::text, s.first_name, s.last_name, c.class_id::text, c.name, coalesce(c.site_id::text, ''),
	       coalesce(student_level_id(s.student_id, r.day, r.day)::text, ''), r.day, g.last,
	       g.since + ` + strconv.Itoa(KeepDays) + `,
	       s.birth_date, coalesce(s.mobile, ''), coalesce(s.email::text, ''), s.preferred_locale
	FROM students s
	JOIN LATERAL (
		SELECT e.class_id, least(greatest($1::date, lower(e.active_period)), coalesce(upper(e.active_period), 'infinity'::date) - 1) AS day
		FROM student_enrollments e WHERE e.student_id = s.student_id
		ORDER BY CASE WHEN e.active_period @> $1::date THEN 0 WHEN lower(e.active_period) > $1::date THEN 1 ELSE 2 END,
		         CASE WHEN lower(e.active_period) > $1::date THEN lower(e.active_period) END, lower(e.active_period) DESC LIMIT 1) r ON true
	JOIN classes c ON c.class_id = r.class_id
	LEFT JOIN unnest($3::uuid[], $4::date[], $5::date[]) AS g (id, last, since) ON g.id = s.student_id
	WHERE (g.last IS NULL OR g.since + ` + strconv.Itoa(KeepDays) + ` > $1::date) AND (cardinality($2::uuid[]) = 0 OR s.student_id = ANY($2::uuid[]))
	ORDER BY lower(s.last_name), lower(s.first_name), s.student_id`

// children is the one answer to "whose logins may she open now, and may she change them": every RPC, slip and list asks here, in the transaction
// that answers. ids narrows it to these children; none asks for all of them. A teacher also gets the other children of the school, not readable, because
// she may know their names, and so does the office for a child it is kept from; everybody else gets only those she may open.
//
//   - Nobody whom a pickup restriction of the child names, whatever she is at the school, also when it begins later (REQ-CUST-SAFE-012).
//   - Whoever of the staff is linked to the child as a guardian: only what she reads as one (people.OwnChildren).
//   - The office: every child, until 30 days after she left.
//   - A teacher: her coachees (also as the deputy of today) to read and change, before the first and between two school years by the coming or the last
//     class; the children she teaches in the running epoch to read. Nobody who left.
//   - A student: herself. A guardian: the children she has custody of today, never as an information-only guardian.
func (s *Service) children(ctx context.Context, db people.Querier, now time.Time, p session.Principal, ids ...string) ([]child, error) {
	today := command.Today(now)
	if ids == nil {
		ids = []string{}
	}
	_, left, err := attending.At(ctx, db, today, ids...)
	if err != nil {
		return nil, fmt.Errorf("logins: reading the children: %w", err)
	}
	gone, last, since := []string{}, []time.Time{}, []time.Time{}
	for id, x := range left {
		gone, last, since = append(gone, id), append(last, x.Last), append(since, x.Since)
	}
	rows, err := db.Query(ctx, childrenSQL, command.ISO(today), ids, gone, last, since)
	if err != nil {
		return nil, fmt.Errorf("logins: reading the children: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c child, err error) {
		err = r.Scan(&c.id, &c.first, &c.last, &c.classID, &c.class, &c.site, &c.level, &c.day, &c.leftOn, &c.goesOn, &c.birth, &c.mobile, &c.email, &c.locale)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("logins: reading the children: %w", err)
	}
	barred, err := people.RestrictedFor(ctx, db, people.Days{From: today}, p.UserID)
	if err != nil {
		return nil, err
	}
	office, teacher := p.Roles&authz.Office != 0, p.Roles.Has(authz.RoleTeacher)
	switch {
	case office:
		for i := range list {
			list[i].read, list[i].write, list[i].staff, list[i].why = true, true, true, why{reason: reasonOffice}
		}
	case teacher:
		if err := s.taught(ctx, db, today, p.UserID, list); err != nil {
			return nil, err
		}
	}
	own, err := people.OwnChildren(ctx, db, today, p.UserID)
	if err != nil {
		return nil, err
	}
	family, err := familyChildren(ctx, db, today, p)
	if err != nil {
		return nil, err
	}
	for i := range list {
		c := &list[i]
		if own[c.id] {
			c.read, c.write, c.staff, c.why = false, false, false, why{}
		}
		if reason := family[c.id]; reason != "" && !c.read {
			c.read, c.why = true, why{reason: reason}
		}
		if barred[c.id] {
			c.read, c.write, c.staff, c.why = false, false, false, why{}
		}
	}
	return slices.DeleteFunc(list, func(c child) bool { return !c.read && (!office && !teacher || c.leftOn != nil) }), nil
}

// taught sets what a teacher may do with each child of the list.
func (s *Service) taught(ctx context.Context, db people.Querier, today time.Time, userID string, list []child) error {
	byDay := map[time.Time][]string{} // in a school year this is one day
	for _, c := range list {
		if c.leftOn == nil {
			byDay[c.day] = append(byDay[c.day], c.id)
		}
	}
	coachees, own := map[string]bool{}, map[string]bool{}
	for day, ids := range byDay {
		r, err := people.CoachRelationsAt(ctx, db, day, today, userID, ids...)
		if err != nil {
			return err
		}
		mine, err := people.OwnCoachees(ctx, db, day, userID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			coachees[id], own[id] = r.CoachOf(id), slices.Contains(mine, id)
		}
	}
	lessons, err := s.duty.Taught(ctx, db, today, userID)
	if err != nil {
		return err
	}
	for i := range list {
		c := &list[i]
		if c.leftOn != nil {
			continue
		}
		if coachees[c.id] {
			c.read, c.write, c.why = true, true, why{reason: reasonDeputy}
			if own[c.id] {
				c.why.reason = reasonCoach
			}
		} else if l, ok := lessons[c.id]; ok {
			c.read, c.why = true, why{reasonTeaches, &l.Since, l.EnteredBy}
		}
		c.staff = c.read
	}
	return nil
}

// one is children for one child whom the caller may open; PERMISSION_DENIED "student" for any other, also for an unknown one.
func (s *Service) one(ctx context.Context, db people.Querier, now time.Time, p session.Principal, studentID string) (child, error) {
	list, err := s.children(ctx, db, now, p, studentID)
	if err != nil {
		return child{}, err
	}
	if len(list) != 1 || !list[0].read {
		return child{}, errDenied
	}
	return list[0], nil
}

// familyChildren are the students whose logins the person reads as the family, with the reason: herself, and her children by parentsOf.
func familyChildren(ctx context.Context, db people.Querier, today time.Time, p session.Principal) (map[string]string, error) {
	out := map[string]string{}
	if p.Roles.Has(authz.RoleStudentOS) {
		rows, err := db.Query(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID)
		if err != nil {
			return nil, fmt.Errorf("logins: reading the student: %w", err)
		}
		own, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, fmt.Errorf("logins: reading the student: %w", err)
		}
		for _, id := range own {
			out[id] = reasonOwn
		}
	}
	if !p.Roles.Has(authz.RoleGuardian) {
		return out, nil
	}
	links, err := people.GuardianRelations(ctx, db, today, p.UserID)
	if err != nil {
		return nil, err
	}
	for id := range links.Guardian {
		parents, err := parentsOf(ctx, db, today, id)
		if err != nil {
			return nil, err
		}
		if slices.Contains(parents, p.UserID) {
			out[id] = reasonCustody
		}
	}
	return out, nil
}

// parentsOf are the accounts of the guardians who read a child's logins on the day, and who are told when they change.
func parentsOf(ctx context.Context, db people.Querier, today time.Time, studentID string) ([]string, error) {
	list, err := people.InformedGuardians(ctx, db, today, people.Days{From: today}, studentID)
	if err != nil {
		return nil, err
	}
	return people.UserIDs(people.WithCustody(list)), nil
}

// familyOf are the accounts of a child's family who read her logins on the day: herself and parentsOf.
func familyOf(ctx context.Context, db people.Querier, today time.Time, studentID string) ([]string, error) {
	out, err := parentsOf(ctx, db, today, studentID)
	if err != nil {
		return nil, err
	}
	var own string
	if err := db.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, studentID).Scan(&own); err != nil {
		return nil, fmt.Errorf("logins: reading the student: %w", err)
	}
	if own != "" {
		out = append(out, own)
	}
	return out, nil
}
