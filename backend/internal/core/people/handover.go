package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// What a staff member who leaves hands to her successor (slice 5C.3; REQ-CUST-GOV-013; UJ-11.S4): the classes she leads,
// her coachees and the coaches she stands in for, and what each enabled feature keeps in her name (Lifecycle). Only what
// goes on after her last day moves: the past stays under her name.

// The kinds of a HandoverItem of core; a feature adds its own ("offerings", "modules").
const (
	HandoverClasses  = "classes"
	HandoverCoachees = "coachees"
	HandoverDeputies = "deputies"
)

// HandoverItem is one kind of what goes to the successor, with how many there are and, for classes, their names.
type HandoverItem struct {
	Kind  string
	Count int
	Names []string
}

// Handover is an exit on its day.
type Handover struct {
	From, FromName string
	To, ToName     string
	// ToTeaches is whether the successor has the teacher role; without it she cannot stand in for a coach.
	ToTeaches bool
	// After is the first day after the last one, as a date at midnight UTC.
	After time.Time
	// Actor is who planned the exit: the changes are made in her name.
	Actor Actor
}

// Lifecycle is what a feature that keeps something in a staff member's name does when she leaves (ADR-24): core declares
// it and the owning feature implements it.
type Lifecycle interface {
	// Holds lists what would go to a successor after the last day.
	Holds(ctx context.Context, db Querier, userID string, after time.Time) ([]HandoverItem, error)
	// HandOver gives it to the successor in the transaction of the exit and writes the notices of everyone concerned but
	// the two into batch: they get one of their own.
	HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, batch *notify.Batch) error
}

// AddLifecycle registers a feature's Lifecycle.
func (h *Hooks) AddLifecycle(x Lifecycle) { h.lifecycles = append(h.lifecycles, x) }

// goesOn is whether an enrolment e holds on the day $2 or later.
const goesOn = `e.active_period && daterange($2::date, NULL)`

// ledClasses are the classes the person leads that go on after her last day.
const ledClasses = `
	SELECT c.class_id::text, c.name, c.from_import FROM classes c JOIN academic_years y USING (academic_year_id)
	WHERE c.class_teacher_user_id = $1::uuid AND c.archived_at IS NULL AND upper(y.period) > $2::date`

// Holds lists what goes to a successor of the person after her last day, of core and of every enabled feature; nothing of
// a kind she has none of.
func (h *Hooks) Holds(ctx context.Context, db Querier, userID string, after time.Time) ([]HandoverItem, error) {
	day := after.Format(time.DateOnly)
	var classes []string
	var coachees, deputies int
	err := db.QueryRow(ctx, `
		SELECT coalesce((SELECT array_agg(x.name ORDER BY x.name COLLATE "und-x-icu") FROM (`+ledClasses+`) x(class_id, name, from_import)), '{}'),
		       (SELECT count(DISTINCT e.student_id) FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		        WHERE `+goesOn+` AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid),
		       (SELECT count(*) FROM coach_deputies WHERE deputy_user_id = $1::uuid AND upper(period) > $2::date)`, userID, day).
		Scan(&classes, &coachees, &deputies)
	if err != nil {
		return nil, fmt.Errorf("people: reading what a staff member holds: %w", err)
	}
	var out []HandoverItem
	for _, item := range []HandoverItem{{HandoverClasses, len(classes), classes}, {HandoverCoachees, coachees, nil}, {HandoverDeputies, deputies, nil}} {
		if item.Count > 0 {
			out = append(out, item)
		}
	}
	if h == nil {
		return out, nil
	}
	for _, x := range h.lifecycles {
		items, err := x.Holds(ctx, db, userID, after)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// HandedOver is the outcome of HandOver: what moved, and whose live facts changed.
type HandedOver struct {
	Items []HandoverItem
	Facts []string
}

// HandOver gives what the leaver holds to her successor, in the exit's transaction at the end of her last day. The
// coachees' families, the coaches she stood in for and those concerned by a feature's data are told in batch; the leaver
// and the successor get no notice of the single changes.
func (s *Service) HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, batch *notify.Batch) (HandedOver, error) {
	items, err := s.hooks.Holds(ctx, tx, h.From, h.After)
	if err != nil {
		return HandedOver{}, err
	}
	out := HandedOver{Items: items, Facts: []string{h.From, h.To}}
	deputy, err := deputyToday(ctx, tx, h.After.AddDate(0, 0, -1), h.From)
	if err != nil {
		return HandedOver{}, err
	}
	out.Facts = append(out.Facts, nonEmpty(deputy)...)
	moved, err := handClasses(ctx, tx, now, h)
	if err != nil {
		return HandedOver{}, err
	}
	for _, st := range moved {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: h.Actor.UserID, ActorRoles: h.Actor.Roles, Action: audit.CoachChanged,
			SubjectKind: audit.KindStudent, SubjectID: st.id, Field: "coach", Before: h.FromName, After: h.ToName}); err != nil {
			return HandedOver{}, err
		}
		family, guardians, err := familyOf(ctx, tx, h.After.AddDate(0, 0, -1), st.id)
		if err != nil {
			return HandedOver{}, err
		}
		recipients := without(append([]string{st.userID, deputy}, family...), h.From, h.To)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: st.id,
			Params: notify.Params{Before: h.FromName, After: h.ToName, Subject: notify.CoachLeaves}}, recipients...); err != nil {
			return HandedOver{}, err
		}
		out.Facts = append(out.Facts, guardians...)
		if err := s.studentChanged(ctx, tx, now, st.id); err != nil {
			return HandedOver{}, err
		}
	}
	others, err := handDeputies(ctx, tx, now, h, batch)
	if err != nil {
		return HandedOver{}, err
	}
	out.Facts = append(out.Facts, others...)
	if s.hooks != nil {
		from, to := map[string]string{}, map[string]string{}
		for _, st := range moved {
			from[st.id], to[st.id] = h.From, h.To
		}
		if err := s.hooks.coachesMoved(ctx, tx, now, from, to); err != nil {
			return HandedOver{}, err
		}
		for _, x := range s.hooks.lifecycles {
			if err := x.HandOver(ctx, tx, now, h, batch); err != nil {
				return HandedOver{}, err
			}
		}
	}
	slices.Sort(out.Facts)
	out.Facts = slices.Compact(out.Facts)
	return out, nil
}

// LockHandover takes the locks of a handover that come before the accounts (the lock order of SaveClass): the led classes,
// then the coachees' rows.
func (s *Service) LockHandover(ctx context.Context, tx pgx.Tx, userID string, after time.Time) error {
	day := after.Format(time.DateOnly)
	if err := lockRows(ctx, tx, `SELECT 1 FROM (`+ledClasses+` ORDER BY c.class_id FOR UPDATE OF c) x`, userID, day); err != nil {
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

// handClasses makes the successor the class teacher of the led classes and the coach of the coachees, and returns the
// students whose coach she becomes. The caller holds the classes and the students (LockHandover).
func handClasses(ctx context.Context, tx pgx.Tx, now time.Time, h Handover) ([]coachee, error) {
	day := h.After.Format(time.DateOnly)
	rows, err := tx.Query(ctx, ledClasses+` ORDER BY c.class_id`, h.From, day)
	if err != nil {
		return nil, fmt.Errorf("people: reading the led classes: %w", err)
	}
	type class struct {
		ID, Name string
		Imported bool
	}
	classes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[class])
	if err != nil {
		return nil, fmt.Errorf("people: reading the led classes: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT DISTINCT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(s.user_id::text, '')
		FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id JOIN students s ON s.student_id = e.student_id
		WHERE `+goesOn+` AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY 1`, h.From, day)
	if err != nil {
		return nil, fmt.Errorf("people: reading the coachees: %w", err)
	}
	students, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (coachee, error) {
		var c coachee
		return c, r.Scan(&c.id, &c.name, &c.userID)
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading the coachees: %w", err)
	}
	for _, c := range classes {
		if _, err := tx.Exec(ctx, `UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_id = $1::uuid`, c.ID, h.To); err != nil {
			return nil, fmt.Errorf("people: handing a class over: %w", err)
		}
		if c.Imported {
			// The next import still names the leaver: the school's own choice stays (as in SaveClass).
			if _, err := tx.Exec(ctx, `
				INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
				VALUES ('CLASS', $1::uuid, 'class_teacher', $2, $3, NULLIF($4, '')::uuid, $5)
				ON CONFLICT DO NOTHING`, c.ID, h.From, reasonClassTeacher, h.Actor.UserID, now); err != nil {
				return nil, fmt.Errorf("people: keeping the class teacher: %w", err)
			}
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: h.Actor.UserID, ActorRoles: h.Actor.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_teacher",
			Before: teacherJSON(c.Name, h.FromName), After: teacherJSON(c.Name, h.ToName)}); err != nil {
			return nil, err
		}
	}
	// An assignment of her own: the successor's, or none where she is the class teacher anyway.
	if _, err := tx.Exec(ctx, `
		UPDATE student_enrollments e SET coach_user_id = CASE WHEN c.class_teacher_user_id = $3::uuid THEN NULL ELSE $3::uuid END
		FROM classes c WHERE c.class_id = e.class_id AND e.coach_user_id = $1::uuid AND `+goesOn, h.From, day, h.To); err != nil {
		return nil, fmt.Errorf("people: handing the coachees over: %w", err)
	}
	return students, nil
}

// handDeputies ends the deputies of the leaver as a coach, and gives her own periods as a deputy to the successor; where
// the successor cannot stand in (she is that coach, or no teacher), the period ends with the leaver. It returns the
// coaches concerned.
func handDeputies(ctx context.Context, tx pgx.Tx, now time.Time, h Handover, batch *notify.Batch) ([]string, error) {
	day := h.After.Format(time.DateOnly)
	for _, sql := range []string{
		`DELETE FROM coach_deputies WHERE coach_user_id = $1::uuid AND lower(period) >= $2::date`,
		`UPDATE coach_deputies SET period = daterange(lower(period), $2::date, '[)') WHERE coach_user_id = $1::uuid AND upper(period) > $2::date`,
	} {
		if _, err := tx.Exec(ctx, sql, h.From, day); err != nil {
			return nil, fmt.Errorf("people: ending the deputies of the leaver: %w", err)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT deputy_id::text, coach_user_id::text, greatest(lower(period), $2::date), upper(period) - 1 FROM coach_deputies
		WHERE deputy_user_id = $1::uuid AND upper(period) > $2::date ORDER BY deputy_id`, h.From, day)
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	type standIn struct {
		ID, Coach   string
		First, Last time.Time
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[standIn])
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	var coaches []string
	for _, d := range list {
		coaches = append(coaches, d.Coach)
		if h.ToTeaches && d.Coach != h.To {
			_, err := SetCoachDeputy(ctx, tx, now, h.After, h.Actor, DeputyInput{ID: d.ID, DeputyUserID: h.To, First: d.First, Last: d.Last}, batch)
			var taken *DeputyOverlapError
			if err == nil {
				continue
			}
			if !errors.As(err, &taken) && !errors.Is(err, ErrTeacherLocked) {
				return nil, err
			}
		}
		if _, err := RemoveCoachDeputy(ctx, tx, now, h.After, h.Actor, d.ID, batch); err != nil {
			return nil, err
		}
	}
	return coaches, nil
}

func without(ids []string, not ...string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return id == "" || slices.Contains(not, id) })
}

// EndStaffAccess takes the staff roles of an account away and ends everything signed in with them, in tx: the sessions,
// the API keys and the calendar of the teacher. An account without another role (a guardian's) is locked. It returns the
// ended sessions; the caller holds the account's row.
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
	} {
		if _, err := tx.Exec(ctx, sql, userID); err != nil {
			return nil, fmt.Errorf("people: ending the staff access: %w", err)
		}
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

// Told makes the live effects of a committed handover: the streams of the people concerned revise their facts.
func (s *Service) Told(ctx context.Context, h HandedOver) { s.facts(s.withDeputies(ctx, h.Facts)...) }

// Holds lists what would go to a successor of the person after her last day (Hooks.Holds).
func (s *Service) Holds(ctx context.Context, db Querier, userID string, after time.Time) ([]HandoverItem, error) {
	return s.hooks.Holds(ctx, db, userID, after)
}
