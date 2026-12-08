package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/audit"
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
	// Before and After are the person's roles.
	Before, After authz.Role
}

// SetRoles gives a staff member the office roles want (a mask of ManagedRoles, not empty); her
// other roles stay. Nothing changes, and the change is nil, when she holds exactly these already.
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
	var held int32
	if err := db.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid FOR UPDATE`, userID).Scan(&held); err != nil {
		return nil, fmt.Errorf("people: changing roles: %w", err)
	}
	before := authz.Role(held)
	after := before&^ManagedRoles | want
	if after == before {
		return nil, nil
	}
	if _, err := db.Exec(ctx, `UPDATE users SET roles = $2, updated_at = $3 WHERE user_id = $1::uuid`, userID, int32(after), now); err != nil {
		return nil, fmt.Errorf("people: changing roles: %w", err)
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
	payload := protowire.AppendString(protowire.AppendTag(nil, rolesUser, protowire.BytesType), userID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesBefore, protowire.VarintType), uint64(before))
	payload = protowire.AppendVarint(protowire.AppendTag(payload, rolesAfter, protowire.VarintType), uint64(after))
	payload = protowire.AppendString(protowire.AppendTag(payload, rolesActor, protowire.BytesType), actor.UserID)
	if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRolesNotice, Payload: payload}); err != nil {
		return nil, err
	}
	return &RoleChange{UserID: userID, Sessions: sessions, Before: before, After: after}, nil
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
	if !isUUID(n.userID) || !n.before.Valid() || !n.after.Valid() {
		return n, errors.New("people: the job names no account or no roles")
	}
	return n, nil
}

// roleNames are the names of roles in a language, joined by ", ".
func roleNames(l i18n.Locale, r authz.Role) string {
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
