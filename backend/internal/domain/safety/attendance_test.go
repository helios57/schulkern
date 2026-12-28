package safety_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

const (
	claudia  = "claudia.schmid@example.ch"
	lukas    = "lukas.meier@example.ch"
	methodOf = "/schulkern.safety.v1.AttendanceService/"
)

// school is the fixture school with two sites on Tuesday 12 January 2027, 14:00: the 5./6. Klasse and the OS at Lernwil, the others at Spielhausen;
// Claudia Schmid and Petra Lang are planned at Lernwil, and nobody at Spielhausen.
type school struct {
	presence             *presence.Hooks // of the check-in
	t                    *testing.T
	pool                 *pgxpool.Pool
	clock                *clocktest.FakeClock
	absent               *spans
	hooks                *duty.Hooks // who stands in for whom
	lernwil, spielhausen string
	known                map[string]context.Context // who has called; nil where a test changes what somebody is
}

type spans struct{ list []presence.Span }

func (s *spans) Away(context.Context, presence.Querier, time.Time, time.Time, []string) ([]presence.Span, error) {
	return s.list, nil
}

func (s *school) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *school) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *school) plan(name, site string, parts ...int) {
	s.t.Helper()
	id := s.text(`WITH m AS (INSERT INTO staff_members (user_id, updated_at) SELECT user_id, '2027-01-01' FROM users WHERE first_name || ' ' || last_name = $1 RETURNING member_id),
		p AS (INSERT INTO staff_plans (member_id, valid_from) SELECT member_id, '2027-01-04' FROM m) SELECT member_id::text FROM m`, name)
	for _, p := range parts {
		s.exec(`INSERT INTO staff_plan_parts (member_id, valid_from, weekday, part, site_id) VALUES ($1::uuid, '2027-01-04', 2, $2, $3::uuid)`, id, p, site)
	}
}

func newSchool(t *testing.T) *school {
	t.Helper()
	s := &school{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2027, 1, 12, 14, 0, 0, 0, clock.Zurich)), absent: &spans{}, hooks: &duty.Hooks{}}
	s.spielhausen = s.text(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.lernwil = s.text(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	s.exec(`UPDATE classes SET site_id = CASE WHEN name IN ('Basisstufe', '3./4. Klasse') THEN $1::uuid ELSE $2::uuid END`, s.spielhausen, s.lernwil)
	s.plan("Claudia Schmid", s.lernwil, 2, 3)
	s.plan("Petra Lang", s.lernwil, 1, 2, 3)
	return s
}

func (s *school) service(pool *pgxpool.Pool) *safety.Attendance {
	p := &presence.Hooks{}
	p.AddSource(s.absent)
	return safety.NewAttendance(command.Runner{Feature: safety.Name, Pool: pool, Clock: s.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, onsite.NewHooks(p), &duty.Hooks{})
}

func (s *school) is(ctx context.Context, svc *safety.Attendance, req *safetyv1.GetAttendanceRequest) *safetyv1.GetAttendanceResponse {
	s.t.Helper()
	out, err := svc.GetAttendance(ctx, req)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func on(m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: 2027, Month: int32(m), Day: int32(d)}
}

func names(a *safetyv1.GetAttendanceResponse) (out []string) {
	for _, g := range a.Groups {
		for _, p := range g.People {
			out = append(out, p.Name)
		}
	}
	return out
}

type file struct {
	grpc.ServerStream
	ctx  context.Context
	name string
	data []byte
}

func (f *file) Context() context.Context { return f.ctx }
func (f *file) Send(m *safetyv1.ExportAttendanceWeekResponse) error {
	f.name, f.data = m.FileName, append(f.data, m.Data...)
	return nil
}

func (s *school) paper(ctx context.Context, svc *safety.Attendance, site string) (string, string) {
	s.t.Helper()
	f := &file{ctx: ctx}
	if err := svc.ExportAttendanceWeek(&safetyv1.ExportAttendanceWeekRequest{Week: on(1, 11), SiteId: site}, f); err != nil {
		s.t.Fatal(err)
	}
	return f.name, string(pdftest.Plain(f.data))
}

func TestAttendance(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	a := s.is(testfx.As(t, s.pool, claudia), svc, &safetyv1.GetAttendanceRequest{})
	if a.Site.GetName() != "Lernwil" || !a.Now || a.Clock != "14:00" || a.Part != corev1.DayPart_DAY_PART_AFTERNOON || a.Phase != safetyv1.AttendancePhase_ATTENDANCE_PHASE_DURING ||
		!a.School || a.NoStaffPlan || a.NoNumbers || a.NextInSeconds != 90*60 || !a.HasMidday || len(a.Sites) != 2 || a.DayUntil != "16:00" {
		t.Errorf("now: %v", a)
	}
	// The level Primarschule, the OS, and the two adults without a level; the adults of a group stand first, everybody with an initial.
	var heads []string
	for _, g := range a.Groups {
		heads = append(heads, fmt.Sprintf("%s %d", g.Name, len(g.People)))
	}
	if len(a.Groups) != 3 || a.Groups[0].Name != "Primarschule" || a.Groups[1].Name != "Orientierungsschule" {
		t.Errorf("the groups: %v", heads)
	}
	if last := a.Groups[len(a.Groups)-1]; last.LevelId != "" || !last.People[0].Adult || last.People[0].Name != "Claudia S." {
		t.Errorf("without a level: %v", last)
	}
	if n := names(a); !slices.Contains(n, "Emma V.") || slices.Contains(n, "Leo K.") {
		t.Errorf("the names: %v", n)
	}
	// A teacher without a plan of the day finds the site of his class, everybody else the first one; what she asks for is read as asked.
	if a := s.is(testfx.As(t, s.pool, lukas), svc, &safetyv1.GetAttendanceRequest{}); a.Site.GetName() != "Spielhausen" || !a.NoStaffPlan {
		t.Errorf("the site of Lukas: %v", a.Site)
	}
	admin := testfx.As(t, s.pool, karin)
	if a := s.is(admin, svc, &safetyv1.GetAttendanceRequest{}); a.Site.GetName() != "Lernwil" {
		t.Errorf("the first site: %v", a.Site)
	}
	a = s.is(admin, svc, &safetyv1.GetAttendanceRequest{Day: on(1, 14), Part: corev1.DayPart_DAY_PART_MIDDAY, SiteId: s.spielhausen})
	if a.Now || a.Part != corev1.DayPart_DAY_PART_MIDDAY || a.NextInSeconds != 0 || len(names(a)) == 0 || slices.ContainsFunc(a.Levels, func(l *safetyv1.AttendancePlace) bool { return l.Name == "Orientierungsschule" }) {
		t.Errorf("Thursday at midday: %v", a)
	}
	if a := s.is(admin, svc, &safetyv1.GetAttendanceRequest{Day: on(1, 14)}); a.Now || a.Part != corev1.DayPart_DAY_PART_MORNING {
		t.Errorf("another day begins with the morning: %v", a.Part)
	}
	if a := s.is(admin, svc, &safetyv1.GetAttendanceRequest{Day: on(2, 23), SiteId: s.lernwil}); a.School || len(a.Groups) != 0 || len(a.Levels) == 0 {
		t.Errorf("in the holidays: %v", a)
	}
	// After the end of the day everybody of the afternoon was there just now, and nobody is expected.
	s.clock.Set(time.Date(2027, 1, 12, 17, 10, 0, 0, clock.Zurich))
	if a := s.is(admin, svc, &safetyv1.GetAttendanceRequest{}); a.Phase != safetyv1.AttendancePhase_ATTENDANCE_PHASE_AFTER || len(a.Groups) != 0 || len(a.JustLeft) == 0 || a.LeftUntil != "" || a.NextInSeconds != (6*60+50)*60 {
		t.Errorf("at ten past five: %v", a)
	}
	s.clock.Set(time.Date(2027, 1, 12, 14, 0, 0, 0, clock.Zurich))

	for _, c := range []struct {
		req  *safetyv1.GetAttendanceRequest
		want string
	}{
		{&safetyv1.GetAttendanceRequest{Day: on(2, 30)}, "day"}, {&safetyv1.GetAttendanceRequest{Part: 4}, "part"}, {&safetyv1.GetAttendanceRequest{Part: -1}, "part"},
		{&safetyv1.GetAttendanceRequest{SiteId: key()}, "site_id"},
	} {
		want(t, c.want, second(svc.GetAttendance(admin, c.req)), codes.InvalidArgument, c.want)
	}
	for _, who := range []string{"mirjam@example.ch", "elena.rossi@example.ch", "beat.frei@example.ch", "thomas.graf@example.ch", "nora@example.ch"} {
		if s.text(`SELECT count(*)::text FROM users WHERE email = $1`, who) == "0" {
			continue
		}
		want(t, who, second(svc.GetAttendance(testfx.As(t, s.pool, who), &safetyv1.GetAttendanceRequest{})), codes.PermissionDenied, "attendance")
		want(t, who, svc.ExportAttendanceWeek(&safetyv1.ExportAttendanceWeekRequest{Week: on(1, 11)}, &file{ctx: testfx.As(t, s.pool, who)}), codes.PermissionDenied, "attendance")
	}
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	want(t, "no midday", second(svc.GetAttendance(admin, &safetyv1.GetAttendanceRequest{Part: corev1.DayPart_DAY_PART_MIDDAY})), codes.InvalidArgument, "part")

	pool, cut := testfx.Faulty(t, s.pool)
	broken := s.service(pool)
	cut.EveryStatement(t, s.pool, "who is there", `SELECT 'x'`, func() error { return second(broken.GetAttendance(admin, &safetyv1.GetAttendanceRequest{})) })
	cut.EveryStatement(t, s.pool, "the week", `SELECT count(*)::text FROM admin_audit_log`, func() error {
		return broken.ExportAttendanceWeek(&safetyv1.ExportAttendanceWeekRequest{Week: on(1, 11), SiteId: s.lernwil}, &file{ctx: admin})
	})
}

// The week for the emergency folder (REQ-CUST-SAFE-014, UJ-09.S83): by the weeks alone, with the numbers per part, and one audit row.
func TestAttendanceWeek(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc, admin := s.service(s.pool), testfx.As(t, s.pool, karin)
	s.absent.list = []presence.Span{{StudentID: s.text(`SELECT student_id::text FROM students WHERE last_name = 'Vogel'`), Day: time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC), Halves: presence.Whole, Why: presence.Absent}}
	s.exec(`UPDATE school_settings SET phone = '+41440003355'`)
	name, text := s.paper(admin, svc, s.lernwil)
	if name != "wer-ist-da-lernwil-2027-01-11.pdf" {
		t.Errorf("the name: %s", name)
	}
	for _, want := range []string{"Wer ist da: Lernwil", "Woche vom 11.01.2027", "Feuerwehr 118", "+41 44 000 33 55", "Emma V.", `Petra L. \(erwachsen\)`, "Primarschule", "Vertraulich", "Erwachsene"} {
		if !strings.Contains(text, want) {
			t.Errorf("the paper does not say %q", want)
		}
	}
	if strings.Contains(text, "kein Einsatzplan") || strings.Contains(text, "Leo K.") {
		t.Error("the paper of Lernwil says something of Spielhausen")
	}
	if _, text := s.paper(admin, svc, s.spielhausen); !strings.Contains(text, "kein Einsatzplan") || !strings.Contains(text, "Leo K.") {
		t.Error("the paper of Spielhausen does not say that the adults are missing")
	}
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'ATTENDANCE_WEEK_PRINTED' AND after_value = '{"site":"Lernwil","week":"2027-01-11"}'`); n != "1" {
		t.Errorf("%s audit rows", n)
	}
	for _, c := range []struct {
		week *commonv1.LocalDate
		site string
		want string
	}{{on(1, 12), s.lernwil, "week"}, {nil, s.lernwil, "week"}, {on(1, 11), "", "site_id"}, {on(1, 11), key(), "site_id"}} {
		want(t, c.want, svc.ExportAttendanceWeek(&safetyv1.ExportAttendanceWeekRequest{Week: c.week, SiteId: c.site}, &file{ctx: admin}), codes.InvalidArgument, c.want)
	}
	// A big school takes several pages, and every one of them has its head.
	s.exec(`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) SELECT 'Kind' || n, 'Muster', 'de-CH', '2026-08-01', '2026-08-01' FROM generate_series(1, 150) n RETURNING student_id)
		INSERT INTO student_enrollments (student_id, class_id, active_period, grade) SELECT s.student_id, e.class_id, e.active_period, e.grade
		FROM s CROSS JOIN (SELECT e.* FROM student_enrollments e JOIN students x USING (student_id) WHERE x.last_name = 'Vogel' LIMIT 1) e`)
	if _, text := s.paper(admin, svc, s.lernwil); strings.Count(text, "Vertraulich") < 3 || !strings.Contains(text, "Kind150 M.") {
		t.Errorf("a big school: %d pages", strings.Count(text, "Vertraulich"))
	}
}

// Claudia Schmid works at Lernwil, where the class of Emma Vogel is, and a pickup restriction names her for Emma: whatever she asks, on every day and
// whether Emma is there or not, she reads the same, no name of Emma and no number for Lernwil, on the page and on the paper; for Spielhausen every
// number (REQ-CUST-SAFE-012).
// @UJ-09.E81
func TestAttendance_restricted(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	emma := s.text(`SELECT student_id::text FROM students WHERE first_name = 'Emma' AND last_name = 'Vogel'`)
	ctx := testfx.As(t, s.pool, claudia)
	open := s.service(s.pool)
	before := s.is(ctx, open, &safetyv1.GetAttendanceRequest{})
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, emma)
	svc := s.service(pool)
	read := func(req *safetyv1.GetAttendanceRequest) *safetyv1.GetAttendanceResponse {
		t.Helper()
		return s.is(guard(ctx, methodOf+"GetAttendance", req), svc, req)
	}
	paper := func(site string) string {
		t.Helper()
		_, text := s.paper(guard(ctx, methodOf+"ExportAttendanceWeek", &safetyv1.ExportAttendanceWeekRequest{Week: on(1, 11), SiteId: site}), svc, site)
		return text
	}
	requests := []*safetyv1.GetAttendanceRequest{{}, {SiteId: s.lernwil}, {SiteId: s.lernwil, Part: corev1.DayPart_DAY_PART_MORNING}, {SiteId: s.lernwil, Day: on(1, 14), Part: corev1.DayPart_DAY_PART_MIDDAY},
		{SiteId: s.lernwil, Day: on(2, 23)}, {SiteId: s.lernwil, Day: on(1, 6)}}
	there, thereOnPaper := make([]*safetyv1.GetAttendanceResponse, len(requests)), paper(s.lernwil)
	for i, req := range requests {
		a := read(req)
		there[i] = a
		if !a.NoNumbers || a.AskName != "Petra Lang" && a.AskName != "Karin Tobler" || slices.Contains(names(a), "Emma V.") {
			t.Errorf("request %d: numbers %t, ask %q", i, !a.NoNumbers, a.AskName)
		}
	}
	if len(names(there[0])) != len(names(before))-1 {
		t.Errorf("she reads %d names of %d", len(names(there[0])), len(names(before)))
	}
	s.absent.list = []presence.Span{{StudentID: emma, Day: time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC), Halves: presence.Whole, Why: presence.Absent}}
	for i, req := range requests {
		if a := read(req); !proto.Equal(a, there[i]) {
			t.Errorf("request %d reads otherwise while Emma is absent:\n%v\n%v", i, a, there[i])
		}
	}
	if text := paper(s.lernwil); text != thereOnPaper || strings.Contains(text, "Emma") || !strings.Contains(text, "Ohne Zahlen") {
		t.Error("the paper of Lernwil says something of Emma, or looks complete")
	}
	if a := read(&safetyv1.GetAttendanceRequest{SiteId: s.spielhausen}); a.NoNumbers || a.AskName != "" {
		t.Errorf("Spielhausen: %v", a)
	}
	if strings.Contains(paper(s.spielhausen), "Ohne Zahlen") {
		t.Error("the paper of Spielhausen has no numbers")
	}
	s.absent.list = nil
	if a := s.is(testfx.As(t, s.pool, karin), open, &safetyv1.GetAttendanceRequest{SiteId: s.lernwil}); a.NoNumbers || !slices.Contains(names(a), "Emma V.") {
		t.Error("the school admin does not count Emma")
	}
}
