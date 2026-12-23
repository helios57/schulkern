package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Role changes (UJ-01.S11, slice 1A.3; from and until a day: slice 9B.9, roleterms.go): the office sets a staff member's roles. Her
// sessions end in the change's transaction (their tickets go with them), the sockets close with
// 1008 once it committed, and she gets the email "Rollen geändert" in any case (PROFILES §3, *Roles
// changed*), with before → after and who changed them. Her next sign-in carries the new roles.

// JobRolesNotice is the job that mails the email of a role change.
const JobRolesNotice = "people.roles_notice"

// RoleChange is the outcome of a change of roles.
type RoleChange struct {
	// UserID is the person's account.
	UserID string
	// Sessions are the sessions that ended (their sockets are closed after the commit).
	Sessions []string
	// Before and After are the person's roles as authz.FormatTerms; Before is "" for somebody who had left.
	Before, After string
	// Coaches are the others whose facts changed: a person who is no teacher any more has and is no deputy.
	Coaches []string
}

// ErrNotAdmin: the actor is no longer an active school admin (another admin changed or locked her
// account while her command ran).
var ErrNotAdmin = errors.New("people: the actor is no longer an active school admin")

// ErrLastAdmin: the change would leave the school without an active school admin.
var ErrLastAdmin = errors.New("people: no active school admin would be left")

// lockedPair is what lockActorAnd found: the target's roles and status, and the roles the actor acts with (0 when her account is not active).
type lockedPair struct {
	roles  authz.Role
	status string
	actor  authz.Role
}

// lockActorAnd locks the rows of the actor and of the target in user_id order, so that two admins
// who change each other at once wait for one another, and refuses an actor who is no longer an
// active account with one of the roles need once she holds the lock. The lock is FOR NO KEY UPDATE (no caller changes a
// user_id): it does not conflict with the FOR KEY SHARE of a foreign key that names the actor, such
// as invitations.invited_by, which an invitation job takes while it holds the target FOR SHARE.
func lockActorAnd(ctx context.Context, db TxDB, now time.Time, actorID, targetID string, need authz.Role, with ...string) (lockedPair, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, roles, roles_at(user_id, roles, $2), status FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR NO KEY UPDATE`,
		append([]string{actorID, targetID}, with...), now)
	if err != nil {
		return lockedPair{}, fmt.Errorf("people: locking accounts: %w", err)
	}
	type row struct {
		id     string
		roles  int32
		acts   int32
		status string
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.id, &x.roles, &x.acts, &x.status)
		return x, err
	})
	if err != nil {
		return lockedPair{}, fmt.Errorf("people: locking accounts: %w", err)
	}
	var target *row
	var out lockedPair
	for i := range found {
		switch found[i].id {
		case actorID:
			if found[i].status == "ACTIVE" {
				out.actor = authz.Role(found[i].acts)
			}
		case targetID:
			target = &found[i]
		}
	}
	if out.actor&need == 0 {
		return lockedPair{}, ErrNotAdmin
	}
	if target == nil {
		return lockedPair{}, ErrNotFound
	}
	out.roles, out.status = authz.Role(target.roles), target.status
	return out, nil
}

// keepAnAdmin refuses a change that takes the target out of the active school admins when no other
// active school admin is left; one whose account waits for the new factor of a recovery does not count, she cannot act.
//
// last is the last day on which she is one (yesterday for a change that holds now): only an admin who stays longer counts.
func keepAnAdmin(ctx context.Context, db TxDB, targetID string, last time.Time) error {
	var others int
	if err := db.QueryRow(ctx, `
		SELECT count(*) FROM users u WHERE `+auth.ActsSQL+` AND u.roles & $2 <> 0 AND u.user_id <> $1::uuid
		  AND NOT EXISTS (SELECT 1 FROM role_terms t WHERE t.user_id = u.user_id AND t.role = $2 AND t.valid_until <= $3::date)`,
		targetID, int32(authz.RoleSchoolAdmin), dayArg(last)).Scan(&others); err != nil {
		return fmt.Errorf("people: counting the school admins: %w", err)
	}
	if others == 0 {
		return ErrLastAdmin
	}
	return nil
}

// The payload of JobRolesNotice in Protobuf wire format:
// message RolesNoticeJob { string user_id = 1; int32 before = 2; int32 after = 3; string actor_user_id = 4;
// string before_text = 5; string after_text = 6; bool planned = 7; }. A job of the previous binary has no texts.
const (
	rolesUser   protowire.Number = 1
	rolesBefore protowire.Number = 2
	rolesAfter  protowire.Number = 3
	rolesActor  protowire.Number = 4
	// The roles with their days (authz.FormatTerms), and that nothing changed on the day of the change (slice 9B.9).
	rolesBeforeText protowire.Number = 5
	rolesAfterText  protowire.Number = 6
	rolesPlanned    protowire.Number = 7
)

type rolesNotice struct {
	userID, actorID string
	before, after   authz.Role
	// The roles with their days, and that they begin or end later alone.
	beforeText, afterText string
	planned               bool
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
		case (number == rolesUser || number == rolesActor || number == rolesBeforeText || number == rolesAfterText) && kind == protowire.BytesType:
			value, size := protowire.ConsumeString(payload)
			if size < 0 {
				return n, protowire.ParseError(size)
			}
			switch number {
			case rolesUser:
				n.userID = value
			case rolesActor:
				n.actorID = value
			case rolesBeforeText:
				n.beforeText = value
			default:
				n.afterText = value
			}
			payload = payload[size:]
		case (number == rolesBefore || number == rolesAfter || number == rolesPlanned) && kind == protowire.VarintType:
			value, size := protowire.ConsumeVarint(payload)
			if size < 0 {
				return n, protowire.ParseError(size)
			}
			switch number {
			case rolesBefore:
				n.before = authz.Role(value)
			case rolesAfter:
				n.after = authz.Role(value)
			default:
				n.planned = value != 0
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
	if n.afterText == "" {
		n.beforeText, n.afterText = authz.FormatTerms(authz.Held(n.before)), authz.FormatTerms(authz.Held(n.after))
	}
	return n, nil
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
	names, err := settings.ReadRoleNames(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.Name, "actor": actor,
		"before": notify.RolesText(l, names, n.beforeText), "after": notify.RolesText(l, names, n.afterText)}
	body := i18n.MailRolesChangedBody
	if n.planned {
		body = i18n.MailRolesPlannedBody
	}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailRolesChangedSubject, params),
		Text: i18n.T(l, body, params)})
}
