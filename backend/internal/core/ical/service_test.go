package ical_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The calendar service on a clone (slice 2E.2; UJ-15.S19, UJ-16.S14, UJ-11.S11): the deny rows per persona, the token, the renewal,
// the family prefix and the rights of the family calendar. The source is a stub that counts what it was asked.

type stub struct {
	mu       sync.Mutex
	students []string
	teachers []string
}

func (s *stub) StudentEvents(_ context.Context, _ ical.DB, _ ical.Asked, id string) ([]ical.Event, error) {
	s.mu.Lock()
	s.students = append(s.students, id)
	s.mu.Unlock()
	return []ical.Event{{UID: "u-" + id, Summary: "Modul", Location: "Raum", Start: day(10), End: day(11)}}, nil
}

func (s *stub) TeacherEvents(_ context.Context, _ ical.DB, _ ical.Asked, id string) ([]ical.Event, error) {
	s.mu.Lock()
	s.teachers = append(s.teachers, id)
	s.mu.Unlock()
	return []ical.Event{{UID: "t-" + id, Summary: "Angebot", Start: day(8), End: day(9)}}, nil
}

func (*stub) Live() []string { return []string{"stub.Changed"} }

func day(h int) time.Time { return time.Date(2026, time.October, 27, h, 0, 0, 0, clock.Zurich) }

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *ical.Service
	src  *stub
	clk  *clocktest.FakeClock
}

func newSite(t *testing.T, withSource bool) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, time.October, 6, 10, 0, 0, 0, clock.Zurich))
	s := &site{t: t, pool: pool, src: &stub{}, clk: clk}
	sources := &ical.Sources{}
	if withSource {
		sources.Add(s.src)
	}
	s.svc = ical.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), sources)
	return s
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

// noSession is the session of a principal the tests make without a sign-in: an ID that no session has.
const noSession = "00000000-0000-7000-8000-000000000001"

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: noSession, Roles: authz.Role(roles)})
}

// guardian is a guardian user with the students she is linked to today, by first name.
func (s *site) guardian() (user string, children []string) {
	s.t.Helper()
	user = s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id)
		WHERE sg.academic_view AND NOT sg.info_only GROUP BY g.user_id HAVING count(*) >= 1 ORDER BY count(*) DESC, g.user_id LIMIT 1`)
	rows, err := s.pool.Query(context.Background(), `SELECT st.first_name FROM students st JOIN student_guardians sg USING (student_id)
		JOIN guardians g USING (guardian_id) WHERE g.user_id = $1::uuid AND sg.academic_view AND NOT sg.info_only ORDER BY st.first_name, st.student_id`, user)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			s.t.Fatal(err)
		}
		children = append(children, n)
	}
	return user, children
}

func (s *site) feeds(ctx context.Context) []*accountv1.CalendarFeed {
	s.t.Helper()
	got, err := s.svc.ListCalendarFeeds(ctx, &accountv1.ListCalendarFeedsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Feeds
}

func code(err error) codes.Code { return status.Code(err) }

func fileOf(path string) string { return strings.TrimPrefix(path, ical.Path) }

// Each persona has the calendars of her relations and no other: a student her own, a guardian the family's, a teacher hers, the office none.
func TestFeeds_everyPersonaHasOnlyHerOwnKinds(t *testing.T) {
	s := newSite(t, true)
	student := s.as(s.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) WHERE u.status = 'ACTIVE' ORDER BY s.user_id LIMIT 1`))
	guardianID, kids := s.guardian()
	guardian := s.as(guardianID)
	teacher := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), int32(authz.Office)))
	secretary := s.as(s.id(`SELECT user_id::text FROM users WHERE roles = $1 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary)))

	kindsOf := func(ctx context.Context) []accountv1.CalendarKind {
		var out []accountv1.CalendarKind
		for _, f := range s.feeds(ctx) {
			out = append(out, f.Kind)
		}
		return out
	}
	if got := kindsOf(student); len(got) != 1 || got[0] != accountv1.CalendarKind_CALENDAR_KIND_STUDENT {
		t.Errorf("student: %v", got)
	}
	if got := kindsOf(guardian); len(got) != 1 || got[0] != accountv1.CalendarKind_CALENDAR_KIND_FAMILY {
		t.Errorf("guardian: %v", got)
	}
	if f := s.feeds(guardian)[0]; len(f.Children) != len(kids) || f.Active {
		t.Errorf("the family names %v, want %v, and has no link yet", f.Children, kids)
	}
	if got := kindsOf(teacher); len(got) != 1 || got[0] != accountv1.CalendarKind_CALENDAR_KIND_TEACHER {
		t.Errorf("teacher: %v", got)
	}
	// Everyone who works at the school has its dates (REQ-CUST-COMM-020).
	if got := kindsOf(secretary); len(got) != 1 || got[0] != accountv1.CalendarKind_CALENDAR_KIND_TEACHER {
		t.Errorf("secretary: %v", got)
	}

	// Deny rows: a kind the person does not have is PERMISSION_DENIED in every call, and a kind that is not set INVALID_ARGUMENT.
	for name, c := range map[string]struct {
		ctx  context.Context
		kind accountv1.CalendarKind
	}{
		"student asks for the family's":   {student, accountv1.CalendarKind_CALENDAR_KIND_FAMILY},
		"student asks for a teacher's":    {student, accountv1.CalendarKind_CALENDAR_KIND_TEACHER},
		"guardian asks for the student":   {guardian, accountv1.CalendarKind_CALENDAR_KIND_STUDENT},
		"guardian asks for a teacher's":   {guardian, accountv1.CalendarKind_CALENDAR_KIND_TEACHER},
		"teacher asks for the family's":   {teacher, accountv1.CalendarKind_CALENDAR_KIND_FAMILY},
		"secretary asks for the family's": {secretary, accountv1.CalendarKind_CALENDAR_KIND_FAMILY},
	} {
		if _, err := s.svc.ExportCalendar(c.ctx, &accountv1.ExportCalendarRequest{Kind: c.kind}); code(err) != codes.PermissionDenied {
			t.Errorf("%s, file: %v", name, err)
		}
		if _, err := s.svc.CreateCalendarFeed(c.ctx, &accountv1.CreateCalendarFeedRequest{Kind: c.kind}); code(err) != codes.PermissionDenied {
			t.Errorf("%s, create: %v", name, err)
		}
		if _, err := s.svc.RenewCalendarFeed(c.ctx, &accountv1.RenewCalendarFeedRequest{Kind: c.kind}); code(err) != codes.PermissionDenied {
			t.Errorf("%s, renew: %v", name, err)
		}
	}
	if _, err := s.svc.ExportCalendar(student, &accountv1.ExportCalendarRequest{}); code(err) != codes.InvalidArgument {
		t.Errorf("no kind: %v", err)
	}
	// No session, and a key, never get in.
	if _, err := s.svc.ListCalendarFeeds(context.Background(), &accountv1.ListCalendarFeedsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	viaKey := session.WithPrincipal(context.Background(), session.Principal{UserID: "x", APIKeyID: "k", Roles: authz.RoleTeacher})
	if _, err := s.svc.ExportCalendar(viaKey, &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER}); code(err) != codes.PermissionDenied {
		t.Errorf("key: %v", err)
	}
}

// UJ-15.S19: the link is a secret that is stored only as a hash, renewing kills the old one at once, and each person has her own.
func TestFeed_createRenewAndFetch(t *testing.T) {
	s := newSite(t, true)
	ctx := context.Background()
	studentID := s.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) WHERE u.status = 'ACTIVE' ORDER BY s.user_id LIMIT 1`)
	student := s.as(studentID)
	studentRow := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, studentID)
	kind := accountv1.CalendarKind_CALENDAR_KIND_STUDENT

	if _, err := s.svc.RenewCalendarFeed(student, &accountv1.RenewCalendarFeedRequest{Kind: kind}); code(err) != codes.NotFound {
		t.Fatalf("renewing a feed that does not exist: %v", err)
	}
	made, err := s.svc.CreateCalendarFeed(student, &accountv1.CreateCalendarFeedRequest{Kind: kind})
	if err != nil || !made.Feed.Active || made.Feed.Since == nil || !strings.HasPrefix(made.Path, ical.Path) || !strings.HasSuffix(made.Path, ".ics") {
		t.Fatalf("create: %v %v", made, err)
	}
	if len(fileOf(made.Path)) != 43+len(".ics") {
		t.Errorf("the secret has %d characters", len(fileOf(made.Path))-4)
	}
	if _, err := s.svc.CreateCalendarFeed(student, &accountv1.CreateCalendarFeedRequest{Kind: kind}); code(err) != codes.AlreadyExists {
		t.Errorf("a second create: %v", err)
	}
	// Only the hash is stored: the secret is nowhere in the table.
	secret := strings.TrimSuffix(fileOf(made.Path), ".ics")
	var leaked bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ical_feeds WHERE encode(token_hash, 'escape') LIKE '%' || $1 || '%')`, secret).Scan(&leaked); err != nil || leaked {
		t.Errorf("the secret is stored: %v %v", leaked, err)
	}
	// The list says there is a link, never the link.
	if f := s.feeds(student)[0]; !f.Active || f.Since == nil {
		t.Errorf("the list: %v", f)
	}

	body, found, err := s.svc.Fetch(ctx, fileOf(made.Path))
	if err != nil || !found || !strings.Contains(string(body), "SUMMARY:Modul") || !strings.Contains(string(body), "LOCATION:Raum") {
		t.Fatalf("fetch: %v %v\n%s", found, err, body)
	}
	if len(s.src.students) == 0 || s.src.students[len(s.src.students)-1] != studentRow {
		t.Errorf("the source was asked for %v, want her own student %s", s.src.students, studentRow)
	}

	renewed, err := s.svc.RenewCalendarFeed(student, &accountv1.RenewCalendarFeedRequest{Kind: kind})
	if err != nil || renewed.Path == made.Path {
		t.Fatalf("renew: %v %v", renewed, err)
	}
	if _, found, _ := s.svc.Fetch(ctx, fileOf(made.Path)); found {
		t.Error("the old link still works")
	}
	if _, found, _ := s.svc.Fetch(ctx, fileOf(renewed.Path)); !found {
		t.Error("the new link does not work")
	}
	// Made-up names are not found and never reach a person's calendar.
	for _, bad := range []string{"", ".ics", "x.ics", strings.Repeat("a", 43) + ".ics", strings.Repeat("a", 43), strings.Repeat("a", 42) + "$.ics", fileOf(renewed.Path) + "x"} {
		if _, found, err := s.svc.Fetch(ctx, bad); found || err != nil {
			t.Errorf("%q: %v %v", bad, found, err)
		}
	}

	// A person who is locked or whose relation ended gets 404 although the secret is right.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, studentID)
	if _, found, _ := s.svc.Fetch(ctx, fileOf(renewed.Path)); found {
		t.Error("a locked account still has a calendar")
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, studentID)
	s.exec(`UPDATE students SET user_id = NULL WHERE student_id = $1::uuid`, studentRow)
	if _, found, _ := s.svc.Fetch(ctx, fileOf(renewed.Path)); found {
		t.Error("a student without her login still has a calendar")
	}
}

// UJ-11.S11: the family file holds every child, each entry with the child's first name; the right follows the link.
func TestFamily_prefixAndRights(t *testing.T) {
	s := newSite(t, true)
	userID, kids := s.guardian()
	guardian := s.as(userID)
	got, err := s.svc.ExportCalendar(guardian, &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY})
	if err != nil || got.ContentType != ical.ContentType || got.FileName != ical.FileName || int(got.Events) != len(kids) {
		t.Fatalf("file: %v %v (children %v)", got, err, kids)
	}
	file := string(got.Data)
	for _, k := range kids {
		if !strings.Contains(file, "SUMMARY:"+k+": Modul") {
			t.Errorf("no entry of %s:\n%s", k, file)
		}
	}
	if !strings.HasSuffix(file, "\r\n") || strings.Contains(file, "\n\n") {
		t.Error("CRLF lines")
	}

	// An information-only link reads the calendar too (PROFILES §3 ◐, REQ-CUST-GOV-010), with the same modules.
	s.exec(`UPDATE student_guardians SET info_only = true, academic_view = false, custody = false WHERE guardian_id IN (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, userID)
	if f := s.feeds(guardian); len(f) != 1 {
		t.Errorf("an information-only guardian has %v", f)
	}
	again, err := s.svc.ExportCalendar(guardian, &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY})
	if err != nil || string(again.Data) != file {
		t.Errorf("file for an information-only guardian: %v", err)
	}
}

// A subscription of a guardian whose link ended is 404, and nothing of the child is read.
func TestFamily_aLinkThatEndedGivesNoCalendar(t *testing.T) {
	s := newSite(t, true)
	userID, _ := s.guardian()
	guardian := s.as(userID)
	made, err := s.svc.CreateCalendarFeed(guardian, &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY})
	if err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.svc.Fetch(context.Background(), fileOf(made.Path)); !found {
		t.Fatal("the family link does not work")
	}
	s.exec(`DELETE FROM student_guardians WHERE guardian_id IN (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, userID)
	before := len(s.src.students)
	if _, found, _ := s.svc.Fetch(context.Background(), fileOf(made.Path)); found {
		t.Error("the link of a guardian without children still works")
	}
	if len(s.src.students) != before {
		t.Error("a child was read for a guardian who no longer has her")
	}
}

// UJ-16.S14: a teacher's feed asks the source for her own user and nothing else; a feature that is off leaves the calendar empty.
func TestTeacher_ownEventsAndEmptyWithoutASource(t *testing.T) {
	s := newSite(t, true)
	userID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher))
	teacher := s.as(userID)
	got, err := s.svc.ExportCalendar(teacher, &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER})
	if err != nil || got.Events != 1 || !strings.Contains(string(got.Data), "SUMMARY:Angebot") {
		t.Fatalf("%v %v", got, err)
	}
	if len(s.src.teachers) != 1 || s.src.teachers[0] != userID {
		t.Errorf("asked for %v, want %s", s.src.teachers, userID)
	}

	off := newSite(t, false)
	userID = off.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher))
	got, err = off.svc.ExportCalendar(off.as(userID), &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER})
	if err != nil || got.Events != 0 || !strings.Contains(string(got.Data), "BEGIN:VCALENDAR") || strings.Contains(string(got.Data), "BEGIN:VEVENT") {
		t.Errorf("without a source: %v %v", got, err)
	}
}

type failing struct{}

func (failing) StudentEvents(context.Context, ical.DB, ical.Asked, string) ([]ical.Event, error) {
	return nil, context.DeadlineExceeded
}

func (failing) Live() []string { return nil }

func (failing) TeacherEvents(context.Context, ical.DB, ical.Asked, string) ([]ical.Event, error) {
	return nil, context.DeadlineExceeded
}

// A source that fails gives INTERNAL for the file and an error for the fetch (the route answers 503), never a half calendar.
func TestSources_aFailureIsNeverAHalfCalendar(t *testing.T) {
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, time.October, 6, 10, 0, 0, 0, clock.Zurich))
	sources := &ical.Sources{}
	sources.Add(failing{})
	svc := ical.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), sources)
	s := &site{t: t, pool: pool, svc: svc, src: &stub{}}
	teacherID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher))
	studentID, _ := s.guardian()
	studentUser := s.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) WHERE u.status = 'ACTIVE' ORDER BY s.user_id LIMIT 1`)
	for name, c := range map[string]struct {
		user string
		kind accountv1.CalendarKind
	}{
		"teacher": {teacherID, accountv1.CalendarKind_CALENDAR_KIND_TEACHER},
		"family":  {studentID, accountv1.CalendarKind_CALENDAR_KIND_FAMILY},
		"student": {studentUser, accountv1.CalendarKind_CALENDAR_KIND_STUDENT},
	} {
		ctx := s.as(c.user)
		if _, err := svc.ExportCalendar(ctx, &accountv1.ExportCalendarRequest{Kind: c.kind}); code(err) != codes.Internal {
			t.Errorf("%s file: %v", name, err)
		}
		made, err := svc.CreateCalendarFeed(ctx, &accountv1.CreateCalendarFeedRequest{Kind: c.kind})
		if err != nil {
			t.Fatalf("%s create: %v", name, err)
		}
		if body, found, err := svc.Fetch(context.Background(), fileOf(made.Path)); err == nil || found || body != nil {
			t.Errorf("%s fetch: %v %v", name, found, err)
		}
	}
}

// REQ-TECH-QA-012: the visitors of a demo instance share the persona's account, so a demo session neither creates nor renews her link
// (FAILED_PRECONDITION "demo") and the one that exists keeps working; the one-time file stays open to her.
func TestFeed_aDemoVisitorHasNoLink(t *testing.T) {
	s := newSite(t, true)
	kind := accountv1.CalendarKind_CALENDAR_KIND_STUDENT
	student := s.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) WHERE u.status = 'ACTIVE' ORDER BY s.user_id LIMIT 1`)
	visit := s.id(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
		VALUES ($1::uuid, '\x01', '2026-10-07', '\x02', '2026-10-07', 1, 'DEMO', '2026-10-06', '2026-10-06') RETURNING session_id::text`, student)
	demo := session.WithPrincipal(context.Background(), session.Principal{UserID: student, SessionID: visit, Roles: authz.RoleStudentOS})
	refused := func(what string, err error) {
		t.Helper()
		if code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "demo" {
			t.Fatalf("%s in a demo session: %v", what, err)
		}
	}
	for ctx, want := range map[context.Context]bool{demo: true, s.as(student): false} {
		if got, err := s.svc.ListCalendarFeeds(ctx, &accountv1.ListCalendarFeedsRequest{}); err != nil || got.Demo != want || len(got.Feeds) != 1 {
			t.Fatalf("the list says demo %v: %v %v", want, got, err)
		}
	}
	_, err := s.svc.CreateCalendarFeed(demo, &accountv1.CreateCalendarFeedRequest{Kind: kind})
	refused("a new link", err)
	made, err := s.svc.CreateCalendarFeed(s.as(student), &accountv1.CreateCalendarFeedRequest{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.svc.RenewCalendarFeed(demo, &accountv1.RenewCalendarFeedRequest{Kind: kind})
	refused("a renewed link", err)
	if _, found, err := s.svc.Fetch(context.Background(), fileOf(made.Path)); err != nil || !found {
		t.Fatalf("the link that exists: found %v, %v", found, err)
	}
	if _, err := s.svc.ExportCalendar(demo, &accountv1.ExportCalendarRequest{Kind: kind}); err != nil {
		t.Fatalf("the one-time file: %v", err)
	}
	// A session the database cannot tell about is refused, never taken for a normal one.
	s.exec(`ALTER TABLE auth_sessions RENAME TO gone_auth_sessions`)
	if _, err := s.svc.RenewCalendarFeed(s.as(student), &accountv1.RenewCalendarFeedRequest{Kind: kind}); code(err) != codes.Internal {
		t.Fatalf("without the sessions: %v", err)
	}
	if _, err := s.svc.ListCalendarFeeds(s.as(student), &accountv1.ListCalendarFeedsRequest{}); code(err) != codes.Internal {
		t.Fatalf("the list without the sessions: %v", err)
	}
}

// The link of a teacher whose role ended yesterday is dead, before the job of the day has run (roles_at).
func TestFetch_afterTheLastDayOfTheRole(t *testing.T) {
	s := newSite(t, true)
	teacher := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher))
	made, err := s.svc.CreateCalendarFeed(s.as(teacher), &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER})
	if err != nil {
		t.Fatal(err)
	}
	today := s.clk.Now().Format(time.DateOnly)
	s.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, 4, $2::date, $3)`, teacher, today, s.clk.Now())
	if _, found, err := s.svc.Fetch(context.Background(), fileOf(made.Path)); err != nil || !found {
		t.Fatalf("on the last day: %t, %v", found, err)
	}
	s.exec(`UPDATE role_terms SET valid_until = valid_until - 1`)
	if _, found, err := s.svc.Fetch(context.Background(), fileOf(made.Path)); err != nil || found {
		t.Fatalf("after it: %t, %v", found, err)
	}
}

// On 5 July the school year is over and nobody is enrolled: the link of a student answers an empty calendar, never 404, because nobody has left. A month after
// the first enrolment of the next year whoever is not in it has left: her link is dead, and her own page says so.
func TestStudent_betweenTwoSchoolYears(t *testing.T) {
	s := newSite(t, false) // no feature has a date in the summer
	own := s.as(s.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) JOIN student_enrollments e USING (student_id)
		WHERE u.status = 'ACTIVE' AND e.active_period @> '2026-10-06'::date ORDER BY s.student_id LIMIT 1`))
	other := s.id(`SELECT student_id::text FROM students WHERE user_id IS NULL ORDER BY student_id LIMIT 1`)
	const kind = accountv1.CalendarKind_CALENDAR_KIND_STUDENT
	made, err := s.svc.CreateCalendarFeed(own, &accountv1.CreateCalendarFeedRequest{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE academic_years SET period = daterange(lower(period), '2027-07-03') WHERE period @> '2026-10-06'::date`)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-07-03') WHERE active_period @> '2026-10-06'::date`)
	works := func(when string, on time.Time, want bool) {
		t.Helper()
		s.clk.Set(on)
		body, found, err := s.svc.Fetch(context.Background(), fileOf(made.GetPath()))
		if err != nil || found != want || found && (!strings.Contains(string(body), "END:VCALENDAR") || strings.Contains(string(body), "BEGIN:VEVENT")) {
			t.Errorf("%s: %t %v %q", when, found, err, body)
		}
		if f := s.feeds(own); len(f) != 1 || f[0].GetLeft() == want || !f[0].GetActive() {
			t.Errorf("%s on the account page: %v", when, f)
		}
	}
	works("5 July", time.Date(2027, time.July, 5, 9, 0, 0, 0, clock.Zurich), true)
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-08'), '2026-08-17')`)
	works("in the summer", time.Date(2027, time.July, 20, 9, 0, 0, 0, clock.Zurich), true)
	works("without a class", time.Date(2027, time.August, 20, 9, 0, 0, 0, clock.Zurich), true)
	s.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-08)', 4, class_id FROM c`, other)
	works("half imported", time.Date(2027, time.September, 18, 9, 0, 0, 0, clock.Zurich), true)
	works("once the year is settled", time.Date(2027, time.September, 19, 9, 0, 0, 0, clock.Zurich), false)
	if _, err := s.svc.RenewCalendarFeed(own, &accountv1.RenewCalendarFeedRequest{Kind: kind}); err != nil {
		t.Errorf("her old link cannot be ended: %v", err)
	}
	s.exec(`DELETE FROM ical_feeds`)
	if _, err := s.svc.CreateCalendarFeed(own, &accountv1.CreateCalendarFeedRequest{Kind: kind}); code(err) != codes.FailedPrecondition {
		t.Errorf("a new link of a student who left: %v", err)
	}
}
