package adapters

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// KindRoster is the import kind of the roster files.
const KindRoster = "roster"

// The two roster files.
const (
	FileStudents = "students.csv"
	FileStaff    = "staff.csv"
)

// The columns of the roster files (DATA-MODEL, Roster files); the optional ones may be absent.
var (
	StudentColumns = []string{
		"external_id", "first_name", "last_name", "birth_date", "grade", "class", "student_email",
		"guardian1_first_name", "guardian1_last_name", "guardian1_email",
		"guardian2_first_name", "guardian2_last_name", "guardian2_email",
	}
	StaffColumns = []string{"external_id", "first_name", "last_name", "email", "roles", "class"}

	// StudentOptionalColumns are the optional columns of students.csv: the statistics (slice 1A.10), what a text about the child
	// needs (REQ-CUST-GOV-046) and each guardian's phone numbers and address. They fill only what is empty: the school's
	// values win, so a sync never changes what the office entered.
	StudentOptionalColumns = append([]string{"sex", "nationality", "first_language", "curriculum_status", "ahv_number",
		people.FieldReportFirstName, people.FieldEnteredOn, "student_phone"},
		slices.Concat(guardianContactColumns("guardian1"), guardianContactColumns("guardian2"), contactColumns("contact1"), contactColumns("contact2"))...)

	studentOptional = optionalSet(append([]string{"student_email"}, StudentOptionalColumns...))
	staffOptional   = map[string]bool{"class": true}
)

// guardianContactColumns are a guardian's optional contact columns.
func guardianContactColumns(slot string) []string {
	return []string{slot + "_mobile", slot + "_phone_private", slot + "_phone_work", slot + "_street", slot + "_building_number",
		slot + "_postal_code", slot + "_town", slot + "_country", slot + "_role"}
}

// contactColumns are the optional columns of a contact person without an account (REQ-CUST-GOV-051): the partner of a parent, a grandmother.
func contactColumns(slot string) []string {
	return []string{slot + "_name", slot + "_role", slot + "_mobile", slot + "_phone_private", slot + "_phone_work", slot + "_email"}
}

func optionalSet(columns []string) map[string]bool {
	out := map[string]bool{}
	for _, c := range columns {
		out[c] = true
	}
	return out
}

// phoneColumns map a guardian's phone column suffix to its kind.
var phoneColumns = [][2]string{{"_mobile", people.PhoneMobile}, {"_phone_private", people.PhonePrivate}, {"_phone_work", people.PhoneWork}}

// rosterRoles are the roles staff.csv may give a new staff member. Roles that open the school's
// administration (school admin, DPO, finance) are given by the school admin by hand: a roster
// upload, which the secretary may run, never grants them.
const rosterRoles = authz.RoleTeacher | authz.RoleSecretary | authz.RoleKitchenStaff | authz.RoleCareStaff | authz.RoleBusDriver

// The fields a student row writes, in the order of the report.
var studentFields = []string{"first_name", "last_name", "birth_date", "email"}

// snapshot is the school's people as the source knows them, read in the run's transaction (and
// locked there when the run commits): the students and staff from the roster by external ID, their
// classes, the corrections, the current guardian links and the accounts the files' addresses have.
type snapshot struct {
	today    time.Time
	yearID   string
	yearFrom time.Time
	yearTo   time.Time
	classes  map[string]*class
	// localNames are the names the school gave imported classes by hand: the files cannot bring a new class by one.
	localNames map[string]bool
	students   map[string]*student
	staff      map[string]*staffMember
	accounts   map[string]*account
	// aliases maps a guardian's address the mail server refused to the address the office corrected
	// it to (a field_overrides row of field email, people.CorrectEmail): the files still name the old
	// one, and it is read as hers (slice 1A.7).
	aliases map[string]string
}

// class is a class of the school year, found by the name the files use (its import name). name is what the
// school calls it here; they differ while a local rename stands (a field_overrides row of entity CLASS).
type class struct {
	id, teacherID, teacherName string
	name                       string
	fromImport                 bool
	// teacherKept: the school set the class teacher by hand (a CLASS override of class_teacher), which the sync keeps.
	teacherKept bool
	// archived: the class is archived (only a row of students.csv brings it back); restored: this run restores it.
	archived, restored bool
	// reported, teacherReported: this run listed the class's kept corrections already.
	reported, teacherReported bool
}

type student struct {
	id, externalID string
	values         map[string]string // first_name, last_name, birth_date, email
	grade          int
	className      string
	missing        bool
	// corrections holds the source's value and the reason of each corrected field.
	corrections map[string][2]string
	guardians   map[string]bool // the addresses of the current guardians
}

func (s *student) name() string { return s.values["first_name"] + " " + s.values["last_name"] }

type staffMember struct {
	id, externalID, first, last string
	missing                     bool
	// left: her exit was carried out and she has no staff role now; teaches: she may be given a class.
	left, teaches bool
}

// account is an account an address of the files belongs to; planned accounts are those the run
// creates (id "" until it does).
type account struct {
	id, name string
	roles    authz.Role
	planned  bool
	// left: she was of the staff.
	left bool
}

func readSnapshot(ctx context.Context, db people.TxDB, today time.Time, lock bool) (*snapshot, error) {
	s := &snapshot{today: today, classes: map[string]*class{}, localNames: map[string]bool{}, students: map[string]*student{}, staff: map[string]*staffMember{},
		accounts: map[string]*account{}, aliases: map[string]string{}}
	day := today.Format(time.DateOnly)
	forUpdate := ""
	if lock {
		forUpdate = " FOR NO KEY UPDATE OF s"
	}
	// The school year of today, else the next one (a day-1 import in the summer holidays).
	err := db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) FROM released_years
		WHERE upper(period) > $1::date ORDER BY lower(period) LIMIT 1`, day).Scan(&s.yearID, &s.yearFrom, &s.yearTo)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("adapters: reading the school year: %w", err)
	}
	classLock := ""
	if lock {
		// A class teacher the school set meanwhile (SaveClass) must not be overwritten by this commit.
		classLock = " FOR UPDATE OF c"
	}
	if s.yearID != "" {
		rows, err := db.Query(ctx, `
			SELECT coalesce(o.source_value, c.name), c.name, c.class_id::text, coalesce(c.class_teacher_user_id::text, ''),
			       coalesce(t.first_name || ' ' || t.last_name, ''), c.from_import, k.entity_id IS NOT NULL, c.archived_at IS NOT NULL
			FROM classes c
			LEFT JOIN field_overrides o ON o.entity = 'CLASS' AND o.entity_id = c.class_id AND o.field = 'name'
			LEFT JOIN field_overrides k ON k.entity = 'CLASS' AND k.entity_id = c.class_id AND k.field = 'class_teacher'
			LEFT JOIN users t ON t.user_id = c.class_teacher_user_id
			WHERE c.academic_year_id = $1::uuid`+classLock, s.yearID)
		if err != nil {
			return nil, fmt.Errorf("adapters: reading classes: %w", err)
		}
		var importName string
		var c class
		if _, err := pgx.ForEachRow(rows, []any{&importName, &c.name, &c.id, &c.teacherID, &c.teacherName, &c.fromImport, &c.teacherKept, &c.archived}, func() error {
			copied := c
			s.classes[importName] = &copied
			if importName != c.name {
				s.localNames[c.name] = true
			}
			return nil
		}); err != nil {
			return nil, fmt.Errorf("adapters: reading classes: %w", err)
		}
	}
	if lock {
		// Also the students the school entered itself: a new class teacher changes their coach too (people.LockStudents).
		if _, err := db.Exec(ctx, `
			SELECT 1 FROM students s WHERE s.external_source = $1 OR EXISTS (SELECT 1 FROM student_enrollments e
			       WHERE e.student_id = s.student_id AND e.active_period && daterange($2::date, NULL))
			ORDER BY s.student_id FOR NO KEY UPDATE`, people.SourceRoster, day); err != nil {
			return nil, fmt.Errorf("adapters: locking the students: %w", err)
		}
	}
	// The students first, in the order of their IDs: the lock order of every change of a student
	// (people.UpdateStudent, people.WriteFromSource), then their corrections.
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.external_id, s.first_name, s.last_name, coalesce(s.birth_date::text, ''), coalesce(s.email::text, ''),
		       coalesce(e.grade, -1), coalesce(o.source_value, c.name, ''), s.missing_since IS NOT NULL
		FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN field_overrides o ON o.entity = 'CLASS' AND o.entity_id = c.class_id AND o.field = 'name'
		WHERE s.external_source = $1
		ORDER BY s.student_id`+forUpdate, people.SourceRoster, day)
	if err != nil {
		return nil, fmt.Errorf("adapters: reading students: %w", err)
	}
	byID := map[string]*student{}
	var st student
	var first, last, birth, email string
	if _, err := pgx.ForEachRow(rows, []any{&st.id, &st.externalID, &first, &last, &birth, &email, &st.grade, &st.className, &st.missing}, func() error {
		copied := st
		copied.values = map[string]string{"first_name": first, "last_name": last, "birth_date": birth, "email": email}
		copied.corrections, copied.guardians = map[string][2]string{}, map[string]bool{}
		s.students[copied.externalID] = &copied
		byID[copied.id] = &copied
		return nil
	}); err != nil {
		return nil, fmt.Errorf("adapters: reading students: %w", err)
	}
	var id string
	if err := s.readCorrections(ctx, db, byID, ""); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT sg.student_id::text, u.email::text FROM student_guardians sg
		JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.valid_period @> $1::date`, day)
	if err != nil {
		return nil, fmt.Errorf("adapters: reading guardians: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &email}, func() error {
		if st := byID[id]; st != nil {
			st.guardians[strings.ToLower(email)] = true
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("adapters: reading guardians: %w", err)
	}
	if err := s.readAliases(ctx, db, ""); err != nil {
		return nil, err
	}
	if lock {
		// The staff are read after the commit's accounts are locked (runRoster, lockAccounts).
		return s, nil
	}
	return s, s.readStaff(ctx, db)
}

// readCorrections reads the local corrections of the students into their snapshot rows; lock is "" or
// " FOR UPDATE" (a commit takes them after the accounts: the lock order, people.CorrectEmail writes them
// under its account lock).
func (s *snapshot) readCorrections(ctx context.Context, db people.TxDB, byID map[string]*student, lock string) error {
	for _, st := range byID {
		st.corrections = map[string][2]string{}
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	// Under a lock only the rows of the run's students: nothing else of the table is held.
	read := `SELECT o.entity_id::text, o.field, coalesce(o.source_value, ''), o.reason FROM field_overrides o WHERE o.entity = 'STUDENT' AND ` + people.ClassCorrectionHolds("$1")
	day := s.today.Format(time.DateOnly)
	var rows pgx.Rows
	var err error
	if lock != "" {
		rows, err = db.Query(ctx, read+` AND o.entity_id = ANY($2::uuid[])`+lock, day, ids)
	} else {
		rows, err = db.Query(ctx, read, day)
	}
	if err != nil {
		return fmt.Errorf("adapters: reading corrections: %w", err)
	}
	var id, field, source, reason string
	if _, err := pgx.ForEachRow(rows, []any{&id, &field, &source, &reason}, func() error {
		if st := byID[id]; st != nil {
			st.corrections[field] = [2]string{source, reason}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("adapters: reading corrections: %w", err)
	}
	return nil
}

// readAliases reads the addresses the mail server refused and the office corrected (see aliases).
func (s *snapshot) readAliases(ctx context.Context, db people.TxDB, lock string) error {
	s.aliases = map[string]string{}
	rows, err := db.Query(ctx, `
		SELECT lower(o.source_value), lower(u.email::text)
		FROM field_overrides o JOIN guardians g ON g.guardian_id = o.entity_id JOIN users u ON u.user_id = g.user_id
		WHERE o.entity = 'GUARDIAN' AND o.field = 'email' AND o.source_value IS NOT NULL`+lock)
	if err != nil {
		return fmt.Errorf("adapters: reading corrected addresses: %w", err)
	}
	var from, to string
	if _, err := pgx.ForEachRow(rows, []any{&from, &to}, func() error {
		s.aliases[from] = to
		return nil
	}); err != nil {
		return fmt.Errorf("adapters: reading corrected addresses: %w", err)
	}
	return nil
}

// readStaff reads the staff of the roster into the snapshot.
func (s *snapshot) readStaff(ctx context.Context, db people.TxDB) error {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, external_id, first_name, last_name, missing_since IS NOT NULL, `+people.LeftSQL+`, roles & $2 <> 0 AND status <> 'LOCKED'
		FROM users u WHERE external_source = $1 ORDER BY user_id`, people.SourceRoster, int32(authz.RoleTeacher))
	if err != nil {
		return fmt.Errorf("adapters: reading staff: %w", err)
	}
	var m staffMember
	if _, err := pgx.ForEachRow(rows, []any{&m.id, &m.externalID, &m.first, &m.last, &m.missing, &m.left, &m.teaches}, func() error {
		copied := m
		s.staff[copied.externalID] = &copied
		return nil
	}); err != nil {
		return fmt.Errorf("adapters: reading staff: %w", err)
	}
	return nil
}

// lockAccounts takes every account a commit may write in one statement, in key order (the lock order of the
// auth tables): the roster's staff, the accounts of the addresses the files name (a guardian's address may
// belong to a hand-made teacher) and of the students. An invitation wave locks its invitees the same way, so
// the two cannot each hold one account and want another. The staff are read afterwards, under the lock.
func (s *snapshot) lockAccounts(ctx context.Context, db people.TxDB, emails []string) error {
	if emails == nil {
		emails = []string{}
	}
	if _, err := db.Exec(ctx, `
		SELECT 1 FROM users
		WHERE external_source = $1 OR email = ANY($2::citext[])
		ORDER BY user_id FOR NO KEY UPDATE`, people.SourceRoster, emails); err != nil {
		return fmt.Errorf("adapters: locking the accounts: %w", err)
	}
	// Under the accounts' lock: the corrections (and the aliases they make) of the students, for update. An
	// alias that came or went since the addresses were worked out names an account that was not locked:
	// the commit is refused as a conflict and the page sends it again.
	before := s.aliases
	byID := map[string]*student{}
	for _, st := range s.students {
		byID[st.id] = st
	}
	if err := s.readCorrections(ctx, db, byID, " FOR UPDATE"); err != nil {
		return err
	}
	if err := s.readAliases(ctx, db, " FOR UPDATE OF o"); err != nil {
		return err
	}
	if !maps.Equal(before, s.aliases) {
		return people.ErrConflict
	}
	return s.readStaff(ctx, db)
}

// readAccounts adds the accounts of the addresses to the snapshot.
func (s *snapshot) readAccounts(ctx context.Context, db people.TxDB, emails []string) error {
	if len(emails) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT lower(email::text), user_id::text, first_name || ' ' || last_name, roles, `+people.LeftSQL+` FROM users u WHERE email = ANY($1::citext[])`, emails)
	if err != nil {
		return fmt.Errorf("adapters: reading accounts: %w", err)
	}
	var email string
	var a account
	var roles int32
	_, err = pgx.ForEachRow(rows, []any{&email, &a.id, &a.name, &roles, &a.left}, func() error {
		copied := a
		copied.roles = authz.Role(roles)
		s.accounts[email] = &copied
		return nil
	})
	if err != nil {
		return fmt.Errorf("adapters: reading accounts: %w", err)
	}
	return nil
}

// Actor is who runs the sync.
type Actor struct {
	UserID string
	Roles  authz.Role
}

// rosterRun compares the files with the snapshot and, when write is set, applies what it found in
// the caller's transaction. The report is the same either way: a dry run shows what the commit does.
type rosterRun struct {
	ctx   context.Context
	tx    pgx.Tx
	write bool
	// keys seal the AHV numbers the optional column brings (slice 1A.10).
	keys *crypto.Keys
	// fieldIssues are the problems of the row being read that leave out only their field.
	fieldIssues []issue
	now         time.Time
	actor       Actor
	domain      notify.MailDomain
	snap        *snapshot
	report      *corev1.SyncRun
	issues      []issue
	// seen are the external IDs the files hold (also those of rows with an error).
	seenStudents, seenStaff map[string]bool
	// changedStudents are the students whose record the commit changed (announced live).
	changedStudents []string
	// factUsers are accounts whose authorization facts the commit changed beyond those students
	// (the old and the new class teacher of a class).
	factUsers []string
	// failed is the first error of the database while a row was read; the run ends with it.
	failed error
}

// guardianIn is a guardian of a student row.
type guardianIn struct {
	slot               string // guardian1, guardian2
	first, last, email string
	firstCol, emailCol string
	// contact is what the optional columns hold (slice 1A.10).
	contact people.Contact
	// roleID and role are what she is to the child, a role of the school's list; "" for none.
	roleID, role string
}

// studentIn is a valid student row.
type studentIn struct {
	line       int
	externalID string
	values     map[string]string
	grade      int
	className  string
	guardians  []guardianIn
	// stats are the optional statistics columns (slice 1A.10), checked.
	stats people.Statistics
	// facts are the optional columns of a text about the child (slice 6B.2), checked.
	facts people.ReportFacts
	// mobile is the child's own number in E.164; contacts are her contact persons without an account (slice 9B.5), checked.
	mobile   string
	contacts []contacts.Input
}

// admin reports whether the school admin runs the sync: only she adds staff and links guardians
// (PROFILES §3, "Roles, staff lifecycle, guardian links and flags").
func (r *rosterRun) admin() bool { return r.actor.Roles.Has(authz.RoleSchoolAdmin) }

// fieldProblem records a problem of one optional field (slice 1A.10): the report lists it, but the
// row is not held back by it (studentRow adds these after judging the row).
func (r *rosterRun) fieldProblem(file string, line int, column, code, externalID string) {
	r.fieldIssues = append(r.fieldIssues, issue{file: file, line: line, column: column, code: code, externalID: externalID})
}

func (r *rosterRun) problem(file string, line int, column, code, externalID string) {
	r.issues = append(r.issues, issue{file: file, line: line, column: column, code: code, externalID: externalID})
}

// runRoster reads both files and compares them, writing when the run commits.
func runRoster(r *rosterRun, studentsCSV, staffCSV []byte) error {
	students := readTable(FileStudents, studentsCSV, append(slices.Clone(StudentColumns), StudentOptionalColumns...), studentOptional)
	staff := readTable(FileStaff, staffCSV, StaffColumns, staffOptional)
	rep := &corev1.SyncRun{StudentsRows: int32(students.count), StaffRows: int32(staff.count), Committable: !students.fatal && !staff.fatal}
	r.report = rep
	rep.IgnoredColumns = append(append(rep.IgnoredColumns, students.ignored...), staff.ignored...)
	r.seenStudents, r.seenStaff = map[string]bool{}, map[string]bool{}
	errorRows := map[string]bool{}
	tableIssues := func(t table) {
		for _, i := range t.issues {
			r.issues = append(r.issues, i)
			if i.externalID != "" {
				if t.file == FileStudents {
					r.seenStudents[i.externalID] = true
				} else {
					r.seenStaff[i.externalID] = true
				}
			}
			errorRows[t.file+":"+strconv.Itoa(i.line)] = true
		}
	}
	tableIssues(students)
	tableIssues(staff)

	// Every address of both files, so that one query finds the accounts they belong to.
	var emails []string
	for _, row := range students.rows {
		for _, c := range []string{"guardian1_email", "guardian2_email"} {
			if e, err := auth.NormalizeEmail(row.get(c)); err == nil {
				emails = append(emails, e)
				if corrected, ok := r.snap.aliases[e]; ok {
					emails = append(emails, corrected)
				}
			}
		}
	}
	for _, row := range staff.rows {
		if e, err := auth.NormalizeEmail(row.get("email")); err == nil {
			emails = append(emails, e)
		}
	}
	if r.write {
		if err := r.snap.lockAccounts(r.ctx, r.tx, emails); err != nil {
			return err
		}
	}
	if err := r.snap.readAccounts(r.ctx, r.tx, emails); err != nil {
		return err
	}

	if !students.fatal {
		if err := r.students(students); err != nil {
			return err
		}
	}
	if !staff.fatal {
		if err := r.staffRows(staff); err != nil {
			return err
		}
	}
	// A record of the source that the files do not hold is marked, never deleted. A file that cannot
	// be read says nothing about who is missing.
	if !students.fatal {
		if err := r.missingStudents(); err != nil {
			return err
		}
	}
	if !staff.fatal {
		if err := r.missingStaff(); err != nil {
			return err
		}
	}

	sort.SliceStable(r.issues, func(i, j int) bool {
		a, b := r.issues[i], r.issues[j]
		if a.file != b.file {
			return a.file == FileStudents
		}
		return a.line < b.line
	})
	for _, i := range r.issues {
		rep.Issues = append(rep.Issues, &corev1.SyncIssue{File: i.file, Line: int32(i.line), Column: i.column, Code: i.code, ExternalId: i.externalID})
		errorRows[i.file+":"+strconv.Itoa(i.line)] = true
	}
	rep.ErrorCount = int32(len(errorRows))
	rep.MissingCount = int32(len(rep.Missing))
	return nil
}

// checkEmail normalises an optional address; ok is false (and the problem recorded) for a bad one.
func (r *rosterRun) checkEmail(file string, line int, column, externalID, raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", true
	}
	e, err := auth.NormalizeEmail(raw)
	if err != nil {
		r.problem(file, line, column, "email_invalid", externalID)
		return "", false
	}
	if !r.domain.Allows(e) {
		r.problem(file, line, column, "mail_domain", externalID)
		return "", false
	}
	return e, true
}

// studentRow checks a row of students.csv; ok is false when it has a problem (recorded).
func (r *rosterRun) studentRow(row record, ids map[string]bool) (studentIn, bool) {
	before := len(r.issues)
	in := studentIn{line: row.line, externalID: row.get("external_id"), values: map[string]string{}}
	f := FileStudents
	if in.externalID == "" {
		r.problem(f, row.line, "external_id", "value_missing", "")
	} else {
		r.seenStudents[in.externalID] = true
		if ids[in.externalID] {
			r.problem(f, row.line, "external_id", "duplicate_id", in.externalID)
		}
		ids[in.externalID] = true
	}
	for _, c := range []string{"first_name", "last_name"} {
		if in.values[c] = row.get(c); in.values[c] == "" {
			r.problem(f, row.line, c, "value_missing", in.externalID)
		}
	}
	if birth := row.get("birth_date"); birth != "" {
		if d, err := time.Parse(time.DateOnly, birth); err != nil || d.Year() < 1900 {
			r.problem(f, row.line, "birth_date", "date_invalid", in.externalID)
		}
		in.values["birth_date"] = birth
	} else {
		in.values["birth_date"] = ""
	}
	switch grade := row.get("grade"); {
	case grade == "":
		r.problem(f, row.line, "grade", "grade_missing", in.externalID)
	default:
		n, err := strconv.Atoi(grade)
		if err != nil || n < people.MinGrade || n > people.MaxGrade {
			r.problem(f, row.line, "grade", "grade_invalid", in.externalID)
		}
		in.grade = n
	}
	if in.className = row.get("class"); in.className == "" {
		r.problem(f, row.line, "class", "value_missing", in.externalID)
	} else if r.snap.yearID == "" {
		r.problem(f, row.line, "class", "class_unknown_year", in.externalID)
	} else if r.classNameTaken(in.className) {
		r.problem(f, row.line, "class", "class_name_taken", in.externalID)
	}
	in.values["email"], _ = r.checkEmail(f, row.line, "student_email", in.externalID, row.get("student_email"))
	in.stats = r.statistics(row, in.externalID)
	in.facts = r.reportFacts(row, in.externalID)
	if v := row.get("student_phone"); v != "" {
		if n, ok := people.NormalizePhone(v); ok {
			in.mobile = n
		} else {
			r.fieldProblem(f, row.line, "student_phone", "value_invalid", in.externalID)
		}
	}
	in.contacts = r.contacts(row, in.externalID)
	for _, slot := range []string{"guardian1", "guardian2"} {
		g := guardianIn{slot: slot, first: row.get(slot + "_first_name"), last: row.get(slot + "_last_name"),
			firstCol: slot + "_first_name", emailCol: slot + "_email"}
		raw := row.get(slot + "_email")
		if raw == "" {
			if g.first != "" || g.last != "" {
				r.problem(f, row.line, g.emailCol, "value_missing", in.externalID)
			}
			continue
		}
		email, ok := r.checkEmail(f, row.line, g.emailCol, in.externalID, raw)
		if !ok {
			continue
		}
		if corrected, ok := r.snap.aliases[email]; ok {
			// The office corrected the address the mail server refused: the files' address is hers.
			email = corrected
		}
		g.email = email
		g.contact = r.guardianContact(row, slot, in.externalID)
		g.roleID, g.role = r.contactRole(row, slot, in.externalID)
		// Linking a guardian is the school admin's (PROFILES §3, "guardian links"): a row that would
		// link one is a problem when someone else runs the sync.
		if known := r.snap.students[in.externalID]; !r.admin() && (known == nil || !known.guardians[email]) {
			r.problem(f, row.line, g.emailCol, "needs_admin", in.externalID)
		}
		switch a := r.snap.accounts[email]; {
		case a != nil && a.roles.Has(authz.RoleStudentOS):
			// A student's own sign-in account cannot be a guardian (people.LinkGuardian).
			r.problem(f, row.line, g.emailCol, "email_taken", in.externalID)
		case a == nil && (g.first == "" || g.last == ""):
			r.problem(f, row.line, g.firstCol, "value_missing", in.externalID)
		}
		in.guardians = append(in.guardians, g)
	}
	// A bad optional value (slice 1A.10) is a problem of its field only: the field is left out and
	// the row still applies.
	ok := len(r.issues) == before
	r.issues = append(r.issues, r.fieldIssues...)
	r.fieldIssues = nil
	return in, ok
}

// students compares the rows of students.csv and writes the valid ones when the run commits.
func (r *rosterRun) students(t table) error {
	ids := map[string]bool{}
	for _, row := range t.rows {
		in, ok := r.studentRow(row, ids)
		if r.failed != nil {
			return r.failed
		}
		if !ok {
			continue
		}
		known := r.snap.students[in.externalID]
		var err error
		if known == nil {
			err = r.newStudent(in)
		} else {
			err = r.knownStudent(in, known)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *rosterRun) change(name, externalID, field, before, after string, result corev1.RosterResult, note string) {
	r.report.Changes = append(r.report.Changes, &corev1.RosterChange{
		PersonName: name, ExternalId: externalID, Field: field, Before: before, After: after, Result: result, Note: note,
	})
}

// classID returns the class of the school year with the name; a class the school does not know yet
// is created by the commit (the day-1 import brings the classes).
func (r *rosterRun) classID(name string) (string, error) {
	if c := r.snap.classes[name]; c != nil {
		// A row of students.csv brings an archived class back (UJ-17.E51); the sync tells nobody, its report is the record.
		if c.archived {
			c.archived, c.restored = false, true
			r.change(c.name, "", "class_restored", "", c.name, corev1.RosterResult_ROSTER_RESULT_NOTE, "")
			// Her class teacher of then may have left since: the class comes back without one, and the report says so.
			gone, err := people.GoneTeacher(r.ctx, r.tx, c.id)
			if err != nil {
				return "", err
			}
			if gone {
				r.change(c.teacherName, "", "class_teacher_unavailable", "", c.name, corev1.RosterResult_ROSTER_RESULT_NOTE, "")
				c.teacherID, c.teacherName = "", ""
				if r.write {
					if _, err := people.DropGoneTeacher(r.ctx, r.tx, r.now, people.Actor{UserID: r.actor.UserID, Roles: r.actor.Roles}, c.id); err != nil {
						return "", err
					}
				}
			}
			if r.write {
				if _, err := r.tx.Exec(r.ctx, `UPDATE classes SET archived_at = NULL WHERE class_id = $1::uuid`, c.id); err != nil {
					return "", fmt.Errorf("adapters: restoring a class: %w", err)
				}
			}
		}
		// A class the school created by hand is the import's from now on, so a later rename survives the sync.
		if !c.fromImport && r.write {
			if _, err := r.tx.Exec(r.ctx, `UPDATE classes SET from_import = true WHERE class_id = $1::uuid`, c.id); err != nil {
				return "", fmt.Errorf("adapters: marking a class: %w", err)
			}
		}
		c.fromImport = true
		if c.name != name && !c.reported {
			// The school renamed the class: the files still call it by the old name, and the sync keeps the new one.
			c.reported = true
			r.report.OverridesKept++
			r.change(c.name, "", "class_name", c.name, name, corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE, "")
		}
		return c.id, nil
	}
	c := &class{name: name, fromImport: true}
	if r.write {
		id, err := people.AddClass(r.ctx, r.tx, r.snap.yearID, name, "")
		if err != nil {
			return "", err
		}
		c.id = id
	}
	r.snap.classes[name] = c
	return c.id, nil
}

// classNameTaken: the files name a class the school does not know by that name, but another class has the name
// here (a local rename): creating it would break the school year's unique names, so the row is an issue.
func (r *rosterRun) classNameTaken(name string) bool {
	return r.snap.classes[name] == nil && r.snap.localNames[name]
}

// shownClass is the name the school calls the class by: the report lists the names as they read here.
func (r *rosterRun) shownClass(importName string) string {
	if c := r.snap.classes[importName]; c != nil && c.name != "" {
		return c.name
	}
	return importName
}

// enrolmentFrom is the first day of a new student's enrolment: today, or the first day of the
// school year when it has not begun.
func (r *rosterRun) enrolmentFrom() time.Time {
	if r.snap.today.Before(r.snap.yearFrom) {
		return r.snap.yearFrom
	}
	return r.snap.today
}

func (r *rosterRun) newStudent(in studentIn) error {
	name := in.values["first_name"] + " " + in.values["last_name"]
	r.report.NewCount++
	r.change(name, in.externalID, "person", "", strconv.Itoa(in.grade)+" · "+r.shownClass(in.className), corev1.RosterResult_ROSTER_RESULT_NEW, "")
	if in.grade >= people.LoginGrade {
		r.report.NotInvited = append(r.report.NotInvited, &corev1.RosterNewPerson{Name: name})
	}
	classID, err := r.classID(in.className)
	if err != nil {
		return err
	}
	st := &student{externalID: in.externalID, values: in.values, grade: in.grade, className: in.className,
		corrections: map[string][2]string{}, guardians: map[string]bool{}}
	if r.write {
		var birth *time.Time
		if d, err := time.Parse(time.DateOnly, in.values["birth_date"]); err == nil {
			birth = &d
		}
		st.id, err = people.AddStudent(r.ctx, r.tx, r.now, people.NewStudent{
			FirstName: in.values["first_name"], LastName: in.values["last_name"], BirthDate: birth, Email: in.values["email"],
			External:  &people.External{Source: people.SourceRoster, ID: in.externalID, SyncedAt: r.now},
			Enrolment: people.Enrolment{From: r.enrolmentFrom(), To: r.snap.yearTo, Grade: in.grade, ClassID: classID},
		})
		if err != nil {
			return err
		}
		r.changedStudents = append(r.changedStudents, st.id)
	}
	r.snap.students[in.externalID] = st
	if err := r.guardians(in, st, false); err != nil {
		return err
	}
	return r.fill(in, st, false)
}

func (r *rosterRun) knownStudent(in studentIn, st *student) error {
	name := st.name()
	changed := false
	var seen kitchen.Seen
	if r.write {
		var err error
		if seen, err = kitchen.See(r.ctx, r.tx, r.now, st.id); err != nil {
			return err
		}
	}
	if st.missing {
		changed = true
		r.change(name, in.externalID, "missing", "", "", corev1.RosterResult_ROSTER_RESULT_BACK, "")
		if r.write {
			if err := people.SetMissing(r.ctx, r.tx, people.KindStudent, st.id, nil); err != nil {
				return err
			}
		}
	}
	for _, f := range studentFields {
		local, next := st.values[f], in.values[f]
		corrected, hasCorrection := st.corrections[f]
		switch {
		case hasCorrection:
			// The office's correction stands: the field keeps its value, the correction learns
			// what the source says now.
			if next != local {
				r.report.OverridesKept++
				r.change(name, in.externalID, f, local, next, corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE, corrected[1])
			}
			if next == corrected[0] {
				continue
			}
		case next == local:
			continue
		default:
			changed = true
			r.change(name, in.externalID, f, local, next, corev1.RosterResult_ROSTER_RESULT_APPLY, "")
		}
		if r.write {
			if _, err := people.WriteFromSource(r.ctx, r.tx, st.id, f, next); err != nil {
				return err
			}
		}
	}
	// A grade or class the office changed by hand stands, like any other correction (people.ChangeClass).
	grade, className, err := r.keptClass(in, st)
	if err != nil {
		return err
	}
	if grade != st.grade || className != st.className {
		changed = true
		if grade != st.grade {
			r.change(name, in.externalID, "grade", gradeText(st.grade), strconv.Itoa(grade), corev1.RosterResult_ROSTER_RESULT_APPLY, "")
		}
		if className != st.className {
			r.change(name, in.externalID, "class", r.shownClass(st.className), r.shownClass(className), corev1.RosterResult_ROSTER_RESULT_APPLY, "")
		}
		classID, err := r.classID(className)
		if err != nil {
			return err
		}
		if r.write {
			// An enrolment that starts today is changed in place (people.SetEnrolment), so the old
			// class teacher no longer shows up in the commit's facts query: name them here.
			if old := r.snap.classes[st.className]; old != nil && old.teacherID != "" {
				r.factUsers = append(r.factUsers, old.teacherID)
			}
			if err := people.SetEnrolment(r.ctx, r.tx, r.snap.today, st.id, grade, classID); err != nil {
				return err
			}
		}
	}
	if r.write {
		if err := seen.Tell(r.ctx, r.tx, r.now); err != nil {
			return err
		}
	}
	linked := len(r.report.Changes)
	if err := r.guardians(in, st, true); err != nil {
		return err
	}
	if err := r.fill(in, st, true); err != nil {
		return err
	}
	changed = changed || len(r.report.Changes) > linked
	if changed {
		r.report.ChangedCount++
	} else {
		r.report.UnchangedCount++
	}
	if r.write {
		if err := people.MarkSynced(r.ctx, r.tx, people.KindStudent, st.id, r.now); err != nil {
			return err
		}
		if changed {
			if err := people.TouchStudent(r.ctx, r.tx, r.now, st.id); err != nil {
				return err
			}
			r.changedStudents = append(r.changedStudents, st.id)
		}
	}
	return nil
}

// keptClass is the grade and the class the student has after the sync: the source's, and for each that the office corrected her own. The correction learns
// what the source says now.
func (r *rosterRun) keptClass(in studentIn, st *student) (grade int, className string, err error) {
	grade, className = in.grade, in.className
	for _, f := range []struct{ field, here, next, shownHere, shownNext string }{
		{people.FieldGrade, strconv.Itoa(st.grade), strconv.Itoa(in.grade), gradeText(st.grade), strconv.Itoa(in.grade)},
		{people.FieldClass, st.className, in.className, r.shownClass(st.className), r.shownClass(in.className)},
	} {
		corrected, ok := st.corrections[f.field]
		if !ok {
			continue
		}
		if f.field == people.FieldGrade {
			grade = st.grade
		} else {
			className = st.className
		}
		if f.next != f.here {
			r.report.OverridesKept++
			r.change(st.name(), in.externalID, f.field, f.shownHere, f.shownNext, corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE, corrected[1])
		}
		if r.write && f.next != corrected[0] {
			if _, err := people.KeepSource(r.ctx, r.tx, st.id, f.field, f.next); err != nil {
				return 0, "", err
			}
		}
	}
	return grade, className, nil
}

// gradeText is a grade as the report stores it: the number, never a label (ADR-24; the pages add the
// school's label when they show it).
func gradeText(grade int) string {
	if grade < 0 {
		return ""
	}
	return strconv.Itoa(grade)
}

// guardians links the guardians of a row the student does not have yet: an address the school
// knows is linked, never duplicated; an unknown one is a new guardian, not invited. A link the
// files no longer name stays (the sync deletes nothing).
func (r *rosterRun) guardians(in studentIn, st *student, listLinks bool) error {
	for _, g := range in.guardians {
		if st.guardians[g.email] {
			continue
		}
		st.guardians[g.email] = true
		a := r.snap.accounts[g.email]
		label := g.first + " " + g.last
		if a != nil && !a.planned {
			label = a.name
		}
		result := corev1.RosterResult_ROSTER_RESULT_APPLY
		if a == nil {
			result = corev1.RosterResult_ROSTER_RESULT_NEW
			r.report.GuardiansCreated++
			r.report.NotInvited = append(r.report.NotInvited, &corev1.RosterNewPerson{Name: label, ChildName: in.values["first_name"] + " " + in.values["last_name"]})
			a = &account{name: label, roles: authz.RoleGuardian, planned: true}
			r.snap.accounts[g.email] = a
		}
		if listLinks {
			r.change(st.name(), in.externalID, g.slot, "", label+", "+g.email, result, "")
		}
		if r.write {
			if _, _, _, err := people.LinkGuardian(r.ctx, r.tx, r.now, r.snap.today, st.id, people.NewGuardian{
				UserID: a.id, FirstName: g.first, LastName: g.last, Email: g.email, Flags: people.DefaultFlags,
				External: &people.External{Source: people.SourceRoster, ID: g.email, SyncedAt: r.now}, CreatedBy: r.actor.UserID,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// statistics checks the optional statistics columns of a row; a bad value is a problem of its field
// (recorded) and is left out, the row still applies.
func (r *rosterRun) statistics(row record, ext string) people.Statistics {
	var out people.Statistics
	for _, c := range []struct {
		column string
		into   *string
	}{
		{"sex", &out.Sex}, {"nationality", &out.Nationality}, {"first_language", &out.FirstLanguage},
		{"curriculum_status", &out.CurriculumStatus}, {"ahv_number", &out.AHV},
	} {
		v := row.get(c.column)
		if v == "" {
			continue
		}
		one := people.Statistics{}
		switch c.column {
		case "sex":
			one.Sex = v
		case "nationality":
			one.Nationality = v
		case "first_language":
			one.FirstLanguage = v
		case "curriculum_status":
			one.CurriculumStatus = v
		case "ahv_number":
			one.AHV = v
		}
		checked, err := people.CheckStatistics(one)
		if err != nil {
			r.fieldProblem(FileStudents, row.line, c.column, "value_invalid", ext)
			continue
		}
		*c.into = checked.Sex + checked.Nationality + checked.FirstLanguage + checked.CurriculumStatus + checked.AHV
	}
	return out
}

// reportFacts checks the optional columns of a text about the child: "1" ticks *Vorname statt sie/er*, the day she came is YYYY-MM-DD. A
// bad value is a problem of its field and is left out.
func (r *rosterRun) reportFacts(row record, ext string) people.ReportFacts {
	var out people.ReportFacts
	switch v := row.get(people.FieldReportFirstName); v {
	case "", "0":
	case "1":
		out.FirstName = true
	default:
		r.fieldProblem(FileStudents, row.line, people.FieldReportFirstName, "value_invalid", ext)
	}
	if v := row.get(people.FieldEnteredOn); v != "" {
		if people.CheckEntry(v, r.snap.today) != nil {
			r.fieldProblem(FileStudents, row.line, people.FieldEnteredOn, "date_invalid", ext)
		} else {
			out.EnteredOn = v
		}
	}
	return out
}

// guardianContact checks a guardian's optional contact columns; a bad number or an incomplete
// address is a problem of its field (recorded) and is left out, the row still applies.
func (r *rosterRun) guardianContact(row record, slot, ext string) people.Contact {
	var c people.Contact
	for _, p := range phoneColumns {
		v := row.get(slot + p[0])
		if v == "" {
			continue
		}
		n, ok := people.NormalizePhone(v)
		if !ok {
			r.fieldProblem(FileStudents, row.line, slot+p[0], "value_invalid", ext)
			continue
		}
		c.Phones = append(c.Phones, people.Phone{Kind: p[1], Number: n})
	}
	a, err := people.CheckAddress(people.Address{Street: row.get(slot + "_street"), BuildingNumber: row.get(slot + "_building_number"),
		PostalCode: row.get(slot + "_postal_code"), Town: row.get(slot + "_town"), CountryCode: row.get(slot + "_country")})
	if err != nil {
		field := strings.TrimPrefix(err.Error(), people.ErrInvalid.Error()+": ")
		column := map[string]string{"street": "_street", "building_number": "_building_number", "postal_code": "_postal_code",
			"town": "_town", "country_code": "_country"}[field]
		r.fieldProblem(FileStudents, row.line, slot+column, "value_invalid", ext)
		return c
	}
	c.Address = a
	return c
}

// contactRole finds the role a row names in the school's list: mother, father and partner whatever the school calls them, any other by its name.
// One the list lacks is a problem of its field: the person comes without a role, and the report says so.
func (r *rosterRun) contactRole(row record, slot, ext string) (id, name string) {
	v := row.get(slot + "_role")
	if v == "" {
		return "", ""
	}
	id, err := contacts.FindRole(r.ctx, r.tx, v)
	if err != nil && r.failed == nil {
		r.failed = err
	}
	if id == "" {
		r.fieldProblem(FileStudents, row.line, slot+"_role", "role_unknown", ext)
	}
	return id, v
}

// contacts checks the contact persons without an account of a row. One without a name or a number is a problem of its field and is left out.
func (r *rosterRun) contacts(row record, ext string) []contacts.Input {
	var out []contacts.Input
	for _, slot := range []string{"contact1", "contact2"} {
		c := contacts.Input{Name: row.get(slot + "_name"), Email: row.get(slot + "_email")}
		for _, p := range phoneColumns {
			v := row.get(slot + p[0])
			if v == "" {
				continue
			}
			if _, ok := people.NormalizePhone(v); !ok || len(c.Phones) == contacts.MaxPhones {
				r.fieldProblem(FileStudents, row.line, slot+p[0], "value_invalid", ext)
				continue
			}
			c.Phones, c.Kinds = append(c.Phones, v), append(c.Kinds, p[1])
		}
		if c.Name == "" && c.Email == "" && len(c.Phones) == 0 && row.get(slot+"_role") == "" {
			continue
		}
		c.RoleID, _ = r.contactRole(row, slot, ext)
		var field contacts.InvalidError
		if errors.As(contacts.CheckInput(c), &field) {
			column := map[string]string{"name": "_name", "phones": "_mobile", "email": "_email"}[field.Field]
			code := "value_invalid"
			if row.get(slot+column) == "" {
				code = "value_missing"
			}
			r.fieldProblem(FileStudents, row.line, slot+column, code, ext)
			continue
		}
		out = append(out, c)
	}
	return out
}

// fill writes the optional columns into what is empty (the school's values win) and, for a known
// student, lists what it fills in the report; the AHV number is listed without its value.
func (r *rosterRun) fill(in studentIn, st *student, report bool) error {
	name := in.values["first_name"] + " " + in.values["last_name"]
	if st.id != "" {
		var fields []string
		var err error
		if r.write {
			fields, err = people.FillStatistics(r.ctx, r.tx, r.keys, st.id, in.stats)
		} else {
			fields, err = people.EmptyStatistics(r.ctx, r.tx, st.id, in.stats)
		}
		if err != nil {
			return err
		}
		more, err := people.FillReportFacts(r.ctx, r.tx, st.id, in.facts, r.write)
		if err != nil {
			return err
		}
		fields = append(fields, more...)
		// The tick is listed like the AHV number: that it changes, not to what.
		values := map[string]string{people.FieldEnteredOn: in.facts.EnteredOn, "sex": in.stats.Sex, "nationality": in.stats.Nationality, "first_language": in.stats.FirstLanguage,
			"curriculum_status": in.stats.CurriculumStatus}
		for _, f := range fields {
			if report {
				r.change(name, in.externalID, f, "", values[f], corev1.RosterResult_ROSTER_RESULT_APPLY, "")
			}
		}
	}
	if err := r.fillPersons(in, st, name, report); err != nil {
		return err
	}
	// Two guardians of a row with the same address share one household.
	households := map[string]string{}
	for _, g := range in.guardians {
		if g.contact.Address.Empty() && len(g.contact.Phones) == 0 {
			continue
		}
		var filled bool
		var err error
		if r.write {
			filled, err = people.FillGuardianContact(r.ctx, r.tx, g.email, g.contact, households)
		} else {
			filled, err = people.EmptyGuardianContact(r.ctx, r.tx, g.email, g.contact)
		}
		if err != nil {
			return err
		}
		if filled && report {
			r.change(name, in.externalID, g.slot+"_contact", "", g.contact.String(), corev1.RosterResult_ROSTER_RESULT_APPLY, "")
		}
	}
	return nil
}

// fillPersons writes the child's own number, what her guardians are to her and her contact persons, each only where the school or the family has
// entered nothing: a role somebody set stays, and so does a list of contacts that anybody changed.
func (r *rosterRun) fillPersons(in studentIn, st *student, name string, report bool) error {
	if st.id == "" {
		return nil // a new child in a dry run
	}
	did, err := people.FillMobile(r.ctx, r.tx, st.id, in.mobile, r.write)
	if err != nil {
		return err
	}
	if did && report {
		r.change(name, in.externalID, "student_phone", "", in.mobile, corev1.RosterResult_ROSTER_RESULT_APPLY, "")
	}
	for _, g := range in.guardians {
		did, err := contacts.FillGuardianRole(r.ctx, r.tx, st.id, g.email, g.roleID, r.write)
		if err != nil {
			return err
		}
		if did && report {
			r.change(name, in.externalID, g.slot+"_role", "", g.role, corev1.RosterResult_ROSTER_RESULT_APPLY, "")
		}
	}
	names, err := contacts.Fill(r.ctx, r.tx, r.now, r.snap.today, st.id, r.actor.UserID, in.contacts, r.write)
	if err != nil {
		return err
	}
	if len(names) > 0 && report {
		r.change(name, in.externalID, "contacts", "", strings.Join(names, ", "), corev1.RosterResult_ROSTER_RESULT_APPLY, "")
	}
	return nil
}

func (r *rosterRun) missingStudents() error {
	ids := make([]string, 0, len(r.snap.students))
	for id := range r.snap.students {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, ext := range ids {
		st := r.snap.students[ext]
		if r.seenStudents[ext] || st.id == "" {
			continue
		}
		r.report.Missing = append(r.report.Missing, &corev1.RosterMissing{PersonId: st.id, Name: st.name(), ExternalId: ext,
			Kind: string(people.KindStudent), Grade: int32(st.grade), ClassName: st.className})
		if r.write && !st.missing {
			if err := people.SetMissing(r.ctx, r.tx, people.KindStudent, st.id, &r.now); err != nil {
				return err
			}
			r.changedStudents = append(r.changedStudents, st.id)
		}
	}
	return nil
}

// staffRows compares the rows of staff.csv. A new staff member is created with the roles of the
// file, not invited; a known one takes the source's name and, with a class, becomes its class
// teacher. The sign-in address and the roles of a known account are not changed by a file: they
// are the school admin's (PROFILES §3, "Roles, staff lifecycle").
func (r *rosterRun) staffRows(t table) error {
	ids := map[string]bool{}
	f := FileStaff
	for _, row := range t.rows {
		before := len(r.issues)
		ext := row.get("external_id")
		if ext == "" {
			r.problem(f, row.line, "external_id", "value_missing", "")
		} else {
			r.seenStaff[ext] = true
			if ids[ext] {
				r.problem(f, row.line, "external_id", "duplicate_id", ext)
			}
			ids[ext] = true
		}
		first, last := row.get("first_name"), row.get("last_name")
		for c, v := range map[string]string{"first_name": first, "last_name": last} {
			if v == "" {
				r.problem(f, row.line, c, "value_missing", ext)
			}
		}
		known := r.snap.staff[ext]
		email := ""
		if raw := row.get("email"); raw == "" {
			r.problem(f, row.line, "email", "value_missing", ext)
		} else if e, ok := r.checkEmail(f, row.line, "email", ext, raw); ok {
			email = e
			if a := r.snap.accounts[e]; known == nil && a != nil {
				code := "email_taken"
				if a.left {
					code = "email_left"
				}
				r.problem(f, row.line, "email", code, ext)
			}
		}
		// The roles count only for a new staff member: a known account's roles are the school
		// admin's, whatever the file says. Adding staff is the school admin's too.
		var roles authz.Role
		if known == nil {
			for _, name := range strings.FieldsFunc(strings.ToUpper(row.get("roles")), func(c rune) bool { return c == '|' || c == ' ' || c == ',' || c == '+' }) {
				one := authz.ParseRoles([]string{name})
				if one == 0 || one&^rosterRoles != 0 {
					roles = 0
					break
				}
				roles |= one
			}
			if roles == 0 {
				r.problem(f, row.line, "roles", "roles_invalid", ext)
			}
			if !r.admin() {
				r.problem(f, row.line, "external_id", "needs_admin", ext)
			}
		}
		className := row.get("class")
		if className != "" && r.snap.yearID == "" {
			r.problem(f, row.line, "class", "class_unknown_year", ext)
		} else if className != "" && r.classNameTaken(className) {
			r.problem(f, row.line, "class", "class_name_taken", ext)
		}
		if len(r.issues) > before {
			continue
		}
		name := first + " " + last
		if known != nil && known.left {
			// She left the school's staff: a file does not bring her back, the school admin hires her again on her page.
			r.change(known.first+" "+known.last, ext, "left", "", "", corev1.RosterResult_ROSTER_RESULT_NOTE, "")
			r.report.UnchangedCount++
			continue
		}
		var id string
		changed := false
		teaches := roles.Has(authz.RoleTeacher)
		if known != nil {
			teaches = known.teaches
		}
		if known == nil {
			r.report.NewCount++
			r.change(name, ext, "person", "", strings.Join(roles.Names(), ","), corev1.RosterResult_ROSTER_RESULT_NEW, "")
			r.report.NotInvited = append(r.report.NotInvited, &corev1.RosterNewPerson{Name: name})
			r.snap.accounts[email] = &account{name: name, roles: roles, planned: true}
			if r.write {
				var err error
				id, err = people.AddStaff(r.ctx, r.tx, r.now, people.NewStaff{FirstName: first, LastName: last, Email: email,
					Roles: roles, External: &people.External{Source: people.SourceRoster, ID: ext, SyncedAt: r.now}, CreatedBy: r.actor.UserID})
				if err != nil {
					return err
				}
			}
			r.snap.staff[ext] = &staffMember{id: id, externalID: ext, first: first, last: last}
		} else {
			id = known.id
			was := known.first + " " + known.last
			if known.missing {
				changed = true
				r.change(was, ext, "missing", "", "", corev1.RosterResult_ROSTER_RESULT_BACK, "")
				if r.write {
					if err := people.SetMissing(r.ctx, r.tx, people.KindStaff, id, nil); err != nil {
						return err
					}
				}
			}
			for _, c := range [][3]string{{"first_name", known.first, first}, {"last_name", known.last, last}} {
				if c[1] != c[2] {
					changed = true
					r.change(was, ext, c[0], c[1], c[2], corev1.RosterResult_ROSTER_RESULT_APPLY, "")
				}
			}
			if r.write && (known.first != first || known.last != last) {
				if err := people.SetStaffName(r.ctx, r.tx, r.now, id, first, last); err != nil {
					return err
				}
			}
		}
		if c := r.snap.classes[className]; className != "" && c != nil && (c.archived || c.restored) {
			// Only students.csv restores a class, and the restoring run takes no class teacher from the staff file.
			if !c.teacherReported {
				c.teacherReported = true
				field := "class_archived"
				if c.restored {
					field = "class_restored_teacher"
				}
				r.change(c.name, "", field, "", c.name, corev1.RosterResult_ROSTER_RESULT_NOTE, "")
			}
		} else if className != "" {
			classID, err := r.classID(className)
			if err != nil {
				return err
			}
			c := r.snap.classes[className]
			switch {
			case c.teacherKept && id != "" && c.teacherID == id:
				// The source names the teacher the school set: the correction is not needed any more.
				c.teacherKept = false
				if r.write {
					if _, err := r.tx.Exec(r.ctx, `DELETE FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'class_teacher'`, classID); err != nil {
						return fmt.Errorf("adapters: removing a class correction: %w", err)
					}
				}
			case c.teacherKept:
				// The class teacher the school set stands; the correction learns what the source says now.
				if !c.teacherReported {
					c.teacherReported = true
					r.report.OverridesKept++
					r.change(r.shownClass(className), "", "class_teacher", c.teacherName, name, corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE, "")
					if r.write && id != "" {
						if _, err := r.tx.Exec(r.ctx, `UPDATE field_overrides SET source_value = $2 WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'class_teacher'`, classID, id); err != nil {
							return fmt.Errorf("adapters: keeping a class correction: %w", err)
						}
					}
				}
			case c.teacherID != id && !teaches:
				// No class goes to somebody without the role as a teacher or with a locked account.
				r.change(name, ext, "class_teacher_unavailable", "", r.shownClass(className), corev1.RosterResult_ROSTER_RESULT_NOTE, "")
			case known == nil || c.teacherID != id:
				if known != nil {
					changed = true
					r.change(name, ext, "class", "", r.shownClass(className), corev1.RosterResult_ROSTER_RESULT_APPLY, "")
				}
				r.factUsers = append(r.factUsers, c.teacherID, id)
				c.teacherID = id
				c.teacherName = name
				if r.write {
					if err := people.SetClassTeacher(r.ctx, r.tx, classID, id); err != nil {
						return err
					}
				}
			}
		}
		if known != nil {
			if changed {
				r.report.ChangedCount++
			} else {
				r.report.UnchangedCount++
			}
		}
		if r.write {
			if err := people.MarkSynced(r.ctx, r.tx, people.KindStaff, id, r.now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *rosterRun) missingStaff() error {
	ids := make([]string, 0, len(r.snap.staff))
	for id := range r.snap.staff {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, ext := range ids {
		m := r.snap.staff[ext]
		if r.seenStaff[ext] || m.id == "" || m.left {
			continue
		}
		r.report.Missing = append(r.report.Missing, &corev1.RosterMissing{PersonId: m.id, Name: m.first + " " + m.last, ExternalId: ext,
			Kind: string(people.KindStaff), Grade: -1})
		if r.write && !m.missing {
			if err := people.SetMissing(r.ctx, r.tx, people.KindStaff, m.id, &r.now); err != nil {
				return err
			}
		}
	}
	return nil
}
