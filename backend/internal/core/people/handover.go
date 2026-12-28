package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// What a staff member who leaves hands to her successor (slice 5C.3; REQ-CUST-GOV-013; UJ-11.S4): the classes she leads
// with their students, her other coachees, the coaches she stands in for, and what each enabled feature keeps in her name
// (Lifecycle). It goes over one unit at a time, each in a savepoint of its own: what the successor cannot take goes to the
// fallback, and what nobody can take stays open for the school admins. What she holds on her last day goes over; what ended
// before stays under her name.

// The kinds of a unit of core; a feature adds its own ("offerings", "sheets", "modules").
const (
	HandoverClasses  = "classes"
	HandoverCoachees = "coachees"
	HandoverDeputies = "deputies"
	// ownDeputies: the periods in which somebody stands in for the leaver. They end; nobody takes them over.
	ownDeputies = "own_deputies"
)

// HandoverUnit is one thing that goes over as a whole.
type HandoverUnit struct {
	Kind, ID string
	// Name is what the preview calls it; "" where only the number counts.
	Name string
	// Students are the coachees that go over with it.
	Students []string
	// Teaching: only somebody with the role as a teacher takes it, or somebody it was given to with a reason.
	Teaching bool
}

// HandoverItem is one kind of what goes over, with how many there are and, for some kinds, their names.
type HandoverItem struct {
	Kind  string
	Count int
	Names []string
}

// HandoverItems counts units by kind, in the order of their first one; the coachees are the students of every unit, each
// once.
func HandoverItems(units []HandoverUnit) []HandoverItem {
	var out []HandoverItem
	at := func(kind string) *HandoverItem {
		i := slices.IndexFunc(out, func(x HandoverItem) bool { return x.Kind == kind })
		if i < 0 {
			i = len(out)
			out = append(out, HandoverItem{Kind: kind})
		}
		return &out[i]
	}
	students := map[string]bool{}
	for _, u := range units {
		if u.Kind != ownDeputies && u.Kind != HandoverCoachees {
			item := at(u.Kind)
			item.Count++
			if u.Name != "" {
				item.Names = append(item.Names, u.Name)
			}
		}
		for _, id := range u.Students {
			if !students[id] {
				students[id] = true
				at(HandoverCoachees).Count++
			}
		}
	}
	return out
}

// Taker is somebody things go to; no ID is nobody. Teaches is whether she takes what a teacher does: she has the role, or a reason was
// given why it is right without.
type Taker struct {
	ID, Name string
	Teaches  bool
}

// Handover is what one taker gets of a leaver.
type Handover struct {
	From, FromName string
	To             Taker
	// LastDay is the leaver's last day, as a date at midnight UTC.
	LastDay time.Time
	// Actor is who planned the exit: the changes are made in her name.
	Actor Actor
}

// After is the day after the last one.
func (h Handover) After() time.Time { return h.LastDay.AddDate(0, 0, 1) }

// Lifecycle is what a feature that keeps something in a staff member's name does when she leaves (ADR-24): core declares
// it and the owning feature implements it.
type Lifecycle interface {
	// Units lists what she holds on her last day and after it.
	Units(ctx context.Context, db Querier, userID string, lastDay time.Time) ([]HandoverUnit, error)
	// HandOver gives one of these units to h.To in a savepoint of the exit's transaction and writes the notices of everyone
	// concerned but the two into batch: they get one of their own. An error leaves the unit as it was.
	HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, u HandoverUnit, batch *notify.Batch) error
}

// Bracket is what a Lifecycle does around all units, when what follows them can only be judged once every unit has its new holder. Both run in the
// exit's transaction outside the savepoints of the units.
type Bracket interface {
	// Begin takes the locks that come before those of a unit.
	Begin(ctx context.Context, tx pgx.Tx, p HandoverPlan) error
	// End runs after the last unit.
	End(ctx context.Context, tx pgx.Tx, now time.Time, p HandoverPlan, batch *notify.Batch) error
}

// goesOn is whether an enrolment e holds on the last day $2 or later.
const goesOn = `upper(e.active_period) > $2::date`

// ledClasses are the classes c the person leads on her last day or after it.
const ledClasses = `classes c JOIN released_years y USING (academic_year_id)
	WHERE c.class_teacher_user_id = $1::uuid AND c.archived_at IS NULL AND upper(y.period) > $2::date`

// Units lists what goes over after the person's last day, of core and of every enabled feature.
func (h *Hooks) Units(ctx context.Context, db Querier, userID string, lastDay time.Time) ([]HandoverUnit, error) {
	rows, err := db.Query(ctx, `
		SELECT kind, id, name, students, kind <> 'own_deputies' FROM (
			SELECT 1 AS n, 'classes' AS kind, c.class_id::text AS id, c.name, ARRAY(SELECT e.student_id::text FROM student_enrollments e
			       WHERE e.class_id = c.class_id AND e.coach_user_id IS NULL AND `+goesOn+` ORDER BY 1) AS students
			FROM `+ledClasses+`
			UNION ALL SELECT DISTINCT 2, 'coachees', e.student_id::text, '', ARRAY[e.student_id::text]
			FROM student_enrollments e WHERE e.coach_user_id = $1::uuid AND `+goesOn+`
			UNION ALL SELECT CASE WHEN deputy_user_id = $1::uuid THEN 3 ELSE 4 END, CASE WHEN deputy_user_id = $1::uuid THEN 'deputies' ELSE 'own_deputies' END,
			       deputy_id::text, '', '{}'
			FROM coach_deputies WHERE $1::uuid IN (deputy_user_id, coach_user_id) AND upper(period) > $2::date + 1) x
		ORDER BY n, name COLLATE "und-x-icu", id`, userID, lastDay.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading what a staff member holds: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HandoverUnit])
	if err != nil {
		return nil, fmt.Errorf("people: reading what a staff member holds: %w", err)
	}
	if h == nil {
		return out, nil
	}
	for _, x := range h.lifecycles {
		units, err := x.Units(ctx, db, userID, lastDay)
		if err != nil {
			return nil, err
		}
		out = append(out, units...)
	}
	return out, nil
}

// Holds lists what would go to a successor of the person after her last day.
func (s *Service) Holds(ctx context.Context, db Querier, userID string, lastDay time.Time) ([]HandoverItem, error) {
	units, err := s.hooks.Units(ctx, db, userID, lastDay)
	return HandoverItems(units), err
}

// Open lists what a person whose access has ended still holds. A period of her own deputy that did not end counts with the
// others.
func (s *Service) Open(ctx context.Context, db Querier, userID string, lastDay time.Time) ([]HandoverItem, error) {
	units, err := s.hooks.Units(ctx, db, userID, lastDay)
	for i := range units {
		if units[i].Kind == ownDeputies {
			units[i].Kind = HandoverDeputies
		}
	}
	return HandoverItems(units), err
}

// OpenForTeacher is whether something of it takes the role as a teacher.
func (s *Service) OpenForTeacher(ctx context.Context, db Querier, userID string, lastDay time.Time) (bool, error) {
	units, err := s.hooks.Units(ctx, db, userID, lastDay)
	return slices.ContainsFunc(units, func(u HandoverUnit) bool { return u.Teaching }), err
}

// HandoverPlan is a handover with who takes over, and who takes what she cannot (no ID for nobody).
type HandoverPlan struct {
	From, FromName      string
	Successor, Fallback Taker
	LastDay             time.Time
	Actor               Actor
}

// HandedOver is the outcome of HandOver: what each of the two took over, what is still open, and whose live facts changed.
type HandedOver struct {
	Successor, Fallback []HandoverItem
	// Open are the units nobody could take: they stay with the leaver until a school admin names somebody.
	Open  []HandoverUnit
	Facts []string
}

// HandOver gives what the leaver holds to her successor, one unit at a time, and what she cannot take to the fallback. The
// families of the coachees, the coaches she stood in for, her own deputies and those concerned by a feature's data are told
// in batch; the leaver and whoever takes a unit get no notice of the single changes. The caller holds the locks of
// LockHandover and of the accounts.
func (s *Service) HandOver(ctx context.Context, tx pgx.Tx, now time.Time, p HandoverPlan, batch *notify.Batch) (HandedOver, error) {
	units, err := s.hooks.Units(ctx, tx, p.From, p.LastDay)
	if err != nil {
		return HandedOver{}, err
	}
	// The deputies of every coach concerned at once, in one order, before the first unit.
	coaches, err := deputyCoaches(ctx, tx, p.From, p.LastDay)
	if err != nil {
		return HandedOver{}, err
	}
	var students []string
	for _, u := range units {
		students = append(students, u.Students...)
	}
	if err := holdDeputies(ctx, tx, nonEmpty(append(coaches, p.From, p.Successor.ID, p.Fallback.ID)...), students...); err != nil {
		return HandedOver{}, err
	}
	var brackets []Bracket
	if s.hooks != nil {
		for _, x := range s.hooks.lifecycles {
			if b, ok := x.(Bracket); ok {
				brackets = append(brackets, b)
			}
		}
	}
	for _, b := range brackets {
		if err := b.Begin(ctx, tx, p); err != nil {
			return HandedOver{}, err
		}
	}
	out := HandedOver{Facts: nonEmpty(p.From, p.Successor.ID, p.Fallback.ID)}
	var first, second []HandoverUnit
	for _, u := range units {
		h := Handover{From: p.From, FromName: p.FromName, LastDay: p.LastDay, Actor: p.Actor}
		done := false
		for i, to := range []Taker{p.Successor, p.Fallback} {
			if to.ID == "" || u.Kind == ownDeputies || (u.Teaching && !to.Teaches) {
				continue
			}
			h.To = to
			facts, ok, err := s.attempt(ctx, tx, batch, func(tx pgx.Tx) ([]string, error) { return s.handUnit(ctx, tx, now, h, u, batch) })
			if err != nil {
				return HandedOver{}, err
			}
			if ok {
				done = true
				out.Facts = append(out.Facts, facts...)
				if i == 0 {
					first = append(first, u)
				} else {
					second = append(second, u)
				}
				break
			}
		}
		if !done && (u.Kind == HandoverDeputies || u.Kind == ownDeputies) {
			// Nobody can stand in: the period ends with the leaver, and the other one of the two is told.
			facts, ok, err := s.attempt(ctx, tx, batch, func(tx pgx.Tx) ([]string, error) {
				c, err := removeDeputy(ctx, tx, now, h.After(), h.Actor, u.ID, batch, h.From)
				return c.Users, err
			})
			if err != nil {
				return HandedOver{}, err
			}
			out.Facts = append(out.Facts, facts...)
			done = ok
		}
		if !done {
			out.Open = append(out.Open, u)
		}
	}
	for _, b := range brackets {
		if err := b.End(ctx, tx, now, p, batch); err != nil {
			return HandedOver{}, err
		}
	}
	out.Successor, out.Fallback = HandoverItems(first), HandoverItems(second)
	slices.Sort(out.Facts)
	out.Facts = slices.Compact(out.Facts)
	return out, nil
}

// attempt runs do in a savepoint; when it fails, the savepoint is undone with its notices, and ok is false. Only what the
// whole transaction cannot survive is an error: a broken connection, or a deadlock, after which the job runs again.
func (s *Service) attempt(ctx context.Context, tx pgx.Tx, batch *notify.Batch, do func(pgx.Tx) ([]string, error)) (facts []string, ok bool, err error) {
	undo := batch.Mark()
	began := false
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) (err error) {
		began = true
		facts, err = do(tx)
		return err
	})
	if err == nil {
		return facts, true, nil
	}
	undo()
	var pgErr *pgconn.PgError
	if !began || ctx.Err() != nil || (errors.As(err, &pgErr) && pgErr.Code[:2] == "40") {
		return nil, false, err
	}
	s.log.Warn("people: a unit of a handover was not taken", "class", "handover")
	return nil, false, nil
}

// handUnit gives one unit to h.To and returns the accounts whose facts changed.
func (s *Service) handUnit(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, u HandoverUnit, batch *notify.Batch) ([]string, error) {
	switch u.Kind {
	case HandoverClasses, HandoverCoachees:
		return s.handStudents(ctx, tx, now, h, u, batch)
	case HandoverDeputies:
		d, err := lockDeputy(ctx, tx, h.After(), u.ID)
		if err != nil {
			return nil, err
		}
		if d.First.Before(h.After()) {
			d.First = h.After()
		}
		c, err := SetCoachDeputy(ctx, tx, now, h.After(), h.Actor, DeputyInput{ID: d.ID, DeputyUserID: h.To.ID, First: d.First, Last: d.Last,
			Selected: d.Selected, Students: d.Students, Tell: d.Tell, untold: []string{h.From, h.To.ID}}, batch)
		return c.Users, err
	}
	for _, x := range s.hooks.lifecycles {
		units, err := x.Units(ctx, tx, h.From, h.LastDay)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(units, func(o HandoverUnit) bool { return o.Kind == u.Kind && o.ID == u.ID }) {
			return nil, x.HandOver(ctx, tx, now, h, u, batch)
		}
	}
	return nil, nil // it went with another unit
}

// DeputyAccounts are the others of the periods as a deputy that go on after her last day: a handover holds their accounts with the
// rest, in one order.
func DeputyAccounts(ctx context.Context, tx Querier, userID string, lastDay time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT CASE WHEN coach_user_id = $1::uuid THEN deputy_user_id ELSE coach_user_id END::text FROM coach_deputies
		WHERE $1::uuid IN (coach_user_id, deputy_user_id) AND upper(period) > $2::date`, userID, lastDay.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	return ids, nil
}

// LockHandover takes the locks of a handover that come before the accounts (the lock order of SaveClass): the led classes,
// then the coachees' rows.
func (s *Service) LockHandover(ctx context.Context, tx pgx.Tx, userID string, lastDay time.Time) error {
	day := lastDay.Format(time.DateOnly)
	if err := lockRows(ctx, tx, `SELECT 1 FROM `+ledClasses+` ORDER BY c.class_id FOR UPDATE OF c`, userID, day); err != nil {
		return fmt.Errorf("people: locking the led classes: %w", err)
	}
	if err := lockRows(ctx, tx, `
		SELECT 1 FROM students WHERE student_id IN (
		    SELECT e.student_id FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		    WHERE `+goesOn+` AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid)
		ORDER BY student_id FOR NO KEY UPDATE`, userID, day); err != nil {
		return fmt.Errorf("people: locking the coachees: %w", err)
	}
	return nil
}

// handStudents makes h.To the class teacher of a class, or the coach of a student with an assignment of her own. The
// families are told when the coach changes who counts for them: the one of the enrolment that runs on the last day, or of
// the next one when none runs. A change of a later school year alone tells nobody.
func (s *Service) handStudents(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, u HandoverUnit, batch *notify.Batch) ([]string, error) {
	day := h.LastDay.Format(time.DateOnly)
	class := ""
	if u.Kind == HandoverClasses {
		class = u.ID
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(s.user_id::text, '') FROM students s
		CROSS JOIN LATERAL (SELECT e.class_id, e.coach_user_id FROM student_enrollments e WHERE e.student_id = s.student_id AND `+goesOn+`
		                    ORDER BY lower(e.active_period) LIMIT 1) e
		WHERE s.student_id = ANY($1::uuid[]) AND CASE WHEN $4 = '' THEN e.coach_user_id = $3::uuid ELSE e.class_id::text = $4 AND e.coach_user_id IS NULL END
		ORDER BY s.student_id`, u.Students, day, h.From, class)
	if err != nil {
		return nil, fmt.Errorf("people: reading the coachees: %w", err)
	}
	running, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c coachee, err error) { return c, r.Scan(&c.id, &c.name, &c.userID) })
	if err != nil {
		return nil, fmt.Errorf("people: reading the coachees: %w", err)
	}
	if class != "" {
		err = handClass(ctx, tx, now, h, u)
	} else if _, err = tx.Exec(ctx, `
		UPDATE student_enrollments e SET coach_user_id = CASE WHEN c.class_teacher_user_id = $3::uuid THEN NULL ELSE $3::uuid END
		FROM classes c WHERE c.class_id = e.class_id AND e.coach_user_id = $1::uuid AND e.student_id = $4::uuid AND `+goesOn, h.From, day, h.To.ID, u.ID); err != nil {
		err = fmt.Errorf("people: handing a coachee over: %w", err)
	}
	if err != nil {
		return nil, err
	}
	var facts []string
	left := map[string][]string{}
	for _, st := range running {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: h.Actor.UserID, ActorRoles: h.Actor.Roles, Action: audit.CoachChanged,
			SubjectKind: audit.KindStudent, SubjectID: st.id, Field: "coach", Before: h.FromName, After: h.To.Name}); err != nil {
			return nil, err
		}
		family, guardians, err := familyOf(ctx, tx, h.LastDay, st.id)
		if err != nil {
			return nil, err
		}
		open, err := takeMove(ctx, tx, st.id)
		if err != nil {
			return nil, err
		}
		left[st.id] = []string{h.From, h.To.ID}
		if open != nil {
			left[st.id] = nonEmpty(append(left[st.id], open.coaches...)...)
		}
		if open != nil && open.before.id != h.From {
			// Nobody was told yet that whoever leaves was the coach for a moment: they hear of the change from the one they know of.
			err = tellCoach(ctx, tx, h.LastDay, batch, st.id, st.userID, open.before, coachRef{h.To.ID, h.To.Name}, open.message, h.From, h.To.ID)
		} else {
			_, err = batch.Add(ctx, tx, notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: st.id,
				Params: notify.Params{Before: h.FromName, After: h.To.Name, Subject: notify.CoachLeaves}},
				without(append([]string{st.userID}, family...), h.From, h.To.ID)...)
			if err == nil {
				err = tellNewCoachDeputies(ctx, tx, h.After(), batch, st.id, coachRef{h.From, h.FromName}, coachRef{h.To.ID, h.To.Name}, false, h.From)
			}
		}
		if err != nil {
			return nil, err
		}
		facts = append(facts, guardians...)
	}
	for _, id := range u.Students {
		if !slices.ContainsFunc(running, func(st coachee) bool { return st.id == id }) {
			// A later school year alone: nobody reads that the coach of then is another one, but what was told of her deputy is not true any more.
			if err := tellNewCoachDeputies(ctx, tx, h.After(), batch, id, coachRef{h.From, h.FromName}, coachRef{h.To.ID, h.To.Name}, true, h.From); err != nil {
				return nil, err
			}
		}
		if err := s.studentChanged(ctx, tx, now, id); err != nil {
			return nil, err
		}
	}
	if s.hooks == nil {
		return facts, nil
	}
	if err := s.hooks.coachesLeft(ctx, tx, now, h.Actor, left); err != nil {
		return nil, err
	}
	return facts, s.hooks.PeopleChanged(ctx, tx, now, u.Students...)
}

// handClass gives the class its new class teacher; an imported class keeps her over the next import, which still names the
// leaver.
func handClass(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, u HandoverUnit) error {
	var imported bool
	if err := tx.QueryRow(ctx, `UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_id = $1::uuid RETURNING from_import`, u.ID, h.To.ID).
		Scan(&imported); err != nil {
		return fmt.Errorf("people: handing a class over: %w", err)
	}
	if imported {
		if _, err := tx.Exec(ctx, `
			INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
			VALUES ('CLASS', $1::uuid, 'class_teacher', $2, $3, NULLIF($4, '')::uuid, $5)
			ON CONFLICT DO NOTHING`, u.ID, h.From, reasonClassTeacher, h.Actor.UserID, now); err != nil {
			return fmt.Errorf("people: keeping the class teacher: %w", err)
		}
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: h.Actor.UserID, ActorRoles: h.Actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_teacher", Before: teacherJSON(u.Name, h.FromName), After: teacherJSON(u.Name, h.To.Name)})
}

func without(ids []string, not ...string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return id == "" || slices.Contains(not, id) })
}

// EndStaffAccess takes the staff roles of an account away and ends everything signed in with them, in tx: the sessions,
// the open sign-in links, the API keys, the calendar of the teacher, her place in the staff plan and at the dates of the school from today on, and that she was
// chosen to read a part of the next school year early. An account without another role (a guardian's) is
// locked. It returns the ended sessions; the caller holds the account's row.
func EndStaffAccess(ctx context.Context, tx pgx.Tx, now time.Time, actorUserID, userID string) ([]string, error) {
	if _, err := tx.Exec(ctx, `
		UPDATE users SET roles = roles & ~$2::integer, updated_at = $3,
		       status = CASE WHEN roles & ~$2::integer = 0 THEN 'LOCKED' ELSE status END,
		       status_before_lock = CASE WHEN roles & ~$2::integer = 0 AND status <> 'LOCKED' THEN status ELSE status_before_lock END
		WHERE user_id = $1::uuid`, userID, int32(authz.StaffRoles), now); err != nil {
		return nil, fmt.Errorf("people: ending the staff roles: %w", err)
	}
	for _, sql := range []string{
		`DELETE FROM invitations WHERE user_id = $1::uuid AND EXISTS (SELECT 1 FROM users u WHERE u.user_id = $1::uuid AND u.status = 'LOCKED')`,
		`DELETE FROM ical_feeds WHERE user_id = $1::uuid AND kind = 'TEACHER'`,
		`DELETE FROM auth_email_tokens WHERE user_id = $1::uuid`,
		`DELETE FROM coach_roles WHERE user_id = $1::uuid`,
		`DELETE FROM staff_places WHERE user_id = $1::uuid`,
		`DELETE FROM year_part_people WHERE user_id = $1::uuid`,
		`DELETE FROM role_terms WHERE user_id = $1::uuid`,
	} {
		if _, err := tx.Exec(ctx, sql, userID); err != nil {
			return nil, fmt.Errorf("people: ending the staff access: %w", err)
		}
	}
	today := now.In(clock.Zurich).Format(time.DateOnly)
	for _, sql := range []string{
		`DELETE FROM staff_plans p USING staff_members m WHERE m.member_id = p.member_id AND m.user_id = $1::uuid AND p.valid_from >= $2::date`,
		// A plan without parts ends the one before it; the past days keep theirs.
		`INSERT INTO staff_plans (member_id, valid_from) SELECT m.member_id, $2::date FROM staff_members m
		 WHERE m.user_id = $1::uuid AND EXISTS (SELECT 1 FROM staff_plans p WHERE p.member_id = m.member_id)`,
		`DELETE FROM staff_days d USING staff_members m WHERE m.member_id = d.member_id AND m.user_id = $1::uuid AND d.day >= $2::date`,
		`DELETE FROM staff_absences a USING staff_members m WHERE m.member_id = a.member_id AND m.user_id = $1::uuid AND a.first_day >= $2::date`,
		// At the dates to come she is not there; a date that is over keeps who was.
		`DELETE FROM school_date_team t WHERE t.user_id = $1::uuid AND (EXISTS (SELECT 1 FROM school_dates d WHERE d.date_id = t.date_id AND d.last_day >= $2::date)
			OR EXISTS (SELECT 1 FROM school_holidays h WHERE h.holiday_id = t.date_id AND h.last_day >= $2::date))`,
		`UPDATE staff_absences a SET last_day = $2::date - 1, row_version = a.row_version + 1 FROM staff_members m
		 WHERE m.member_id = a.member_id AND m.user_id = $1::uuid AND a.last_day >= $2::date`,
	} {
		if _, err := tx.Exec(ctx, sql, userID, today); err != nil {
			return nil, fmt.Errorf("people: ending the staff plan: %w", err)
		}
	}
	// A form that is still open is refused.
	if _, err := tx.Exec(ctx, `UPDATE staff_members SET row_version = row_version + 1, updated_at = $2 WHERE user_id = $1::uuid`, userID, now); err != nil {
		return nil, fmt.Errorf("people: ending the staff plan: %w", err)
	}
	if err := closeRecoveries(ctx, tx, now, userID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		WITH keys AS (
			UPDATE api_keys SET revoked_at = $2, revoked_by = NULLIF($3, '')::uuid WHERE user_id = $1::uuid AND revoked_at IS NULL)
		DELETE FROM auth_sessions WHERE user_id = $1::uuid RETURNING session_id::text`, userID, now, actorUserID)
	if err != nil {
		return nil, fmt.Errorf("people: ending sessions: %w", err)
	}
	sessions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: ending sessions: %w", err)
	}
	return sessions, nil
}

// Changed tells the features, in the transaction of the change, that something about these people changed (Hooks.PeopleChanged): for a package that
// changes an account itself.
func (s *Service) Changed(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error {
	return s.hooks.PeopleChanged(ctx, tx, now, ids...)
}

// Told makes the live effects of a committed handover or the end of an access: the streams of the people concerned revise
// their facts.
func (s *Service) Told(ctx context.Context, userIDs ...string) {
	s.facts(s.withDeputies(ctx, userIDs)...)
}
