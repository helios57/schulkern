package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// A guardian's link to a child changes over time (DATA-MODEL §2; UJ-17.S8, S49): the rights are
// changed in place, a removed link keeps its row with a closed period, and every change is a row of
// guardian_link_history and of the audit trail. The guardian alone is told (PROFILES §3, "Changes
// and who is informed"), also an info-only one: a notice about her own account (slice 1A.8), and her
// open pages follow live.

// Change kinds of guardian_link_history.
const (
	linkLinked   = "LINKED"
	linkFlags    = "FLAGS"
	linkUnlinked = "UNLINKED"
)

// Mask is the flags as the bit mask of guardian_link_history, in the order of AGENTS.md §5.
func (f Flags) Mask() int16 {
	var m int16
	for i, on := range []bool{f.Custody, f.AcademicView, f.Billing, f.Pickup, f.ConsentAuthority, f.InfoOnly} {
		if on {
			m |= 1 << i
		}
	}
	return m
}

// recordLink appends a row of guardian_link_history; a nil before or after is "no link".
func recordLink(ctx context.Context, db DB, now time.Time, by, studentID, guardianID, change string, before, after *Flags) error {
	mask := func(f *Flags) any {
		if f == nil {
			return nil
		}
		return f.Mask()
	}
	_, err := db.Exec(ctx, `
		INSERT INTO guardian_link_history (student_id, guardian_id, change, flags_before, flags_after, changed_by, changed_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, NULLIF($6, '')::uuid, $7)`,
		studentID, guardianID, change, mask(before), mask(after), by, now)
	if err != nil {
		return fmt.Errorf("people: recording a guardian link: %w", err)
	}
	return nil
}

// currentLink locks the guardian's link to the student that holds today and returns its rights,
// its first day and the guardian's account. ErrNotFound without one.
func currentLink(ctx context.Context, db DB, today time.Time, studentID, guardianID string) (Flags, time.Time, string, error) {
	if !isUUID(studentID) || !isUUID(guardianID) {
		return Flags{}, time.Time{}, "", ErrNotFound
	}
	var f Flags
	var from time.Time
	var userID string
	err := db.QueryRow(ctx, `
		SELECT sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only, lower(sg.valid_period),
		       g.user_id::text
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.guardian_id = $2::uuid AND sg.valid_period @> $3::date
		FOR UPDATE OF sg`, studentID, guardianID, today.Format(time.DateOnly)).Scan(
		&f.Custody, &f.AcademicView, &f.Billing, &f.Pickup, &f.ConsentAuthority, &f.InfoOnly, &from, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Flags{}, time.Time{}, "", ErrNotFound
	}
	if err != nil {
		return Flags{}, time.Time{}, "", fmt.Errorf("people: reading a guardian link: %w", err)
	}
	return f, from, userID, nil
}

// SetFlags sets the rights of a guardian for a student, audited and in the link's history. It
// returns the guardian's account and whether the rights changed. ErrNotFound without a current link.
func SetFlags(ctx context.Context, db DB, now, today time.Time, actor Actor, studentID, guardianID string, f Flags) (string, bool, error) {
	userID, before, err := setFlags(ctx, db, now, today, actor, studentID, guardianID, f)
	return userID, before != nil, err
}

// setFlags is SetFlags that returns the rights before the change (nil when nothing changed).
func setFlags(ctx context.Context, db DB, now, today time.Time, actor Actor, studentID, guardianID string, f Flags) (string, *Flags, error) {
	before, _, userID, err := currentLink(ctx, db, today, studentID, guardianID)
	if err != nil {
		return "", nil, err
	}
	if before == f {
		return userID, nil, nil
	}
	_, err = db.Exec(ctx, `
		UPDATE student_guardians SET custody = $4, academic_view = $5, billing = $6, pickup = $7, consent_authority = $8, info_only = $9
		WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`,
		studentID, guardianID, today.Format(time.DateOnly), f.Custody, f.AcademicView, f.Billing, f.Pickup, f.ConsentAuthority, f.InfoOnly)
	if err != nil {
		return "", nil, fmt.Errorf("people: changing a guardian's rights: %w", err)
	}
	if err := recordLink(ctx, db, now, actor.UserID, studentID, guardianID, linkFlags, &before, &f); err != nil {
		return "", nil, err
	}
	return userID, &before, audit.Append(ctx, db, now, audit.Entry{
		ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.GuardianFlagsChanged, SubjectKind: audit.KindGuardian,
		SubjectID: guardianID, RelatedID: studentID, Field: "flags",
		Before: strings.Join(before.Names(), ","), After: strings.Join(f.Names(), ","),
	})
}

// Unlink ends a guardian's link to a student from today on: a link that began before today keeps
// its row, closed; one made today goes (its history row remains). It returns the guardian's
// account. ErrNotFound without a current link.
func Unlink(ctx context.Context, db DB, now, today time.Time, actor Actor, studentID, guardianID string) (string, error) {
	userID, _, err := unlink(ctx, db, now, today, actor, studentID, guardianID)
	return userID, err
}

// unlink is Unlink that also returns the rights the link had.
func unlink(ctx context.Context, db DB, now, today time.Time, actor Actor, studentID, guardianID string) (string, Flags, error) {
	before, from, userID, err := currentLink(ctx, db, today, studentID, guardianID)
	if err != nil {
		return "", Flags{}, err
	}
	day := today.Format(time.DateOnly)
	if from.Before(today) {
		_, err = db.Exec(ctx, `
			UPDATE student_guardians SET valid_period = daterange(lower(valid_period), $3::date)
			WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`, studentID, guardianID, day)
	} else {
		_, err = db.Exec(ctx, `
			DELETE FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`,
			studentID, guardianID, day)
	}
	if err != nil {
		return "", Flags{}, fmt.Errorf("people: removing a guardian link: %w", err)
	}
	if err := recordLink(ctx, db, now, actor.UserID, studentID, guardianID, linkUnlinked, &before, nil); err != nil {
		return "", Flags{}, err
	}
	// Whoever has another role and no child here any more has no view as a guardian either (UJ-11.S5); an account of a guardian alone
	// keeps its role, so she can still sign in and read that the link is gone.
	if _, err := db.Exec(ctx, `
		UPDATE users SET roles = roles & ~$2::integer, updated_at = $4 WHERE user_id = $1::uuid AND roles & ~$2::integer <> 0
		   AND NOT EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE g.user_id = $1::uuid AND upper(sg.valid_period) IS NULL
		                   OR g.user_id = $1::uuid AND upper(sg.valid_period) > $3::date)`, userID, int32(authz.RoleGuardian), day, now); err != nil {
		return "", Flags{}, fmt.Errorf("people: ending the role of a guardian: %w", err)
	}
	return userID, before, audit.Append(ctx, db, now, audit.Entry{
		ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.GuardianUnlinked, SubjectKind: audit.KindGuardian,
		SubjectID: guardianID, RelatedID: studentID, Field: "flags", Before: strings.Join(before.Names(), ","),
	})
}

// guardianUsers returns the accounts of a student's current guardians.
func guardianUsers(ctx context.Context, db Querier, today time.Time, studentID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading guardians: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading guardians: %w", err)
	}
	return ids, nil
}

// MyChild is a child as its guardian's start page shows it.
type MyChild struct {
	StudentID        string
	FirstName        string
	LastName         string
	ClassName        string
	ClassTeacherName string
	CoachName        string
	InfoOnly         bool
	HasLogin         bool
	// SeesTimetable is authz.GuardianRights.SeesTimetable of the link.
	SeesTimetable bool
	// CoachSince is the day her coach of today became it, within CoachNews; nil when that is longer ago.
	CoachSince *time.Time
	Custody    bool
}

// CoachNews is how many days a new coach is marked as new.
const CoachNews = 30

// MyChildren returns the children the account is a guardian of today, sorted by first name.
func MyChildren(ctx context.Context, db Querier, today time.Time, userID string) ([]MyChild, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name, coalesce(c.name, ''), coalesce(ct.first_name || ' ' || ct.last_name, ''),
		       coalesce(co.first_name || ' ' || co.last_name, ''), sg.info_only, s.user_id IS NOT NULL,
		       sg.custody OR sg.academic_view OR sg.info_only,
		       (SELECT CASE WHEN a.after_value = co.first_name || ' ' || co.last_name THEN (a.at AT TIME ZONE 'Europe/Zurich')::date END FROM admin_audit_log a
		        WHERE a.action = 'COACH_CHANGED' AND a.subject_id = s.student_id AND (a.at AT TIME ZONE 'Europe/Zurich')::date BETWEEN $2::date - $3::integer AND $2::date
		        ORDER BY a.at DESC, a.entry_id DESC LIMIT 1),
		       sg.custody AND NOT sg.info_only
		FROM guardians g
		JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period @> $2::date
		JOIN students s ON s.student_id = sg.student_id
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN users ct ON ct.user_id = c.class_teacher_user_id
		`+coachJoin+`
		WHERE g.user_id = $1::uuid
		ORDER BY s.first_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.student_id`, userID, today.Format(time.DateOnly), CoachNews)
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MyChild])
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	return out, nil
}
