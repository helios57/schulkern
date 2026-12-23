package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// Account locks (UJ-17.S10, UJ-01.S4): a locked account cannot sign in (only an ACTIVE one gets a
// sign-in link), its sessions end, and its data stays as it is. Unlocking gives the account back
// the state it had. The person gets the neutral email "Konto gesperrt" or "Konto entsperrt" in any
// case (PROFILES §3), without a reason; the job sends it after the change committed.

// JobAccountNotice is the job that mails the neutral email of a lock or an unlock.
const JobAccountNotice = "people.account_notice"

// ErrNoAccount: the person has no account to lock (a student below the login grade or before her
// invitation).
var ErrNoAccount = errors.New("people: the person has no account")

// ErrOwnAccount: nobody locks her own account.
var ErrOwnAccount = errors.New("people: the own account")

// ErrLeft: the staff member left and has no role any more; the account opens again once she is given one.
var ErrLeft = errors.New("people: the person has left and has no role")

// accountOf returns the account of a person (a student's, a guardian's or a staff member's ID)
// and what kind of person it is. ErrNotFound for no person, ErrNoAccount for one without an account.
func accountOf(ctx context.Context, db DB, id string) (string, audit.Kind, error) {
	if !isUUID(id) {
		return "", "", ErrNotFound
	}
	var kind string
	var userID *string
	err := db.QueryRow(ctx, `
		SELECT 'STUDENT', user_id::text FROM students WHERE student_id = $1::uuid
		UNION ALL SELECT 'GUARDIAN', user_id::text FROM guardians WHERE guardian_id = $1::uuid
		UNION ALL SELECT 'STAFF', user_id::text FROM users u WHERE user_id = $1::uuid AND `+staffOrLeft+`
		LIMIT 1`, id, int32(staffMask)).Scan(&kind, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("people: reading an account: %w", err)
	}
	if userID == nil {
		return "", "", ErrNoAccount
	}
	return *userID, audit.Kind(kind), nil
}

// holdAccounts holds accounts, in the order of their IDs, until the end of the transaction: none of them is locked, loses a
// role or leaves meanwhile. Every command that gives somebody a task calls it before it checks her account, so that it never
// goes to a person whose exit has just been carried out. An ID that is none is left out.
func holdAccounts(ctx context.Context, db Querier, ids ...string) error {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !isUUID(id) })
	if err := lockRows(ctx, db, `SELECT 1 FROM users WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR SHARE`, ids); err != nil {
		return fmt.Errorf("people: holding accounts: %w", err)
	}
	return nil
}

// heldTeacher holds an account and returns its name; ErrInvalid field when it is no teacher's or locked.
func heldTeacher(ctx context.Context, db Querier, id, field string) (string, error) {
	if !isUUID(id) {
		return "", invalid(field)
	}
	if err := holdAccounts(ctx, db, id); err != nil {
		return "", err
	}
	var name string
	err := db.QueryRow(ctx, `
		SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0 AND status <> 'LOCKED'`,
		id, int32(authz.RoleTeacher)).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalid(field)
	}
	if err != nil {
		return "", fmt.Errorf("people: reading a teacher: %w", err)
	}
	return name, nil
}

// Lock locks the person's account, ends its sessions and queues the neutral email. It returns the
// ended sessions (their sockets are closed once the change committed) and whether the account was
// unlocked before.
func Lock(ctx context.Context, db TxDB, now time.Time, actor Actor, id string) ([]string, bool, error) {
	userID, kind, err := accountOf(ctx, db, id)
	if err != nil {
		return nil, false, err
	}
	if userID == actor.UserID {
		return nil, false, ErrOwnAccount
	}
	if err := HoldAdmins(ctx, db); err != nil {
		return nil, false, err
	}
	locked, err := lockActorAnd(ctx, db, now, actor.UserID, userID, authz.RoleSchoolAdmin)
	if err != nil {
		return nil, false, err
	}
	roles, before := locked.roles, locked.status
	if before == "LOCKED" {
		return nil, false, nil
	}
	if before == "ACTIVE" && roles.Has(authz.RoleSchoolAdmin) {
		if err := keepAnAdmin(ctx, db, userID, dayOf(now)); err != nil {
			return nil, false, err
		}
	}
	if _, err := db.Exec(ctx, `UPDATE users SET status = 'LOCKED', status_before_lock = $2, updated_at = $3 WHERE user_id = $1::uuid`,
		userID, before, now); err != nil {
		return nil, false, fmt.Errorf("people: locking an account: %w", err)
	}
	// An open invitation stops working: unlocking gives back the state, not the old link.
	if _, err := db.Exec(ctx, `DELETE FROM invitations WHERE user_id = $1::uuid`, userID); err != nil {
		return nil, false, fmt.Errorf("people: ending an invitation: %w", err)
	}
	// Its personal API keys end with the sessions, for good (slice 1D.20, REQ-TECH-SEC-014): an unlock does not
	// bring them back.
	rows, err := db.Query(ctx, `
		WITH keys AS (
			UPDATE api_keys SET revoked_at = $2, revoked_by = NULLIF($3, '')::uuid WHERE user_id = $1::uuid AND revoked_at IS NULL)
		DELETE FROM auth_sessions WHERE user_id = $1::uuid RETURNING session_id::text`, userID, now, actor.UserID)
	if err != nil {
		return nil, false, fmt.Errorf("people: ending sessions: %w", err)
	}
	sessions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, fmt.Errorf("people: ending sessions: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.AccountLocked,
		SubjectKind: kind, SubjectID: id, Field: "status", Before: before, After: "LOCKED"}); err != nil {
		return nil, false, err
	}
	if err := closeRecoveries(ctx, db, now, userID); err != nil {
		return nil, false, err
	}
	return sessions, true, enqueueNotice(ctx, db, now, userID, true)
}

// Unlock gives a locked account back the state it had and queues the neutral email. It reports
// whether the account was locked.
func Unlock(ctx context.Context, db TxDB, now time.Time, actor Actor, id string) (bool, error) {
	userID, kind, err := accountOf(ctx, db, id)
	if err != nil {
		return false, err
	}
	var after string
	err = db.QueryRow(ctx, `
		UPDATE users SET status = coalesce(status_before_lock, 'ACTIVE'), status_before_lock = NULL, updated_at = $2
		WHERE user_id = $1::uuid AND status = 'LOCKED' AND roles <> 0
		RETURNING status`, userID, now).Scan(&after)
	if errors.Is(err, pgx.ErrNoRows) {
		var left bool
		if err := db.QueryRow(ctx, `SELECT roles = 0 FROM users WHERE user_id = $1::uuid`, userID).Scan(&left); err != nil {
			return false, fmt.Errorf("people: reading an account: %w", err)
		}
		if left {
			return false, ErrLeft
		}
		return false, nil // not locked
	}
	if err != nil {
		return false, fmt.Errorf("people: unlocking an account: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.AccountUnlocked,
		SubjectKind: kind, SubjectID: id, Field: "status", Before: "LOCKED", After: after}); err != nil {
		return false, err
	}
	return true, enqueueNotice(ctx, db, now, userID, false)
}

// The payload of JobAccountNotice in Protobuf wire format (AGENTS.md §5: no untyped payloads):
// message AccountNoticeJob { string user_id = 1; bool locked = 2; }.
const (
	noticeUser   protowire.Number = 1
	noticeLocked protowire.Number = 2
)

func enqueueNotice(ctx context.Context, db jobs.DB, now time.Time, userID string, locked bool) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, noticeUser, protowire.BytesType), userID)
	if locked {
		payload = protowire.AppendVarint(protowire.AppendTag(payload, noticeLocked, protowire.VarintType), 1)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobAccountNotice, Payload: payload})
}

func decodeNotice(payload []byte) (userID string, locked bool, err error) {
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", false, protowire.ParseError(n)
		}
		payload = payload[n:]
		switch {
		case number == noticeUser && kind == protowire.BytesType:
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", false, protowire.ParseError(n)
			}
			userID, payload = value, payload[n:]
		case number == noticeLocked && kind == protowire.VarintType:
			value, n := protowire.ConsumeVarint(payload)
			if n < 0 {
				return "", false, protowire.ParseError(n)
			}
			locked, payload = value != 0, payload[n:]
		default:
			// A field a later version added.
			n := protowire.ConsumeFieldValue(number, kind, payload)
			if n < 0 {
				return "", false, protowire.ParseError(n)
			}
			payload = payload[n:]
		}
	}
	if !isUUID(userID) {
		return "", false, errors.New("people: the job names no account")
	}
	return userID, locked, nil
}

// sendNotice is the handler of JobAccountNotice: the neutral email in the person's language. It
// names neither a reason nor who locked the account, only whom to ask.
func (s *Service) sendNotice(ctx context.Context, job jobs.Job) error {
	userID, locked, err := decodeNotice(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("people: an account notice job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid`, userID).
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
	subject, body := i18n.MailAccountUnlockedSubject, i18n.MailAccountUnlockedBody
	if locked {
		subject, body = i18n.MailAccountLockedSubject, i18n.MailAccountLockedBody
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.Name}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, subject, params), Text: i18n.T(l, body, params)})
}
