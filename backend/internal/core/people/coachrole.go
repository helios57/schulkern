package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Who can be a coach (REQ-CUST-GOV-065; UJ-17.E128): every teacher, or only a person with the role coach, as the school wants it (may_coach, 0321). The
// role grants nothing: what a coach sees and does follows from the children she coaches.

// heldCoach holds an account and returns its name; ErrInvalid field when she cannot be chosen as a coach.
func heldCoach(ctx context.Context, db Querier, id, field string) (string, error) {
	name, err := heldTeacher(ctx, db, id, field)
	if err != nil {
		return "", err
	}
	var may bool
	if err := db.QueryRow(ctx, `SELECT may_coach($1::uuid)`, id).Scan(&may); err != nil {
		return "", fmt.Errorf("people: reading who can be a coach: %w", err)
	}
	if !may {
		return "", invalid(field)
	}
	return name, nil
}

// CoachSettings are who can be a coach.
type CoachSettings struct {
	RoleRequired bool
	Version      int64
}

// ReadCoachSettings reads them; lock holds the row until the commit.
func ReadCoachSettings(ctx context.Context, db Querier, lock bool) (CoachSettings, error) {
	var c CoachSettings
	sql := `SELECT role_required, row_version FROM coach_settings`
	if lock {
		sql += ` FOR UPDATE`
	}
	if err := db.QueryRow(ctx, sql).Scan(&c.RoleRequired, &c.Version); err != nil {
		return c, fmt.Errorf("people: reading who can be a coach: %w", err)
	}
	return c, nil
}

// SaveCoachSettings sets whether only a person with the role coach can be one. Switching it on gives the role to everybody who has coachees now or in an
// enrolment to come, so nobody loses anything by it. ErrStale for another version than the caller saw.
func SaveCoachSettings(ctx context.Context, db TxDB, now, today time.Time, actor Actor, required bool, version int64) error {
	was, err := ReadCoachSettings(ctx, db, true)
	if err != nil {
		return err
	}
	if was.Version != version {
		return settings.ErrStale
	}
	if was.RoleRequired == required {
		return nil
	}
	if _, err := db.Exec(ctx, `UPDATE coach_settings SET role_required = $1, row_version = row_version + 1`, required); err != nil {
		return fmt.Errorf("people: saving who can be a coach: %w", err)
	}
	word := map[bool]string{true: "role", false: "teachers"}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "coaches", Before: word[was.RoleRequired], After: word[required]}); err != nil || !required {
		return err
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT u.user_id::text FROM student_enrollments e JOIN classes c USING (class_id)
		JOIN users u ON u.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE upper(e.active_period) > $1::date AND u.roles & $2 <> 0 AND NOT EXISTS (SELECT 1 FROM coach_roles r WHERE r.user_id = u.user_id) ORDER BY 1`,
		today.Format(time.DateOnly), int32(authz.RoleTeacher))
	if err != nil {
		return fmt.Errorf("people: reading the coaches: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("people: reading the coaches: %w", err)
	}
	for _, id := range ids {
		if err := setCoachRole(ctx, db, now, actor, id, true); err != nil {
			return err
		}
	}
	return nil
}

func setCoachRole(ctx context.Context, db TxDB, now time.Time, actor Actor, userID string, has bool) error {
	entry := audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachRoleSet, SubjectKind: audit.KindStaff, SubjectID: userID, Field: "coach_role"}
	sql, args := `DELETE FROM coach_roles WHERE user_id = $1::uuid`, []any{userID}
	if entry.Before = "coach"; has {
		sql, args = `INSERT INTO coach_roles (user_id, given_at, given_by) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid) ON CONFLICT DO NOTHING`, []any{userID, now, actor.UserID}
		entry.Before, entry.After = "", "coach"
	}
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("people: changing the role coach: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return audit.Append(ctx, db, now, entry)
}

// SetCoachRole gives a teacher the role coach or takes it away. Whoever has coachees keeps them until somebody moves them. ErrInvalid roles for somebody
// who is no teacher, because a coach works on the pages of a teacher; ErrNotFound for nobody of the staff.
func SetCoachRole(ctx context.Context, db TxDB, now time.Time, actor Actor, userID string, has bool) error {
	if !isUUID(userID) {
		return ErrNotFound
	}
	if err := holdAccounts(ctx, db, userID); err != nil {
		return err
	}
	var roles int32
	err := db.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, userID, int32(authz.StaffRoles)).Scan(&roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("people: reading a staff member: %w", err)
	}
	if has && !authz.Role(roles).Has(authz.RoleTeacher) {
		return invalid("roles")
	}
	return setCoachRole(ctx, db, now, actor, userID, has)
}

// CoachSpan is a coach of a student from a day on (zero: the first one known), "" for a time without one, and who made the change.
type CoachSpan struct {
	From        time.Time
	Name, Actor string
}

// CoachHistory returns the coaches of a student, the newest first, from the audit trail, which has every change within a school year, and her enrolments up
// to today, because a new school year brings another coach without anybody changing one (no actor then). One per day on which her coach changed, so a change
// that was undone the same day leaves no trace here (the trail has both).
func CoachHistory(ctx context.Context, db Querier, today time.Time, studentID string) ([]CoachSpan, error) {
	type event struct {
		day                  time.Time
		before, after, actor string
	}
	rows, err := db.Query(ctx, `
		SELECT a.at, coalesce(a.before_value, ''), coalesce(a.after_value, ''), coalesce(u.first_name || ' ' || u.last_name, '')
		FROM admin_audit_log a LEFT JOIN users u ON u.user_id = a.actor_user_id
		WHERE a.action = $2 AND a.subject_id = $1::uuid ORDER BY a.at, a.entry_id`, studentID, string(audit.CoachChanged))
	if err != nil {
		return nil, fmt.Errorf("people: reading the coaches of a student: %w", err)
	}
	changes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (e event, err error) {
		var at time.Time
		err = r.Scan(&at, &e.before, &e.after, &e.actor)
		at = at.In(clock.Zurich)
		e.day = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading the coaches of a student: %w", err)
	}
	if rows, err = db.Query(ctx, `
		SELECT lower(e.active_period), upper(e.active_period), coalesce(co.first_name || ' ' || co.last_name, '')
		FROM student_enrollments e JOIN classes c USING (class_id) LEFT JOIN users co ON co.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE e.student_id = $1::uuid AND lower(e.active_period) <= $2::date ORDER BY 1`, studentID, today.Format(time.DateOnly)); err != nil {
		return nil, fmt.Errorf("people: reading the coaches of a student: %w", err)
	}
	var all []event
	var from time.Time
	var to *time.Time
	var coach string
	if _, err := pgx.ForEachRow(rows, []any{&from, &to, &coach}, func() error {
		// The coach she began with is the one before the first change since, or, without a change, the one the enrolment has.
		first := slices.IndexFunc(changes, func(x event) bool { return !x.day.Before(from) && (to == nil || x.day.Before(*to)) })
		if first >= 0 {
			coach = changes[first].before
		}
		all = append(all, event{day: from, before: coach, after: coach})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the coaches of a student: %w", err)
	}
	// On one day the enrolment comes first.
	all = append(all, changes...)
	slices.SortStableFunc(all, func(a, b event) int { return a.day.Compare(b.day) })
	var out []CoachSpan
	var last time.Time
	for _, x := range all {
		if len(out) == 0 {
			out = append(out, CoachSpan{Name: x.before})
		}
		// The last change of a day counts.
		if n := len(out) - 1; n > 0 && x.day.Equal(last) && out[n].From.Equal(x.day) {
			out = out[:n]
		}
		if out[len(out)-1].Name != x.after {
			out = append(out, CoachSpan{From: x.day, Name: x.after, Actor: x.actor})
		}
		last = x.day
	}
	if len(out) <= 1 {
		return nil, nil // nothing but changes that were undone
	}
	slices.Reverse(out)
	return out, nil
}

// CoachPlaces are the sites a coach is at by what is known today: those of the classes of her coachees and of the class she leads; none when nothing is
// known. MayCoach says whether she can be chosen.
type CoachPlaces struct {
	UserID, FirstName, LastName string
	Sites                       []string
	MayCoach                    bool
}

// CoachesOn returns everybody who coaches somebody on the day and, for a list that offers a choice, everybody who can be a coach, by first name.
func CoachesOn(ctx context.Context, db Querier, day, today time.Time, choice bool) ([]CoachPlaces, error) {
	rows, err := db.Query(ctx, `
		WITH known AS (
			SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) AS coach, `+siteOfClass+` AS site, e.active_period @> $1::date AS shown
			FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.active_period @> $1::date OR e.active_period @> $2::date
			UNION ALL SELECT c.class_teacher_user_id, `+siteOfClass+`, false FROM classes c JOIN released_years y USING (academic_year_id)
			WHERE y.period @> $2::date AND c.archived_at IS NULL)
		SELECT u.user_id::text, u.first_name, u.last_name, coalesce(array_agg(DISTINCT k.site::text) FILTER (WHERE k.site IS NOT NULL), '{}'), may_coach(u.user_id)
		FROM users u LEFT JOIN known k ON k.coach = u.user_id
		GROUP BY u.user_id, u.first_name, u.last_name HAVING bool_or(k.shown) OR $3 AND may_coach(u.user_id)
		ORDER BY u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", u.user_id`, day.Format(time.DateOnly), today.Format(time.DateOnly), choice)
	if err != nil {
		return nil, fmt.Errorf("people: listing the coaches: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CoachPlaces])
	if err != nil {
		return nil, fmt.Errorf("people: listing the coaches: %w", err)
	}
	return out, nil
}
