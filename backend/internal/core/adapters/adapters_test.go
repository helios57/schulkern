package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *adapters.Service
	// keys seal the stored files of a dry run; runner runs the job that expires them.
	keys   *crypto.Keys
	runner *jobs.Runner
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := jobs.NewRunner(pool, clk, log)
	svc := adapters.NewService(pool, clk, log, "", nil).WithFieldKeys(keys).Attach(runner)
	return &site{t: t, pool: pool, clock: clk, svc: svc, keys: keys, runner: runner}
}

func (s *site) as(persona string) context.Context {
	s.t.Helper()
	p, _ := seed.ByPersona(persona)
	id := s.str(`SELECT user_id::text FROM users WHERE email = $1`, p.Email)
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: s.openSession(id), Roles: p.Roles})
}

// openSession stores a signed-in session of the account whose second factor was entered now, as a
// sign-in does: committing a roster is a sensitive action and checks its step-up against the session.
func (s *site) openSession(userID string) string {
	s.t.Helper()
	now := s.clock.Now()
	return s.str(`
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation,
		                           method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '15 minutes',
		        sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $2, $2, $2)
		RETURNING session_id::text`, userID, now)
}

func (s *site) str(sql string, args ...any) string {
	s.t.Helper()
	var out string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (s *site) num(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// correctNora corrects Nora's first name locally, as the office does in UJ-17.S5.
func (s *site) correctNora() {
	s.t.Helper()
	id := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	karin := s.str(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email)
	birth := time.Date(2012, 3, 14, 0, 0, 0, 0, time.UTC)
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := people.UpdateStudent(context.Background(), tx, s.clock.Now(), people.Actor{UserID: karin, Roles: seed.Karin.Roles}, id,
			people.StudentChange{FirstName: "Nora", LastName: "Keller", BirthDate: &birth, Email: seed.Nora.Email, Locale: i18n.DeCH,
				Reasons: map[string]string{"first_name": "Schreibweise gemäss Pass"}})
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) dryRun(ctx context.Context, students, staff []byte) *corev1.SyncRun {
	s.t.Helper()
	got, err := s.svc.DryRunRoster(ctx, &corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.GetRun()
}

func (s *site) apply(ctx context.Context, id string) *corev1.SyncRun {
	s.t.Helper()
	got, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: id})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.GetRun()
}

type counts struct{ new, changed, unchanged, missing, errors int32 }

func countsOf(r *corev1.SyncRun) counts {
	return counts{r.GetNewCount(), r.GetChangedCount(), r.GetUnchangedCount(), r.GetMissingCount(), r.GetErrorCount()}
}

// change finds the report's change of a person's field.
func change(r *corev1.SyncRun, name, field string) *corev1.RosterChange {
	for _, c := range r.GetChanges() {
		if c.GetPersonName() == name && c.GetField() == field {
			return c
		}
	}
	return nil
}

// The state of the people the second export touches, to see that a dry run changes nothing.
func (s *site) state() string {
	return s.str(`
		SELECT string_agg(x, '|' ORDER BY x) FROM (
			SELECT s.external_id || ':' || s.first_name || ':' || coalesce(s.birth_date::text, '') || ':' || c.name || ':' ||
			       (s.missing_since IS NOT NULL)::text || ':' || coalesce(s.external_synced_at::text, '') AS x
			FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id)
			UNION ALL SELECT 'users:' || count(*)::text FROM users
			UNION ALL SELECT 'links:' || count(*)::text FROM student_guardians
			UNION ALL SELECT 'enrolments:' || count(*)::text FROM student_enrollments
			UNION ALL SELECT 'overrides:' || string_agg(field || '=' || coalesce(source_value, ''), ',') FROM field_overrides
		) t`)
}

// UJ-17.S12, S13 (Go): the dry run of the second export shows what the commit does and changes
// nothing; the commit applies it in one transaction, keeps the correction, marks Levin and sends
// nothing; committing again changes nothing.
func TestRoster_dryRunAndCommit(t *testing.T) {
	s := newSite(t)
	s.correctNora()
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	before := s.state()
	jobs := s.num(`SELECT count(*) FROM background_jobs`)

	dry := s.dryRun(ctx, students, staff)
	if got := countsOf(dry); got != (counts{0, 3, 57, 1, 1}) || !dry.GetCommittable() || dry.GetStatus() != corev1.SyncRunStatus_SYNC_RUN_STATUS_DRY_RUN {
		t.Fatalf("dry run: %+v, committable %t, %v", got, dry.GetCommittable(), dry.GetStatus())
	}
	if dry.GetStudentsRows() != 55 || dry.GetStaffRows() != 6 || dry.GetCreatedByName() != seed.Karin.Name() || dry.GetAppliedAt() != nil {
		t.Fatalf("rows %d/%d, by %q", dry.GetStudentsRows(), dry.GetStaffRows(), dry.GetCreatedByName())
	}
	if len(dry.GetIssues()) != 1 || dry.GetIssues()[0].GetFile() != "students.csv" || dry.GetIssues()[0].GetLine() != 38 ||
		dry.GetIssues()[0].GetColumn() != "grade" || dry.GetIssues()[0].GetCode() != "grade_missing" || dry.GetIssues()[0].GetExternalId() != "S-1056" {
		t.Fatalf("issues: %v", dry.GetIssues())
	}
	if c := change(dry, "Nora Keller", "class"); c == nil || c.GetBefore() != "OS 7/8" || c.GetAfter() != "OS 8/9" || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_APPLY {
		t.Errorf("Nora's class: %v", c)
	}
	if c := change(dry, "Nora Keller", "first_name"); c == nil || c.GetBefore() != "Nora" || c.GetAfter() != "Norah" ||
		c.GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE || c.GetNote() != "Schreibweise gemäss Pass" {
		t.Errorf("Nora's first name: %v", c)
	}
	if c := change(dry, "Tim Aebi", "birth_date"); c == nil || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_APPLY || c.GetBefore() == c.GetAfter() {
		t.Errorf("Tim's birth date: %v", c)
	}
	if c := change(dry, "Finn Gerber", "guardian2"); c == nil || c.GetBefore() != "" || c.GetAfter() != "Petra Gerber, petra.gerber@example.ch" ||
		c.GetResult() != corev1.RosterResult_ROSTER_RESULT_NEW {
		t.Errorf("Finn's guardian: %v", c)
	}
	if len(dry.GetChanges()) != 4 || dry.GetOverridesKept() != 1 || dry.GetGuardiansCreated() != 1 {
		t.Errorf("%d changes, %d kept, %d guardians", len(dry.GetChanges()), dry.GetOverridesKept(), dry.GetGuardiansCreated())
	}
	if len(dry.GetMissing()) != 1 || dry.GetMissing()[0].GetName() != "Levin Kaufmann" || dry.GetMissing()[0].GetClassName() != "5./6. Klasse" ||
		dry.GetMissing()[0].GetGrade() != 7 || dry.GetMissing()[0].GetKind() != "STUDENT" {
		t.Errorf("missing: %v", dry.GetMissing())
	}
	if len(dry.GetNotInvited()) != 1 || dry.GetNotInvited()[0].GetName() != "Petra Gerber" || dry.GetNotInvited()[0].GetChildName() != "Finn Gerber" {
		t.Errorf("not invited: %v", dry.GetNotInvited())
	}
	if s.state() != before {
		t.Fatal("the dry run changed the people")
	}

	// The commit: one transaction, the report of what it did, who and when.
	s.clock.Advance(2 * time.Minute)
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = ids })
	done := s.apply(ctx, dry.GetId())
	if got := countsOf(done); got != (counts{0, 3, 57, 1, 1}) || done.GetStatus() != corev1.SyncRunStatus_SYNC_RUN_STATUS_APPLIED ||
		done.GetAppliedByName() != seed.Karin.Name() || !done.GetAppliedAt().AsTime().Equal(s.clock.Now()) || len(done.GetIssues()) != 1 {
		t.Fatalf("commit: %+v %v by %q", got, done.GetStatus(), done.GetAppliedByName())
	}
	if got := s.str(`SELECT c.name FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> DATE '2027-01-11'
		JOIN classes c USING (class_id) WHERE s.external_id = 'S-1042'`); got != "OS 8/9" {
		t.Errorf("Nora's class: %s", got)
	}
	// Her old class stays in the history; her own coach stays.
	if n := s.num(`SELECT count(*) FROM student_enrollments e JOIN students s USING (student_id) WHERE s.external_id = 'S-1042'`); n != 2 {
		t.Errorf("Nora has %d enrolments", n)
	}
	if got := s.str(`SELECT u.last_name FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> DATE '2027-01-11'
		JOIN users u ON u.user_id = e.coach_user_id WHERE s.external_id = 'S-1042'`); got != "Meier" {
		t.Errorf("Nora's coach: %s", got)
	}
	if got := s.str(`SELECT first_name || '/' || source_value FROM students s JOIN field_overrides o ON o.entity_id = s.student_id WHERE s.external_id = 'S-1042'`); got != "Nora/Norah" {
		t.Errorf("Nora's correction: %s", got)
	}
	if got := s.str(`SELECT u.status || ':' || sg.custody || sg.academic_view || sg.billing || ':' || g.external_id
		FROM users u JOIN guardians g USING (user_id) JOIN student_guardians sg USING (guardian_id) JOIN students s USING (student_id)
		WHERE u.email = 'petra.gerber@example.ch' AND s.external_id = 'S-1033'`); got != "NOT_INVITED:truetruefalse:petra.gerber@example.ch" {
		t.Errorf("Petra: %s", got)
	}
	// The streams of the people whose facts changed are revised: Nora's own account and her old and
	// new class teacher, Finn's new guardian.
	for _, who := range []string{seed.Nora.Email, "petra.lang@example.ch", "simon.hunziker@example.ch", "petra.gerber@example.ch"} {
		if id := s.str(`SELECT user_id::text FROM users WHERE email = $1`, who); !slices.Contains(facts, id) {
			t.Errorf("%s is not among the changed facts", who)
		}
	}
	if n := s.num(`SELECT count(*) FROM students WHERE external_id = 'S-1019' AND missing_since IS NOT NULL AND birth_date IS NOT NULL`); n != 1 {
		t.Errorf("Levin is not marked: %d", n)
	}
	if n := s.num(`SELECT count(*) FROM students WHERE external_id = 'S-1056'`); n != 0 {
		t.Errorf("the row with the error was imported")
	}
	// A sync tells nobody: no email and no notice leaves (the one job is the expiry of a dry run's
	// files, slice 1A.10).
	if n := s.num(`SELECT count(*) FROM background_jobs WHERE kind <> $1`, adapters.JobExpireFiles); n != jobs {
		t.Errorf("%d jobs were queued", n-jobs)
	}
	// Classes and guardians are not on the kitchen's list.
	const kitchenHeard = `SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.KitchenListChanged' AND scopes = '{kitchen,care}' AND length(payload) = 0`
	if n := s.num(kitchenHeard); n != 0 {
		t.Errorf("the kitchen heard of %d changes it does not show", n)
	}
	if n := s.num(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.PeopleChanged'`); n == 0 {
		t.Error("the office's pages were not told")
	}

	// Committing the same run again answers with its report and changes nothing.
	after := s.state()
	again := s.apply(ctx, dry.GetId())
	if again.GetAppliedByName() != seed.Karin.Name() || countsOf(again) != countsOf(done) || s.state() != after {
		t.Fatal("a second commit of the run changed something")
	}
	latest, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{})
	if err != nil || latest.GetRun().GetId() != dry.GetId() || len(latest.GetRun().GetIssues()) != 1 {
		t.Fatalf("latest: %v, %v", latest, err)
	}

	// UJ-17.E5 (the sync is repeatable): the same files again change nothing and keep the same
	// problem and missing row.
	second := s.dryRun(ctx, students, staff)
	if got := countsOf(second); got != (counts{0, 0, 60, 1, 1}) || second.GetOverridesKept() != 1 {
		t.Fatalf("second dry run: %+v, kept %d", got, second.GetOverridesKept())
	}
	if len(second.GetIssues()) != 1 || second.GetIssues()[0].GetLine() != 38 || len(second.GetMissing()) != 1 ||
		second.GetMissing()[0].GetName() != "Levin Kaufmann" || second.GetGuardiansCreated() != 0 || len(second.GetNotInvited()) != 0 {
		t.Fatalf("second dry run: issues %v, missing %v, %d guardians", second.GetIssues(), second.GetMissing(), second.GetGuardiansCreated())
	}
	// Only the kept correction is listed, as a correction that stands.
	if len(second.GetChanges()) != 1 || second.GetChanges()[0].GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE {
		t.Fatalf("second dry run changes: %v", second.GetChanges())
	}
	// The record of what the people are: every row and its version, the accounts and the links.
	records := func() string {
		return s.str(`SELECT concat_ws('|',
			(SELECT string_agg(student_id::text || ':' || row_version || ':' || updated_at, ',' ORDER BY student_id) FROM students),
			(SELECT string_agg(guardian_id::text || ':' || row_version || ':' || updated_at, ',' ORDER BY guardian_id) FROM guardians),
			(SELECT string_agg(user_id::text || ':' || status || ':' || roles || ':' || updated_at, ',' ORDER BY user_id) FROM users),
			(SELECT string_agg(student_id::text || guardian_id::text || valid_period::text, ',' ORDER BY 1) FROM student_guardians),
			(SELECT count(*) FROM classes), (SELECT count(*) FROM households), (SELECT count(*) FROM field_overrides))`)
	}
	kept := records()
	// Only the run itself is announced: to the office by its ID, to the open lists of the children without any.
	const aboutPeople = `SELECT count(*) FROM domain_events WHERE entity_id <> $1::uuid AND type <> 'schulkern.core.v1.ContactListsChanged'`
	studentEvents := s.num(aboutPeople, second.GetId())
	s.clock.Advance(time.Minute)
	s.apply(ctx, second.GetId())
	if records() != kept {
		t.Fatal("the second commit changed a person")
	}
	if n := s.num(aboutPeople, second.GetId()); n != studentEvents {
		t.Errorf("the second commit announced %d changed students", n-studentEvents)
	}
	// A name that the source changes is on the open list of the kitchen; the event names nobody.
	if _, err := s.pool.Exec(ctx, `UPDATE students SET last_name = 'Anders' WHERE external_id = 'S-1011'`); err != nil {
		t.Fatal(err)
	}
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if n := s.num(kitchenHeard); n != 1 {
		t.Errorf("the kitchen heard %d times of one changed name", n)
	}
}

// A commit on an installation that has lost its field keys is FAILED_PRECONDITION "no_field_keys" like a dry run, never
// INTERNAL: the files of the run are sealed with them.
func TestRoster_applyWithoutFieldKeys(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	run := s.dryRun(ctx, students, staff)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bare := adapters.NewService(s.pool, s.clock, log, "", nil)
	if _, err := bare.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "no_field_keys" {
		t.Fatalf("apply without keys: %v", err)
	}
}

// UJ-17.E2 (Go): both files are needed; a file without a required column is named and nothing can
// be committed.
func TestRoster_filesAndHeaders(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	for _, req := range []*corev1.DryRunRosterRequest{{StudentsCsv: students}, {StaffCsv: staff}} {
		if _, err := s.svc.DryRunRoster(ctx, req); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "files" {
			t.Errorf("one file: %v", err)
		}
	}
	big := bytes.Repeat([]byte("x"), adapters.MaxFileBytes+1)
	if _, err := s.svc.DryRunRoster(ctx, &corev1.DryRunRosterRequest{StudentsCsv: big, StaffCsv: staff}); status.Convert(err).Message() != "too_large" {
		t.Errorf("too large: %v", err)
	}
	// staff.csv without its first column.
	var cut []string
	for _, line := range strings.Split(strings.TrimSuffix(string(staff), "\n"), "\n") {
		_, rest, _ := strings.Cut(line, ";")
		cut = append(cut, rest)
	}
	before := s.state()
	run := s.dryRun(ctx, students, []byte(strings.Join(cut, "\n")+"\n"))
	if run.GetCommittable() || len(run.GetIssues()) != 2 {
		t.Fatalf("committable %t, issues %v", run.GetCommittable(), run.GetIssues())
	}
	if i := run.GetIssues()[1]; i.GetFile() != "staff.csv" || i.GetLine() != 1 || i.GetColumn() != "external_id" || i.GetCode() != "missing_column" {
		t.Errorf("the missing column: %v", i)
	}
	// A file that cannot be read marks nobody of its kind as missing.
	for _, m := range run.GetMissing() {
		if m.GetKind() == "STAFF" {
			t.Errorf("%s is missing", m.GetName())
		}
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("commit: %v", err)
	}
	if s.state() != before {
		t.Fatal("something changed")
	}
	// Not UTF-8: the file is named, nothing can be committed.
	latin := s.dryRun(ctx, []byte("external_id;first_name\nS-1;J\xe9r\xf4me\n"), staff)
	if latin.GetCommittable() || latin.GetIssues()[0].GetCode() != "encoding" {
		t.Errorf("latin-1: %v", latin.GetIssues())
	}
	empty := s.dryRun(ctx, []byte("\xef\xbb\xbf"), staff)
	if empty.GetCommittable() || empty.GetIssues()[0].GetCode() != "missing_column" {
		t.Errorf("empty: %v", empty.GetIssues())
	}
}

// UJ-17.E3 (Go): a student missing from the files keeps everything and carries the mark until the
// files hold him again.
func TestRoster_missingComesBack(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	levin := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1019'`)
	if s.num(`SELECT count(*) FROM student_guardians WHERE student_id = $1::uuid`, levin) != 2 {
		t.Fatal("Levin lost his guardians")
	}
	s.clock.Advance(24 * time.Hour)
	// A later sync that still misses him keeps the first day of the mark.
	since := s.str(`SELECT missing_since::text FROM students WHERE student_id = $1::uuid`, levin)
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if s.str(`SELECT missing_since::text FROM students WHERE student_id = $1::uuid`, levin) != since {
		t.Fatal("the mark moved")
	}

	var row string
	for i, p := range seed.Pupils {
		if p.ExternalID == "S-1019" {
			from, _, _ := seed.SchoolYear(seed.FixtureStart())
			row = strings.Join([]string{p.ExternalID, p.FirstName, p.LastName, p.BirthDate(from, i).Format(time.DateOnly), "7", p.Class, "",
				"Nicole", "Kaufmann", "nicole.kaufmann@example.ch", "Peter", "Kaufmann", "peter.kaufmann@example.ch"}, ";")
		}
	}
	back := s.dryRun(ctx, append(slices.Clone(students), []byte(row+"\n")...), staff)
	if c := change(back, "Levin Kaufmann", "missing"); c == nil || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_BACK || back.GetMissingCount() != 0 || back.GetChangedCount() != 1 {
		t.Fatalf("back: %v, %+v", c, countsOf(back))
	}
	s.apply(ctx, back.GetId())
	if n := s.num(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND missing_since IS NULL`, levin); n != 1 {
		t.Fatal("the mark stayed")
	}
	p, err := people.Get(context.Background(), s.pool, time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC), levin)
	if err != nil || p.MissingSince != nil {
		t.Fatalf("%v, %v", p.MissingSince, err)
	}
}

// UJ-17.E4 (Go): a student added by hand has no external ID; the sync neither changes him nor lists
// him as missing.
func TestRoster_manualRecordsAreNotTouched(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	class := s.str(`SELECT class_id::text FROM classes WHERE name = 'OS 8/9'`)
	var milan string
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		var err error
		milan, err = people.AddStudent(context.Background(), tx, s.clock.Now(), people.NewStudent{FirstName: "Milan", LastName: "Kovac", Locale: i18n.DeCH,
			Enrolment: people.Enrolment{From: time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 7, 3, 0, 0, 0, 0, time.UTC), Grade: 11, ClassID: class}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	students, staff := seed.RosterFiles()
	run := s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	for _, m := range run.GetMissing() {
		if m.GetPersonId() == milan {
			t.Fatal("Milan is listed as missing")
		}
	}
	if n := s.num(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND missing_since IS NULL AND external_synced_at IS NULL AND row_version = 1`, milan); n != 1 {
		t.Fatal("Milan was touched")
	}
}

// Day-1 import shapes: new students, guardians and staff, the comma, a BOM, a skipped column and
// every problem of a row by file, line and column.
func TestRoster_newPeopleAndProblems(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	header := "\xef\xbb\xbfexternal_id,first_name,last_name,birth_date,grade,class,guardian1_first_name,guardian1_last_name,guardian1_email," +
		"guardian2_first_name,guardian2_last_name,guardian2_email,password\n"
	students := header + strings.Join([]string{
		"S-2001,Aline,Neu,2015-04-01,6,Neue Klasse,Bea,Neu,bea.neu@example.ch,,,,geheim", // line 2: new, new class, new guardian
		"S-2002,Bruno,Neu,2013-02-01,9,Neue Klasse,,,bea.neu@example.ch,,,,",             // 3: the same guardian, linked once
		"S-2003,Carla,Falsch,2013-02-30,13,OS 7/8,,,,,,,",                                // 4: date and grade
		"S-2004,Dora,Falsch,,x,,,,nora.keller@example.ch,Eva,,kein-mail,",                // 5: grade, class, student account, email
		"S-2001,Aline,Doppelt,2015-04-01,6,Neue Klasse,,,,,,,",                           // 6: duplicate
		",Ohne,Id,2015-04-01,6,Neue Klasse,,,,,,,",                                       // 7: no ID
		"S-2005,Fritz,Unbekannt,2015-04-01,6,Neue Klasse,,,fritz.papa@example.ch,,,,",    // 8: unknown guardian without a name
		"S-2006,Zu,Kurz", // 9: too few fields
		"S-2007,Gina,Ohne,2015-04-01,6,Neue Klasse,Gabi,,,,,,", // 10: a guardian name without an email
	}, "\n") + "\n"
	staff := "external_id,first_name,last_name,email,roles,class\n" + strings.Join([]string{
		"P-201,Hanna,Neu,hanna.neu@example.ch,teacher|secretary,Neue Klasse", // line 2: new staff, class teacher of the new class
		"P-202,Ivo,Admin,ivo.admin@example.ch,school_admin,",                 // 3: a role a file may not grant
		"P-203,Jon,Belegt,karin.tobler@example.ch,teacher,",                  // 4: the address of an account
		"P-204,,,,,", // 5: everything missing
		"P-101,Miriam,Hofer-Neu,miriam.hofer@example.ch,teacher,3./4. Klasse", // 6: a new name and a class
	}, "\n") + "\n"
	run := s.dryRun(ctx, []byte(students), []byte(staff))
	type key struct {
		file string
		line int32
		col  string
		code string
	}
	var got []key
	for _, i := range run.GetIssues() {
		got = append(got, key{i.GetFile(), i.GetLine(), i.GetColumn(), i.GetCode()})
	}
	for _, want := range []key{
		{"students.csv", 4, "birth_date", "date_invalid"}, {"students.csv", 4, "grade", "grade_invalid"},
		{"students.csv", 5, "grade", "grade_invalid"}, {"students.csv", 5, "class", "value_missing"},
		{"students.csv", 5, "guardian1_email", "email_taken"}, {"students.csv", 5, "guardian2_email", "email_invalid"},
		{"students.csv", 6, "external_id", "duplicate_id"}, {"students.csv", 7, "external_id", "value_missing"},
		{"students.csv", 8, "guardian1_first_name", "value_missing"}, {"students.csv", 9, "", "columns"},
		{"students.csv", 10, "guardian1_email", "value_missing"},
		{"staff.csv", 3, "roles", "roles_invalid"}, {"staff.csv", 4, "email", "email_taken"}, {"staff.csv", 5, "first_name", "value_missing"},
		{"staff.csv", 5, "email", "value_missing"}, {"staff.csv", 5, "roles", "roles_invalid"},
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing problem %v in %v", want, got)
		}
	}
	if !slices.Equal(run.GetIgnoredColumns(), []string{"students.csv:password"}) {
		t.Errorf("ignored: %v", run.GetIgnoredColumns())
	}
	if run.GetNewCount() != 3 || run.GetChangedCount() != 1 || run.GetErrorCount() != 10 || run.GetGuardiansCreated() != 1 || !run.GetCommittable() {
		t.Errorf("%+v, guardians %d", countsOf(run), run.GetGuardiansCreated())
	}
	// Every other student and teacher of the roster is missing from these files.
	if run.GetMissingCount() != 55+5 {
		t.Errorf("missing %d", run.GetMissingCount())
	}
	if c := change(run, "Miriam Hofer", "last_name"); c == nil || c.GetAfter() != "Hofer-Neu" {
		t.Errorf("Miriam: %v", c)
	}

	done := s.apply(ctx, run.GetId())
	if countsOf(done) != countsOf(run) {
		t.Errorf("commit %+v, dry run %+v", countsOf(done), countsOf(run))
	}
	if got := s.str(`SELECT string_agg(s.first_name || ':' || c.name || ':' || e.grade, ',' ORDER BY s.first_name)
		FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id) WHERE s.external_id LIKE 'S-20%'`); got != "Aline:Neue Klasse:6,Bruno:Neue Klasse:9" {
		t.Errorf("new students: %s", got)
	}
	if n := s.num(`SELECT count(*) FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u USING (user_id) WHERE u.email = 'bea.neu@example.ch'`); n != 2 {
		t.Errorf("Bea has %d links", n)
	}
	if got := s.str(`SELECT u.roles::text || ':' || u.status || ':' || c.name FROM users u JOIN classes c ON c.class_teacher_user_id = u.user_id WHERE u.external_id = 'P-201'`); got != "12:NOT_INVITED:Neue Klasse" {
		t.Errorf("Hanna: %s", got)
	}
	if got := s.str(`SELECT u.last_name || ':' || string_agg(c.name, ',' ORDER BY c.name) FROM users u JOIN classes c ON c.class_teacher_user_id = u.user_id WHERE u.external_id = 'P-101' GROUP BY u.last_name`); got != "Hofer-Neu:3./4. Klasse,Basisstufe" {
		t.Errorf("Miriam: %s", got)
	}
	if n := s.num(`SELECT count(*) FROM users WHERE external_id = 'P-104' AND missing_since IS NOT NULL`); n != 1 {
		t.Error("Lukas is not marked as missing")
	}
	// A staff member back in the file loses the mark.
	back := s.dryRun(ctx, []byte(students), []byte(staff+"P-104,Lukas,Meier,lukas.meier@example.ch,teacher,\n"))
	if c := change(back, "Lukas Meier", "missing"); c == nil || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_BACK {
		t.Fatalf("Lukas: %v", back.GetChanges())
	}
	s.apply(ctx, back.GetId())
	if n := s.num(`SELECT count(*) FROM users WHERE external_id = 'P-104' AND missing_since IS NULL`); n != 1 {
		t.Error("Lukas is still marked")
	}
}

// The commit of a day-1 import before the school year begins enrols from the year's first day.
func TestRoster_beforeTheSchoolYear(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	s.clock.Set(time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC))
	students := strings.Join(adapters.StudentColumns, ";") + "\nS-3001;Lou;Sommer;2016-01-01;5;Basisstufe;;;;;;;\n"
	staff := strings.Join(adapters.StaffColumns, ";") + "\n"
	run := s.apply(ctx, s.dryRun(ctx, []byte(students), []byte(staff)).GetId())
	if run.GetNewCount() != 1 {
		t.Fatalf("%+v %v", countsOf(run), run.GetIssues())
	}
	if got := s.str(`SELECT lower(e.active_period)::text FROM students s JOIN student_enrollments e USING (student_id) WHERE s.external_id = 'S-3001'`); got != "2026-08-17" {
		t.Errorf("enrolled from %s", got)
	}
}

// Who may run it, and unknown runs.
func TestRoster_callsAndRuns(t *testing.T) {
	s := newSite(t)
	students, staff := seed.RosterFiles()
	if _, err := s.svc.DryRunRoster(context.Background(), &corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("dry run without a session: %v", err)
	}
	if _, err := s.svc.ApplyRoster(context.Background(), &corev1.ApplyRosterRequest{RunId: "x"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("commit without a session: %v", err)
	}
	ctx := s.as("UP-09")
	for _, id := range []string{"x", "0190a3c4-0000-7000-8000-000000000000"} {
		if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: id}); status.Code(err) != codes.NotFound {
			t.Errorf("commit %s: %v", id, err)
		}
		if _, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{RunId: id}); status.Code(err) != codes.NotFound {
			t.Errorf("get %s: %v", id, err)
		}
	}
	none, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{})
	if err != nil || none.GetRun() != nil {
		t.Fatalf("no run yet: %v, %v", none, err)
	}
	// A newer dry run of the same person replaces her older one.
	first := s.dryRun(ctx, students, staff)
	second := s.dryRun(ctx, students, staff)
	if _, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{RunId: first.GetId()}); status.Code(err) != codes.NotFound {
		t.Errorf("the first dry run: %v", err)
	}
	got, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{RunId: second.GetId()})
	if err != nil || got.GetRun().GetStatus() != corev1.SyncRunStatus_SYNC_RUN_STATUS_DRY_RUN {
		t.Fatalf("%v, %v", got, err)
	}
}

// Two commits of the same run at once: one applies, the other answers with its report.
func TestRoster_concurrentCommits(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	run := s.dryRun(ctx, students, staff)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatal(errs)
	}
	if n := s.num(`SELECT count(*) FROM users WHERE email = 'petra.gerber@example.ch'`); n != 1 {
		t.Fatalf("%d accounts", n)
	}
}

// On the public demo every address of the files must be on the demo's mail domain.
func TestRoster_demoMailDomain(t *testing.T) {
	s := newSite(t)
	svc := adapters.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "demo.example.org", nil).WithFieldKeys(s.keys)
	students, staff := seed.RosterFiles()
	got, err := svc.DryRunRoster(s.as("UP-09"), &corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff})
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]int{}
	for _, i := range got.GetRun().GetIssues() {
		codes[i.GetCode()]++
	}
	if codes["mail_domain"] == 0 {
		t.Fatalf("issues: %v", codes)
	}
}

// Without its database every call answers INTERNAL and logs no name.
func TestRoster_databaseDown(t *testing.T) {
	s := newSite(t)
	var log bytes.Buffer
	s.svc = adapters.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(&log, nil)), "", nil)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	s.pool.Close()
	for name, call := range map[string]func() error{
		"DryRunRoster": func() error {
			_, err := s.svc.DryRunRoster(ctx, &corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff})
			return err
		},
		"ApplyRoster": func() error {
			_, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: "0190a3c4-0000-7000-8000-000000000000"})
			return err
		},
		"GetSyncRun latest": func() error { _, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{}); return err },
		"GetSyncRun": func() error {
			_, err := s.svc.GetSyncRun(ctx, &corev1.GetSyncRunRequest{RunId: "0190a3c4-0000-7000-8000-000000000000"})
			return err
		},
	} {
		if err := call(); status.Code(err) != codes.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
	if strings.Contains(log.String(), "Keller") || !strings.Contains(log.String(), "adapters:") {
		t.Errorf("log: %s", log.String())
	}
}

// UJ-17.E6 (Go, the secretary's scope): adding staff and linking guardians are the school admin's. In
// the secretary's sync such rows are problems (needs_admin) and nothing of them is written.
func TestRoster_secretaryNeedsTheAdminForStaffAndLinks(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	students, staff := seed.RosterFiles()
	extra := "S-2001;Aline;Neu;2015-04-01;6;Basisstufe;;Bea;Neu;bea.neu@example.ch;;;\n" + // a new student with a guardian
		"S-2002;Bruno;Neu;2015-04-01;6;Basisstufe;;;;;;;\n" + // a new student without one
		"S-1001;Ben;Aeschlimann;2020-01-01;2;Basisstufe;;Daniela;Aeschlimann;daniela.aeschlimann@example.ch;Andrea;Brunner;andrea.brunner@example.ch\n"
	students = append(slices.Clone(students), []byte(extra)...)
	staff = append(slices.Clone(staff), []byte("P-201;Hanna;Neu;hanna.neu@example.ch;teacher;\n")...)
	run := s.dryRun(ctx, students, staff)
	var got []string
	for _, i := range run.GetIssues() {
		if i.GetCode() == "needs_admin" {
			got = append(got, i.GetExternalId()+":"+i.GetColumn())
		}
	}
	want := []string{"S-1033:guardian2_email", "S-1056:guardian1_email", "S-2001:guardian1_email", "S-1001:guardian2_email", "P-201:external_id"}
	if !slices.Equal(got, want) {
		t.Fatalf("needs_admin: %v", got)
	}
	users := s.num(`SELECT count(*) FROM users`)
	done := s.apply(ctx, run.GetId())
	if done.GetNewCount() != 1 || s.num(`SELECT count(*) FROM users`) != users {
		t.Fatalf("new %d; accounts %d → %d", done.GetNewCount(), users, s.num(`SELECT count(*) FROM users`))
	}
	if s.num(`SELECT count(*) FROM students WHERE external_id IN ('S-2001', 'S-2002')`) != 1 {
		t.Fatal("the student with a guardian was imported")
	}
	// Nora's class change needs no school admin.
	if got := s.str(`SELECT c.name FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> DATE '2027-01-11'
		JOIN classes c USING (class_id) WHERE s.external_id = 'S-1042'`); got != "OS 8/9" {
		t.Errorf("Nora's class: %s", got)
	}
}

// A row with the wrong number of fields counts as in the file by its external_id, wherever that
// column stands: its person is not missing.
func TestRoster_malformedRowKeepsItsPerson(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	cols := slices.Clone(adapters.StudentColumns)
	cols[0], cols[1] = cols[1], cols[0] // first_name;external_id;…
	file := strings.Join(cols, ";") + "\nLevin;S-1019;Kaufmann\n"
	for _, line := range strings.Split(strings.TrimSpace(string(students)), "\n")[1:] {
		f := strings.Split(line, ";")
		f[0], f[1] = f[1], f[0]
		file += strings.Join(f, ";") + "\n"
	}
	run := s.dryRun(ctx, []byte(file), staff)
	if run.GetMissingCount() != 0 || run.GetIssues()[0].GetCode() != "columns" || run.GetIssues()[0].GetExternalId() != "S-1019" {
		t.Fatalf("missing %d, issues %v", run.GetMissingCount(), run.GetIssues())
	}
}

// UJ-17.S16 (Go): an address the mail server refused and the office corrected stays corrected
// through the next sync: the files still name the old address, which is read as the guardian's (no
// second guardian), and the student's corrected address is kept.
func TestRoster_correctedRefusedAddressesStay(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	karin := people.Actor{UserID: s.str(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email), Roles: seed.Karin.Roles}
	besim := s.str(`SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'besim.berisha@example.ch'`)
	luca := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1031'`)
	for _, c := range []struct{ id, email string }{{besim, "b.berisha@example.ch"}, {luca, "luca.b@example.ch"}} {
		err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
			var userID string
			if err := tx.QueryRow(bg, `SELECT coalesce((SELECT user_id::text FROM guardians WHERE guardian_id = $1::uuid),
				(SELECT user_id::text FROM students WHERE student_id = $1::uuid))`, c.id).Scan(&userID); err != nil {
				return err
			}
			// The mail server refused the address of the invitation.
			if err := people.MarkUndeliverable(bg, tx, s.clock.Now(), userID); err != nil {
				return err
			}
			_, err := people.CorrectEmail(bg, tx, s.clock.Now(), karin, c.id, c.email)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := s.num(`SELECT count(*) FROM field_overrides WHERE field = 'email' AND reason = $1
		AND ((entity = 'GUARDIAN' AND entity_id = $2::uuid AND source_value = 'besim.berisha@example.ch')
		  OR (entity = 'STUDENT' AND entity_id = $3::uuid AND source_value = 'luca.bianchi@example.ch'))`, people.ReasonRefused, besim, luca); n != 2 {
		t.Fatalf("%d corrections stored", n)
	}
	guardians, users := s.num(`SELECT count(*) FROM guardians`), s.num(`SELECT count(*) FROM users`)

	students, staff := seed.RosterFiles()
	dry := s.dryRun(ctx, students, staff)
	if c := change(dry, "Sofia Berisha", "guardian1"); c != nil {
		t.Errorf("the dry run links a guardian to Sofia: %v", c)
	}
	if c := change(dry, "Sofia Berisha", "guardian2"); c != nil {
		t.Errorf("the dry run links a guardian to Sofia: %v", c)
	}
	s.apply(ctx, dry.GetId())
	if got := s.num(`SELECT count(*) FROM guardians`); got != guardians+1 {
		// The second export adds Petra Gerber, and nobody else.
		t.Errorf("%d guardians after the sync, want %d", got, guardians+1)
	}
	if got := s.num(`SELECT count(*) FROM users WHERE email = 'besim.berisha@example.ch'`); got != 0 {
		t.Errorf("the refused address is back: %d accounts", got)
	}
	if got := s.str(`SELECT u.email::text FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = $1::uuid`, besim); got != "b.berisha@example.ch" {
		t.Errorf("Besim's address: %s", got)
	}
	if got := s.str(`SELECT coalesce(email::text, '') FROM students WHERE student_id = $1::uuid`, luca); got != "luca.b@example.ch" {
		t.Errorf("Luca's address: %s", got)
	}
	if got := s.num(`SELECT count(*) FROM users`); got != users+1 {
		t.Errorf("%d accounts after the sync, want %d", got, users+1)
	}
}

// A student whose enrolment starts today and who is moved by a sync the same day: the enrolment is
// changed in place, so the old class teacher is told through the sync's own list of facts.
func TestRoster_sameDayMoveTellsTheOldClassTeacher(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	// The first sync settles the staff, so the second one changes nothing but Nora's class.
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	oldTeacher := s.str(`SELECT u.user_id::text FROM users u JOIN classes c ON c.class_teacher_user_id = u.user_id WHERE c.name = 'OS 8/9'`)
	if _, err := s.pool.Exec(context.Background(), `
		UPDATE student_enrollments SET active_period = daterange(DATE '2027-01-11', upper(active_period))
		WHERE active_period @> DATE '2027-01-11' AND student_id = (SELECT student_id FROM students WHERE external_id = 'S-1042')`); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(students), "\n") {
		if strings.HasPrefix(l, "S-1042;") {
			l = strings.Replace(l, "OS 8/9", "OS 7/8", 1)
		}
		lines = append(lines, l)
	}
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = ids })
	run := s.apply(ctx, s.dryRun(ctx, []byte(strings.Join(lines, "\n")), staff).GetId())
	if run.GetChangedCount() != 1 {
		t.Fatalf("%+v", countsOf(run))
	}
	if got := s.str(`SELECT c.name FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> DATE '2027-01-11'
		JOIN classes c USING (class_id) WHERE s.external_id = 'S-1042'`); got != "OS 7/8" {
		t.Fatalf("Nora's class: %s", got)
	}
	if !slices.Contains(facts, oldTeacher) {
		t.Errorf("the old class teacher %s is not in the facts %v", oldTeacher, facts)
	}
}

// contacts hears of the people whose place on a list may have changed.
type contacts struct {
	of  []string
	err error
}

func (c *contacts) PhonesChanged(context.Context, pgx.Tx, time.Time, string) error { return nil }

func (c *contacts) PeopleChanged(_ context.Context, _ pgx.Tx, _ time.Time, ids ...string) error {
	c.of = append(c.of, ids...)
	return c.err
}

// A sync that moves a child to another class tells the features that show guardians to each other (REQ-CUST-COMM-017), in its transaction:
// when one of them fails, nothing is committed.
func TestRoster_aMoveIsToldToTheFeatures(t *testing.T) {
	s := newSite(t)
	heard := &contacts{}
	hooks := &people.Hooks{}
	hooks.AddContacts(heard)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.svc = adapters.NewService(s.pool, s.clock, log, "", hooks).WithFieldKeys(s.keys).Attach(jobs.NewRunner(s.pool, s.clock, log))
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	heard.of = nil
	var lines []string
	for _, l := range strings.Split(string(students), "\n") {
		if strings.HasPrefix(l, "S-1042;") {
			l = strings.Replace(l, "OS 8/9", "OS 7/8", 1)
		}
		lines = append(lines, l)
	}
	run := s.dryRun(ctx, []byte(strings.Join(lines, "\n")), staff).GetId()
	heard.err = errors.New("down")
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run}); err == nil {
		t.Error("an error is swallowed")
	}
	heard.err, heard.of = nil, nil
	s.apply(ctx, run)
	if nora := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`); !slices.Equal(heard.of, []string{nora}) {
		t.Errorf("heard of %v, not of %s", heard.of, nora)
	}
}

// Committing a roster is a sensitive action (REQ-TECH-SEC-010): new staff get the roles of the file,
// so a second factor 25 minutes old is refused with STEP_UP_REQUIRED and nothing is written; after the
// code the retry with the same run commits.
func TestRoster_applyNeedsTheStepUpAndTheRetryCommits(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	p, _ := session.PrincipalFrom(ctx)
	if _, err := s.pool.Exec(bg, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`,
		p.UserID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	students := "external_id,first_name,last_name,birth_date,grade,class,guardian1_first_name,guardian1_last_name,guardian1_email," +
		"guardian2_first_name,guardian2_last_name,guardian2_email,password\n"
	run := s.dryRun(ctx, []byte(students), []byte("external_id,first_name,last_name,email,roles,class\nP-301,Tina,Neu,tina.neu@example.ch,teacher|secretary,\n"))
	s.clock.Advance(25 * time.Minute)
	_, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()})
	if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != auth.StepUpRequired {
		t.Fatalf("a second factor 25 minutes old: %v", err)
	}
	if got := s.str(`SELECT status FROM sync_runs WHERE run_id = $1::uuid`, run.GetId()); got == "APPLIED" {
		t.Fatal("the run was committed without the step-up")
	}
	if n := s.num(`SELECT count(*) FROM users WHERE email = 'tina.neu@example.ch'`); n != 0 {
		t.Fatal("staff were created without the step-up")
	}
	if _, err := s.pool.Exec(bg, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, p.SessionID, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); err != nil {
		t.Fatalf("the same run after the step-up: %v", err)
	}
	if got := s.str(`SELECT status FROM sync_runs WHERE run_id = $1::uuid`, run.GetId()); got != "APPLIED" {
		t.Fatalf("the run is %s after the retry", got)
	}
	if n := s.num(`SELECT count(*) FROM users WHERE email = 'tina.neu@example.ch' AND roles & $1 <> 0`, int32(authz.RoleSecretary)); n != 1 {
		t.Fatal("the new staff member was not created with her roles")
	}
}

// A roster commit locks every account it may write in one statement in key order, once the addresses of
// the files are known: also a hand-made staff member (Elena Rossi) whose address a student row names as a guardian (it
// links her as a guardian at the end of the commit). While another transaction holds that teacher's row,
// the commit waits there and holds no account that comes after hers in the order (the holder's NOWAIT
// probe of the later accounts succeeds); locked late, it would have held them all already.
func TestRoster_applyLocksTheAccountsOfTheFilesInKeyOrder(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	teacher := s.str(`SELECT user_id::text FROM users WHERE email = $1 AND external_source IS DISTINCT FROM $2`, seed.Elena.Email, people.SourceRoster)
	email := s.str(`SELECT email::text FROM users WHERE user_id = $1::uuid`, teacher)
	// The probe's accounts: those of the commit's lock set that come after the teacher's (the roster's staff).
	const later = `SELECT 1 FROM users WHERE user_id > $1::uuid AND external_source = $2`
	if n := s.num(`SELECT count(*) FROM (`+later+`) x`, teacher, people.SourceRoster); n == 0 {
		t.Fatal("no account of the lock set comes after the teacher's: the probe could not fail")
	}
	students := "external_id,first_name,last_name,birth_date,grade,class,guardian1_first_name,guardian1_last_name,guardian1_email," +
		"guardian2_first_name,guardian2_last_name,guardian2_email,password\n" +
		"S-9001,Neu,Kind,2015-04-01,6,Neue Klasse," + "Tea,Cher," + email + ",,,,\n"
	staff := "external_id,first_name,last_name,email,roles,class\n"
	run := s.dryRun(ctx, []byte(students), []byte(staff))
	if !run.GetCommittable() {
		t.Fatalf("the dry run is not committable: %v", run.GetIssues())
	}
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, teacher); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()})
		done <- err
	}()
	testfx.Eventually(t, "the commit waits for the teacher's row", func() bool {
		return s.num(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
	})
	if _, err := tx.Exec(bg, later+` FOR UPDATE NOWAIT`, teacher, people.SourceRoster); err != nil {
		t.Fatalf("the commit already held an account after the teacher's: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the commit: %v", err)
	}
	if n := s.num(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, teacher, int32(authz.RoleGuardian)); n != 1 {
		t.Fatal("the teacher was not linked as a guardian")
	}
}

// A corrected address that appears while the commit waits for its accounts names an account it did not
// lock: the commit answers ABORTED (a conflict), writes nothing, and the same run goes through when
// it is sent again.
func TestRoster_applyRefusesAnAliasThatAppearedWhileItLocked(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	email := s.str(`SELECT email::text FROM users WHERE email = $1`, seed.Elena.Email)
	students := "external_id,first_name,last_name,birth_date,grade,class,guardian1_first_name,guardian1_last_name,guardian1_email," +
		"guardian2_first_name,guardian2_last_name,guardian2_email,password\n" +
		"S-9002,Neu,Kind,2015-04-01,6,Neue Klasse,Elena,Rossi," + email + ",,,,\n"
	run := s.dryRun(ctx, []byte(students), []byte("external_id,first_name,last_name,email,roles,class\n"))
	if !run.GetCommittable() {
		t.Fatalf("the dry run is not committable: %v", run.GetIssues())
	}
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM users WHERE email = $1 FOR NO KEY UPDATE`, email); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()})
		done <- err
	}()
	testfx.Eventually(t, "the commit waits for the account's row", func() bool {
		return s.num(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
	})
	// The office corrects a guardian's refused address meanwhile.
	if _, err := tx.Exec(bg, `
		INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_at)
		SELECT 'GUARDIAN', g.guardian_id, 'email', 'alt@example.ch', 'Adresse korrigiert', $2
		FROM guardians g JOIN users u USING (user_id) WHERE u.email = $1`, seed.Mirjam.Email, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; status.Code(err) != codes.Aborted {
		t.Fatalf("the commit after a new alias: %v", err)
	}
	if got := s.str(`SELECT status FROM sync_runs WHERE run_id = $1::uuid`, run.GetId()); got == "APPLIED" {
		t.Fatal("the run was applied")
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); err != nil {
		t.Fatalf("the same run again: %v", err)
	}
}

// UJ-17.S74 (Go), ADR-24: a changed label never changes a roster run. After a sync the school gives
// grades own labels: the next dry run shows no change, and a real change of a grade is reported with
// the numbers, never with a label.
func TestRoster_ownGradeLabelsChangeNothingAndTheReportKeepsNumbers(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if _, err := s.pool.Exec(context.Background(),
		`INSERT INTO grade_labels (grade, label) VALUES (2, 'Basisjahr'), (3, '1H'), (9, '7. Klasse'), (10, '8. Klasse')`); err != nil {
		t.Fatal(err)
	}
	again := s.dryRun(ctx, students, staff)
	if len(again.GetChanges()) != 0 || again.GetChangedCount() != 0 || len(again.GetIssues()) != 1 {
		t.Fatalf("after a label change: %d changes, %d changed, issues %v", len(again.GetChanges()), again.GetChangedCount(), again.GetIssues())
	}
	// S-1001 moves from grade 2 to 3: the report names the numbers.
	lines := strings.Split(string(students), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "S-1001;") {
			f := strings.Split(l, ";")
			f[4] = "3"
			lines[i] = strings.Join(f, ";")
		}
	}
	moved := s.dryRun(ctx, []byte(strings.Join(lines, "\n")), staff)
	if c := change(moved, "Ben Aeschlimann", "grade"); c == nil || c.GetBefore() != "2" || c.GetAfter() != "3" {
		t.Fatalf("the grade change keeps numbers: %v", c)
	}
}

// saveClass is the school admin's SaveClass of the settings (slice 1D.17), through the service's own function.
func (s *site) saveClass(in people.ClassSave) {
	s.t.Helper()
	karin := s.str(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email)
	now := s.clock.Now()
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := people.SaveClass(context.Background(), tx, now, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
			people.Actor{UserID: karin, Roles: seed.Karin.Roles}, in, notify.NewBatch(karin, now))
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// UJ-17.S73, E48 (Go): the sync finds a renamed class by the name of its files, creates no class, keeps the name and
// the class teacher the school set, lists both as kept corrections and tells nobody.
func TestRoster_keepsTheRenamedClassAndItsTeacher(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	os89 := s.str(`SELECT class_id::text FROM classes WHERE name = 'OS 8/9'`)
	simon := s.str(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	s.saveClass(people.ClassSave{ID: os89, ClassFields: people.ClassFields{Name: "Oberstufe 2", TeacherID: simon}})
	classes := s.num(`SELECT count(*) FROM classes`)
	notices := s.num(`SELECT count(*) FROM notifications`)

	dry := s.dryRun(ctx, students, staff)
	var moved, kept *corev1.RosterChange
	for _, c := range dry.GetChanges() {
		switch {
		case c.GetField() == "class" && c.GetAfter() == "Oberstufe 2":
			moved = c
		case c.GetField() == "class_name":
			kept = c
		}
	}
	if moved == nil || moved.GetBefore() != "OS 7/8" || moved.GetResult() != corev1.RosterResult_ROSTER_RESULT_APPLY {
		t.Fatalf("Nora's class change: %v", moved)
	}
	if kept == nil || kept.GetBefore() != "Oberstufe 2" || kept.GetAfter() != "OS 8/9" || kept.GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE {
		t.Fatalf("the kept class name: %v", kept)
	}
	if dry.GetOverridesKept() != 1 {
		t.Fatalf("kept %d", dry.GetOverridesKept())
	}
	s.apply(ctx, dry.GetId())
	if s.num(`SELECT count(*) FROM classes`) != classes || s.str(`SELECT name FROM classes WHERE class_id = $1::uuid`, os89) != "Oberstufe 2" {
		t.Fatal("the commit created a class or reset the name")
	}
	if got := s.str(`SELECT string_agg(c.name, ',') FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id)
		WHERE s.external_id = 'S-1042' AND e.active_period @> DATE '2027-01-11'`); got != "Oberstufe 2" {
		t.Fatalf("Nora is in %s", got)
	}
	// A second run changes nothing in the classes and keeps the same exception.
	again := s.dryRun(ctx, students, staff)
	if change(again, "Oberstufe 2", "class_name") == nil {
		t.Fatal("the kept name is not listed again")
	}

	// The class teacher the school set stands: the file still names Simon Hunziker.
	petra := s.str(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	s.saveClass(people.ClassSave{ID: os89, ClassFields: people.ClassFields{Name: "Oberstufe 2", TeacherID: petra}})
	notices = s.num(`SELECT count(*) FROM notifications`)
	dry = s.dryRun(ctx, students, staff)
	teacher := change(dry, "Oberstufe 2", "class_teacher")
	if teacher == nil || teacher.GetBefore() != "Petra Lang" || teacher.GetAfter() != "Simon Hunziker" ||
		teacher.GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE {
		t.Fatalf("the kept class teacher: %v", teacher)
	}
	s.apply(ctx, dry.GetId())
	if s.str(`SELECT class_teacher_user_id::text FROM classes WHERE class_id = $1::uuid`, os89) != petra {
		t.Fatal("the commit changed the class teacher")
	}
	if s.num(`SELECT count(*) FROM notifications`) != notices {
		t.Fatal("the sync told somebody")
	}
	// A class the school created by hand is the import's once the files name it.
	s.saveClass(people.ClassSave{ClassFields: people.ClassFields{Name: "Werkgruppe"}})
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND NOT from_import`) != 1 {
		t.Fatal("a class by hand is the import's before any file names it")
	}
}

// The class teacher the school set stands, and the file now names a person who is new in it: the dry run lists the kept
// correction, the commit creates her and the correction learns her as the source's value.
func TestRoster_keptClassTeacherLearnsANewPerson(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	os89 := s.str(`SELECT class_id::text FROM classes WHERE name = 'OS 8/9'`)
	simon := s.str(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	petra := s.str(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	s.saveClass(people.ClassSave{ID: os89, ClassFields: people.ClassFields{Name: "OS 8/9", TeacherID: simon}})
	s.saveClass(people.ClassSave{ID: os89, ClassFields: people.ClassFields{Name: "OS 8/9", TeacherID: petra}})
	lines := strings.Split(strings.TrimRight(string(staff), "\n"), "\n")
	for i, l := range lines {
		if strings.Contains(l, ";Hunziker;") {
			lines[i] = strings.TrimSuffix(l, "OS 8/9")
		}
	}
	lines = append(lines, "T-9001;Nina;Neu;nina.neu@example.ch;teacher;OS 8/9")
	staff = []byte(strings.Join(lines, "\n") + "\n")
	dry := s.dryRun(ctx, students, staff)
	if c := change(dry, "OS 8/9", "class_teacher"); c == nil || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE || c.GetAfter() != "Nina Neu" {
		t.Fatalf("the kept class teacher: %v", c)
	}
	s.apply(ctx, dry.GetId())
	nina := s.str(`SELECT user_id::text FROM users WHERE email = 'nina.neu@example.ch'`)
	if s.str(`SELECT class_teacher_user_id::text FROM classes WHERE class_id = $1::uuid`, os89) != petra {
		t.Fatal("the commit changed the class teacher")
	}
	if got := s.str(`SELECT source_value FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'class_teacher'`, os89); got != nina {
		t.Fatalf("the correction's source value is %q, want the new person %q", got, nina)
	}
}

// UJ-17.S73 (Go): the files bring a new class under the name the school gave another class: that row is a sync issue,
// the commit is not lost and the other rows go through.
func TestRoster_newClassUnderALocalNameIsAnIssue(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	os89 := s.str(`SELECT class_id::text FROM classes WHERE name = 'OS 8/9'`)
	simon := s.str(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	s.saveClass(people.ClassSave{ID: os89, ClassFields: people.ClassFields{Name: "Oberstufe 2", TeacherID: simon}})
	lines := strings.Split(strings.TrimRight(string(students), "\n"), "\n")
	lines = append(lines, "S-3001;Lou;Sommer;2016-01-01;5;Oberstufe 2;;;;;;;")
	dry := s.dryRun(ctx, []byte(strings.Join(lines, "\n")+"\n"), staff)
	found := false
	for _, i := range dry.GetIssues() {
		found = found || (i.GetCode() == "class_name_taken" && i.GetExternalId() == "S-3001")
	}
	if !found {
		t.Fatalf("issues: %v", dry.GetIssues())
	}
	s.apply(ctx, dry.GetId())
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Oberstufe 2'`) != 1 || s.num(`SELECT count(*) FROM students WHERE external_id = 'S-3001'`) != 0 {
		t.Fatal("the row was taken or a class was created")
	}
}

// UJ-17.E51 (Go): an archived class stays archived while only staff.csv names it; a row of students.csv restores it,
// the restoring run takes no class teacher from staff.csv, a later run applies it again, and the sync tells nobody.
func TestRoster_archivedClassComesBackOnlyThroughStudents(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	students, staff := seed.RosterFiles()
	s.saveClass(people.ClassSave{ClassFields: people.ClassFields{Name: "Werkgruppe"}})
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET archived_at = $1 WHERE name = 'Werkgruppe'`, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	staffWith := []byte(strings.Replace(string(staff), "P-102;Ruth;Ammann;ruth.ammann@example.ch;teacher;", "P-102;Ruth;Ammann;ruth.ammann@example.ch;teacher;Werkgruppe", 1))
	if string(staffWith) == string(staff) {
		t.Fatal("the staff file has no row of Ruth Ammann without a class")
	}
	// The files of the second export are taken first, so the next runs differ only in the class.
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	notices := s.num(`SELECT count(*) FROM notifications`)
	audits := s.num(`SELECT count(*) FROM admin_audit_log`)

	// Only staff.csv names the class: it stays archived, without a class teacher.
	dry := s.dryRun(ctx, students, staffWith)
	if c := change(dry, "Werkgruppe", "class_archived"); c == nil || change(dry, "Werkgruppe", "class_restored") != nil {
		t.Fatalf("the notice of an archived class: %v", dry.GetChanges())
	}
	if dry.GetNewCount() != 0 || dry.GetChangedCount() != 0 || len(dry.GetChanges()) != 1 {
		t.Fatalf("the staff.csv-only run changes people: %v", dry.GetChanges())
	}
	sameNumbers(t, dry, s.apply(ctx, dry.GetId()))
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND archived_at IS NOT NULL AND class_teacher_user_id IS NULL`) != 1 {
		t.Fatal("the class was restored or got a class teacher")
	}

	// students.csv puts Tim Aebi into it: restored, no class teacher, listed beside Tim's class change.
	moved := []byte(strings.Replace(string(students), "S-1036;Tim;Aebi;2013-09-22;9;OS 7/8;", "S-1036;Tim;Aebi;2013-09-22;9;Werkgruppe;", 1))
	dry = s.dryRun(ctx, moved, staffWith)
	if c := change(dry, "Tim Aebi", "class"); c == nil || c.GetBefore() != "OS 7/8" || c.GetAfter() != "Werkgruppe" {
		t.Fatalf("Tim's class change: %v", c)
	}
	if change(dry, "Werkgruppe", "class_restored") == nil || change(dry, "Werkgruppe", "class_restored_teacher") == nil {
		t.Fatalf("the restore and its notice: %v", dry.GetChanges())
	}
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND archived_at IS NOT NULL`) != 1 {
		t.Fatal("a dry run restored the class")
	}
	done := s.apply(ctx, dry.GetId())
	sameNumbers(t, dry, done)
	if change(done, "Werkgruppe", "class_restored") == nil {
		t.Fatal("the stored report does not name the restore")
	}
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND archived_at IS NULL AND class_teacher_user_id IS NULL`) != 1 {
		t.Fatal("the class is archived or has a class teacher")
	}
	if s.num(`SELECT count(*) FROM notifications`) != notices || s.num(`SELECT count(*) FROM admin_audit_log`) != audits {
		t.Fatal("the sync told somebody or wrote an audit row")
	}

	// A later run applies staff.csv as usual.
	again := s.dryRun(ctx, moved, staffWith)
	if change(again, "Werkgruppe", "class_restored") != nil || change(again, "Werkgruppe", "class_archived") != nil {
		t.Fatalf("a second run lists a restore: %v", again.GetChanges())
	}
	sameNumbers(t, again, s.apply(ctx, again.GetId()))
	if s.num(`SELECT count(*) FROM classes c JOIN users u ON u.user_id = c.class_teacher_user_id
		WHERE c.name = 'Werkgruppe' AND u.last_name = 'Ammann'`) != 1 {
		t.Fatal("the later run did not apply staff.csv")
	}
}

// UJ-11.S49 (Go): the file still names somebody who left: nothing of her changes, she gets no class and is not reported as
// missing without a row; her address on a new row leads to her page. No class goes to a teacher whose account is locked.
func TestRoster_somebodyWhoLeft(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	students, staff := seed.RosterFiles()
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	ruth := s.str(`SELECT user_id::text FROM users WHERE email = 'ruth.ammann@example.ch'`)
	s.saveClass(people.ClassSave{Name: "Werkgruppe"})
	with := func(row string) []byte {
		out := strings.Replace(string(staff), "P-102;Ruth;Ammann;ruth.ammann@example.ch;teacher;", row, 1)
		if out == string(staff) {
			t.Fatal("the staff file has no row of Ruth Ammann without a class")
		}
		return []byte(out)
	}
	if _, err := s.pool.Exec(bg, `UPDATE users SET status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE user_id = $1::uuid`, ruth); err != nil {
		t.Fatal(err)
	}
	// code is the problem of the staff file; the student file of the fixture has one of its own.
	code := func(r *corev1.SyncRun) string {
		for _, i := range r.GetIssues() {
			if i.GetFile() == "staff.csv" {
				return i.GetCode()
			}
		}
		return ""
	}
	named := with("P-102;Ruth;Ammann;ruth.ammann@example.ch;teacher;Werkgruppe")
	dry := s.dryRun(ctx, students, named)
	if change(dry, "Ruth Ammann", "class_teacher_unavailable") == nil {
		t.Fatalf("a locked teacher: %v", dry.GetChanges())
	}
	sameNumbers(t, dry, s.apply(ctx, dry.GetId()))
	if n := s.num(`SELECT count(*) FROM classes WHERE class_teacher_user_id = $1::uuid`, ruth); n != 0 {
		t.Fatal("a class went to a locked account")
	}

	if _, err := s.pool.Exec(bg, `UPDATE users SET roles = 0 WHERE user_id = $1::uuid`, ruth); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version) VALUES ($1::uuid, '2027-01-08', 'DONE', $2, $2, 1)`, ruth, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	dry = s.dryRun(ctx, students, with("P-102;Ruth;Anders;ruth.ammann@example.ch;teacher;Werkgruppe"))
	if c := change(dry, "Ruth Ammann", "left"); c == nil || code(dry) != "" {
		t.Fatalf("somebody who left: %v, %v", dry.GetChanges(), dry.GetIssues())
	}
	sameNumbers(t, dry, s.apply(ctx, dry.GetId()))
	if got := s.str(`SELECT last_name || ':' || roles || ':' || status FROM users WHERE user_id = $1::uuid`, ruth); got != "Ammann:0:LOCKED" {
		t.Fatalf("the file changed her: %s", got)
	}
	dry = s.dryRun(ctx, students, with("P-999;Ruth;Ammann;ruth.ammann@example.ch;teacher;"))
	if code(dry) != "email_left" {
		t.Fatalf("her address on a new row: %v", dry.GetIssues())
	}
	for _, m := range dry.GetMissing() {
		if m.GetPersonId() == ruth {
			t.Error("somebody who left is reported as missing")
		}
	}
}

// UJ-17.E51 (Go): a class that students.csv brings back comes without a class teacher who has left since, and the report says so.
func TestRoster_restoredClassWithoutATeacherWhoLeft(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	students, staff := seed.RosterFiles()
	s.saveClass(people.ClassSave{Name: "Werkgruppe"})
	for _, sql := range []string{
		`UPDATE classes SET archived_at = '2027-01-10T08:00:00Z', class_teacher_user_id = (SELECT user_id FROM users WHERE email = 'ruth.ammann@example.ch') WHERE name = 'Werkgruppe'`,
		`UPDATE users SET roles = 0, status = 'LOCKED' WHERE email = 'ruth.ammann@example.ch'`,
	} {
		if _, err := s.pool.Exec(bg, sql); err != nil {
			t.Fatal(err)
		}
	}
	moved := []byte(strings.Replace(string(students), "S-1036;Tim;Aebi;2013-09-22;9;OS 7/8;", "S-1036;Tim;Aebi;2013-09-22;9;Werkgruppe;", 1))
	dry := s.dryRun(ctx, moved, staff)
	if change(dry, "Ruth Ammann", "class_teacher_unavailable") == nil || change(dry, "Werkgruppe", "class_restored") == nil {
		t.Fatalf("the report: %v", dry.GetChanges())
	}
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND class_teacher_user_id IS NULL`) != 0 {
		t.Fatal("a dry run changed the class")
	}
	sameNumbers(t, dry, s.apply(ctx, dry.GetId()))
	if s.num(`SELECT count(*) FROM classes WHERE name = 'Werkgruppe' AND archived_at IS NULL AND class_teacher_user_id IS NULL`) != 1 {
		t.Fatal("the class came back with somebody who left")
	}
}

// sameNumbers: the dry run and its commit report the same counts and the same changes.
func sameNumbers(t *testing.T, dry, done *corev1.SyncRun) {
	t.Helper()
	if dry.GetNewCount() != done.GetNewCount() || dry.GetChangedCount() != done.GetChangedCount() ||
		dry.GetUnchangedCount() != done.GetUnchangedCount() || dry.GetOverridesKept() != done.GetOverridesKept() {
		t.Fatalf("dry run %d/%d/%d/%d, commit %d/%d/%d/%d", dry.GetNewCount(), dry.GetChangedCount(), dry.GetUnchangedCount(), dry.GetOverridesKept(),
			done.GetNewCount(), done.GetChangedCount(), done.GetUnchangedCount(), done.GetOverridesKept())
	}
	if len(dry.GetChanges()) != len(done.GetChanges()) {
		t.Fatalf("changes: %d in the dry run, %d in the commit", len(dry.GetChanges()), len(done.GetChanges()))
	}
	for i, c := range dry.GetChanges() {
		d := done.GetChanges()[i]
		if c.GetPersonName() != d.GetPersonName() || c.GetField() != d.GetField() || c.GetBefore() != d.GetBefore() ||
			c.GetAfter() != d.GetAfter() || c.GetResult() != d.GetResult() {
			t.Fatalf("change %d: %v, commit %v", i, c, d)
		}
	}
}

// REQ-CUST-GOV-069: the grade and class the office gave a student by hand survive the sync, each on its own; the correction learns what the source says, and
// in the next school year the source gives her class again.
func TestRoster_keepsTheClassByHand(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	students, staff := seed.RosterFiles()
	nora := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	class := s.str(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse'`)
	karin := people.Actor{UserID: s.str(`SELECT user_id::text FROM users WHERE email = $1`, seed.Karin.Email), Roles: seed.Karin.Roles}
	grade := s.num(`SELECT grade FROM student_enrollments WHERE student_id = $1::uuid`, nora)
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		batch := notify.NewBatch(karin.UserID, s.clock.Now())
		if _, err := people.ChangeClass(bg, tx, s.clock.Now(), testfx.FixtureStart(), karin, nora, people.ClassChange{Grade: grade, ClassID: class, Reason: "Probe"}, batch); err != nil {
			return err
		}
		return batch.Close(bg, tx)
	}); err != nil {
		t.Fatal(err)
	}
	where := func() string {
		return s.str(`SELECT e.grade || ' ' || c.name || coalesce(' ' || (SELECT source_value FROM field_overrides WHERE entity_id = e.student_id AND field = 'class'), '') FROM student_enrollments e JOIN classes c USING (class_id)
			WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`, nora, s.clock.Now().Format(time.DateOnly))
	}
	run := s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if c := change(run, "Norah Keller", "class"); c.GetResult() != corev1.RosterResult_ROSTER_RESULT_KEEP_OVERRIDE || c.GetNote() != "Probe" || where() != strconv.Itoa(grade)+" 3./4. Klasse OS 8/9" {
		t.Fatalf("%v, %s", c, where())
	}
	// The source has another grade and class: the grade is applied, the class is only noted.
	moved := []byte(replaceField(replaceField(string(students), "S-1042", 4, strconv.Itoa(grade+1)), "S-1042", 5, "5./6. Klasse"))
	s.apply(ctx, s.dryRun(ctx, moved, staff).GetId())
	if where() != strconv.Itoa(grade+1)+" 3./4. Klasse 5./6. Klasse" {
		t.Fatal(where())
	}
	// The next school year has its own classes: what the office chose in the old one no longer holds.
	for _, sql := range []string{`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`} {
		if _, err := s.pool.Exec(bg, sql); err != nil {
			t.Fatal(err)
		}
	}
	s.clock.Set(time.Date(2027, 8, 20, 8, 0, 0, 0, time.UTC))
	ctx = s.as("UP-09")
	s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if got := where(); !strings.HasPrefix(got, strconv.Itoa(grade)+" OS 8/9") {
		t.Fatalf("in the next year: %s", got)
	}
}

// The source catches up with what the office changed by hand, first with the grade, then with the class: each correction can be removed, whether the other
// one has caught up or not. Where nothing differs any more only the correction goes: her enrolment stays and nobody is told.
func TestRoster_removesACorrectionTheSourceCaughtUpWith(t *testing.T) {
	for _, c := range []struct{ name, grade, class string }{{"both", "11", "5./6. Klasse"}, {"the grade alone", "11", "OS 8/9"}} {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			ctx := s.as("UP-09")
			office := people.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "")
			nora, class := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`), s.str(`SELECT class_id::text FROM classes WHERE name = '5./6. Klasse'`)
			if _, err := office.SetStudentClass(ctx, &corev1.SetStudentClassRequest{IdempotencyKey: uuid.NewV7().String(), StudentId: nora, Grade: 11, ClassId: class, Reason: "Probe"}); err != nil {
				t.Fatal(err)
			}
			students, staff := seed.RosterFiles()
			s.apply(ctx, s.dryRun(ctx, []byte(replaceField(replaceField(string(students), "S-1042", 4, c.grade), "S-1042", 5, c.class)), staff).GetId())
			enrolment := func() string {
				return s.str(`SELECT string_agg(grade || c.name || active_period::text, ',' ORDER BY active_period) FROM student_enrollments JOIN classes c USING (class_id) WHERE student_id = $1::uuid`, nora)
			}
			was, told := enrolment(), s.num(`SELECT count(*) FROM notifications`)
			remove := func(field string) {
				t.Helper()
				if _, err := office.RemoveCorrection(ctx, &corev1.RemoveCorrectionRequest{IdempotencyKey: uuid.NewV7().String(), Id: nora, Field: field}); err != nil {
					t.Fatal(field, err)
				}
				if n := s.num(`SELECT count(*) FROM field_overrides WHERE entity_id = $1::uuid AND field = $2`, nora, field); n != 0 {
					t.Errorf("the correction of the %s stays", field)
				}
				if n := s.num(`SELECT count(*) FROM admin_audit_log WHERE action = 'CORRECTION_REMOVED' AND subject_id = $1::uuid AND field = $2`, nora, field); n != 1 {
					t.Errorf("%d audit rows of the %s", n, field)
				}
			}
			remove("grade")
			if enrolment() != was || s.num(`SELECT count(*) FROM notifications`) != told {
				t.Errorf("the grade was the same, and yet: %s, before %s", enrolment(), was)
			}
			remove("class")
			if same := enrolment() == was && s.num(`SELECT count(*) FROM notifications`) == told; same != (c.class == "5./6. Klasse") {
				t.Errorf("the class of the source is %s: %s, before %s", c.class, enrolment(), was)
			}
			if got := s.str(`SELECT e.grade || ' ' || c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`, nora, s.clock.Now().Format(time.DateOnly)); got != "11 "+c.class {
				t.Errorf("she is in %s", got)
			}
		})
	}
}
