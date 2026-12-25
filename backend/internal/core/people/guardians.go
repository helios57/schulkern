package people

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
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

// Span is the days a change of a link holds: from From on (zero: today), up to Until (exclusive; zero: without an end). Reason is why, for the
// school admin and the audit trail alone.
type Span struct {
	From, Until time.Time
	Reason      string
}

// dateArg is a day for SQL; zero is NULL.
func dateArg(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Format(time.DateOnly)
}

// recordLink appends a row of guardian_link_history; a nil before or after is "no link".
func recordLink(ctx context.Context, db DB, now time.Time, by, studentID, guardianID, change string, before, after *Flags, span Span) error {
	mask := func(f *Flags) any {
		if f == nil {
			return nil
		}
		return f.Mask()
	}
	_, err := db.Exec(ctx, `
		INSERT INTO guardian_link_history (student_id, guardian_id, change, flags_before, flags_after, changed_by, changed_at, valid_from, valid_until, reason)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, NULLIF($6, '')::uuid, $7, $8::date, $9::date, NULLIF($10, ''))`,
		studentID, guardianID, change, mask(before), mask(after), by, now, dateArg(span.From), dateArg(span.Until), span.Reason)
	if err != nil {
		return fmt.Errorf("people: recording a guardian link: %w", err)
	}
	return nil
}

// link is a stretch of a guardian's link to a student: her rights on its days [from, until).
type link struct {
	flags       Flags
	informed    bool
	from, until time.Time // until zero: without an end
	version     int64
}

// heldLink are the stretches of a link that hold today or later, in order, and the guardian's account.
type heldLink struct {
	userID string
	rows   []link
}

// now is the stretch that holds on the day, else the next one.
func (h heldLink) now() link { return h.rows[0] }

// holdLink locks the guardian's link to the student as it holds from today on. ErrNotFound without one. The student's row is taken first,
// so two commands about one link follow each other also when it has several stretches.
func holdLink(ctx context.Context, db TxDB, today time.Time, studentID, guardianID string) (heldLink, error) {
	if !isUUID(studentID) || !isUUID(guardianID) {
		return heldLink{}, ErrNotFound
	}
	if err := LockStudents(ctx, db, []string{studentID}); err != nil {
		return heldLink{}, err
	}
	rows, err := db.Query(ctx, `
		SELECT sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only, sg.informed, lower(sg.valid_period),
		       upper(sg.valid_period), sg.row_version, g.user_id::text
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.guardian_id = $2::uuid AND sg.valid_period && daterange($3::date, NULL)
		ORDER BY sg.valid_period FOR UPDATE OF sg`, studentID, guardianID, today.Format(time.DateOnly))
	if err != nil {
		return heldLink{}, fmt.Errorf("people: reading a guardian link: %w", err)
	}
	var h heldLink
	h.rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (link, error) {
		var l link
		var until *time.Time
		err := r.Scan(&l.flags.Custody, &l.flags.AcademicView, &l.flags.Billing, &l.flags.Pickup, &l.flags.ConsentAuthority, &l.flags.InfoOnly,
			&l.informed, &l.from, &until, &l.version, &h.userID)
		if until != nil {
			l.until = *until
		}
		return l, err
	})
	if err != nil {
		return heldLink{}, fmt.Errorf("people: reading a guardian link: %w", err)
	}
	if len(h.rows) == 0 {
		return heldLink{}, ErrNotFound
	}
	return h, nil
}

// insertLink writes a stretch of a link.
func insertLink(ctx context.Context, db DB, studentID, guardianID string, l link) error {
	f := l.flags
	_, err := db.Exec(ctx, `
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, informed, valid_period, row_version)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, daterange($10::date, $11::date), $12)`,
		studentID, guardianID, f.Custody, f.AcademicView, f.Billing, f.Pickup, f.ConsentAuthority, f.InfoOnly, l.informed, dateArg(l.from), dateArg(l.until), l.version)
	if err != nil {
		return fmt.Errorf("people: writing a guardian link: %w", err)
	}
	return nil
}

// Rights is what a save of the form *Rechte* sets: the six flags, the automatic notices of an information-only guardian, and the days.
type Rights struct {
	Flags    Flags
	Informed bool
	Span     Span
	// Version is the version the form was opened with; 0 stands for the first one.
	Version int64
}

// RightsChange is a change of a guardian's rights that was made.
type RightsChange struct {
	StudentID, GuardianID, UserID string
	// Before are the rights she was told last: those of today, or those planned for a later day that this change cancels.
	Before, After Flags
	// From is the first day of the new rights: today, or a later one.
	From time.Time
	// Until is the first day without them, OldUntil the one she was told before; zero without an end.
	Until, OldUntil time.Time
}

// Told reports whether the change is one of the rights themselves or of their last day: then she is told, and the features and finance follow.
func (c RightsChange) Told() bool { return c.Before != c.After || !c.Until.Equal(c.OldUntil) }

// Since is the first day on which something is different: the first one without the rights when only the last day changed.
func (c RightsChange) Since() time.Time {
	if c.Before == c.After && !c.Until.IsZero() {
		return c.Until
	}
	return c.From
}

// SetRights sets the rights of a guardian for a student from a day on, audited and in the link's history; what was planned for later days
// is replaced. It returns the change; nil when nothing changes. ErrNotFound without a current or coming link, settings.ErrStale when
// somebody else changed it since r.Version, ErrInvalid "period" or "reason".
func SetRights(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, guardianID string, r Rights) (*RightsChange, error) {
	from, err := r.Span.start(today)
	if err != nil {
		return nil, err
	}
	reason, err := cleanReason(r.Span.Reason)
	if err != nil {
		return nil, err
	}
	h, err := holdLink(ctx, db, today, studentID, guardianID)
	if err != nil {
		return nil, err
	}
	// A coming link cannot hold rights before its own first day.
	if h.now().from.After(from) {
		from = h.now().from
		if !r.Span.Until.IsZero() && !r.Span.Until.After(from) {
			return nil, invalid("period")
		}
	}
	informed := r.Informed && r.Flags.InfoOnly
	last := h.rows[len(h.rows)-1]
	at := h.rows[0]
	for _, l := range h.rows {
		if !l.from.After(from) {
			at = l
		}
	}
	// Already as wanted: nothing is written, whatever version the form had.
	if last == at && at.flags == r.Flags && at.informed == informed && at.until.Equal(r.Span.Until) {
		return nil, nil
	}
	if reason == "" {
		return nil, invalid("reason") // nothing is changed without one (UJ-17.S8)
	}
	if max(r.Version, 1) != last.version {
		return nil, settings.ErrStale
	}
	day := from.Format(time.DateOnly)
	if _, err := db.Exec(ctx, `
		DELETE FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND lower(valid_period) > $3::date`, studentID, guardianID, day); err != nil {
		return nil, fmt.Errorf("people: replacing planned rights: %w", err)
	}
	next := link{flags: r.Flags, informed: informed, from: from, until: r.Span.Until, version: last.version + 1}
	if from.Equal(today) || !at.from.Before(from) {
		f := r.Flags
		_, err = db.Exec(ctx, `
			UPDATE student_guardians SET custody = $4, academic_view = $5, billing = $6, pickup = $7, consent_authority = $8, info_only = $9, informed = $10,
			       valid_period = daterange(lower(valid_period), $11::date), row_version = $12
			WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`,
			studentID, guardianID, day, f.Custody, f.AcademicView, f.Billing, f.Pickup, f.ConsentAuthority, f.InfoOnly, informed, dateArg(r.Span.Until), next.version)
	} else {
		_, err = db.Exec(ctx, `
			UPDATE student_guardians SET valid_period = daterange(lower(valid_period), $3::date), row_version = $4
			WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`, studentID, guardianID, day, next.version)
		if err == nil {
			err = insertLink(ctx, db, studentID, guardianID, next)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("people: changing a guardian's rights: %w", err)
	}
	if err := recordLink(ctx, db, now, actor.UserID, studentID, guardianID, linkFlags, &at.flags, &r.Flags, Span{From: from, Until: r.Span.Until, Reason: reason}); err != nil {
		return nil, err
	}
	// Somebody whose rights change holds no unused ticket any more (UJ-10.E3); her open streams follow with AuthzFactsChanged.
	if err := auth.DropTickets(ctx, db, h.userID); err != nil {
		return nil, err
	}
	was := at
	if last != at {
		if at.flags == r.Flags {
			was = last // back to the rights of today: what she was told is what was planned
		}
		was.until = last.until
		at.until = time.Time{} // the day before the rights that were planned: this change replaces them
	}
	if err := audit.Append(ctx, db, now, audit.Entry{
		ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.GuardianFlagsChanged, SubjectKind: audit.KindGuardian,
		SubjectID: guardianID, RelatedID: studentID, Field: "flags", Reason: reason,
		Before: rightsText(at, today), After: rightsText(next, today),
	}); err != nil {
		return nil, err
	}
	return &RightsChange{StudentID: studentID, GuardianID: guardianID, UserID: h.userID, Before: was.flags, After: r.Flags, From: from, Until: r.Span.Until, OldUntil: was.until}, nil
}

// rightsText is a stretch of a link for the audit trail: the names of the flags, then "informed", "from=2027-03-01" and "until=2027-07-31"
// (the last day) where they apply.
func rightsText(l link, today time.Time) string {
	out := l.flags.Names()
	if l.informed {
		out = append(out, "informed")
	}
	if l.from.After(today) {
		out = append(out, "from="+l.from.Format(time.DateOnly))
	}
	if !l.until.IsZero() {
		out = append(out, "until="+l.until.AddDate(0, 0, -1).Format(time.DateOnly))
	}
	return strings.Join(out, ",")
}

// start is the first day of the span; ErrInvalid "period" for a day in the past or an end that is not after it.
func (s Span) start(today time.Time) (time.Time, error) {
	from := s.From
	if from.IsZero() {
		from = today
	}
	if from.Before(today) || !s.Until.IsZero() && !s.Until.After(from) {
		return from, invalid("period")
	}
	return from, nil
}

// maxReason is how long the reason of a change may be.
const maxReason = 300

func cleanReason(text string) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxReason {
		return "", invalid("reason")
	}
	return text, nil
}

// Unlink ends a guardian's link to a student from today on: a link that began before today keeps
// its row, closed; one made today goes (its history row remains), and so does what was planned. It returns the guardian's
// account. ErrNotFound without a current or coming link.
func Unlink(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, guardianID string) (string, error) {
	userID, _, err := unlink(ctx, db, now, today, actor, studentID, guardianID)
	return userID, err
}

// unlink is Unlink that also returns the rights the link had.
func unlink(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, guardianID string) (string, Flags, error) {
	h, err := holdLink(ctx, db, today, studentID, guardianID)
	if err != nil {
		return "", Flags{}, err
	}
	before, userID := h.now().flags, h.userID
	day := today.Format(time.DateOnly)
	if _, err = db.Exec(ctx, `
		DELETE FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND lower(valid_period) >= $3::date`,
		studentID, guardianID, day); err == nil {
		_, err = db.Exec(ctx, `
			UPDATE student_guardians SET valid_period = daterange(lower(valid_period), $3::date), row_version = row_version + 1
			WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date`, studentID, guardianID, day)
	}
	if err != nil {
		return "", Flags{}, fmt.Errorf("people: removing a guardian link: %w", err)
	}
	if err := recordLink(ctx, db, now, actor.UserID, studentID, guardianID, linkUnlinked, &before, nil, Span{From: today}); err != nil {
		return "", Flags{}, err
	}
	if err := auth.DropTickets(ctx, db, userID); err != nil {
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
	// DeputyName stands in for the coach until DeputyUntil, when the families were told; "" and nil else.
	DeputyName  string
	DeputyUntil *time.Time
	InfoOnly    bool
	HasLogin    bool
	// SeesTimetable is authz.GuardianRights.SeesTimetable of the link.
	SeesTimetable bool
	// CoachSince is the day her coach of today became it, within CoachNews; nil when that is longer ago.
	CoachSince *time.Time
	// Custody: she keeps the child's health data; not while a pickup restriction names her.
	Custody bool
	// AskSchool: a pickup restriction names the guardian, so the pages show no time and no place of the child and say that the school tells it
	// by phone, never why (REQ-CUST-SAFE-012).
	AskSchool bool
	// Rights are the rights of today; before and since are those before their last change, within RightsNews.
	Rights       Flags
	RightsBefore *int16
	RightsSince  *time.Time
}

// RightsNews is how many days a guardian reads on her start page what changed about her rights.
const RightsNews = 30

// flagsOfMask is the inverse of Flags.Mask.
func flagsOfMask(m int16) Flags {
	on := func(bit int) bool { return m&(1<<bit) != 0 }
	return Flags{Custody: on(0), AcademicView: on(1), Billing: on(2), Pickup: on(3), ConsentAuthority: on(4), InfoOnly: on(5)}
}

// CoachNews is how many days a new coach is marked as new.
const CoachNews = 30

// MyChildren returns the children the account is a guardian of today, sorted by first name.
func MyChildren(ctx context.Context, db Querier, today time.Time, userID string) ([]MyChild, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name, coalesce(c.name, ''), coalesce(ct.first_name || ' ' || ct.last_name, ''),
		       coalesce(co.first_name || ' ' || co.last_name, ''), sg.info_only, s.user_id IS NOT NULL,
		       (sg.custody OR sg.academic_view OR sg.info_only) AND NOT held.restricted,
		       (SELECT CASE WHEN a.after_value = co.first_name || ' ' || co.last_name THEN (a.at AT TIME ZONE 'Europe/Zurich')::date END FROM admin_audit_log a
		        WHERE a.action = 'COACH_CHANGED' AND a.subject_id = s.student_id AND (a.at AT TIME ZONE 'Europe/Zurich')::date BETWEEN $2::date - $3::integer AND $2::date
		        ORDER BY a.at DESC, a.entry_id DESC LIMIT 1),
		       sg.custody AND NOT sg.info_only AND NOT held.restricted,
		       held.restricted, sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only, news.flags_before, news.since,
		       coalesce(dep.name, ''), dep.until
		FROM guardians g
		JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period @> $2::date
		CROSS JOIN LATERAL (SELECT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)) AS restricted) held
		LEFT JOIN LATERAL (SELECT x.flags_before, x.since FROM (
			SELECT h.change, h.flags_before, h.flags_after, coalesce(h.valid_from, (h.changed_at AT TIME ZONE 'Europe/Zurich')::date) AS since, h.changed_at, h.history_id
			FROM guardian_link_history h WHERE h.student_id = sg.student_id AND h.guardian_id = sg.guardian_id) x
			-- Only what holds: a change planned for a later day and replaced before it came is no news.
			WHERE x.change = 'FLAGS' AND x.flags_before <> x.flags_after AND x.since <= $2::date
			  AND x.flags_after = sg.custody::integer + 2 * sg.academic_view::integer + 4 * sg.billing::integer + 8 * sg.pickup::integer
			                      + 16 * sg.consent_authority::integer + 32 * sg.info_only::integer
			ORDER BY x.changed_at DESC, x.history_id DESC LIMIT 1) news ON news.since >= $2::date - $4::integer
		JOIN students s ON s.student_id = sg.student_id
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN users ct ON ct.user_id = c.class_teacher_user_id
		`+coachJoin+`
		LEFT JOIN LATERAL (SELECT u.first_name || ' ' || u.last_name AS name, upper(d.period) - 1 AS until
			FROM coach_deputies d JOIN users u ON u.user_id = d.deputy_user_id
			WHERE d.coach_user_id = co.user_id AND d.period @> $2::date AND d.tell_families
			  AND d.deputy_user_id = coach_deputy_for(co.user_id, s.student_id, $2::date)) dep ON true
		WHERE g.user_id = $1::uuid
		ORDER BY s.first_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.student_id`, userID, today.Format(time.DateOnly), CoachNews, RightsNews)
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c MyChild, err error) {
		f := &c.Rights
		err = r.Scan(&c.StudentID, &c.FirstName, &c.LastName, &c.ClassName, &c.ClassTeacherName, &c.CoachName, &c.InfoOnly, &c.HasLogin, &c.SeesTimetable,
			&c.CoachSince, &c.Custody, &c.AskSchool, &f.Custody, &f.AcademicView, &f.Billing, &f.Pickup, &f.ConsentAuthority, &f.InfoOnly, &c.RightsBefore, &c.RightsSince, &c.DeputyName, &c.DeputyUntil)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	return out, nil
}
