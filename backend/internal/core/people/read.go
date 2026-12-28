package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Querier is what the reads need: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// staffOrLeft is whether the account of the users row u is a staff member's ($2 is staffMask), or was one until her exit
// was carried out: her page stays, and a role can be given back there.
const staffOrLeft = `(u.roles & $2 <> 0 OR ` + hasLeft + `)`

const hasLeft = `EXISTS (SELECT 1 FROM staff_exits x WHERE x.user_id = u.user_id AND x.state IN ('ENDED', 'DONE'))`

// LeftSQL is whether the account of the users row u was a staff member's and is none now: her exit was carried out.
var LeftSQL = fmt.Sprintf(`(u.roles & %d = 0 AND `+hasLeft+`)`, staffMask)

// StatusLeft in a Filter lists the former staff, and is the status of their rows.
const StatusLeft Status = "LEFT"

// staffMask selects the accounts of the staff list: every staff role (authz).
const staffMask = authz.RoleTeacher | authz.RoleSecretary | authz.RoleKitchenStaff | authz.RoleCareStaff |
	authz.RoleBusDriver | authz.RoleFinanceAdmin | authz.RoleSchoolAdmin | authz.RoleDPOAuditor

// The SQL of the status of an account (users u) and of a student, who has an account only from her
// invitation on: without one she is NOT_INVITED from the login grade on and has no login below it.
// $1 of every query is today, $2 the default login grade; the school's own (school_settings, slice
// 1B.1) wins.
const (
	enrolledToday = `e.student_id = s.student_id AND e.active_period @> $1::date`
	studentStatus = `CASE WHEN u.user_id IS NOT NULL THEN ` + accountStatus + `
		WHEN e.grade >= ` + loginGrade + ` THEN 'NOT_INVITED' ELSE 'NO_LOGIN' END`
	// accountStatus is the status of an account u as the office reads it: an invited account whose
	// address the mail server refused is UNDELIVERABLE (slice 1A.7, UJ-17.S16).
	accountStatus = `CASE WHEN u.status = 'INVITED' AND EXISTS (
		SELECT 1 FROM email_delivery_status d WHERE d.user_id = u.user_id AND d.status = 'REJECTED') THEN 'UNDELIVERABLE' ELSE u.status END`
	loginGrade = `coalesce((SELECT login_grade FROM school_settings), $2)`
	// The coach: the own one, else the class teacher.
	coachJoin = `LEFT JOIN users co ON co.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)`
	// Sorted as people read names: by last name, then first name, accents ignored (ICU root).
	byName = `last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", id`
)

// Counts is the size of each group.
type Counts struct{ Students, Guardians, Staff int }

// CountAll returns the size of each group: students enrolled today, guardians with a current link,
// and staff accounts.
func CountAll(ctx context.Context, db Querier, today time.Time) (Counts, error) {
	var c Counts
	err := db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM students s JOIN student_enrollments e ON `+enrolledToday+`),
		       (SELECT count(*) FROM guardians g WHERE EXISTS (
		            SELECT 1 FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date)),
		       (SELECT count(*) FROM users WHERE roles & $2 <> 0)`,
		today.Format(time.DateOnly), int32(staffMask)).Scan(&c.Students, &c.Guardians, &c.Staff)
	if err != nil {
		return Counts{}, fmt.Errorf("people: counting: %w", err)
	}
	return c, nil
}

// Filter selects rows of one group.
type Filter struct {
	Kind Kind
	// Query is what somebody typed: each word is part of the name, of the class of a student or of a role of the staff.
	Query string
	// RoleNames are the names of the roles as the reader sees them, by role; for the staff.
	RoleNames map[authz.Role]string
	ClassID   string // students only
	SiteID    string // students only: the site of their class (slice 1B.2)
	Status    Status // "" for all
	Limit     int
}

// Row is one row of the people list.
type Row struct {
	ID        string
	Kind      Kind
	FirstName string
	LastName  string
	Status    Status
	Imported  bool
	// Students.
	Grade     int
	ClassName string
	CoachName string
	// Guardians and staff.
	Email    string
	Children []Child
	// Staff.
	Roles          authz.Role
	Coachees       int
	ClassTeacherOf []string
	SecondFactor   bool
}

// Child is a guardian's link to a student.
type Child struct {
	StudentID string
	Name      string
	Grade     int
	Flags     Flags
}

// patterns are the LIKE patterns of a search, one per word: a row is found when each word stands somewhere in its texts (foundSQL). None finds everybody.
func patterns(query string) []string {
	out := []string{}
	for _, w := range strings.Fields(query) {
		out = append(out, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(w)+"%")
	}
	return out
}

// plainSQL is a text without capital letters and accents: "Zürich" is found with "zurich", as on every list (REQ-CUST-GOV-078).
func plainSQL(text string) string {
	return `translate(lower(regexp_replace(normalize(` + text + `, NFD), '[\u0300-\u036f]', '', 'g')), 'đłıø', 'dlio')`
}

// foundSQL is the condition of a search: words is the parameter with the patterns, text what a row is found by.
func foundSQL(words, text string) string {
	return `NOT EXISTS (SELECT 1 FROM unnest(` + words + `::text[]) w WHERE ` + plainSQL(text) + ` NOT LIKE ` + plainSQL("w") + `)`
}

// List returns the rows of one group that match the filter, sorted by last name, at most
// f.Limit, and how many match in all.
func List(ctx context.Context, db Querier, today time.Time, f Filter) ([]Row, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 500
	}
	switch f.Kind {
	case KindStudent:
		return listStudents(ctx, db, today, f)
	case KindGuardian:
		return listGuardians(ctx, db, today, f)
	case KindStaff:
		return listStaff(ctx, db, today, f)
	}
	return nil, 0, invalid("kind")
}

func listStudents(ctx context.Context, db Querier, today time.Time, f Filter) ([]Row, int, error) {
	rows, err := db.Query(ctx, `
		WITH r AS (
			SELECT s.student_id::text AS id, s.first_name, s.last_name, `+studentStatus+` AS status,
			       s.external_id IS NOT NULL AS imported, e.grade, c.class_id::text AS class_id, c.name AS class_name,
			       coalesce(c.site_id, `+firstSite+`)::text AS site_id,
			       coalesce(co.first_name || ' ' || co.last_name, '') AS coach_name
			FROM students s
			JOIN student_enrollments e ON `+enrolledToday+`
			JOIN classes c ON c.class_id = e.class_id
			LEFT JOIN users u ON u.user_id = s.user_id
			`+coachJoin+`
		)
		SELECT id, first_name, last_name, status, imported, grade, class_name, coach_name, count(*) OVER ()
		FROM r
		WHERE `+foundSQL("$3", `first_name || ' ' || last_name || ' ' || class_name`)+`
		  AND ($4 = '' OR class_id = $4)
		  AND ($5 = '' OR status = $5)
		  AND ($7 = '' OR site_id = $7)
		ORDER BY `+byName+`
		LIMIT $6`,
		today.Format(time.DateOnly), LoginGrade, patterns(f.Query), f.ClassID, string(f.Status), f.Limit, f.SiteID)
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing students: %w", err)
	}
	matched := 0
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		r := Row{Kind: KindStudent}
		var status string
		err := row.Scan(&r.ID, &r.FirstName, &r.LastName, &status, &r.Imported, &r.Grade, &r.ClassName, &r.CoachName, &matched)
		r.Status = Status(status)
		return r, err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing students: %w", err)
	}
	return out, matched, nil
}

func listGuardians(ctx context.Context, db Querier, today time.Time, f Filter) ([]Row, int, error) {
	rows, err := db.Query(ctx, `
		WITH r AS (
			SELECT g.guardian_id::text AS id, u.first_name, u.last_name, `+accountStatus+` AS status, g.external_id IS NOT NULL AS imported,
			       u.email::text AS email
			FROM guardians g JOIN users u USING (user_id)
			WHERE EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date)
		)
		SELECT id, first_name, last_name, status, imported, email, count(*) OVER ()
		FROM r
		WHERE `+foundSQL("$2", `first_name || ' ' || last_name`)+`
		  AND ($3 = '' OR status = $3)
		ORDER BY `+byName+`
		LIMIT $4`,
		today.Format(time.DateOnly), patterns(f.Query), string(f.Status), f.Limit)
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing guardians: %w", err)
	}
	matched := 0
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		r := Row{Kind: KindGuardian}
		var status string
		err := row.Scan(&r.ID, &r.FirstName, &r.LastName, &status, &r.Imported, &r.Email, &matched)
		r.Status = Status(status)
		return r, err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing guardians: %w", err)
	}
	if len(out) == 0 {
		return out, matched, nil
	}
	ids := make([]string, len(out))
	for i, r := range out {
		ids[i] = r.ID
	}
	children, err := childrenOf(ctx, db, today, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Children = children[out[i].ID]
	}
	return out, matched, nil
}

// childrenOf returns the current links of the guardians, by guardian ID, the children sorted by name.
func childrenOf(ctx context.Context, db Querier, today time.Time, guardianIDs []string) (map[string][]Child, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.guardian_id::text, s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(e.grade, -1),
		       sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only
		FROM student_guardians sg
		JOIN students s USING (student_id)
		LEFT JOIN student_enrollments e ON `+enrolledToday+`
		WHERE sg.guardian_id = ANY($2::uuid[]) AND sg.valid_period @> $1::date
		ORDER BY s.first_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.student_id`,
		today.Format(time.DateOnly), guardianIDs)
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	out := map[string][]Child{}
	var guardian string
	var c Child
	_, err = pgx.ForEachRow(rows, []any{&guardian, &c.StudentID, &c.Name, &c.Grade, &c.Flags.Custody, &c.Flags.AcademicView,
		&c.Flags.Billing, &c.Flags.Pickup, &c.Flags.ConsentAuthority, &c.Flags.InfoOnly}, func() error {
		out[guardian] = append(out[guardian], c)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading children: %w", err)
	}
	return out, nil
}

// staffColumns are the staff fields of a users row u: roles, coachees today, the classes of the
// current year it teaches, the second factor. $1 is today.
var staffColumns = `u.roles,
	(SELECT count(*) FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
	 WHERE e.active_period @> $1::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) = u.user_id),
	coalesce((SELECT array_agg(c.name ORDER BY c.name) FROM classes c JOIN released_years y USING (academic_year_id)
	          WHERE c.class_teacher_user_id = u.user_id AND c.archived_at IS NULL AND y.period @> $1::date), '{}'),
	` + auth.HasFactorSQL

// listStaff lists the staff, or with StatusLeft those who left.
func listStaff(ctx context.Context, db Querier, today time.Time, f Filter) ([]Row, int, error) {
	bits, names := []int32{}, []string{}
	for role, name := range f.RoleNames {
		bits, names = append(bits, int32(role)), append(names, name)
	}
	who, state := `u.roles & $2 <> 0`, accountStatus
	if f.Status == StatusLeft {
		who, state = `$2::integer IS NOT NULL AND `+LeftSQL, `'LEFT'`
	}
	rows, err := db.Query(ctx, `
		WITH r AS (
			SELECT u.user_id::text AS id, u.first_name, u.last_name, `+state+` AS status, u.external_id IS NOT NULL AS imported,
			       u.email::text AS email, `+staffColumns+`
			FROM users u
			WHERE `+who+`
		)
		SELECT r.*, count(*) OVER ()
		FROM r
		WHERE `+foundSQL("$3", `first_name || ' ' || last_name || ' ' || coalesce((SELECT string_agg(t.name, ' ') FROM unnest($6::int[], $7::text[]) t (bit, name) WHERE r.roles & t.bit <> 0), '')`)+`
		  AND ($4 = '' OR status = $4)
		ORDER BY `+byName+`
		LIMIT $5`,
		today.Format(time.DateOnly), int32(staffMask), patterns(f.Query), string(f.Status), f.Limit, bits, names)
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing staff: %w", err)
	}
	matched := 0
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		r := Row{Kind: KindStaff}
		var status string
		var roles int32
		err := row.Scan(&r.ID, &r.FirstName, &r.LastName, &status, &r.Imported, &r.Email, &roles, &r.Coachees,
			&r.ClassTeacherOf, &r.SecondFactor, &matched)
		r.Status, r.Roles = Status(status), authz.Role(roles)
		return r, err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("people: listing staff: %w", err)
	}
	return out, matched, nil
}

// Person is a person's page.
type Person struct {
	Row
	BirthDate           *time.Time
	ClassTeacherName    string
	CoachIsClassTeacher bool
	// CoachUserID is the coach's account (students).
	CoachUserID  string
	Locale       string
	ExternalID   string
	LastSyncedAt *time.Time
	// MissingSince is set while the committed roster syncs do not find the record (slice 1A.4).
	MissingSince  *time.Time
	CreatedByName string
	CreatedAt     time.Time
	HasAccount    bool
	SecondFactor  bool
	Passkey       bool
	// Recovering: only the recovery link opens the account (auth.RecoveringSQL).
	Recovering   bool
	LastSignInAt *time.Time
	Guardians    []Guardian
	// SignInEmail is a student's account address ("" without an account); Email is her contact
	// address (DATA-MODEL §1.9), which a correction changes and the account's never.
	SignInEmail string
	// Statistics are a student's data for the official statistics (slice 1A.10); the AHV number is
	// in AHVSealed until the service opens it.
	Statistics Statistics
	AHVSealed  []byte
	// ReportFacts are what the texts about a student need (slice 6B.2); only the office and her coach may read the tick.
	ReportFacts ReportFacts
	// Contact is a guardian's household address and phone numbers (slice 1A.10).
	Contact Contact
	// Mobile is a student's own mobile number in E.164 (REQ-CUST-GOV-049).
	Mobile string
}

// Guardian is a student's guardian with the rights granted for her.
type Guardian struct {
	GuardianID string
	Name       string
	Email      string
	Status     Status
	Flags      Flags
	Contact    Contact
	// Informed, From, Until and Version are of the link: the automatic notices of an information-only guardian, the first day of a coming
	// link (nil once it began), the day after its last one (nil without an end) and the version for the next change.
	Informed    bool
	From, Until *time.Time
	Version     int64
	// Planned are the rights from PlannedFrom on; nil without a planned change.
	Planned     *Flags
	PlannedFrom *time.Time
	// PlannedInformed is Informed from PlannedFrom on.
	PlannedInformed bool
	// ChangedBy, ChangedAt and Reason are of the last change of the rights; nil and "" when nobody changed them.
	ChangedBy, Reason string
	ChangedAt         *time.Time
}

// Get returns the person with the ID: a student, a guardian or a staff member. ErrNotFound when
// there is none.
func Get(ctx context.Context, db Querier, today time.Time, id string) (Person, error) {
	if !isUUID(id) {
		return Person{}, ErrNotFound
	}
	var kind string
	err := db.QueryRow(ctx, `
		SELECT CASE
			WHEN EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid) THEN 'STUDENT'
			WHEN EXISTS (SELECT 1 FROM guardians WHERE guardian_id = $1::uuid) THEN 'GUARDIAN'
			WHEN EXISTS (SELECT 1 FROM users u WHERE u.user_id = $1::uuid AND `+staffOrLeft+`) THEN 'STAFF'
			ELSE '' END`, id, int32(staffMask)).Scan(&kind)
	if err != nil {
		return Person{}, fmt.Errorf("people: reading a person: %w", err)
	}
	if kind == "" {
		return Person{}, ErrNotFound
	}
	switch Kind(kind) {
	case KindStudent:
		return getStudent(ctx, db, today, id)
	case KindGuardian:
		return getGuardian(ctx, db, today, id)
	default:
		return getStaff(ctx, db, today, id)
	}
}

func getStudent(ctx context.Context, db Querier, today time.Time, id string) (Person, error) {
	p := Person{Row: Row{ID: id, Kind: KindStudent}}
	var status string
	var email *string
	var lastSignIn *time.Time
	err := db.QueryRow(ctx, `
		SELECT s.first_name, s.last_name, s.birth_date, s.email::text, coalesce(u.email::text, ''), s.preferred_locale,
		       coalesce(s.external_id, ''), s.external_synced_at, s.missing_since, coalesce(cb.first_name || ' ' || cb.last_name, ''), s.created_at,
		       coalesce(e.grade, -1), coalesce(c.name, ''), coalesce(ct.first_name || ' ' || ct.last_name, ''),
		       coalesce(co.first_name || ' ' || co.last_name, ''), e.coach_user_id IS NULL, coalesce(co.user_id::text, ''),
		       `+studentStatus+`, u.user_id IS NOT NULL, u.last_sign_in_at,
		       `+auth.HasFactorSQL+`, `+auth.HasPasskeySQL+`
		FROM students s
		LEFT JOIN users u ON u.user_id = s.user_id
		LEFT JOIN users cb ON cb.user_id = s.created_by
		LEFT JOIN student_enrollments e ON `+enrolledToday+`
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN users ct ON ct.user_id = c.class_teacher_user_id
		`+coachJoin+`
		WHERE s.student_id = $3::uuid`, today.Format(time.DateOnly), LoginGrade, id).Scan(
		&p.FirstName, &p.LastName, &p.BirthDate, &email, &p.SignInEmail, &p.Locale, &p.ExternalID, &p.LastSyncedAt, &p.MissingSince, &p.CreatedByName, &p.CreatedAt,
		&p.Grade, &p.ClassName, &p.ClassTeacherName, &p.CoachName, &p.CoachIsClassTeacher, &p.CoachUserID, &status, &p.HasAccount, &lastSignIn,
		&p.SecondFactor, &p.Passkey)
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	if err != nil {
		return Person{}, fmt.Errorf("people: reading a student: %w", err)
	}
	if email != nil {
		p.Email = *email
	}
	p.Status, p.Imported, p.LastSignInAt = Status(status), p.ExternalID != "", lastSignIn
	rows, err := db.Query(ctx, `
		SELECT g.guardian_id::text, u.first_name || ' ' || u.last_name, u.email::text, `+accountStatus+`,
		       sg.custody, sg.academic_view, sg.billing, sg.pickup, sg.consent_authority, sg.info_only,
		       sg.informed, coalesce(n.informed, false), CASE WHEN lower(sg.valid_period) > $2::date THEN lower(sg.valid_period) END, upper(coalesce(n.valid_period, sg.valid_period)),
		       coalesce(n.row_version, sg.row_version),
		       lower(n.valid_period), coalesce(n.custody, false), coalesce(n.academic_view, false), coalesce(n.billing, false), coalesce(n.pickup, false),
		       coalesce(n.consent_authority, false), coalesce(n.info_only, false),
		       coalesce(hu.first_name || ' ' || hu.last_name, ''), h.changed_at, coalesce(h.reason, '')
		FROM student_guardians sg
		JOIN guardians g USING (guardian_id)
		JOIN users u ON u.user_id = g.user_id
		LEFT JOIN LATERAL (SELECT x.* FROM student_guardians x WHERE x.student_id = sg.student_id AND x.guardian_id = sg.guardian_id
			AND lower(x.valid_period) > $2::date AND lower(x.valid_period) > lower(sg.valid_period) ORDER BY x.valid_period DESC LIMIT 1) n ON true
		LEFT JOIN LATERAL (SELECT x.* FROM guardian_link_history x WHERE x.student_id = sg.student_id AND x.guardian_id = sg.guardian_id
			ORDER BY x.changed_at DESC, x.history_id DESC LIMIT 1) h ON h.change = 'FLAGS'
		LEFT JOIN users hu ON hu.user_id = h.changed_by
		WHERE sg.student_id = $1::uuid AND sg.valid_period && daterange($2::date, NULL)
		  AND (sg.valid_period @> $2::date OR NOT EXISTS (SELECT 1 FROM student_guardians x WHERE x.student_id = sg.student_id AND x.guardian_id = sg.guardian_id
			AND x.valid_period && daterange($2::date, lower(sg.valid_period))))
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", g.guardian_id`, id, today.Format(time.DateOnly))
	if err != nil {
		return Person{}, fmt.Errorf("people: reading guardians: %w", err)
	}
	p.Guardians, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Guardian, error) {
		var g Guardian
		var status string
		var next Flags
		err := row.Scan(&g.GuardianID, &g.Name, &g.Email, &status, &g.Flags.Custody, &g.Flags.AcademicView, &g.Flags.Billing,
			&g.Flags.Pickup, &g.Flags.ConsentAuthority, &g.Flags.InfoOnly, &g.Informed, &g.PlannedInformed, &g.From, &g.Until, &g.Version,
			&g.PlannedFrom, &next.Custody, &next.AcademicView, &next.Billing, &next.Pickup, &next.ConsentAuthority, &next.InfoOnly,
			&g.ChangedBy, &g.ChangedAt, &g.Reason)
		g.Status = Status(status)
		if g.PlannedFrom != nil {
			g.Planned = &next
		}
		return g, err
	})
	if err != nil {
		return Person{}, fmt.Errorf("people: reading guardians: %w", err)
	}
	ids := make([]string, len(p.Guardians))
	for i, g := range p.Guardians {
		ids[i] = g.GuardianID
	}
	contacts, err := contactOf(ctx, db, ids)
	if err != nil {
		return Person{}, err
	}
	for i := range p.Guardians {
		p.Guardians[i].Contact = contacts[p.Guardians[i].GuardianID]
	}
	p.Statistics, p.AHVSealed, err = storedStatistics(ctx, db, id, false)
	if err != nil {
		return Person{}, err
	}
	if p.ReportFacts, err = storedReportFacts(ctx, db, id, false); err != nil {
		return Person{}, err
	}
	if p.Mobile, err = storedMobile(ctx, db, id, false); err != nil {
		return Person{}, err
	}
	return p, nil
}

// accountColumns are the account fields of a users row u, with who created it (cb).
var accountColumns = `u.first_name, u.last_name, u.email::text, u.preferred_locale, ` + accountStatus + `,
	coalesce(u.external_id, ''), u.external_synced_at, coalesce(cb.first_name || ' ' || cb.last_name, ''), u.created_at,
	u.last_sign_in_at, ` + auth.HasFactorSQL + `, ` + auth.HasPasskeySQL + `, ` + auth.RecoveringSQL

func (p *Person) scanAccount(row pgx.Row, more ...any) error {
	var status string
	err := row.Scan(append([]any{&p.FirstName, &p.LastName, &p.Email, &p.Locale, &status, &p.ExternalID, &p.LastSyncedAt,
		&p.CreatedByName, &p.CreatedAt, &p.LastSignInAt, &p.SecondFactor, &p.Passkey, &p.Recovering}, more...)...)
	p.Status, p.HasAccount = Status(status), true
	return err
}

func getGuardian(ctx context.Context, db Querier, today time.Time, id string) (Person, error) {
	p := Person{Row: Row{ID: id, Kind: KindGuardian}}
	var external string
	err := p.scanAccount(db.QueryRow(ctx, `
		SELECT `+accountColumns+`, coalesce(g.external_id, '')
		FROM guardians g JOIN users u USING (user_id) LEFT JOIN users cb ON cb.user_id = g.created_by
		WHERE g.guardian_id = $1::uuid`, id), &external)
	if err != nil {
		return Person{}, fmt.Errorf("people: reading a guardian: %w", err)
	}
	// A guardian's source is the guardian record's, not the account's.
	p.ExternalID, p.Imported = external, external != ""
	children, err := childrenOf(ctx, db, today, []string{id})
	if err != nil {
		return Person{}, err
	}
	p.Children = children[id]
	contacts, err := contactOf(ctx, db, []string{id})
	if err != nil {
		return Person{}, err
	}
	p.Contact = contacts[id]
	return p, nil
}

func getStaff(ctx context.Context, db Querier, today time.Time, id string) (Person, error) {
	p := Person{Row: Row{ID: id, Kind: KindStaff}}
	var roles int32
	err := p.scanAccount(db.QueryRow(ctx, `
		SELECT `+accountColumns+`, `+staffColumns+`, u.missing_since
		FROM users u LEFT JOIN users cb ON cb.user_id = u.created_by
		WHERE u.user_id = $2::uuid`, today.Format(time.DateOnly), id), &roles, &p.Coachees, &p.ClassTeacherOf, &p.SecondFactor, &p.MissingSince)
	if err != nil {
		return Person{}, fmt.Errorf("people: reading a staff member: %w", err)
	}
	p.Roles, p.Imported = authz.Role(roles), p.ExternalID != ""
	return p, nil
}

// Class is a class of the current school year.
type Class struct {
	ID               string
	Name             string
	ClassTeacherID   string
	ClassTeacherName string
	// SiteID is the class's site; "" while the school has no site (slice 1B.2).
	SiteID string
	// ImportName is the name the roster files call the class by while a local rename made it differ ("" otherwise).
	ImportName string
	// Students are its students today, Grades their grades (ascending, each once) and Levels the levels of
	// those grades (slice 1D.17).
	Students int
	Grades   []int32
	Levels   []string
	// CoachedByTeacher are its students of today and later without a coach of their own: they follow the class teacher (coacheesOfClass).
	CoachedByTeacher int
}

// firstSite is the site a class without one belongs to: the first one created (settings, slice 1B.2).
const firstSite = `(SELECT site_id FROM sites ORDER BY site_id LIMIT 1)`

// SiteOf is the site of a child: that of her class, of the one she had last, or of the one she comes to; empty for a child without a class in a school with several sites.
func SiteOf(ctx context.Context, db Querier, today time.Time, studentID string) (site Ref, err error) {
	rows, err := db.Query(ctx, `
		SELECT s.site_id::text, s.name FROM sites s WHERE s.site_id = coalesce((
			SELECT coalesce(c.site_id, `+firstSite+`) FROM (
				SELECT e.class_id, CASE WHEN lower(e.active_period) <= $2::date THEN 0 ELSE 1 END AS kind, abs(lower(e.active_period) - $2::date) AS days
				FROM student_enrollments e WHERE e.student_id = $1::uuid
				UNION ALL SELECT w.class_id, 2, 0 FROM student_entries w WHERE w.student_id = $1::uuid AND w.class_id IS NOT NULL) x JOIN classes c USING (class_id)
			ORDER BY x.kind, x.days LIMIT 1),
			CASE WHEN (SELECT count(*) FROM sites) = 1 THEN `+firstSite+` END)`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return site, fmt.Errorf("people: reading the site of a child: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&site.ID, &site.Name}, func() error { return nil }); err != nil {
		return site, fmt.Errorf("people: reading the site of a child: %w", err)
	}
	return site, nil
}

// Sites returns the school's sites by name (slice 1B.2): the lists offer the filter Standort from two on.
func Sites(ctx context.Context, db Querier) ([]Ref, error) {
	rows, err := db.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY name COLLATE "und-x-icu", site_id`)
	if err != nil {
		return nil, fmt.Errorf("people: listing sites: %w", err)
	}
	sites, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Ref])
	if err != nil {
		return nil, fmt.Errorf("people: listing sites: %w", err)
	}
	return sites, nil
}

// Ref names a person.
type Ref struct{ ID, Name string }

// TeacherRef is a teacher in a choice; MayCoach is the answer of may_coach.
type TeacherRef struct {
	ID, Name string
	MayCoach bool
}

// Classes returns the active classes of the school year of today, by name, then the archived ones, and the
// teachers, by last name. A command that answers with them counts no child kept from the caller (REQ-CUST-SAFE-012).
func Classes(ctx context.Context, db Querier, today time.Time) (active, archived []Class, teachers []TeacherRef, err error) {
	rows, err := db.Query(ctx, `
		SELECT c.class_id::text, c.name, coalesce(t.user_id::text, ''), coalesce(t.first_name || ' ' || t.last_name, ''),
		       coalesce(coalesce(c.site_id, `+firstSite+`)::text, ''), coalesce(o.source_value, ''),
		       (SELECT count(*)::int FROM student_enrollments e WHERE e.class_id = c.class_id AND e.active_period @> $1::date AND e.student_id <> ALL($2::uuid[])),
		       coalesce((SELECT array_agg(DISTINCT e.grade::int ORDER BY e.grade::int) FROM student_enrollments e
		                 WHERE e.class_id = c.class_id AND e.active_period @> $1::date AND e.student_id <> ALL($2::uuid[])), '{}'),
		       '{}'::text[],
		       (SELECT count(DISTINCT e.student_id)::int FROM student_enrollments e
		        WHERE e.class_id = c.class_id AND e.active_period && daterange($1::date, NULL) AND e.coach_user_id IS NULL AND e.student_id <> ALL($2::uuid[])),
		       c.archived_at IS NOT NULL
		FROM classes c JOIN released_years y USING (academic_year_id)
		LEFT JOIN users t ON t.user_id = c.class_teacher_user_id
		LEFT JOIN field_overrides o ON o.entity = 'CLASS' AND o.entity_id = c.class_id AND o.field = 'name'
		WHERE y.period @> $1::date
		ORDER BY c.name COLLATE "und-x-icu", c.class_id`, today.Format(time.DateOnly), append([]string{}, KeptBack(ctx)...))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing classes: %w", err)
	}
	type listed struct {
		Class
		archived bool
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (listed, error) {
		var c listed
		err := r.Scan(&c.ID, &c.Name, &c.ClassTeacherID, &c.ClassTeacherName, &c.SiteID, &c.ImportName, &c.Students, &c.Grades, &c.Levels, &c.CoachedByTeacher, &c.archived)
		return c, err
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing classes: %w", err)
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing classes: %w", err)
	}
	hand, err := settings.HandOfClasses(ctx, db, today)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing classes: %w", err)
	}
	for _, c := range all {
		c.Levels = classLevels(levels, hand, c.ID, c.Grades)
		if c.archived {
			archived = append(archived, c.Class)
		} else {
			active = append(active, c.Class)
		}
	}
	rows, err = db.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name, may_coach(user_id) FROM users
		WHERE roles & $1 <> 0 AND status <> 'LOCKED'
		ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", user_id`, int32(authz.RoleTeacher))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing teachers: %w", err)
	}
	teachers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TeacherRef])
	if err != nil {
		return nil, nil, nil, fmt.Errorf("people: listing teachers: %w", err)
	}
	return active, archived, teachers, nil
}

// Attention is what the dashboard counts (UJ-17.S1).
type Attention struct {
	// InvitationsOpen: accounts invited that have not signed in yet.
	InvitationsOpen int
	// NotInvited: people who will get a login and have no invitation yet, each once (waitingSQL).
	NotInvited int
	// Undeliverable: invited accounts whose address the mail server refused (slice 1A.7, UJ-17.S16).
	Undeliverable int
}

// CountAttention counts what needs attention today.
func CountAttention(ctx context.Context, db Querier, today time.Time) (Attention, error) {
	var a Attention
	err := db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM users WHERE status = 'INVITED'),
		       (SELECT count(DISTINCT coalesce(w.account::text, w.id)) FROM (`+waitingSQL+`) w),
		       (SELECT count(*) FROM users u JOIN email_delivery_status d ON d.user_id = u.user_id AND d.status = 'REJECTED'
		        WHERE u.status = 'INVITED')`,
		today.Format(time.DateOnly), LoginGrade, int32(authz.RoleTeacher), int32(staffMask)).Scan(&a.InvitationsOpen, &a.NotInvited, &a.Undeliverable)
	if err != nil {
		return Attention{}, fmt.Errorf("people: counting the dashboard: %w", err)
	}
	return a, nil
}
