package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Role changes (UJ-01.S11, slice 1A.3): the school admin sets a staff member's office roles. Her
// sessions end in the change's transaction (their tickets go with them), the sockets close with
// 1008 once it committed, and she gets the email "Rollen geändert" in any case (PROFILES §3, *Roles
// changed*), with before → after and who changed them. Her next sign-in carries the new roles.

// JobRolesNotice is the job that mails the email of a role change.
const JobRolesNotice = "people.roles_notice"

// ManagedRoles are the roles the people page sets; every other role a person holds stays.
const ManagedRoles = authz.RoleTeacher | authz.RoleSecretary | authz.RoleSchoolAdmin

// RoleChange is the outcome of SetRoles.
type RoleChange struct {
	// UserID is the person's account.
	UserID string
	// Sessions are the sessions that ended (their sockets are closed after the commit).
	Sessions []string
	// Before and After are the person's roles; Before is 0 for somebody who had left.
	Before, After authz.Role
	// Coaches are the others whose facts changed: a person who is no teacher any more has and is no deputy.
	Coaches []string
}

// ErrNotAdmin: the actor is no longer an active school admin (another admin changed or locked her
// account while her command ran).
var ErrNotAdmin = errors.New("people: the actor is no longer an active school admin")

// ErrLastAdmin: the change would leave the school without an active school admin.
var ErrLastAdmin = errors.New("people: no active school admin would be left")

// lockActorAnd locks the rows of the actor and of the target in user_id order, so that two admins
// who change each other at once wait for one another, and refuses an actor who is no longer an
// active school admin once she holds the lock. The lock is FOR NO KEY UPDATE (no caller changes a
// user_id): it does not conflict with the FOR KEY SHARE of a foreign key that names the actor, such
// as invitations.invited_by, which an invitation job takes while it holds the target FOR SHARE. It returns the target's roles and status.
func lockActorAnd(ctx context.Context, db TxDB, actorID, targetID string, with ...string) (authz.Role, string, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, roles, status FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR NO KEY UPDATE`,
		append([]string{actorID, targetID}, with...))
	if err != nil {
		return 0, "", fmt.Errorf("people: locking accounts: %w", err)
	}
	type row struct {
		id     string
		roles  int32
		status string
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.id, &x.roles, &x.status)
		return x, err
	})
	if err != nil {
		return 0, "", fmt.Errorf("people: locking accounts: %w", err)
	}
	var target *row
	actorOK := false
	for i := range found {
		switch found[i].id {
		case actorID:
			actorOK = found[i].status == "ACTIVE" && authz.Role(found[i].roles).Has(authz.RoleSchoolAdmin)
		case targetID:
			target = &found[i]
		}
	}
	if !actorOK {
		return 0, "", ErrNotAdmin
	}
	if target == nil {
		return 0, "", ErrNotFound
	}
	return authz.Role(target.roles), target.status, nil
}

// keepAnAdmin refuses a change that takes the target out of the active school admins when no other
// active school admin is left; one whose account waits for the new factor of a recovery does not count, she cannot act.
func keepAnAdmin(ctx context.Context, db TxDB, targetID string) error {
	var others int
	if err := db.QueryRow(ctx, `
		SELECT count(*) FROM users u WHERE `+auth.ActsSQL+` AND u.roles & $2 <> 0 AND u.user_id <> $1::uuid`,
		targetID, int32(authz.RoleSchoolAdmin)).Scan(&others); err != nil {
		return fmt.Errorf("people: counting the school admins: %w", err)
	}
	if others == 0 {
		return ErrLastAdmin
	}
	return nil
}

// SetRoles gives a staff member the office roles want (a mask of ManagedRoles, not empty); her
// other roles stay. Nothing changes, and the change is nil, when she holds exactly these already.
// Somebody who had left is hired again: an account the exit locked opens as it was before, and a
// handover still open ends when she is a teacher again (also later, after another role), because she keeps what she holds; in another
// role it stays a to-do. Without the role as a teacher she stands in for nobody any more, and nobody for her.
func SetRoles(ctx context.Context, db TxDB, now time.Time, actor Actor, id string, want authz.Role) (*RoleChange, error) {
	if want == 0 || want&^ManagedRoles != 0 {
		return nil, invalid("roles")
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
	day := now.In(clock.Zurich)
	today := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	var others []string
	if !want.Has(authz.RoleTeacher) {
		if others, err = DeputyAccounts(ctx, db, userID, today); err != nil {
			return nil, err
		}
	}
	before, status, err := lockActorAnd(ctx, db, actor.UserID, userID, others...)
	if err != nil {
		return nil, err
	}
	after := before&^ManagedRoles | want
	if after == before {
		return nil, nil
	}
	if status == "ACTIVE" && before.Has(authz.RoleSchoolAdmin) && !after.Has(authz.RoleSchoolAdmin) {
		if err := keepAnAdmin(ctx, db, userID); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(ctx, `
		UPDATE users SET roles = $2, updated_at = $3, status = CASE WHEN roles = 0 THEN coalesce(status_before_lock, 'ACTIVE') ELSE status END,
		       status_before_lock = CASE WHEN roles = 0 THEN NULL ELSE status_before_lock END
		WHERE user_id = $1::uuid`, userID, int32(after), now); err != nil {
		return nil, fmt.Errorf("people: changing roles: %w", err)
	}
	if !before.Has(authz.RoleTeacher) && after.Has(authz.RoleTeacher) {
		if _, err := db.Exec(ctx, `UPDATE staff_exits SET state = 'DONE', row_version = row_version + 1 WHERE user_id = $1::uuid AND state = 'ENDED'`, userID); err != nil {
			return nil, fmt.Errorf("people: ending an open handover: %w", err)
		}
	}
	var coaches []string
	if before.Has(authz.RoleTeacher) && !after.Has(authz.RoleTeacher) {
		if coaches, err = endDeputies(ctx, db, now, today, actor, userID); err != nil {
			return nil, err
		}
		// The role coach stands beside the role as a teacher, never alone.
		if err := setCoachRole(ctx, db, now, actor, userID, false); err != nil {
			return nil, err
		}
	}
	// Every session ends; its WebSocket tickets are deleted with it (ON DELETE CASCADE).
	rows, err := db.Query(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid RETURNING session_id::text`, userID)
	if err != nil {
		return nil, fmt.Errorf("people: ending sessions: %w", err)
	}
	sessions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: ending sessions: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RolesChanged,
		SubjectKind: audit.KindStaff, SubjectID: id, Field: "roles",
		Before: strings.Join(before.Names(), ","), After: strings.Join(after.Names(), ",")}); err != nil {
		return nil, err
	}
	if err := closeRecoveries(ctx, db, now, userID); err != nil {
		return nil, err
	}
	payload := protowire.AppendString(protowire.AppendTag(nil, rolesUser, protowire.BytesType), userID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesBefore, protowire.VarintType), uint64(before))
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesAfter, protowire.VarintType), uint64(after))
	payload = protowire.AppendString(protowire.AppendTag(payload, rolesActor, protowire.BytesType), actor.UserID)
	if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRolesNotice, Payload: payload}); err != nil {
		return nil, err
	}
	return &RoleChange{UserID: userID, Sessions: sessions, Before: before, After: after, Coaches: coaches}, nil
}

// The payload of JobRolesNotice in Protobuf wire format:
// message RolesNoticeJob { string user_id = 1; int32 before = 2; int32 after = 3; string actor_user_id = 4; }.
const (
	rolesUser   protowire.Number = 1
	rolesBefore protowire.Number = 2
	rolesAfter  protowire.Number = 3
	rolesActor  protowire.Number = 4
)

type rolesNotice struct {
	userID, actorID string
	before, after   authz.Role
}

func decodeRolesNotice(payload []byte) (rolesNotice, error) {
	var n rolesNotice
	for len(payload) > 0 {
		number, kind, size := protowire.ConsumeTag(payload)
		if size < 0 {
			return n, protowire.ParseError(size)
		}
		payload = payload[size:]
		switch {
		case (number == rolesUser || number == rolesActor) && kind == protowire.BytesType:
			value, size := protowire.ConsumeString(payload)
			if size < 0 {
				return n, protowire.ParseError(size)
			}
			if number == rolesUser {
				n.userID = value
			} else {
				n.actorID = value
			}
			payload = payload[size:]
		case (number == rolesBefore || number == rolesAfter) && kind == protowire.VarintType:
			value, size := protowire.ConsumeVarint(payload)
			if size < 0 {
				return n, protowire.ParseError(size)
			}
			if number == rolesBefore {
				n.before = authz.Role(value)
			} else {
				n.after = authz.Role(value)
			}
			payload = payload[size:]
		default:
			// A field a later version added.
			size := protowire.ConsumeFieldValue(number, kind, payload)
			if size < 0 {
				return n, protowire.ParseError(size)
			}
			payload = payload[size:]
		}
	}
	if !isUUID(n.userID) || (n.before != 0 && !n.before.Valid()) || !n.after.Valid() {
		return n, errors.New("people: the job names no account or no roles")
	}
	return n, nil
}

// roleNames are the names of roles in a language, joined by ", ".
func roleNames(l i18n.Locale, r authz.Role) string {
	if r == 0 {
		return i18n.T(l, i18n.RoleNone, nil)
	}
	names := make([]string, 0, 3)
	for _, single := range r.Each() {
		names = append(names, i18n.T(l, i18n.RoleKey(single.String()), nil))
	}
	return strings.Join(names, ", ")
}

// sendRolesNotice is the handler of JobRolesNotice: the email in the person's language, with the
// roles before and after and who changed them (the school's name when that account is gone).
func (s *Service) sendRolesNotice(ctx context.Context, job jobs.Job) error {
	n, err := decodeRolesNotice(job.Payload)
	if err != nil {
		s.log.Error("people: a roles notice job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid`, n.userID).
		Scan(&email, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the account is gone
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	actor := school.Name
	if isUUID(n.actorID) {
		var name string
		err := s.pool.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, n.actorID).Scan(&name)
		switch {
		case err == nil:
			actor = name
		case !errors.Is(err, pgx.ErrNoRows):
			return jobs.Classify("database", err)
		}
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.Name, "actor": actor,
		"before": roleNames(l, n.before), "after": roleNames(l, n.after)}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailRolesChangedSubject, params),
		Text: i18n.T(l, i18n.MailRolesChangedBody, params)})
}
