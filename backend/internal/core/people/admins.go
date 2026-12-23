package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The school admins and until when they stay (REQ-CUST-GOV-066, REQ-CUST-GOV-013): the one answer to whether the school keeps an active one, for a role
// that goes or gets a day, and for a planned exit.

// ErrLastAdmin: the change would leave the school without an active school admin, at once or from a day on.
var ErrLastAdmin = errors.New("people: no active school admin would be left")

// AdminSpan is the time somebody who can act is a school admin: From a day that has not begun (zero: she is one), Until the last day of the role and Exit
// that of a planned exit (zero: none).
type AdminSpan struct {
	UserID            string
	From, Until, Exit time.Time
}

// end is her last day as a school admin; zero for none.
func (s AdminSpan) end() time.Time {
	if s.Until.IsZero() || (!s.Exit.IsZero() && s.Exit.Before(s.Until)) {
		return s.Exit
	}
	return s.Until
}

func (s AdminSpan) covers(day time.Time) bool {
	return !s.From.After(day) && (s.end().IsZero() || !s.end().Before(day))
}

// HoldAdmins serialises, until the commit, the commands that decide whether the school keeps a school admin: each looks at the days of all of them. It is
// an advisory lock, so it comes before every row (the lock order, auth.lockAccount).
func HoldAdmins(ctx context.Context, db DB) error {
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('people.school_admins'))`); err != nil {
		return fmt.Errorf("people: holding the school admins: %w", err)
	}
	return nil
}

// AdminSpans are the school admins who can act (auth.ActsSQL), now or from a day on.
func AdminSpans(ctx context.Context, db Querier) ([]AdminSpan, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, coalesce(CASE WHEN u.roles & $1 = 0 THEN t.valid_from END, '0001-01-01'::date), coalesce(t.valid_until, '0001-01-01'::date),
		       coalesce(x.last_day, '0001-01-01'::date)
		FROM users u LEFT JOIN role_terms t ON t.user_id = u.user_id AND t.role = $1
		LEFT JOIN staff_exits x ON x.user_id = u.user_id AND x.state = 'PLANNED'
		WHERE `+auth.ActsSQL+` AND (u.roles & $1 <> 0 OR t.valid_from IS NOT NULL) ORDER BY u.user_id`, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, fmt.Errorf("people: reading the school admins: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AdminSpan])
	if err != nil {
		return nil, fmt.Errorf("people: reading the school admins: %w", err)
	}
	return out, nil
}

// Covered reports whether there is a school admin on every day from today on.
func Covered(spans []AdminSpan, today time.Time) bool {
	for day := today; ; {
		var last time.Time
		for _, s := range spans {
			if !s.covers(day) {
				continue
			}
			if s.end().IsZero() {
				return true
			}
			if s.end().After(last) {
				last = s.end()
			}
		}
		if last.IsZero() {
			return false
		}
		day = last.AddDate(0, 0, 1)
	}
}

func withoutAdmin(spans []AdminSpan, userID string) []AdminSpan {
	return slices.DeleteFunc(slices.Clone(spans), func(s AdminSpan) bool { return s.UserID == userID })
}

// keepAnAdmin refuses to take the target out of the active school admins today when nobody else is one today. What comes later does not count: a lock
// must work at once, and the last one who can act stays by herself when her day comes (keepLastAdmin, staff.EndExit).
func keepAnAdmin(ctx context.Context, db Querier, targetID string, today time.Time) error {
	spans, err := AdminSpans(ctx, db)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(withoutAdmin(spans, targetID), func(s AdminSpan) bool { return s.covers(today) }) {
		return ErrLastAdmin
	}
	return nil
}

// keepAdminWith refuses a set of roles that would leave a day without a school admin. Only a set that shortens her time as one is asked about.
func keepAdminWith(ctx context.Context, db Querier, userID string, today time.Time, want []authz.RoleTerm) error {
	spans, err := AdminSpans(ctx, db)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(spans, func(s AdminSpan) bool { return s.UserID == userID })
	if i < 0 {
		return nil
	}
	was := spans[i]
	if w := slices.IndexFunc(want, func(t authz.RoleTerm) bool { return t.Role == authz.RoleSchoolAdmin }); w < 0 {
		spans = withoutAdmin(spans, userID)
	} else {
		spans[i].From, spans[i].Until = want[w].From, want[w].Until
		sooner := !spans[i].Until.IsZero() && (was.Until.IsZero() || spans[i].Until.Before(was.Until))
		if !sooner && !spans[i].From.After(was.From) {
			return nil
		}
	}
	if !Covered(spans, today) {
		return ErrLastAdmin
	}
	return nil
}

// TellAdmins gives every active school admin, but the actor and those of not, a notice about the school. Its email is never held back (CategoryPeople).
func TellAdmins(ctx context.Context, tx TxDB, now time.Time, actorID string, n notify.Notice, not ...string) error {
	rows, err := tx.Query(ctx, `
		SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $3) & $1 <> 0 AND status = 'ACTIVE' AND NOT (user_id = ANY($2::uuid[])) ORDER BY user_id`,
		int32(authz.RoleSchoolAdmin), append([]string{}, not...), now)
	if err != nil {
		return fmt.Errorf("people: reading the school admins: %w", err)
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("people: reading the school admins: %w", err)
	}
	batch := notify.NewBatch(actorID, now)
	n.SubjectKind = notify.SubjectAccount
	for _, id := range admins {
		n.SubjectID = id
		if _, err := batch.Add(ctx, tx, n, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}
