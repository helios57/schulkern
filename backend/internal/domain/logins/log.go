package logins

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

// The actions of the log, as login_log.action and the enum LoginAction name them.
const (
	actionViewed     = "VIEWED"
	actionUnreadable = "UNREADABLE"
	actionChanged    = "CHANGED"
	actionPrinted    = "PRINTED"
	actionDeleted    = "DELETED"
)

// AuditFieldLogReads names the setting in the audit trail.
const AuditFieldLogReads = "login_log_reads"

// systemRole stands for the nightly deletion.
const systemRole = "SYSTEM"

// LogYears is how long an entry stays (category AUDIT_LOGINS, DATA-MODEL §5).
const LogYears = 1

// logPage is how many entries one answer holds.
const logPage = 50

// note writes an entry in the transaction of what it describes: when it cannot be written, nothing is answered.
// why the caller had the right goes with it.
func note(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, action string, c child, services ...string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO login_log (at, actor_user_id, actor_role, action, student_id, services, reason, since, entered_by)
		VALUES ($1, $2::uuid, $3, $4, $5::uuid, $6, $7, $8::date, NULLIF($9, '')::uuid)`,
		now, p.UserID, roles(p), action, c.id, services, c.why.reason, c.why.since, c.why.enteredBy); err != nil {
		return fmt.Errorf("logins: writing the log: %w", err)
	}
	return nil
}

// noteRead writes an entry about a login that was uncovered or printed, where the school keeps those (REQ-CUST-GOV-061).
func noteRead(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, action string, c child, services ...string) error {
	on, err := logReads(ctx, tx)
	if err != nil || !on {
		return err
	}
	return note(ctx, tx, now, p, action, c, services...)
}

// logReads tells whether uncovering and printing are entries of the log; they are until the school switches it off.
func logReads(ctx context.Context, db people.Querier) (on bool, err error) {
	if err = db.QueryRow(ctx, `SELECT coalesce((SELECT log_reads FROM login_settings), true)`).Scan(&on); err != nil {
		err = fmt.Errorf("logins: reading the settings: %w", err)
	}
	return on, err
}

// SaveLoginSettings saves whether uncovering and printing are entries of the log.
func (s *Services) SaveLoginSettings(ctx context.Context, req *loginsv1.SaveLoginSettingsRequest) (*loginsv1.SaveLoginSettingsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &loginsv1.SaveLoginSettingsResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveLoginSettings", out, func(tx pgx.Tx, now time.Time) error {
		// Two saves at the same time run one after the other, so the audit row names the true value before.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('login_settings'))`); err != nil {
			return err
		}
		was, err := logReads(ctx, tx)
		if err != nil || was == req.GetLogReads() {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO login_settings (log_reads) VALUES ($1) ON CONFLICT (only_row) DO UPDATE SET log_reads = excluded.log_reads`, req.GetLogReads()); err != nil {
			return err
		}
		// The setting has no version of its own; who works in the overview reads there which of the two holds.
		if err := changed(ctx, tx, now, &loginsv1.LoginsChanged{}, audit.SchoolID, now.UnixMicro(), events.ScopeOffice, events.ScopeTeachers); err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: AuditFieldLogReads, Before: strconv.FormatBool(was), After: strconv.FormatBool(req.GetLogReads())})
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// logSQL reads a page of the log. The last column is of how many children the person uncovered or printed logins on the day of the entry: somebody who
// goes through a whole class stands out.
const logSQL = `
	SELECT l.entry_id::text, l.at, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(l.actor_user_id::text, ''), l.actor_role, l.action,
	       coalesce(s.first_name || ' ' || s.last_name, ''), l.student_id::text, l.services,
	       (SELECT count(DISTINCT d.student_id) FROM login_log d WHERE d.actor_user_id = l.actor_user_id AND d.action IN ('VIEWED', 'PRINTED')
	          AND d.at >= date_trunc('day', l.at, 'Europe/Zurich') AND d.at < date_trunc('day', l.at, 'Europe/Zurich') + interval '25 hours'
	          AND (d.at AT TIME ZONE 'Europe/Zurich')::date = (l.at AT TIME ZONE 'Europe/Zurich')::date)::int,
	       l.reason, l.since, coalesce(b.first_name || ' ' || b.last_name, ''), coalesce(l.entered_by = l.actor_user_id, false)
	FROM login_log l LEFT JOIN users u ON u.user_id = l.actor_user_id LEFT JOIN users b ON b.user_id = l.entered_by LEFT JOIN students s USING (student_id)
	WHERE ($1 = '' OR l.student_id = NULLIF($1, '')::uuid) AND ($2 = '' OR l.actor_user_id = NULLIF($2, '')::uuid)
	  AND ($3 = '' OR (l.at, l.entry_id) < (SELECT a.at, a.entry_id FROM login_log a WHERE a.entry_id = NULLIF($3, '')::uuid))
	ORDER BY l.at DESC, l.entry_id DESC LIMIT $4`

// ListLoginLog lists the log, newest first.
func (s *Services) ListLoginLog(ctx context.Context, req *loginsv1.ListLoginLogRequest) (*loginsv1.ListLoginLogResponse, error) {
	for name, id := range map[string]string{"student_id": req.GetStudentId(), "actor_user_id": req.GetActorUserId(), "after": req.GetAfter()} {
		if id != "" && !command.IsUUID(id) {
			return nil, command.Invalid(name)
		}
	}
	out := &loginsv1.ListLoginLogResponse{}
	if err := s.run.Read(ctx, "reading the log", func(tx pgx.Tx, _ time.Time) error {
		rows, err := tx.Query(ctx, logSQL, req.GetStudentId(), req.GetActorUserId(), req.GetAfter(), logPage+1)
		if err != nil {
			return fmt.Errorf("logins: reading the log: %w", err)
		}
		out.Entries, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*loginsv1.LoginLogEntry, error) {
			e := &loginsv1.LoginLogEntry{}
			var at time.Time
			var action, reason string
			var since *time.Time
			err := r.Scan(&e.Id, &at, &e.ActorName, &e.ActorUserId, &e.ActorRole, &action, &e.StudentName, &e.StudentId, &e.Services, &e.ChildrenThatDay,
				&reason, &since, &e.EnteredByName, &e.EnteredHerself)
			e.At, e.Action = timestamppb.New(at), loginsv1.LoginAction(loginsv1.LoginAction_value["LOGIN_ACTION_"+action])
			if e.Reason = loginsv1.LoginReason(loginsv1.LoginReason_value["LOGIN_REASON_"+reason]); since != nil {
				e.Since = command.WireDay(*since)
			}
			return e, err
		})
		if err != nil {
			return fmt.Errorf("logins: reading the log: %w", err)
		}
		if out.More = len(out.Entries) > logPage; out.More {
			out.Entries = out.Entries[:logPage]
		}
		if out.Actors, err = readNamed(ctx, tx, `
			SELECT u.user_id::text, u.first_name || ' ' || u.last_name FROM users u
			WHERE EXISTS (SELECT 1 FROM login_log l WHERE l.actor_user_id = u.user_id) ORDER BY u.first_name, u.last_name, u.user_id`); err != nil {
			return err
		}
		if out.LogReads, err = logReads(ctx, tx); err != nil {
			return err
		}
		out.Students, err = readNamed(ctx, tx, `
			SELECT s.student_id::text, s.first_name || ' ' || s.last_name FROM students s
			WHERE EXISTS (SELECT 1 FROM login_log l WHERE l.student_id = s.student_id) ORDER BY s.first_name, s.last_name, s.student_id`)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}
