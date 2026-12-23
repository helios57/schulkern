package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// The roles of a staff member, several of them, from and until a day (slice 9B.9; REQ-CUST-GOV-066; UJ-11.S61, E60 to E62; DATA-MODEL §2 *Roles*):
// users.roles holds the roles of today, role_terms the days. SetRoles saves the whole set; JobRoleTerms carries a day out at its beginning.

// JobRoleTerms begins and ends the roles whose day has come. It has no payload: what it finds then decides.
const JobRoleTerms = "people.role_terms"

// MaxRoleAhead is how far ahead a role begins or ends.
const MaxRoleAhead = 5 * 366 * 24 * time.Hour

// ErrAdminRole: a role that only a school admin gives, takes or dates.
var ErrAdminRole = errors.New("people: only a school admin gives, takes or dates this role")

// dayOf is the day of the school at an instant (UTC midnight).
func dayOf(at time.Time) time.Time {
	d := at.In(clock.Zurich)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// startOf is the first instant of a day of the school.
func startOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, clock.Zurich)
}

// readTerms are the roles of a staff member: those of the mask, with the last day where one has it, and those that begin later.
func readTerms(ctx context.Context, db Querier, userID string, mask authz.Role, today time.Time) ([]authz.RoleTerm, error) {
	out := authz.Held(mask & authz.StaffRoles)
	rows, err := db.Query(ctx, `SELECT role, valid_from, valid_until FROM role_terms WHERE user_id = $1::uuid ORDER BY role`, userID)
	if err != nil {
		return nil, fmt.Errorf("people: reading the days of roles: %w", err)
	}
	var role int32
	var from, until *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&role, &from, &until}, func() error {
		t := authz.RoleTerm{Role: authz.Role(role)}
		if until != nil {
			t.Until = *until
		}
		if i := slices.IndexFunc(out, func(x authz.RoleTerm) bool { return x.Role == t.Role }); i >= 0 {
			out[i].Until = t.Until
			return nil
		}
		// A row of a role she does not have and that does not begin later says nothing any more: the previous binary took the role away.
		if from != nil && from.After(today) {
			t.From = *from
			out = append(out, t)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the days of roles: %w", err)
	}
	return out, nil
}

// cleanTerms checks the set of roles somebody asks for: each a role of the staff and named once, a first day that is not over (one of today is none), a
// last day not before it, and from the first day on a role on every day up to the last one.
func cleanTerms(want []authz.RoleTerm, today time.Time) ([]authz.RoleTerm, error) {
	if len(want) == 0 {
		return nil, invalid("roles")
	}
	want = slices.Clone(want)
	var seen authz.Role
	for i, t := range want {
		if len(t.Role.Each()) != 1 || t.Role&authz.StaffRoles == 0 || seen&t.Role != 0 {
			return nil, invalid("roles")
		}
		seen |= t.Role
		if !t.From.IsZero() && (t.From.Before(today) || t.From.Sub(today) > MaxRoleAhead) {
			return nil, invalid("from")
		}
		if t.From.Equal(today) {
			want[i].From = time.Time{}
		}
		if !t.Until.IsZero() && (t.Until.Before(today) || t.Until.Before(t.From) || t.Until.Sub(today) > MaxRoleAhead) {
			return nil, invalid("until")
		}
	}
	byStart := slices.Clone(want)
	slices.SortFunc(byStart, func(a, b authz.RoleTerm) int { return a.From.Compare(b.From) })
	last := byStart[0].Until
	for _, t := range byStart {
		if last.IsZero() {
			break
		}
		if t.From.After(last.AddDate(0, 0, 1)) {
			return nil, invalid("roles_gap")
		}
		if t.Until.IsZero() || t.Until.After(last) {
			last = t.Until
		}
	}
	return want, nil
}

// today's part of a set of roles.
func maskToday(terms []authz.RoleTerm) authz.Role {
	return authz.TermRoles(slices.DeleteFunc(slices.Clone(terms), func(t authz.RoleTerm) bool { return !t.From.IsZero() }))
}

// adminOnly are the roles of a set that only a school admin changes, with their days.
func adminOnly(terms []authz.RoleTerm) string {
	return authz.FormatTerms(slices.DeleteFunc(slices.Clone(terms), func(t authz.RoleTerm) bool { return t.Role&authz.AdminOnlyRoles == 0 }))
}

// SetRoles gives a staff member the roles want, each from and until its day: the whole set, every staff role that is not in it goes; what she is besides
// (a guardian) stays. seen is the state the form was opened with (authz.FormatTerms), "" for one that does not say: another state now is
// settings.ErrStale. Nothing changes, and the change is nil, when she has exactly these already.
//
// The school admin and the secretary may; a role of authz.AdminOnlyRoles, and somebody who has no role today, are the school admin's. Somebody who had left
// is hired again: an account the exit locked opens as it was before, and a handover still open ends when she is a teacher again (also later, after another
// role), because she keeps what she holds; in another role it stays a to-do. Without the role as a teacher she stands in for nobody any more, and nobody for her.
func SetRoles(ctx context.Context, db TxDB, now time.Time, actor Actor, id string, want []authz.RoleTerm, seen string) (*RoleChange, error) {
	today := dayOf(now)
	want, err := cleanTerms(want, today)
	if err != nil {
		return nil, err
	}
	userID, kind, err := accountOf(ctx, db, id)
	if errors.Is(err, ErrNoAccount) || (err == nil && kind != audit.KindStaff) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if userID == actor.UserID {
		return nil, ErrOwnAccount
	}
	// With the other one of each period as a deputy: all accounts are locked at once in one order, as a handover does.
	var others []string
	if !maskToday(want).Has(authz.RoleTeacher) {
		if others, err = DeputyAccounts(ctx, db, userID, today); err != nil {
			return nil, err
		}
	}
	locked, err := lockActorAnd(ctx, db, now, actor.UserID, userID, authz.Office, others...)
	if err != nil {
		return nil, err
	}
	have, err := readTerms(ctx, db, userID, locked.roles, today)
	if err != nil {
		return nil, err
	}
	before, after := authz.FormatTerms(have), authz.FormatTerms(want)
	if seen != "" && seen != before {
		return nil, settings.ErrStale
	}
	if !locked.actor.Has(authz.RoleSchoolAdmin) {
		if locked.roles&authz.StaffRoles == 0 {
			return nil, ErrNotAdmin
		}
		if adminOnly(have) != adminOnly(want) {
			return nil, ErrAdminRole
		}
	}
	if before == after {
		return nil, nil
	}
	mask := locked.roles&^authz.StaffRoles | maskToday(want)
	if locked.roles&authz.StaffRoles != 0 && mask&authz.StaffRoles == 0 {
		return nil, invalid("roles_gap") // no role from today until the first one begins
	}
	if locked.status == "ACTIVE" && locked.roles.Has(authz.RoleSchoolAdmin) {
		if err := keepAdminUntil(ctx, db, userID, today, want); err != nil {
			return nil, err
		}
	}
	if err := writeTerms(ctx, db, now, actor.UserID, userID, want); err != nil {
		return nil, err
	}
	change := &RoleChange{UserID: userID, Before: before, After: after}
	if mask != locked.roles {
		if err := setMask(ctx, db, now, actor, change, locked.roles, mask); err != nil {
			return nil, err
		}
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RolesChanged,
		SubjectKind: audit.KindStaff, SubjectID: id, Field: "roles", Before: before, After: after}); err != nil {
		return nil, err
	}
	return change, mailRoles(ctx, db, now, actor.UserID, change, locked.roles, authz.TermRoles(want), mask == locked.roles)
}

// keepAdminUntil refuses a set of roles that would leave the school without an active school admin: at once when the role goes, or after its last day.
func keepAdminUntil(ctx context.Context, db TxDB, userID string, today time.Time, want []authz.RoleTerm) error {
	last := today.AddDate(0, 0, -1)
	for _, t := range want {
		if t.Role == authz.RoleSchoolAdmin && t.From.IsZero() {
			if t.Until.IsZero() {
				return nil
			}
			last = t.Until
		}
	}
	return keepAnAdmin(ctx, db, userID, last)
}

// writeTerms replaces the days of a person's roles, and queues the job of each day.
func writeTerms(ctx context.Context, db TxDB, now time.Time, givenBy, userID string, terms []authz.RoleTerm) error {
	if _, err := db.Exec(ctx, `DELETE FROM role_terms WHERE user_id = $1::uuid`, userID); err != nil {
		return fmt.Errorf("people: writing the days of roles: %w", err)
	}
	for _, t := range terms {
		if t.From.IsZero() && t.Until.IsZero() {
			continue
		}
		if _, err := db.Exec(ctx, `
			INSERT INTO role_terms (user_id, role, valid_from, valid_until, given_by, given_at) VALUES ($1::uuid, $2, $3::date, $4::date, NULLIF($5, '')::uuid, $6)`,
			userID, int32(t.Role), dayArg(t.From), dayArg(t.Until), givenBy, now); err != nil {
			return fmt.Errorf("people: writing the days of roles: %w", err)
		}
		if !t.From.IsZero() {
			if err := enqueueTerms(ctx, db, now, t.From); err != nil {
				return err
			}
		}
		if !t.Until.IsZero() {
			if err := enqueueTerms(ctx, db, now, t.Until.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
	}
	return nil
}

func dayArg(day time.Time) *string {
	if day.IsZero() {
		return nil
	}
	s := day.Format(time.DateOnly)
	return &s
}

func enqueueTerms(ctx context.Context, db TxDB, now, day time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRoleTerms, RunAt: startOf(day)})
}

// setMask writes the roles of today and what follows from them: a handover that is over, the periods as a deputy, the role coach, the sessions with their
// tickets, open recoveries.
func setMask(ctx context.Context, db TxDB, now time.Time, actor Actor, change *RoleChange, before, after authz.Role) error {
	userID := change.UserID
	if _, err := db.Exec(ctx, `
		UPDATE users SET roles = $2, updated_at = $3, status = CASE WHEN roles = 0 THEN coalesce(status_before_lock, 'ACTIVE') ELSE status END,
		       status_before_lock = CASE WHEN roles = 0 THEN NULL ELSE status_before_lock END
		WHERE user_id = $1::uuid`, userID, int32(after), now); err != nil {
		return fmt.Errorf("people: changing roles: %w", err)
	}
	if !before.Has(authz.RoleTeacher) && after.Has(authz.RoleTeacher) {
		if _, err := db.Exec(ctx, `UPDATE staff_exits SET state = 'DONE', row_version = row_version + 1 WHERE user_id = $1::uuid AND state = 'ENDED'`, userID); err != nil {
			return fmt.Errorf("people: ending an open handover: %w", err)
		}
	}
	if before.Has(authz.RoleTeacher) && !after.Has(authz.RoleTeacher) {
		coaches, err := endDeputies(ctx, db, now, dayOf(now), actor, userID)
		if err != nil {
			return err
		}
		change.Coaches = coaches
		// The role coach stands beside the role as a teacher, never alone.
		if err := setCoachRole(ctx, db, now, actor, userID, false); err != nil {
			return err
		}
	}
	// Every session ends; its WebSocket tickets are deleted with it (ON DELETE CASCADE).
	rows, err := db.Query(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid RETURNING session_id::text`, userID)
	if err != nil {
		return fmt.Errorf("people: ending sessions: %w", err)
	}
	if change.Sessions, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return fmt.Errorf("people: ending sessions: %w", err)
	}
	return closeRecoveries(ctx, db, now, userID)
}

// mailRoles queues the email of a change of roles. planned says that nothing changes today.
func mailRoles(ctx context.Context, db TxDB, now time.Time, actorID string, c *RoleChange, before, after authz.Role, planned bool) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, rolesUser, protowire.BytesType), c.UserID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesBefore, protowire.VarintType), uint64(before))
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesAfter, protowire.VarintType), uint64(after))
	payload = protowire.AppendString(protowire.AppendTag(payload, rolesActor, protowire.BytesType), actorID)
	payload = protowire.AppendString(protowire.AppendTag(payload, rolesBeforeText, protowire.BytesType), c.Before)
	payload = protowire.AppendString(protowire.AppendTag(payload, rolesAfterText, protowire.BytesType), c.After)
	if planned {
		payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesPlanned, protowire.VarintType), 1)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRolesNotice, Payload: payload})
}

// tellRoles writes the notice of a change of roles in her list; the email is mailRoles'.
func tellRoles(ctx context.Context, tx pgx.Tx, batch *notify.Batch, c *RoleChange) error {
	_, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindRolesChanged, SubjectKind: notify.SubjectAccount, SubjectID: c.UserID,
		Params: notify.Params{Before: c.Before, After: c.After}, Quiet: true}, c.UserID)
	return err
}

// OnLastRole sets what ends the access of a person whose last role has ended: the exit of package staff, which hands over what she holds and keeps the last
// school admin. givenBy is who set the day, lastDay the last day of the role.
func (s *Service) OnLastRole(end func(ctx context.Context, tx pgx.Tx, now time.Time, userID, givenBy string, lastDay time.Time) error) *Service {
	s.lastRole = end
	return s
}

// runRoleTerms is the handler of JobRoleTerms: one transaction per person whose day has come. A second run finds nothing.
func (s *Service) runRoleTerms(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	today := dayOf(now).Format(time.DateOnly)
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT user_id::text FROM role_terms WHERE valid_from <= $1::date OR valid_until < $1::date ORDER BY 1`, today)
	if err != nil {
		return jobs.Classify("database", err)
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return jobs.Classify("database", err)
	}
	var failed error
	for _, id := range due {
		var change *RoleChange
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			change, err = s.applyTerms(ctx, tx, now, id)
			return err
		}); err != nil {
			failed = err // the others go on; the job runs again for this one
			continue
		}
		if change != nil {
			s.endSessions(change.Sessions)
			s.facts(append(change.Coaches, change.UserID)...)
		}
	}
	s.wake()
	return jobs.Classify("database", failed)
}

// applyTerms carries out the days of one person's roles that have come. The last role of a person who works here goes with her access (OnLastRole); the
// role of the only school admin who can act moves on by one day.
func (s *Service) applyTerms(ctx context.Context, tx pgx.Tx, now time.Time, userID string) (*RoleChange, error) {
	today := dayOf(now)
	others, err := DeputyAccounts(ctx, tx, userID, today)
	if err != nil {
		return nil, err
	}
	if err := lockRows(ctx, tx, `SELECT 1 FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR NO KEY UPDATE`, append(others, userID)); err != nil {
		return nil, fmt.Errorf("people: locking accounts: %w", err)
	}
	var mask int32
	var status string
	err = tx.QueryRow(ctx, `SELECT roles, status FROM users WHERE user_id = $1::uuid`, userID).Scan(&mask, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // the account is gone, and its rows with it
	}
	if err != nil {
		return nil, fmt.Errorf("people: reading an account: %w", err)
	}
	before := authz.Role(mask)
	have, err := readTerms(ctx, tx, userID, before, time.Time{}) // with those that should have begun
	if err != nil {
		return nil, err
	}
	var giver string
	var giverRoles int32
	err = tx.QueryRow(ctx, `
		SELECT coalesce(t.given_by::text, ''), coalesce(u.roles, 0) FROM role_terms t LEFT JOIN users u ON u.user_id = t.given_by
		WHERE t.user_id = $1::uuid AND (t.valid_from <= $2::date OR t.valid_until < $2::date) ORDER BY t.role LIMIT 1`,
		userID, today.Format(time.DateOnly)).Scan(&giver, &giverRoles)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // changed meanwhile
	}
	if err != nil {
		return nil, fmt.Errorf("people: reading the days of roles: %w", err)
	}
	next := make([]authz.RoleTerm, 0, len(have))
	var last time.Time
	for _, t := range have {
		if !t.From.After(today) {
			t.From = time.Time{}
		}
		if !t.Until.IsZero() && t.Until.Before(today) {
			if t.Until.After(last) {
				last = t.Until
			}
			if t.Role != authz.RoleSchoolAdmin || status != "ACTIVE" || !before.Has(t.Role) {
				continue
			}
			err := keepAnAdmin(ctx, tx, userID, today.AddDate(0, 0, -1))
			if err == nil {
				continue
			}
			if !errors.Is(err, ErrLastAdmin) {
				return nil, err
			}
			t.Until = today // the only one who can act: one more day
		}
		next = append(next, t)
	}
	after := before&^authz.StaffRoles | maskToday(next)
	if before&authz.StaffRoles != 0 && after&authz.StaffRoles == 0 {
		// The exit does the rest: it ends the access with the roles as they are, so the days go first.
		if _, err := tx.Exec(ctx, `DELETE FROM role_terms WHERE user_id = $1::uuid`, userID); err != nil {
			return nil, fmt.Errorf("people: ending the last role: %w", err)
		}
		return nil, s.lastRole(ctx, tx, now, userID, giver, last)
	}
	if err := writeTerms(ctx, tx, now, giver, userID, next); err != nil {
		return nil, err
	}
	actor := Actor{UserID: giver, Roles: authz.Role(giverRoles)}
	change := &RoleChange{UserID: userID, Before: authz.FormatTerms(have), After: authz.FormatTerms(next)}
	if change.Before == change.After && after == before {
		return nil, nil
	}
	if after != before {
		if err := setMask(ctx, tx, now, actor, change, before, after); err != nil {
			return nil, err
		}
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RolesChanged,
		SubjectKind: audit.KindStaff, SubjectID: userID, Field: "roles", Before: change.Before, After: change.After}); err != nil {
		return nil, err
	}
	batch := notify.NewBatch(giver, now).TellActor()
	if err := tellRoles(ctx, tx, batch, change); err != nil {
		return nil, err
	}
	if err := mailRoles(ctx, tx, now, giver, change, before, authz.TermRoles(next), after == before); err != nil {
		return nil, err
	}
	if err := s.hooks.PeopleChanged(ctx, tx, now, userID); err != nil {
		return nil, err
	}
	return change, changed(ctx, tx, now, userID)
}
