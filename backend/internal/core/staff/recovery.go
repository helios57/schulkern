// Package staff is what the school does with a staff member's account beyond her roles (milestone 5C;
// REQ-CUST-GOV-012, REQ-CUST-GOV-013): bringing her back in with two people after she lost every second factor
// (recovery.go), and StaffService over it (service.go).
package staff

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// The four-eyes recovery (slice 5C.2; AUTH-AND-SECURITY §4; UJ-11.S3, S40, E2, E41): somebody of the office checks the
// person face to face and opens it with a reason; a school admin, never the one who opened it, approves or declines it.
// Until then nothing changes for the person, who is told at once, so that she can object when it was not she. A recovery
// stands on an opener of the office whose account works: a lock or a lost role closes it (people.closeRecoveries), and
// after RecoveryTTL it ends by itself (expiry.go). The rule holds in the database too (recovery_requests, CHECK opened_by <>
// decided_by), whatever roles one person holds.

// MaxReason is the length of a reason, in characters.
const MaxReason = 500

// RecoveryShown is how long the person page shows a decided recovery.
const RecoveryShown = 7 * 24 * time.Hour

var (
	// ErrNotFound: no such staff member or recovery.
	ErrNotFound = errors.New("staff: not found")
	// ErrNotChecked: the opener did not confirm that she checked the person herself.
	ErrNotChecked = errors.New("staff: the person was not checked in person")
	// ErrReason: a reason is missing or too long.
	ErrReason = errors.New("staff: a reason of at most 500 characters is needed")
	// ErrSelf: nobody recovers her own account, nor decides about it.
	ErrSelf = errors.New("staff: the own account")
	// ErrNotActive: the account is locked or was never accepted: a link could not sign in.
	ErrNotActive = errors.New("staff: the account is not active")
	// ErrSoleAdmin: the only active school admin, whom nobody could approve; the operator recovers her.
	ErrSoleAdmin = errors.New("staff: nobody could approve a recovery of the only school admin")
	// ErrNoApprover: the opener is the only school admin who could approve it; somebody else of the office opens it.
	ErrNoApprover = errors.New("staff: nobody but the opener could approve the recovery")
	// ErrDemo: a demo session acts on the account of a tester, a real person.
	ErrDemo = errors.New("staff: a demo session recovers no account of a tester")
	// ErrNotOpener: only the opener withdraws a recovery.
	ErrNotOpener = errors.New("staff: only the opener withdraws the recovery")
	// ErrNotOffice: the opener's account is no longer an active one of the office.
	ErrNotOffice = errors.New("staff: the caller is not of the office")
	// ErrOpener: the opener decides about her own recovery.
	ErrOpener = errors.New("staff: the opener cannot decide the recovery")
	// ErrNotOpen: the recovery is decided, was opened again or has ended.
	ErrNotOpen = errors.New("staff: the recovery is not open any more")
	// ErrNotAdmin: the decider is no longer an active school admin.
	ErrNotAdmin = errors.New("staff: the caller is not an active school admin")
)

// Recovery is a staff member's recovery, with the names as they are now.
type Recovery struct {
	ID, UserID, Name       string
	State                  string
	OpenedBy, OpenedByName string
	OpenedAt               time.Time
	Reason                 string
	DecidedByName          string
	DecidedAt              *time.Time
	DeclineReason          string
}

// The states of a recovery (recovery_requests.state).
const (
	Open     = "OPEN"
	Approved = "APPROVED"
	Declined = "DECLINED"
	Replaced = "REPLACED"
	// Withdrawn by its opener, Expired after RecoveryTTL, Closed because the opener or the person was locked or lost
	// the role.
	Withdrawn = "WITHDRAWN"
	Expired   = "EXPIRED"
	Closed    = "CLOSED"
)

const recoveryQuery = `
	SELECT r.recovery_id::text, r.user_id::text, u.first_name || ' ' || u.last_name, r.state,
	       r.opened_by::text, o.first_name || ' ' || o.last_name, r.opened_at, r.reason,
	       coalesce(d.first_name || ' ' || d.last_name, ''), r.decided_at, coalesce(r.decline_reason, '')
	FROM recovery_requests r JOIN users u ON u.user_id = r.user_id JOIN users o ON o.user_id = r.opened_by
	LEFT JOIN users d ON d.user_id = r.decided_by `

func scanRecovery(row pgx.Row) (Recovery, error) {
	var r Recovery
	err := row.Scan(&r.ID, &r.UserID, &r.Name, &r.State, &r.OpenedBy, &r.OpenedByName, &r.OpenedAt, &r.Reason,
		&r.DecidedByName, &r.DecidedAt, &r.DeclineReason)
	return r, err
}

// CurrentRecovery is the open recovery of a staff member, or her last one decided within RecoveryShown; nil without one.
func CurrentRecovery(ctx context.Context, db people.Querier, now time.Time, userID string) (*Recovery, error) {
	r, err := scanRecovery(db.QueryRow(ctx, recoveryQuery+`
		WHERE r.user_id = $1::uuid AND r.state NOT IN ('REPLACED', 'WITHDRAWN') AND (r.state = 'OPEN' OR r.decided_at > $2)
		ORDER BY r.opened_at DESC, r.recovery_id DESC LIMIT 1`, userID, now.Add(-RecoveryShown)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("staff: reading a recovery: %w", err)
	}
	return &r, nil
}

// ToApprove lists the open recoveries the school admin can decide, the oldest first: not those she opened, nor her own.
func ToApprove(ctx context.Context, db people.Querier, adminID string) ([]Recovery, error) {
	rows, err := db.Query(ctx, recoveryQuery+`
		WHERE r.state = 'OPEN' AND r.opened_by <> $1::uuid AND r.user_id <> $1::uuid ORDER BY r.opened_at, r.recovery_id`, adminID)
	if err != nil {
		return nil, fmt.Errorf("staff: listing the recoveries: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Recovery, error) { return scanRecovery(r) })
	if err != nil {
		return nil, fmt.Errorf("staff: listing the recoveries: %w", err)
	}
	return out, nil
}

// reasonOf is a reason as it is stored.
func reasonOf(text string) (string, error) {
	reason := strings.TrimSpace(text)
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return "", ErrReason
	}
	return reason, nil
}

type account struct {
	name   string
	roles  authz.Role
	status string
	// acts is whether she can do anything: active, and not waiting for the new factor of a recovery (auth.ActsSQL).
	acts bool
}

// admin reports whether the account is a school admin who can act.
func (a account) admin() bool { return a.acts && a.roles.Has(authz.RoleSchoolAdmin) }

// office reports whether the account may open a recovery and stand for it: of the office, and able to act.
func (a account) office() bool {
	return a.acts && a.roles&people.OfficeMask != 0
}

// lockAccounts locks the accounts in the order of their IDs, as every command that changes one (the lock order of
// auth.lockAccount), and returns them with the roles they have at now (roles_at).
func lockAccounts(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) (map[string]account, error) {
	rows, err := tx.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name, roles_at(user_id, roles, $2), status, `+auth.ActsSQL+` FROM users u
		WHERE user_id = ANY($1::uuid[]) ORDER BY user_id FOR NO KEY UPDATE`, ids, now)
	if err != nil {
		return nil, fmt.Errorf("staff: locking accounts: %w", err)
	}
	out := map[string]account{}
	var id string
	var a account
	var roles int32
	if _, err := pgx.ForEachRow(rows, []any{&id, &a.name, &roles, &a.status, &a.acts}, func() error {
		a.roles = authz.Role(roles)
		out[id] = a
		return nil
	}); err != nil {
		return nil, fmt.Errorf("staff: locking accounts: %w", err)
	}
	return out, nil
}

// OpenRecovery opens a recovery for a staff member the actor checked in person. An open one of somebody else is
// replaced (its opener is told); the actor's own is returned as it is. Every school admin who can approve it is told,
// and the person herself. sessionID is the actor's: like the approval, the opening asks for a second factor of the last
// 10 minutes.
func OpenRecovery(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, sessionID, userID string, checked bool, reason string, batch *notify.Batch) (Recovery, error) {
	if !isUUID(userID) {
		return Recovery{}, ErrNotFound
	}
	if !checked {
		return Recovery{}, ErrNotChecked
	}
	reason, err := reasonOf(reason)
	if err != nil {
		return Recovery{}, err
	}
	accounts, err := lockAccounts(ctx, tx, now, actor.UserID, userID)
	if err != nil {
		return Recovery{}, err
	}
	person, ok := accounts[userID]
	switch {
	case !ok || !person.roles.Staff():
		return Recovery{}, ErrNotFound
	case userID == actor.UserID:
		return Recovery{}, ErrSelf
	case !accounts[actor.UserID].office():
		return Recovery{}, ErrNotOffice
	case person.status != string(auth.StatusActive):
		return Recovery{}, ErrNotActive
	}
	admins, err := otherAdmins(ctx, tx, now, userID)
	if err != nil {
		return Recovery{}, err
	}
	if len(admins) == 0 {
		return Recovery{}, ErrSoleAdmin
	}
	if len(admins) == 1 && admins[0] == actor.UserID {
		return Recovery{}, ErrNoApprover
	}
	old, err := scanRecovery(tx.QueryRow(ctx, recoveryQuery+`WHERE r.user_id = $1::uuid AND r.state = 'OPEN' FOR UPDATE OF r`, userID))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return Recovery{}, fmt.Errorf("staff: reading a recovery: %w", err)
	case old.OpenedBy == actor.UserID:
		return old, nil
	default:
		if _, err := tx.Exec(ctx, `UPDATE recovery_requests SET state = 'REPLACED', decided_by = $2::uuid, decided_at = $3 WHERE recovery_id = $1::uuid`,
			old.ID, actor.UserID, now); err != nil {
			return Recovery{}, fmt.Errorf("staff: replacing a recovery: %w", err)
		}
		if err := tellOpener(ctx, tx, batch, old, Replaced, ""); err != nil {
			return Recovery{}, err
		}
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO recovery_requests (user_id, opened_by, opened_at, reason) VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING recovery_id::text`, userID, actor.UserID, now, reason).Scan(&id); err != nil {
		return Recovery{}, fmt.Errorf("staff: opening a recovery: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RecoveryOpened,
		SubjectKind: audit.KindStaff, SubjectID: userID, Reason: reason}); err != nil {
		return Recovery{}, err
	}
	for _, admin := range admins {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindRecoveryOpened, SubjectKind: notify.SubjectAccount, SubjectID: admin,
			RelatedID: userID, Params: notify.Params{Subject: person.name}}, admin); err != nil {
			return Recovery{}, err
		}
	}
	if err := people.TellRecovered(ctx, tx, now, batch, userID, false); err != nil {
		return Recovery{}, err
	}
	if err := enqueueExpiry(ctx, tx, now, id); err != nil {
		return Recovery{}, err
	}
	// Last (the lock order): the opener's own session, within the step-up, held until the commit.
	if err := auth.StepUpHeld(ctx, tx, sessionID, now); err != nil {
		return Recovery{}, err
	}
	return readRecovery(ctx, tx, id)
}

func readRecovery(ctx context.Context, db people.Querier, id string) (Recovery, error) {
	r, err := scanRecovery(db.QueryRow(ctx, recoveryQuery+`WHERE r.recovery_id = $1::uuid`, id))
	if err != nil {
		return Recovery{}, fmt.Errorf("staff: reading a recovery: %w", err)
	}
	return r, nil
}

// otherAdmins are the school admins who can act, but the person.
func otherAdmins(ctx context.Context, db people.Querier, now time.Time, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text FROM users u WHERE `+auth.ActsSQL+` AND roles_at(u.user_id, u.roles, $3) & $2 <> 0 AND u.user_id <> $1::uuid ORDER BY u.user_id`,
		userID, int32(authz.RoleSchoolAdmin), now)
	if err != nil {
		return nil, fmt.Errorf("staff: reading the school admins: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("staff: reading the school admins: %w", err)
	}
	return out, nil
}

// lockRecovery locks the accounts of a recovery and then its row, and checks who may decide it: an active school admin
// who neither opened it nor is the person, and only while it is open, younger than RecoveryTTL and its opener still of
// the office.
func lockRecovery(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, id string) (Recovery, account, error) {
	if !isUUID(id) {
		return Recovery{}, account{}, ErrNotFound
	}
	var userID, openerID string
	err := tx.QueryRow(ctx, `SELECT user_id::text, opened_by::text FROM recovery_requests WHERE recovery_id = $1::uuid`, id).Scan(&userID, &openerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Recovery{}, account{}, ErrNotFound
	}
	if err != nil {
		return Recovery{}, account{}, fmt.Errorf("staff: reading a recovery: %w", err)
	}
	accounts, err := lockAccounts(ctx, tx, now, actor.UserID, userID, openerID)
	if err != nil {
		return Recovery{}, account{}, err
	}
	if !accounts[actor.UserID].admin() {
		return Recovery{}, account{}, ErrNotAdmin
	}
	r, err := scanRecovery(tx.QueryRow(ctx, recoveryQuery+`WHERE r.recovery_id = $1::uuid FOR UPDATE OF r`, id))
	if err != nil {
		return Recovery{}, account{}, fmt.Errorf("staff: reading a recovery: %w", err)
	}
	switch {
	case r.State != Open, !r.OpenedAt.Add(RecoveryTTL).After(now), !accounts[openerID].office():
		return Recovery{}, account{}, ErrNotOpen
	case r.OpenedBy == actor.UserID:
		return Recovery{}, account{}, ErrOpener
	case r.UserID == actor.UserID:
		return Recovery{}, account{}, ErrSelf
	}
	return r, accounts[userID], nil
}

// ApproveRecovery approves a recovery: every way into the account ends (auth.RecoverStaff) and the link is queued. It
// returns the ended sessions, whose sockets the caller closes after the commit. sessionID is the actor's: she passed her
// second factor within the last 10 minutes and is still signed in.
func ApproveRecovery(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, sessionID, id string, batch *notify.Batch) (Recovery, []string, error) {
	r, person, err := lockRecovery(ctx, tx, now, actor, id)
	if err != nil {
		return Recovery{}, nil, err
	}
	if person.status != string(auth.StatusActive) || !person.roles.Staff() {
		return Recovery{}, nil, ErrNotActive
	}
	if _, err := tx.Exec(ctx, `UPDATE recovery_requests SET state = 'APPROVED', decided_by = $2::uuid, decided_at = $3 WHERE recovery_id = $1::uuid`,
		id, actor.UserID, now); err != nil {
		return Recovery{}, nil, fmt.Errorf("staff: approving a recovery: %w", err)
	}
	// The row of the approval names the opener too: both people and the reason stand together.
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RecoveryApproved,
		SubjectKind: audit.KindStaff, SubjectID: r.UserID, Field: "opened_by", Before: r.OpenedByName, Reason: r.Reason}); err != nil {
		return Recovery{}, nil, err
	}
	if err := tellOpener(ctx, tx, batch, r, Approved, ""); err != nil {
		return Recovery{}, nil, err
	}
	ended, err := auth.RecoverStaff(ctx, tx, now, r.UserID)
	if err != nil {
		return Recovery{}, nil, err
	}
	// Last (the lock order): the approver's own session, within the step-up, held until the commit.
	if err := auth.StepUpHeld(ctx, tx, sessionID, now); err != nil {
		return Recovery{}, nil, err
	}
	out, err := readRecovery(ctx, tx, id)
	return out, ended, err
}

// DeclineRecovery declines a recovery with a reason; the opener reads it, and the person hears that it ended.
func DeclineRecovery(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, id, reason string, batch *notify.Batch) (Recovery, error) {
	reason, err := reasonOf(reason)
	if err != nil {
		return Recovery{}, err
	}
	r, _, err := lockRecovery(ctx, tx, now, actor, id)
	if err != nil {
		return Recovery{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE recovery_requests SET state = 'DECLINED', decided_by = $2::uuid, decided_at = $3, decline_reason = $4 WHERE recovery_id = $1::uuid`,
		id, actor.UserID, now, reason); err != nil {
		return Recovery{}, fmt.Errorf("staff: declining a recovery: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RecoveryDeclined,
		SubjectKind: audit.KindStaff, SubjectID: r.UserID, Field: "opened_by", Before: r.OpenedByName, Reason: reason}); err != nil {
		return Recovery{}, err
	}
	if err := tellOpener(ctx, tx, batch, r, Declined, reason); err != nil {
		return Recovery{}, err
	}
	if err := people.TellRecovered(ctx, tx, now, batch, r.UserID, true); err != nil {
		return Recovery{}, err
	}
	return readRecovery(ctx, tx, id)
}

// WithdrawRecovery takes the actor's own open recovery back: the to-do of the school admins goes, and the
// person, who was told of the opening, hears that it ended.
func WithdrawRecovery(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, id string, batch *notify.Batch) (Recovery, error) {
	if !isUUID(id) {
		return Recovery{}, ErrNotFound
	}
	r, err := scanRecovery(tx.QueryRow(ctx, recoveryQuery+`WHERE r.recovery_id = $1::uuid FOR UPDATE OF r`, id))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Recovery{}, ErrNotFound
	case err != nil:
		return Recovery{}, fmt.Errorf("staff: reading a recovery: %w", err)
	case r.OpenedBy != actor.UserID:
		return Recovery{}, ErrNotOpener
	case r.State != Open:
		return Recovery{}, ErrNotOpen
	}
	if _, err := tx.Exec(ctx, `UPDATE recovery_requests SET state = 'WITHDRAWN', decided_at = $2 WHERE recovery_id = $1::uuid`, id, now); err != nil {
		return Recovery{}, fmt.Errorf("staff: withdrawing a recovery: %w", err)
	}
	if err := people.TellRecovered(ctx, tx, now, batch, r.UserID, true); err != nil {
		return Recovery{}, err
	}
	return r, audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.RecoveryWithdrawn,
		SubjectKind: audit.KindStaff, SubjectID: r.UserID})
}

// checkDemo refuses a demo session that acts on the account of a tester (REQ-TECH-QA-012): its visitors are strangers,
// and a tester's address is the one of a real person. On the public demo every address is the demo's own.
func checkDemo(ctx context.Context, tx pgx.Tx, domain notify.MailDomain, sessionID, userID string) error {
	var demo bool
	var email string
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM auth_sessions WHERE session_id = NULLIF($1, '')::uuid AND method = 'DEMO'),
		       coalesce((SELECT email::text FROM users WHERE user_id::text = $2), '')`, sessionID, userID).Scan(&demo, &email)
	if err != nil {
		return fmt.Errorf("staff: reading the session: %w", err)
	}
	if demo && domain == "" && email != "" && !notify.Reserved(email) {
		return ErrDemo
	}
	return nil
}

// tellOpener tells the opener what became of her recovery; a reason stands as the message of the notice.
func tellOpener(ctx context.Context, tx pgx.Tx, batch *notify.Batch, r Recovery, state, reason string) error {
	_, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindRecoveryDecided, SubjectKind: notify.SubjectAccount, SubjectID: r.OpenedBy,
		RelatedID: r.UserID, Params: notify.Params{Subject: r.Name, After: state, Message: reason}}, r.OpenedBy)
	return err
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}
