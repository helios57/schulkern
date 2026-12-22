package people

import (
	"context"
	"errors"
	"fmt"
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

// What a change of an account means for the open recoveries of staff members (recovery_requests, package staff; slice
// 5C.2, AUTH-AND-SECURITY §4): a recovery stands on its opener, somebody of the office whose account works, and on the
// person, an active staff member. A lock or another role takes one of them away: the recovery is closed in the same
// transaction, and the opener and the person are told.

// JobRecoveryNotice mails the person that a recovery of her account was opened, or ended without an approval.
const JobRecoveryNotice = "people.recovery_notice"

// OfficeMask are the roles that open a recovery.
const OfficeMask = authz.RoleSecretary | authz.RoleSchoolAdmin

// EndedRecovery is an open recovery that ends without a decision.
type EndedRecovery struct{ ID, UserID, Name, OpenedBy string }

// closeRecoveries closes the open recoveries the account belongs to, as the person or as the opener, that no longer
// stand after its change in db.
func closeRecoveries(ctx context.Context, db TxDB, now time.Time, userID string) error {
	rows, err := db.Query(ctx, `
		UPDATE recovery_requests r SET state = 'CLOSED', decided_at = $2
		FROM users p, users o
		WHERE r.state = 'OPEN' AND $1::uuid IN (r.user_id, r.opened_by) AND p.user_id = r.user_id AND o.user_id = r.opened_by
		  AND (p.status <> 'ACTIVE' OR p.roles & $3 = 0 OR o.status <> 'ACTIVE' OR o.roles & $4 = 0)
		RETURNING r.recovery_id::text, r.user_id::text, p.first_name || ' ' || p.last_name, r.opened_by::text`,
		userID, now, int32(authz.StaffRoles), int32(OfficeMask))
	if err != nil {
		return fmt.Errorf("people: closing recoveries: %w", err)
	}
	ended, err := pgx.CollectRows(rows, pgx.RowToStructByPos[EndedRecovery])
	if err != nil {
		return fmt.Errorf("people: closing recoveries: %w", err)
	}
	for _, r := range ended {
		if err := RecoveryEnded(ctx, db, now, r, "CLOSED"); err != nil {
			return err
		}
	}
	return nil
}

// RecoveryEnded audits a recovery that ended without a decision (state CLOSED or EXPIRED) and tells the opener and the
// person; the office's open pages follow.
func RecoveryEnded(ctx context.Context, db TxDB, now time.Time, r EndedRecovery, state string) error {
	if err := audit.Append(ctx, db, now, audit.Entry{Action: audit.RecoveryEnded, SubjectKind: audit.KindStaff, SubjectID: r.UserID,
		Field: "state", After: state}); err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindRecoveryDecided, SubjectKind: notify.SubjectAccount, SubjectID: r.OpenedBy,
		RelatedID: r.UserID, Params: notify.Params{Subject: r.Name, After: state}}, r.OpenedBy); err != nil {
		return err
	}
	if err := TellRecovered(ctx, db, now, batch, r.UserID, true); err != nil {
		return err
	}
	if err := batch.Close(ctx, db); err != nil {
		return err
	}
	return changed(ctx, db, now, r.UserID)
}

// TellRecovered tells the person that a recovery of her account was opened, or ended without an approval: an entry in
// her list and an email of its own, which reaches her also when somebody else stood in the office in her name.
func TellRecovered(ctx context.Context, db TxDB, now time.Time, batch *notify.Batch, userID string, ended bool) error {
	var locked bool
	if err := db.QueryRow(ctx, `SELECT status = 'LOCKED' FROM users WHERE user_id = $1::uuid`, userID).Scan(&locked); err != nil {
		return fmt.Errorf("people: reading an account: %w", err)
	}
	n := notify.Notice{Kind: notify.KindRecoveryOwn, SubjectKind: notify.SubjectAccount, SubjectID: userID, Quiet: true}
	payload := protowire.AppendString(protowire.AppendTag(nil, noticeUser, protowire.BytesType), userID)
	if ended {
		n.Params.After = "ENDED"
		if locked {
			n.Params.After = "ENDED_LOCKED"
		}
		payload = protowire.AppendVarint(protowire.AppendTag(payload, noticeLocked, protowire.VarintType), 1)
	}
	if _, err := batch.Add(ctx, db, n, userID); err != nil {
		return err
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRecoveryNotice, Payload: payload})
}

// sendRecoveryNotice is the handler of JobRecoveryNotice. Its payload is that of JobAccountNotice: field 2 is whether
// the recovery ended.
func (s *Service) sendRecoveryNotice(ctx context.Context, job jobs.Job) error {
	userID, ended, err := decodeNotice(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("people: a recovery notice job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale string
	var locked bool
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale, status = 'LOCKED' FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&email, &firstName, &locale, &locked)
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
	subject, body := i18n.MailRecoveryOpenedSubject, i18n.MailRecoveryOpenedBody
	if ended {
		subject, body = i18n.MailRecoveryEndedSubject, i18n.MailRecoveryEndedBody
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.Name, "unchanged": ""}
	if !locked {
		// A person who is locked has lost her access by the lock: nothing is said about it here.
		params["unchanged"] = " " + i18n.T(l, i18n.MailRecoveryUnchanged, nil)
	}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, subject, params), Text: i18n.T(l, body, params)})
}
