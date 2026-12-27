// Package people is the core's people of the school (REQ-CUST-GOV-025, DATA-MODEL §2): students with
// their enrolment (grade, class, coach), guardians with their rights per child, and staff, who are
// users with roles. The office lists, searches and opens them and adds people by hand
// (MasterDataService, service.go); the roster import (slice 1A.4) and the seed write through the
// same functions. Every change the office makes is audited (internal/core/audit) and announced live
// to the office's pages in the same transaction.
package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// LoginGrade is the default HarmoS grade from which students have their own login: OS 7 (grade 9).
// The school's setting (school_settings.login_grade, slice 1B.1, UJ-17.S22) wins in every read.
const LoginGrade = 9

// The grades a student may have (owner, 2026-12-08): 0 the playgroup year, 1–11 HarmoS, 12 a
// voluntary 10th school year. NoGrade is what a read shows for a student without a current enrolment.
const (
	MinGrade = 0
	MaxGrade = 12
	NoGrade  = -1
)

// SourceRoster is the external source of records from the roster files (DATA-MODEL §1.9).
const SourceRoster = "roster"

// Status is the state of a person's account as the office reads it.
type Status string

// The states of the people list (UJ-17.S2). StatusUndeliverable (*E-Mail unzustellbar*) is an
// invited account whose address the mail server refused (slice 1A.7, UJ-17.S16).
const (
	StatusActive        Status = "ACTIVE"
	StatusInvited       Status = "INVITED"
	StatusNotInvited    Status = "NOT_INVITED"
	StatusNoLogin       Status = "NO_LOGIN"
	StatusLocked        Status = "LOCKED"
	StatusUndeliverable Status = "UNDELIVERABLE"
)

// Kind is one of the three groups of the people list.
type Kind string

// The groups.
const (
	KindStudent  Kind = "STUDENT"
	KindGuardian Kind = "GUARDIAN"
	KindStaff    Kind = "STAFF"
)

// External marks a record that comes from an outside source: the roster's ID and when the source
// last confirmed it.
type External struct {
	Source   string
	ID       string
	SyncedAt time.Time
}

// Flags are a guardian's rights for one child (AGENTS.md §5).
type Flags struct {
	Custody          bool
	AcademicView     bool
	Billing          bool
	Pickup           bool
	ConsentAuthority bool
	InfoOnly         bool
}

// DefaultFlags are the rights of a guardian added by the roster or by hand (DATA-MODEL §2).
var DefaultFlags = Flags{Custody: true, AcademicView: true}

// Names returns the names of the granted flags in the fixed order of the rights.
func (f Flags) Names() []string {
	var out []string
	for _, flag := range []struct {
		on   bool
		name string
	}{
		{f.Custody, "custody"}, {f.AcademicView, "academic_view"}, {f.Billing, "billing"},
		{f.Pickup, "pickup"}, {f.ConsentAuthority, "consent_authority"}, {f.InfoOnly, "info_only"},
	} {
		if flag.on {
			out = append(out, flag.name)
		}
	}
	return out
}

// Errors of the commands; the service maps them to status codes.
var (
	// ErrInvalid: a field is missing or not acceptable; the message names it.
	ErrInvalid = errors.New("people: invalid")
	// ErrEmailTaken: the email belongs to someone the command may not take over.
	ErrEmailTaken = errors.New("people: the email address belongs to someone else")
	// ErrNotFound: no person with that ID.
	ErrNotFound = errors.New("people: not found")
	// ErrWaits: the child waits for her enrolment, and nobody is her guardian before.
	ErrWaits = errors.New("people: the student waits for her enrolment")
	// ErrConflict: a concurrent command changed the same people; sending the command again succeeds.
	ErrConflict = errors.New("people: a concurrent change; try again")
)

func invalid(what string) error { return fmt.Errorf("%w: %s", ErrInvalid, what) }

// DB is what the commands need: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Enrolment is where a student is this school year.
type Enrolment struct {
	// Period is the school year, [From, To).
	From, To time.Time
	Grade    int
	ClassID  string
	// CoachUserID is the student's own coach; "" means the class teacher.
	CoachUserID string
}

// NewStudent is a student to add.
type NewStudent struct {
	FirstName string
	LastName  string
	BirthDate *time.Time // nil when unknown
	Email     string     // "" for none
	Locale    i18n.Locale
	// UserID links an existing account (the seed's personas); "" for none.
	UserID    string
	Enrolment Enrolment
	// Waits: she enters later, so nothing is enrolled here; schoolyear.Enter follows in the same transaction (slice 11A.2b).
	Waits    bool
	External *External // nil for a record added by hand
	// CreatedBy is who added the record by hand ("" for an import and the seed).
	CreatedBy string
}

// NewGuardian is a guardian to link to a student: an existing account (UserID, the seed's
// personas), else the account with Email, else a new account.
type NewGuardian struct {
	UserID    string
	FirstName string
	LastName  string
	Email     string
	Locale    i18n.Locale
	// Status of a new account; NOT_INVITED by default.
	Status   auth.Status
	Flags    Flags
	External *External
	// Span are the days of the link; without one it holds from today on.
	Span Span
	// CreatedBy is who added the guardian by hand ("" for an import and the seed).
	CreatedBy string
	// TrialAddress: the office said that the address of the child's trial is this guardian's. Without that word she gets none, and the address stays with the trial.
	TrialAddress bool
}

// NewStaff is a staff member to add.
type NewStaff struct {
	FirstName string
	LastName  string
	Email     string
	Locale    i18n.Locale
	Roles     authz.Role
	// Status of the new account; NOT_INVITED by default.
	Status    auth.Status
	External  *External
	CreatedBy string
}

// externalArgs returns the three external columns of a record (NULL for a manual one).
func externalArgs(e *External) (source, id, synced any) {
	if e == nil {
		return nil, nil, nil
	}
	return e.Source, e.ID, e.SyncedAt
}

func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AddStudent stores a student with her enrolment and returns the student's ID. now is the instant
// of the injected clock.
func AddStudent(ctx context.Context, db DB, now time.Time, s NewStudent) (string, error) {
	s.FirstName, s.LastName = strings.TrimSpace(s.FirstName), strings.TrimSpace(s.LastName)
	switch {
	case s.FirstName == "":
		return "", invalid("first_name")
	case s.LastName == "":
		return "", invalid("last_name")
	case !s.Waits && (s.Enrolment.Grade < MinGrade || s.Enrolment.Grade > MaxGrade):
		return "", invalid("grade")
	case !s.Waits && s.Enrolment.ClassID == "":
		return "", invalid("class_id")
	case s.Locale != "" && i18n.Parse(string(s.Locale)) != s.Locale:
		return "", invalid("locale")
	}
	// A language the school does not offer, or none, is its default language (slice 5A.3).
	languages, err := settings.ReadLanguages(ctx, db)
	if err != nil {
		return "", err
	}
	s.Locale = languages.Or(s.Locale)
	email := ""
	if strings.TrimSpace(s.Email) != "" {
		normal, err := auth.NormalizeEmail(s.Email)
		if err != nil {
			return "", invalid("email")
		}
		// A contact address: families share addresses, so it may be a guardian's, a staff member's or
		// another student's (owner, 2026-12-08). Only a sign-in account needs an address of its own,
		// which the invitation wave checks (UJ-17.S14).
		email = normal
	}
	var birth any
	if s.BirthDate != nil {
		birth = s.BirthDate.Format(time.DateOnly)
	}
	source, extID, synced := externalArgs(s.External)
	var id string
	err = db.QueryRow(ctx, `
		INSERT INTO students (first_name, last_name, birth_date, email, user_id, preferred_locale,
		                      external_source, external_id, external_synced_at, created_by, created_at, updated_at)
		VALUES ($1, $2, $3::date, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, NULLIF($10, '')::uuid, $11, $11)
		RETURNING student_id::text`,
		s.FirstName, s.LastName, birth, optional(email), s.UserID, string(s.Locale), source, extID, synced, s.CreatedBy, now).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("people: adding a student: %w", err)
	}
	if s.Waits {
		return id, nil
	}
	e := s.Enrolment
	_, err = db.Exec(ctx, `
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		VALUES ($1::uuid, daterange($2::date, $3::date), $4, $5::uuid, NULLIF($6, '')::uuid)`,
		id, e.From.Format(time.DateOnly), e.To.Format(time.DateOnly), e.Grade, e.ClassID, e.CoachUserID)
	if err != nil {
		return "", fmt.Errorf("people: enrolling a student: %w", err)
	}
	return id, nil
}

// GuardianToBe checks who will be linked as a guardian later and returns the normalized address; it changes nothing. ErrInvalid "guardian_name" or
// "guardian_email", ErrEmailTaken for the account of a student.
func GuardianToBe(ctx context.Context, db Querier, first, last, address string) (string, error) {
	email, err := auth.NormalizeEmail(address)
	if err != nil {
		return "", invalid("guardian_email")
	}
	if strings.TrimSpace(first) == "" || strings.TrimSpace(last) == "" {
		return "", invalid("guardian_name")
	}
	var student bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1::citext AND roles & $2 <> 0)`, email, int32(authz.RoleStudentOS)).Scan(&student); err != nil {
		return "", fmt.Errorf("people: %w", err)
	}
	if student {
		return "", ErrEmailTaken
	}
	return email, nil
}

// LinkGuardian links a guardian to a student for the days of g.Span (from today on without one) and returns the guardian's ID and
// whether the guardian was created. A known account (by UserID or email) is linked, never
// duplicated: it gains the guardian role if it lacks it. A link that exists already keeps its
// rights and creates no second one (linked is false then). A new link is a row of the link's
// history, by g.CreatedBy. A child of the office who waits for her enrolment has no guardian yet (ErrWaits; schoolyear.Entry.Guardian).
func LinkGuardian(ctx context.Context, db DB, now time.Time, today time.Time, studentID string, g NewGuardian) (guardianID string, created, linked bool, err error) {
	// The student's row before any account's (the lock order, auth.lockAccount): the link below takes it
	// through a foreign key anyway, and the roster commit and the invitation wave take students first.
	var waits bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_entries n WHERE n.student_id = s.student_id AND n.source = 'OFFICE')
		FROM students s WHERE s.student_id = $1::uuid FOR NO KEY UPDATE`, studentID).Scan(&waits); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", false, false, fmt.Errorf("people: locking a student: %w", err)
	}
	if waits {
		return "", false, false, ErrWaits
	}
	userID := g.UserID
	if userID == "" {
		email, err := auth.NormalizeEmail(g.Email)
		if err != nil {
			return "", false, false, invalid("guardian_email")
		}
		var roles int32
		err = db.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE email = $1`, email).Scan(&userID, &roles)
		switch {
		case err == nil && authz.Role(roles).Has(authz.RoleStudentOS):
			// The address of a student's own sign-in account: a guardian is someone else, and one
			// account cannot be both. A student's contact address without an account is no hindrance.
			return "", false, false, ErrEmailTaken
		case errors.Is(err, pgx.ErrNoRows):
			if strings.TrimSpace(g.FirstName) == "" || strings.TrimSpace(g.LastName) == "" {
				return "", false, false, invalid("guardian_name")
			}
			status := g.Status
			if status == "" {
				status = auth.StatusNotInvited
			}
			userID, err = auth.AddUser(ctx, db, now, auth.NewUser{
				Email: email, FirstName: g.FirstName, LastName: g.LastName, Roles: authz.RoleGuardian, Status: status, Locale: g.Locale,
			})
			if errors.Is(err, auth.ErrEmailTaken) {
				// Another command created the account for this address a moment ago; the failed insert
				// has aborted this transaction, so the client sends the command again and links it.
				return "", false, false, ErrConflict
			}
			if err != nil {
				return "", false, false, fmt.Errorf("people: adding a guardian's account: %w", err)
			}
			if g.CreatedBy != "" {
				if _, err := db.Exec(ctx, `UPDATE users SET created_by = $2::uuid WHERE user_id = $1::uuid`, userID, g.CreatedBy); err != nil {
					return "", false, false, fmt.Errorf("people: %w", err)
				}
			}
		case err != nil:
			return "", false, false, fmt.Errorf("people: %w", err)
		}
	}
	// Somebody who left the school's staff and becomes a guardian: the account opens again as it was.
	if _, err := db.Exec(ctx, `
		UPDATE users SET roles = roles | $2, status = CASE WHEN roles = 0 THEN coalesce(status_before_lock, 'ACTIVE') ELSE status END,
		       status_before_lock = CASE WHEN roles = 0 THEN NULL ELSE status_before_lock END
		WHERE user_id = $1::uuid`, userID, int32(authz.RoleGuardian)); err != nil {
		return "", false, false, fmt.Errorf("people: %w", err)
	}
	err = db.QueryRow(ctx, `SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, userID).Scan(&guardianID)
	if errors.Is(err, pgx.ErrNoRows) {
		source, extID, synced := externalArgs(g.External)
		err = db.QueryRow(ctx, `
			INSERT INTO guardians (user_id, external_source, external_id, external_synced_at, created_by, created_at, updated_at)
			VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6, $6)
			RETURNING guardian_id::text`, userID, source, extID, synced, g.CreatedBy, now).Scan(&guardianID)
		created = true
		if isUnique(err) {
			// A concurrent command made the same account a guardian a moment ago.
			return "", false, false, ErrConflict
		}
	}
	if err != nil {
		return "", false, false, fmt.Errorf("people: adding a guardian: %w", err)
	}
	f := g.Flags
	from, err := g.Span.start(today)
	if err != nil {
		return "", false, false, err
	}
	tag, err := db.Exec(ctx, `
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, daterange($10::date, $11::date)
		WHERE NOT EXISTS (SELECT 1 FROM student_guardians
		                  WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period && daterange($9::date, NULL))`,
		studentID, guardianID, f.Custody, f.AcademicView, f.Billing, f.Pickup, f.ConsentAuthority, f.InfoOnly, today.Format(time.DateOnly),
		dateArg(from), dateArg(g.Span.Until))
	if err != nil {
		return "", false, false, fmt.Errorf("people: linking a guardian: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return guardianID, created, false, nil
	}
	if err := recordLink(ctx, db, now, g.CreatedBy, studentID, guardianID, linkLinked, nil, &f, Span{From: from, Until: g.Span.Until}); err != nil {
		return "", false, false, err
	}
	if g.TrialAddress {
		if err := takeTrialAddress(ctx, db, studentID, guardianID); err != nil {
			return "", false, false, err
		}
	}
	return guardianID, created, true, nil
}

// LeftError: the address belongs to somebody who was of the staff and left; she is hired again on her page (SetRoles).
type LeftError struct{ UserID string }

func (e *LeftError) Error() string { return "people: the person was of the staff and left" }

// AddStaff stores a staff member's account and returns the user ID; *LeftError for somebody who was of the staff before.
func AddStaff(ctx context.Context, db DB, now time.Time, s NewStaff) (string, error) {
	if !s.Roles.Valid() || !s.Roles.Staff() || s.Roles.Has(authz.RoleGuardian) || s.Roles.Has(authz.RoleStudentOS) {
		return "", invalid("roles")
	}
	if strings.TrimSpace(s.FirstName) == "" {
		return "", invalid("first_name")
	}
	if strings.TrimSpace(s.LastName) == "" {
		return "", invalid("last_name")
	}
	if _, err := auth.NormalizeEmail(s.Email); err != nil {
		return "", invalid("email")
	}
	if s.Locale != "" && i18n.Parse(string(s.Locale)) != s.Locale {
		return "", invalid("locale")
	}
	var former string
	switch err := db.QueryRow(ctx, `SELECT u.user_id::text FROM users u WHERE u.email = $1::citext AND `+LeftSQL, strings.TrimSpace(s.Email)).Scan(&former); {
	case err == nil:
		return "", &LeftError{UserID: former}
	case !errors.Is(err, pgx.ErrNoRows):
		return "", fmt.Errorf("people: reading an account: %w", err)
	}
	status := s.Status
	if status == "" {
		status = auth.StatusNotInvited
	}
	id, err := auth.AddUser(ctx, db, now, auth.NewUser{
		Email: s.Email, FirstName: s.FirstName, LastName: s.LastName, Roles: s.Roles, Status: status, Locale: s.Locale,
	})
	if errors.Is(err, auth.ErrEmailTaken) {
		return "", ErrEmailTaken
	}
	if err != nil {
		return "", fmt.Errorf("people: adding a staff member: %w", err)
	}
	source, extID, synced := externalArgs(s.External)
	if _, err := db.Exec(ctx, `
		UPDATE users SET external_source = $2, external_id = $3, external_synced_at = $4, created_by = NULLIF($5, '')::uuid
		WHERE user_id = $1::uuid`, id, source, extID, synced, s.CreatedBy); err != nil {
		return "", fmt.Errorf("people: adding a staff member: %w", err)
	}
	return id, nil
}

// MarkImported records that an existing account (a persona of the seed) comes from the roster.
func MarkImported(ctx context.Context, db DB, userID string, e External) error {
	_, err := db.Exec(ctx, `UPDATE users SET external_source = $2, external_id = $3, external_synced_at = $4 WHERE user_id = $1::uuid`,
		userID, e.Source, e.ID, e.SyncedAt)
	if err != nil {
		return fmt.Errorf("people: %w", err)
	}
	return nil
}

// AddYear stores a school year [from, to) and returns its ID. It counts as released since its first day: whoever writes a year this way writes
// its enrolments as facts (a next year of the settings is in preparation, settings.SaveCalendar).
func AddYear(ctx context.Context, db DB, name string, from, to time.Time) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		INSERT INTO academic_years (name, period, released_at) VALUES ($1, daterange($2::date, $3::date), $2::date::timestamp AT TIME ZONE 'Europe/Zurich')
		RETURNING academic_year_id::text`,
		name, from.Format(time.DateOnly), to.Format(time.DateOnly)).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("people: adding a school year: %w", err)
	}
	return id, nil
}

// AddClass stores a class of a school year with its class teacher ("" for none) and returns its ID. The roster
// sync and the seed that mirrors it create classes this way, so they count as the import's (classes.from_import).
func AddClass(ctx context.Context, db DB, yearID, name, classTeacherUserID string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		INSERT INTO classes (academic_year_id, name, class_teacher_user_id, from_import) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, true)
		RETURNING class_id::text`, yearID, name, classTeacherUserID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("people: adding a class: %w", err)
	}
	return id, nil
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// auditCreated appends the audit rows of a person added by hand.
func auditCreated(ctx context.Context, db audit.DB, now time.Time, actor string, roles authz.Role, kind audit.Kind, id, after string) error {
	return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor, ActorRoles: roles, Action: audit.PersonCreated, SubjectKind: kind, SubjectID: id, After: after})
}
