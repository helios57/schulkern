package schoolyear_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// suite is a clone of the fixture school: 2026/27 runs from 17.08.2026 to 02.07.2027.
type suite struct {
	t     *testing.T
	pool  *pgxpool.Pool
	now   time.Time
	actor schoolyear.Actor
}

func newSuite(t *testing.T) *suite {
	t.Helper()
	s := &suite{t: t, pool: testfx.NewPool(t), now: testfx.FixtureStart()}
	s.actor = schoolyear.Actor{UserID: s.text(`SELECT user_id::text FROM users WHERE last_name = 'Brunner'`), Roles: authz.RoleSecretary}
	return s
}

func (s *suite) text(sql string, args ...any) string {
	s.t.Helper()
	var out string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (s *suite) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

// child adds a student without an enrolment.
func (s *suite) child(first string) string {
	s.t.Helper()
	return s.text(`INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ($1, 'Zimmerli', 'de-CH', $2, $2)
		RETURNING student_id::text`, first, s.now)
}

// year adds a school year with the class *Neu* and returns both IDs.
func (s *suite) year(name, from, to string, released bool) (year, class string) {
	s.t.Helper()
	year = s.text(`INSERT INTO academic_years (name, period, released_at) VALUES ($1, daterange($2::date, $3::date), CASE WHEN $4 THEN $5::timestamptz END)
		RETURNING academic_year_id::text`, name, from, to, released, s.now)
	return year, s.text(`INSERT INTO classes (academic_year_id, name) VALUES ($1::uuid, 'Neu') RETURNING class_id::text`, year)
}

func (s *suite) enter(e schoolyear.Entry) (state schoolyear.State, err error) {
	if e.Source == "" {
		e.Source = schoolyear.Admission
	}
	err = pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		state, err = schoolyear.Enter(context.Background(), tx, s.now, s.actor, e)
		return err
	})
	return state, err
}

func (s *suite) mustEnter(want schoolyear.State, e schoolyear.Entry) {
	s.t.Helper()
	if got, err := s.enter(e); err != nil || got != want {
		s.t.Fatalf("Enter: state %d, %v; want %d", got, err, want)
	}
}

const (
	enrolments = `SELECT coalesce(string_agg(active_period::text || ' ' || grade || ' ' || c.name || ' ' || coalesce(u.last_name, '-'), ', '), '')
		FROM student_enrollments e JOIN classes c USING (class_id) LEFT JOIN users u ON u.user_id = e.coach_user_id WHERE student_id = $1::uuid`
	entries = `SELECT coalesce(string_agg(first_day::text || ' ' || grade || ' ' || coalesce(c.name, '-') || ' v' || row_version, ', '), '')
		FROM student_entries LEFT JOIN classes c USING (class_id) WHERE student_id = $1::uuid`
	trail = `SELECT count(*)::text FROM admin_audit_log WHERE action = 'STUDENT_ENTERS' AND subject_id = $1::uuid`
)

// UJ-08.S4 (Go side): where an entry goes follows from the year of its first day.
func TestEnter(t *testing.T) {
	first := date(2027, 8, 16)
	for _, c := range []struct {
		name     string
		year     string // "", "preparation" or "released"
		class    bool
		first    time.Time
		want     schoolyear.State
		enrolled string
		waits    string
	}{
		{"the year does not exist yet", "", false, first, schoolyear.Waiting, "", "2027-08-16 1 - v1"},
		{"the year is in preparation", "preparation", true, first, schoolyear.Waiting, "", "2027-08-16 1 Neu v1"},
		{"released, with a class", "released", true, first, schoolyear.Enrolled, "[2027-08-16,2028-07-08) 1 Neu Lang", ""},
		{"released, without a class", "released", false, first, schoolyear.Waiting, "", "2027-08-16 1 - v1"},
		{"later in a released year", "released", true, date(2027, 10, 25), schoolyear.Enrolled, "[2027-10-25,2028-07-08) 1 Neu Lang", ""},
		{"between two years, the next one is released", "released", true, date(2027, 7, 20), schoolyear.Enrolled, "[2027-08-16,2028-07-08) 1 Neu Lang", ""},
		{"between two years, the next one is in preparation", "preparation", true, date(2027, 7, 20), schoolyear.Waiting, "", "2027-07-20 1 Neu v1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSuite(t)
			class := ""
			if c.year != "" {
				if _, class = s.year("2027/28", "2027-08-16", "2028-07-08", c.year == "released"); !c.class {
					class = ""
				}
			}
			id := s.child("Noa")
			e := schoolyear.Entry{StudentID: id, FirstDay: c.first, Grade: 1, ClassID: class, CoachUserID: s.text(`SELECT user_id::text FROM users WHERE last_name = 'Lang'`)}
			for range 2 { // the same call again changes nothing
				s.mustEnter(c.want, e)
				if got := s.text(enrolments, id); got != c.enrolled {
					t.Errorf("enrolled: %q, want %q", got, c.enrolled)
				}
				if got := s.text(entries, id); got != c.waits {
					t.Errorf("waits: %q, want %q", got, c.waits)
				}
				if got := s.text(trail, id); got != "1" {
					t.Errorf("%s audit rows, want 1", got)
				}
			}
		})
	}
}

// The current year is released, a child who starts in the middle of it is enrolled; a child who waits is moved by another call, and gets her
// enrolment once the year is released and she has a class.
func TestEnter_fromWaitingToEnrolled(t *testing.T) {
	s := newSuite(t)
	basis := s.text(`SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`)
	alma := s.child("Alma")
	s.mustEnter(schoolyear.Enrolled, schoolyear.Entry{StudentID: alma, FirstDay: date(2027, 3, 15), Grade: 5, ClassID: basis, Source: schoolyear.Office})
	if got := s.text(enrolments, alma); got != "[2027-03-15,2027-07-03) 5 Basisstufe -" {
		t.Errorf("Alma: %q", got)
	}

	noa := s.child("Noa")
	e := schoolyear.Entry{StudentID: noa, FirstDay: date(2027, 8, 16), Grade: 1}
	s.mustEnter(schoolyear.Waiting, e)
	year, class := s.year("2027/28", "2027-08-16", "2028-07-08", false)
	e.ClassID, e.Grade = class, 2
	s.mustEnter(schoolyear.Waiting, e)
	if got := s.text(entries, noa); got != "2027-08-16 2 Neu v2" {
		t.Errorf("another call replaces the entry: %q", got)
	}
	s.exec(`UPDATE academic_years SET released_at = $2 WHERE academic_year_id = $1::uuid`, year, s.now)
	s.mustEnter(schoolyear.Enrolled, e)
	if got, left := s.text(enrolments, noa), s.text(entries, noa); got != "[2027-08-16,2028-07-08) 2 Neu -" || left != "" {
		t.Errorf("enrolled %q, still waits %q", got, left)
	}
}

func TestEnter_refuses(t *testing.T) {
	s := newSuite(t)
	_, class := s.year("2027/28", "2027-08-16", "2028-07-08", true)
	basis := s.text(`SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`)
	id, leo := s.child("Noa"), s.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	good := schoolyear.Entry{StudentID: id, FirstDay: date(2027, 8, 16), Grade: 1, ClassID: class, Source: schoolyear.Office}
	for field, change := range map[string]func(e *schoolyear.Entry){
		"student_id": func(e *schoolyear.Entry) { e.StudentID = "Noa" },
		"first_day":  func(e *schoolyear.Entry) { e.FirstDay = date(2027, 1, 10) },
		"grade":      func(e *schoolyear.Entry) { e.Grade = 13 },
		"class_id":   func(e *schoolyear.Entry) { e.ClassID = basis }, // a class of the current year
		"coach_user_id": func(e *schoolyear.Entry) {
			e.CoachUserID = s.text(`SELECT user_id::text FROM users WHERE last_name = 'Brunner'`) // no teacher
		},
		"source": func(e *schoolyear.Entry) { e.Source = "ELSEWHERE" },
	} {
		e := good
		change(&e)
		if _, err := s.enter(e); !errors.Is(err, schoolyear.ErrInvalid{Field: field}) {
			t.Errorf("%s: %v", field, err)
		}
	}
	for _, bad := range []func(e *schoolyear.Entry){
		func(e *schoolyear.Entry) { e.ClassID = "Neu" }, func(e *schoolyear.Entry) { e.CoachUserID = "Lang" }, func(e *schoolyear.Entry) { e.FirstDay = time.Time{} },
	} {
		e := good
		bad(&e)
		if _, err := s.enter(e); err == nil {
			t.Errorf("%+v is accepted", e)
		}
	}
	e := good
	e.StudentID = "00000000-0000-7000-8000-000000000001"
	if _, err := s.enter(e); !errors.Is(err, schoolyear.ErrNotFound) {
		t.Errorf("an unknown child: %v", err)
	}
	// Leo is at the school today: he does not enter it in March.
	e = good
	e.StudentID, e.FirstDay, e.ClassID = leo, date(2027, 3, 1), basis
	if _, err := s.enter(e); !errors.Is(err, schoolyear.ErrAlreadyEnrolled) {
		t.Errorf("a child who is enrolled: %v", err)
	}
	if n := s.text(`SELECT count(*)::text FROM student_entries`); n != "0" {
		t.Errorf("%s entries after refusals", n)
	}
}

// Two people enter the same child at once: she waits once.
func TestEnter_twoAtOnce(t *testing.T) {
	s := newSuite(t)
	id := s.child("Noa")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if state, err := s.enter(schoolyear.Entry{StudentID: id, FirstDay: date(2027, 8, 16), Grade: 1 + i%2}); err != nil || state != schoolyear.Waiting {
				t.Errorf("state %d, %v", state, err)
			}
		})
	}
	wg.Wait()
	if n := s.text(`SELECT count(*)::text FROM student_entries`); n != "1" {
		t.Errorf("%s entries", n)
	}
}

// Who waits and who is enrolled already count together, by level; a child who was at the school before does not enter.
func TestEntering(t *testing.T) {
	s := newSuite(t)
	_, class := s.year("2027/28", "2027-08-16", "2028-07-08", true)
	s.mustEnter(schoolyear.Enrolled, schoolyear.Entry{StudentID: s.child("Noa"), FirstDay: date(2027, 8, 16), Grade: 1, ClassID: class})
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Lio"), FirstDay: date(2027, 8, 16), Grade: 2})
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Ava"), FirstDay: date(2027, 9, 1), Grade: 3})
	s.mustEnter(schoolyear.Waiting, schoolyear.Entry{StudentID: s.child("Ilan"), FirstDay: date(2028, 8, 14), Grade: 1})
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2027-08-16,2028-07-08)', 6, $1::uuid FROM students WHERE first_name = 'Leo'`, class)
	s.exec(`DELETE FROM school_levels WHERE name = 'Primarschule'`)
	got, err := schoolyear.Entering(context.Background(), s.pool, date(2027, 8, 16), date(2028, 7, 8))
	kinder := s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Kindergarten'`)
	if err != nil || len(got) != 2 || got[kinder] != 2 || got[""] != 1 {
		t.Errorf("%v, %v: want 2 in the Kindergarten and 1 without a level", got, err)
	}
}

// The first year of an installation is released from the start and has nothing to prepare; a next year the previous binary creates is in preparation, and
// so is one that a school had before the migration, with its holidays and its classes made then. A year with children in it is none.
//
// @UJ-07.E29
func TestYearReleased(t *testing.T) {
	s := newSuite(t)
	const released = `SELECT coalesce(year_released(academic_year_id)::text, 'null') FROM academic_years WHERE name = $1`
	s.exec(`UPDATE academic_years SET released_at = NULL`)
	if got := s.text(released, "2026/27"); got != "true" {
		t.Errorf("the first year: %s", got)
	}
	if y, ok, err := schoolyear.InPreparation(context.Background(), s.pool); ok || err != nil {
		t.Errorf("the first year has a page of a preparation: %+v %v", y, err)
	}
	next := s.text(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)') RETURNING academic_year_id::text`)
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) VALUES ($1::uuid, 'Herbstferien', '2027-10-11', '2027-10-22')`, next)
	if got := s.text(released, "2027/28"); got != "false" {
		t.Errorf("a next year without a mark: %s", got)
	}
	// The migrations 0510 and 0511 over a school with these two years.
	migrate := func() {
		t.Helper()
		for file, from := range map[string]string{"0510_core_student_entries.sql": "UPDATE academic_years y SET", "0511_core_year_proposal.sql": "SELECT prepare_year(academic_year_id)"} {
			sql, err := migrations.FS.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			_, rest, ok := strings.Cut(string(sql), from)
			statement, _, end := strings.Cut(rest, ";")
			if !ok || !end {
				t.Fatalf("%s has another shape", file)
			}
			s.exec(from + statement)
		}
	}
	migrate()
	state := func(name string) string {
		return s.text(released, name) + " " + s.text(`SELECT count(*)::text FROM classes JOIN academic_years USING (academic_year_id) WHERE academic_years.name = $1`, name)
	}
	if got := state("2026/27") + ", " + state("2027/28"); got != "true 5, false 5" {
		t.Errorf("after the migration, released with how many classes: %s", got)
	}
	if got := s.text(`SELECT name FROM school_holidays WHERE academic_year_id = $1::uuid`, next); got != "Herbstferien" {
		t.Errorf("its holidays: %s", got)
	}
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-08)', 1, class_id FROM classes WHERE academic_year_id = $2::uuid LIMIT 1`, s.child("Noa"), next)
	migrate()
	if got := s.text(released, "2027/28"); got != "true" {
		t.Errorf("a next year with a child in it: %s", got)
	}
}

// Each statement of Enter that fails takes the whole transaction back.
func TestEnter_databaseGone(t *testing.T) {
	s := newSuite(t)
	id := s.child("Noa")
	ctx, cancel := context.WithCancel(context.Background())
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		cancel()
		_, err := schoolyear.Enter(ctx, tx, s.now, s.actor, schoolyear.Entry{StudentID: id, FirstDay: date(2027, 8, 16), Grade: 1, Source: schoolyear.Office})
		return err
	})
	if err == nil {
		t.Error("no error with a cancelled context")
	}
	if _, err := schoolyear.Entering(ctx, s.pool, s.now, s.now); err == nil {
		t.Error("Entering: no error with a cancelled context")
	}
}

// failingTx fails its nth statement and lets the others through.
type failingTx struct {
	pgx.Tx
	n, failAt int
}

type failedRow struct{}

func (failedRow) Scan(...any) error { return errGone }

var errGone = errors.New("the database failed")

func (f *failingTx) next() bool { f.n++; return f.n == f.failAt }

func (f *failingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.next() {
		return failedRow{}
	}
	return f.Tx.QueryRow(ctx, sql, args...)
}

func (f *failingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if f.next() {
		return pgconn.CommandTag{}, errGone
	}
	return f.Tx.Exec(ctx, sql, args...)
}

// Whatever statement fails, the caller hears of it and its transaction writes nothing.
func TestEnter_everyStatementFails(t *testing.T) {
	s := newSuite(t)
	class := s.text(`SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`)
	for _, c := range []struct {
		name       string
		e          schoolyear.Entry
		statements int // without the audit row
	}{
		{"enrolled at once", schoolyear.Entry{FirstDay: date(2027, 2, 1), Grade: 1, ClassID: class, Source: schoolyear.Office}, 6},
		{"waiting", schoolyear.Entry{FirstDay: date(2027, 8, 16), Grade: 1, Source: schoolyear.Office}, 5},
	} {
		c.e.StudentID = s.child("Noa")
		for i := 1; i <= c.statements; i++ {
			err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
				_, err := schoolyear.Enter(context.Background(), &failingTx{Tx: tx, failAt: i}, s.now, s.actor, c.e)
				return err
			})
			if !errors.Is(err, errGone) {
				t.Errorf("%s, statement %d: %v", c.name, i, err)
			}
		}
		if n := s.text(`SELECT ((SELECT count(*) FROM student_entries WHERE student_id = $1::uuid) + (SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid))::text`, c.e.StudentID); n != "0" {
			t.Errorf("%s: %s rows after the failures", c.name, n)
		}
	}
	if got := (schoolyear.ErrInvalid{Field: "grade"}).Error(); got != "schoolyear: invalid grade" {
		t.Error(got)
	}
}

// REQ-CUST-GOV-062: the guardian somebody names is words while the child waits, and becomes a guardian with the enrolment: her account opens again and gets
// the role, and the link holds from that day.
func TestEnter_theGuardianComesWithTheEnrolment(t *testing.T) {
	s := newSuite(t)
	year, class := s.year("2027/28", "2027-08-16", "2028-07-08", false)
	left := s.text(`UPDATE users SET roles = 0, status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE last_name = 'Brunner' RETURNING email::text`)
	accounts := func() string {
		return s.text(`SELECT concat_ws(' ', u.roles, u.status, u.last_name, sg.valid_period::text) FROM users u LEFT JOIN guardians g USING (user_id) LEFT JOIN student_guardians sg USING (guardian_id) WHERE u.email = $1`, left)
	}
	before := accounts()
	e := schoolyear.Entry{StudentID: s.child("Noa"), FirstDay: date(2027, 8, 16), Grade: 1, ClassID: class, Source: schoolyear.Office, Guardian: &schoolyear.Guardian{FirstName: " Vera ", LastName: "Zimmerli", Email: " " + left}}
	s.mustEnter(schoolyear.Waiting, e)
	if got := accounts(); got != before {
		t.Errorf("while she waits: %q, before %q", got, before)
	}
	link := func() error {
		return s.tx(func(ctx context.Context, tx pgx.Tx) error {
			_, _, _, err := people.LinkGuardian(ctx, tx, s.now, date(2027, 1, 11), e.StudentID, people.NewGuardian{FirstName: "Vera", LastName: "Zimmerli", Email: "vera@example.ch", Flags: people.DefaultFlags})
			return err
		})
	}
	if err := link(); !errors.Is(err, people.ErrWaits) {
		t.Errorf("a link while she waits: %v", err)
	}
	guardian := e.Guardian
	for _, g := range []schoolyear.Guardian{{FirstName: "Vera", LastName: "Zimmerli", Email: "vera"}, {LastName: "Zimmerli", Email: left}, {FirstName: "Vera", LastName: "Zimmerli", Email: s.text(`UPDATE users SET roles = roles | 2 WHERE last_name = 'Egli' RETURNING email::text`)}} {
		e.Guardian = &g
		if _, err := s.enter(e); err == nil {
			t.Errorf("%+v is taken as a guardian", g)
		}
	}
	// A later call without a guardian keeps the one who is named; so does a change of the grade.
	e.Guardian, e.Grade = nil, 2
	s.mustEnter(schoolyear.Waiting, e)
	e.Guardian = guardian
	e.Guardian.FirstName = "Verena"
	s.mustEnter(schoolyear.Waiting, e)
	if got := s.text(`SELECT concat_ws(' ', guardian_first_name, guardian_last_name, guardian_email, row_version) FROM student_entries`); got != "Verena Zimmerli "+left+" 3" {
		t.Errorf("the entry: %q", got)
	}
	s.exec(`UPDATE academic_years SET released_at = $2 WHERE academic_year_id = $1::uuid`, year, s.now)
	e.Guardian = nil
	s.mustEnter(schoolyear.Enrolled, e)
	if got := accounts(); got == before || !strings.HasSuffix(got, "[2027-01-11,)") || strings.HasPrefix(got, "0 ") {
		t.Errorf("once she is enrolled: %q", got)
	}
	if n := s.text(`SELECT count(*)::text FROM users WHERE last_name = 'Zimmerli'`); n != "0" {
		t.Errorf("%s new accounts, though the address has one", n)
	}
	s.must(link()) // from now on like for every child
}
