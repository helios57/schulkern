package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Invitation waves (slice 1A.7, UJ-17.S14, S15, S16, E11; REQ-CUST-GOV-009, REQ-CUST-COMM-010,
// REQ-TECH-DB-007). Invitations never leave by themselves: the office sends them in waves, from the
// invitations page or from the people list. A wave remembers whom it invited (an account belongs to
// the wave that last invited it); the jobs of internal/core/auth mail the links and record whether the
// mail server took them. An address the server refused for good (a hard bounce) makes the person
// "E-Mail unzustellbar" until the office corrects it.

// Group is the group of a person on the invitations page.
type Group string

const (
	GroupStudents  Group = "STUDENTS"
	GroupGuardians Group = "GUARDIANS"
	GroupTeachers  Group = "TEACHERS"
	GroupStaff     Group = "STAFF" // the other staff (secretary, kitchen, care, bus, finance, …)
)

// allGroups is the order of the groups on the page.
var allGroups = []Group{GroupStudents, GroupGuardians, GroupTeachers, GroupStaff}

func groupOf(kind Kind, roles authz.Role) Group {
	switch {
	case kind == KindStudent:
		return GroupStudents
	case kind == KindGuardian:
		return GroupGuardians
	case roles&authz.RoleTeacher != 0:
		return GroupTeachers
	}
	return GroupStaff
}

// ResendValid is how long a wave reads "Erneut gesendet" after its open invitations were sent again:
// as long as the new links work.
const ResendValid = auth.InvitationTTL

// newWave makes the next wave, sent now by actor ("" for none). Two waves at once take turns.
func newWave(ctx context.Context, db DB, now time.Time, actor string) (string, int, error) {
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('invitation_waves'))`); err != nil {
		return "", 0, fmt.Errorf("people: numbering a wave: %w", err)
	}
	var id string
	var number int
	err := db.QueryRow(ctx, `
		INSERT INTO invitation_waves (number, sent_by, sent_at, sent, groups)
		VALUES ((SELECT coalesce(max(number), 0) + 1 FROM invitation_waves), (SELECT user_id FROM users WHERE user_id = $1::uuid), $2, 0, '{}')
		RETURNING wave_id::text, number`, optional(actor), now).Scan(&id, &number)
	if err != nil {
		return "", 0, fmt.Errorf("people: making a wave: %w", err)
	}
	return id, number, nil
}

// joinWave makes the wave the one that last invited the account.
func joinWave(ctx context.Context, db TxDB, now time.Time, waveID, userID string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO invitation_wave_members (user_id, wave_id, sent_at) VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (user_id) DO UPDATE SET wave_id = EXCLUDED.wave_id, sent_at = EXCLUDED.sent_at, accepted_at = NULL`,
		userID, waveID, now)
	if err != nil {
		return fmt.Errorf("people: adding to a wave: %w", err)
	}
	return nil
}

// Waiting is a person who has no invitation yet and will get a login.
type Waiting struct {
	ID        string
	Group     Group
	FirstName string
	LastName  string
	Email     string
	Locale    string
	// NoOwnAddress: a student whose address another account uses (families share addresses, owner
	// 2026-12-08) or who has none. She gets no invitation (UJ-17.S14).
	NoOwnAddress bool
}

// waitingSQL is who waits for an invitation on the day $1 (REQ-CUST-GOV-001): staff and guardians whose account is NOT_INVITED, and students
// from the login grade on ($2) without an account; $3 the role of teachers, $4 those of staff. A guardian waits from the day her link to a
// child holds, so the mother of a child who enters next year is not there before the release (REQ-CUST-GOV-062). The list and the number on
// the overview are this one answer.
const waitingSQL = `
		SELECT s.student_id::text AS id, NULL::uuid AS account, 'STUDENTS' AS grp, s.first_name, s.last_name, coalesce(s.email::text, '') AS email,
		       s.preferred_locale AS locale, s.email IS NULL OR EXISTS (SELECT 1 FROM users o WHERE o.email = s.email) AS no_own, 0 AS ord
		FROM students s JOIN student_enrollments e ON ` + enrolledToday + `
		WHERE s.user_id IS NULL AND e.grade >= ` + loginGrade + `
		UNION ALL
		SELECT g.guardian_id::text, u.user_id, 'GUARDIANS', u.first_name, u.last_name, u.email::text, u.preferred_locale, false, 1
		FROM guardians g JOIN users u USING (user_id)
		WHERE u.status = 'NOT_INVITED'
		  AND EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date)
		UNION ALL
		SELECT u.user_id::text, u.user_id, CASE WHEN u.roles & $3 <> 0 THEN 'TEACHERS' ELSE 'STAFF' END, u.first_name, u.last_name,
		       u.email::text, u.preferred_locale, false, CASE WHEN u.roles & $3 <> 0 THEN 2 ELSE 3 END
		FROM users u
		WHERE u.status = 'NOT_INVITED' AND u.roles & $4 <> 0`

// ListWaiting returns who waits for an invitation today, by group and name (waitingSQL).
func ListWaiting(ctx context.Context, db Querier, today time.Time) ([]Waiting, error) {
	rows, err := db.Query(ctx, `
		SELECT id, grp, first_name, last_name, email, locale, no_own, ord FROM (`+waitingSQL+`) w
		ORDER BY ord, last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", id`,
		today.Format(time.DateOnly), LoginGrade, int32(authz.RoleTeacher), int32(staffMask))
	if err != nil {
		return nil, fmt.Errorf("people: listing who waits for an invitation: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Waiting, error) {
		var w Waiting
		var group string
		var order int
		err := row.Scan(&w.ID, &group, &w.FirstName, &w.LastName, &w.Email, &w.Locale, &w.NoOwnAddress, &order)
		w.Group = Group(group)
		return w, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: listing who waits for an invitation: %w", err)
	}
	return out, nil
}

// WaveRow is a sent wave with what became of its invitations.
type WaveRow struct {
	ID     string
	Number int
	SentAt time.Time
	Groups []Group
	// Sent: how many left with it; the others count its members as they are now.
	Sent, Accepted, Open, Undeliverable int
	// Resent: its open invitations were sent again less than ResendValid ago.
	Resent bool
}

// ListWaves returns the sent waves, newest first. now is the instant of the injected clock.
func ListWaves(ctx context.Context, db Querier, now time.Time) ([]WaveRow, error) {
	rows, err := db.Query(ctx, `
		SELECT w.wave_id::text, w.number, w.sent_at, w.groups, w.sent,
		       count(m.user_id) FILTER (WHERE m.accepted_at IS NOT NULL),
		       count(m.user_id) FILTER (WHERE m.accepted_at IS NULL AND u.status = 'INVITED' AND d.user_id IS NULL),
		       count(m.user_id) FILTER (WHERE m.accepted_at IS NULL AND u.status = 'INVITED' AND d.user_id IS NOT NULL),
		       coalesce(w.resent_at > $1, false)
		FROM invitation_waves w
		LEFT JOIN invitation_wave_members m ON m.wave_id = w.wave_id
		LEFT JOIN users u ON u.user_id = m.user_id
		LEFT JOIN email_delivery_status d ON d.user_id = m.user_id AND d.status = 'REJECTED'
		GROUP BY w.wave_id
		ORDER BY w.number DESC`, now.Add(-ResendValid))
	if err != nil {
		return nil, fmt.Errorf("people: listing the waves: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaveRow, error) {
		var w WaveRow
		var groups []string
		err := row.Scan(&w.ID, &w.Number, &w.SentAt, &groups, &w.Sent, &w.Accepted, &w.Open, &w.Undeliverable, &w.Resent)
		for _, g := range groups {
			w.Groups = append(w.Groups, Group(g))
		}
		return w, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: listing the waves: %w", err)
	}
	return out, nil
}

// NextWave is the number the next wave gets.
func NextWave(ctx context.Context, db Querier) (int, error) {
	var n int
	if err := db.QueryRow(ctx, `SELECT coalesce(max(number), 0) + 1 FROM invitation_waves`).Scan(&n); err != nil {
		return 0, fmt.Errorf("people: numbering the next wave: %w", err)
	}
	return n, nil
}

// Resent is what a resend did: how many links left again, and how many open invitations were
// skipped because the mail server refused their address.
type Resent struct{ Sent, Undeliverable int }

// ResendWave sends every open invitation of a wave again (UJ-17.S15): a new link valid 7 days, the
// old one stops working. Accepted invitations and refused addresses are left out. ErrNotFound for an
// unknown wave.
func ResendWave(ctx context.Context, db TxDB, now time.Time, actor Actor, waveID string) (Resent, error) {
	if !isUUID(waveID) {
		return Resent{}, ErrNotFound
	}
	tag, err := db.Exec(ctx, `UPDATE invitation_waves SET resent_at = $2 WHERE wave_id = $1::uuid`, waveID, now)
	if err != nil {
		return Resent{}, fmt.Errorf("people: resending a wave: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Resent{}, ErrNotFound
	}
	return resend(ctx, db, now, actor, `m.wave_id = $1::uuid`, waveID)
}

// ResendPerson sends one person's open invitation again (*Erneut einladen*, UJ-17.S15): she keeps her
// wave. ErrNotFound for an unknown person; ErrNotInvited when her invitation is not open.
func ResendPerson(ctx context.Context, db TxDB, now time.Time, actor Actor, id string) (Resent, error) {
	userID, _, err := accountOf(ctx, db, id)
	if err != nil {
		return Resent{}, err
	}
	r, err := resend(ctx, db, now, actor, `m.user_id = $1::uuid`, userID)
	if err != nil {
		return Resent{}, err
	}
	if r.Sent == 0 {
		return Resent{}, ErrNotInvited
	}
	return r, nil
}

// ErrNotInvited means the person has no open invitation to send again (accepted, not sent yet, locked
// or with a refused address).
var ErrNotInvited = errors.New("people: no open invitation")

// resend sends again the open invitations of the wave members that match where ($1 its argument).
func resend(ctx context.Context, db TxDB, now time.Time, actor Actor, where, arg string) (Resent, error) {
	rows, err := db.Query(ctx, `
		SELECT m.user_id::text, d.user_id IS NOT NULL,
		       coalesce((SELECT 'STUDENT:' || s.student_id::text FROM students s WHERE s.user_id = m.user_id),
		                (SELECT 'GUARDIAN:' || g.guardian_id::text FROM guardians g WHERE g.user_id = m.user_id),
		                'STAFF:' || m.user_id::text)
		FROM invitation_wave_members m
		JOIN users u ON u.user_id = m.user_id
		LEFT JOIN email_delivery_status d ON d.user_id = m.user_id AND d.status = 'REJECTED'
		WHERE `+where+` AND m.accepted_at IS NULL AND u.status = 'INVITED'
		ORDER BY m.user_id
		FOR UPDATE OF m`, arg)
	if err != nil {
		return Resent{}, fmt.Errorf("people: reading open invitations: %w", err)
	}
	type open struct {
		userID   string
		rejected bool
		subject  string
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (open, error) {
		var o open
		err := row.Scan(&o.userID, &o.rejected, &o.subject)
		return o, err
	})
	if err != nil {
		return Resent{}, fmt.Errorf("people: reading open invitations: %w", err)
	}
	var r Resent
	for _, o := range found {
		if o.rejected {
			r.Undeliverable++
			continue
		}
		kind, subjectID, _ := strings.Cut(o.subject, ":")
		if _, err := db.Exec(ctx, `UPDATE invitation_wave_members SET sent_at = $2 WHERE user_id = $1::uuid`, o.userID, now); err != nil {
			return Resent{}, fmt.Errorf("people: resending an invitation: %w", err)
		}
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.InvitationSent,
			SubjectKind: audit.Kind(kind), SubjectID: subjectID, Field: "status", Before: "INVITED", After: "INVITED"}); err != nil {
			return Resent{}, err
		}
		if err := auth.EnqueueInvitation(ctx, db, now, o.userID, actor.UserID); err != nil {
			return Resent{}, err
		}
		if err := accountChanged(ctx, db, now, o.userID); err != nil {
			return Resent{}, err
		}
		r.Sent++
	}
	return r, nil
}

// ErrDeliverable means the address of the person was not refused by the mail server, or her account
// is active or locked: only the refused address of an invitation is corrected here (UJ-17.S16); a
// student's address is corrected with her master data.
var ErrDeliverable = errors.New("people: the address was not refused")

// CorrectEmail corrects the address the mail server refused (UJ-17.S16): the account takes the new
// address, its delivery status goes, and it is NOT_INVITED again, out of its wave, so the next wave
// reaches it. One audit row (before, after). ErrEmailTaken when another account has the address.
func CorrectEmail(ctx context.Context, db TxDB, now time.Time, actor Actor, id, email string) (string, error) {
	email, err := auth.NormalizeEmail(email)
	if err != nil {
		return "", invalid("email")
	}
	userID, kind, err := accountOf(ctx, db, id)
	if err != nil {
		return "", err
	}
	if kind == audit.KindStudent {
		// The student's row before her account's (the lock order): her contact address follows below.
		if _, err := db.Exec(ctx, `SELECT 1 FROM students WHERE user_id = $1::uuid FOR NO KEY UPDATE`, userID); err != nil {
			return "", fmt.Errorf("people: locking a student: %w", err)
		}
	}
	var before string
	err = db.QueryRow(ctx, `
		SELECT u.email::text
		FROM users u JOIN email_delivery_status d ON d.user_id = u.user_id AND d.status = 'REJECTED'
		WHERE u.user_id = $1::uuid AND u.status IN ('INVITED', 'NOT_INVITED')
		FOR UPDATE OF u`, userID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrDeliverable
	}
	if err != nil {
		return "", fmt.Errorf("people: reading a refused address: %w", err)
	}
	_, err = db.Exec(ctx, `
		UPDATE users SET email = $2, status = CASE WHEN status = 'INVITED' THEN 'NOT_INVITED' ELSE status END, updated_at = $3
		WHERE user_id = $1::uuid`, userID, email, now)
	if isUnique(err) {
		return "", ErrEmailTaken
	}
	if err != nil {
		return "", fmt.Errorf("people: correcting an address: %w", err)
	}
	if kind == audit.KindStudent {
		// A student's sign-in address is her contact address too, as when her account was made.
		if _, err := db.Exec(ctx, `UPDATE students SET email = $2, updated_at = $3 WHERE user_id = $1::uuid`, userID, email, now); err != nil {
			return "", fmt.Errorf("people: correcting an address: %w", err)
		}
	}
	if err := keepCorrectedEmail(ctx, db, now, actor, kind, id, before); err != nil {
		return "", err
	}
	// Out of its wave, without a link and without the refusal: the next wave reaches the new address.
	if _, err := db.Exec(ctx, `
		WITH refusal AS (DELETE FROM email_delivery_status WHERE user_id = $1::uuid),
		     member AS (DELETE FROM invitation_wave_members WHERE user_id = $1::uuid)
		DELETE FROM invitations WHERE user_id = $1::uuid`, userID); err != nil {
		return "", fmt.Errorf("people: correcting an address: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.EmailCorrected,
		SubjectKind: kind, SubjectID: id, Field: "email", Before: before, After: email}); err != nil {
		return "", err
	}
	return userID, accountChanged(ctx, db, now, userID)
}

// ReasonRefused is the reason of the local correction a corrected refused address leaves.
const ReasonRefused = "Adresse vom Mailserver abgewiesen"

// keepCorrectedEmail records the corrected address of an imported student or guardian as a local
// correction (field_overrides, field email), so the next roster sync keeps it: for a student the
// sync then leaves her address, for a guardian it reads the refused address in the files as hers.
// An earlier correction keeps its source value. Records added by hand and staff (matched by their
// external ID, their address is the school admin's) need none.
func keepCorrectedEmail(ctx context.Context, db DB, now time.Time, actor Actor, kind audit.Kind, id, before string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
		SELECT $1, $2::uuid, 'email', $3, $4, NULLIF($5, '')::uuid, $6
		WHERE EXISTS (SELECT 1 FROM students WHERE $1 = 'STUDENT' AND student_id = $2::uuid AND external_id IS NOT NULL)
		   OR EXISTS (SELECT 1 FROM guardians WHERE $1 = 'GUARDIAN' AND guardian_id = $2::uuid AND external_id IS NOT NULL)
		ON CONFLICT (entity, entity_id, field) DO UPDATE
		SET reason = EXCLUDED.reason, created_by = EXCLUDED.created_by, created_at = EXCLUDED.created_at`,
		string(kind), id, before, ReasonRefused, actor.UserID, now)
	if err != nil {
		return fmt.Errorf("people: storing a correction: %w", err)
	}
	return nil
}

// Invitation is what the person page shows of a person's invitation: her wave, when its link last
// left and when she accepted it.
type Invitation struct {
	Wave       int
	SentAt     time.Time
	AcceptedAt *time.Time
}

// invitationOf returns the invitation of an account; nil without a wave.
func invitationOf(ctx context.Context, db Querier, userID string) (*Invitation, error) {
	var inv Invitation
	err := db.QueryRow(ctx, `
		SELECT w.number, m.sent_at, m.accepted_at
		FROM invitation_wave_members m JOIN invitation_waves w USING (wave_id)
		WHERE m.user_id = $1::uuid`, userID).Scan(&inv.Wave, &inv.SentAt, &inv.AcceptedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("people: reading an invitation: %w", err)
	}
	return &inv, nil
}

// SeedWave writes a past wave of the seed (internal/seed): the accounts in userIDs, sent at sentAt,
// the active ones accepted at acceptedAt. It returns the wave's number.
func SeedWave(ctx context.Context, db DB, sentAt, acceptedAt time.Time, sentBy string, groups []Group, userIDs []string) (int, error) {
	id, number, err := newWave(ctx, db, sentAt, sentBy)
	if err != nil {
		return 0, err
	}
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = string(g)
	}
	if _, err := db.Exec(ctx, `UPDATE invitation_waves SET sent = $2, groups = $3 WHERE wave_id = $1::uuid`, id, len(userIDs), names); err != nil {
		return 0, fmt.Errorf("people: seeding a wave: %w", err)
	}
	_, err = db.Exec(ctx, `
		INSERT INTO invitation_wave_members (user_id, wave_id, sent_at, accepted_at)
		SELECT u.user_id, $2::uuid, $3, CASE WHEN u.status = 'ACTIVE' THEN $4::timestamptz END
		FROM users u WHERE u.user_id = ANY($1::uuid[])
		ON CONFLICT (user_id) DO UPDATE SET wave_id = EXCLUDED.wave_id, sent_at = EXCLUDED.sent_at, accepted_at = EXCLUDED.accepted_at`,
		userIDs, id, sentAt, acceptedAt)
	if err != nil {
		return 0, fmt.Errorf("people: seeding a wave: %w", err)
	}
	return number, nil
}

// MarkUndeliverable records that the mail server refused the account's address (the seed's hard
// bounces of wave 1).
func MarkUndeliverable(ctx context.Context, db DB, now time.Time, userID string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO email_delivery_status (user_id, status, updated_at) VALUES ($1::uuid, 'REJECTED', $2)
		ON CONFLICT (user_id) DO UPDATE SET status = 'REJECTED', updated_at = EXCLUDED.updated_at`, userID, now)
	if err != nil {
		return fmt.Errorf("people: marking an address refused: %w", err)
	}
	return nil
}
