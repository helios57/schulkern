package daysheet_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	tickOpen    = epochsv1.ModuleTickState_MODULE_TICK_STATE_OPEN
	tickHere    = epochsv1.ModuleTickState_MODULE_TICK_STATE_HERE
	tickMissing = epochsv1.ModuleTickState_MODULE_TICK_STATE_MISSING
	tickExcused = epochsv1.ModuleTickState_MODULE_TICK_STATE_EXCUSED
	tickHidden  = epochsv1.ModuleTickState_MODULE_TICK_STATE_UNSPECIFIED
)

func (s *site) module(ctx context.Context, offering string) *epochsv1.ModuleCheckIn {
	s.t.Helper()
	out, err := s.svc.ListModuleCheckIns(ctx, &epochsv1.ListModuleCheckInsRequest{Date: date(2026, 11, 2)})
	if err != nil {
		s.t.Fatal(err)
	}
	i := slices.IndexFunc(out.Modules, func(m *epochsv1.ModuleCheckIn) bool { return m.OfferingId == offering })
	if i < 0 {
		s.t.Fatalf("the module is not there: %v", out.Modules)
	}
	return out.Modules[i]
}

func (s *site) stateOf(ctx context.Context, offering, student string) epochsv1.ModuleTickState {
	s.t.Helper()
	m := s.module(ctx, offering)
	return m.Children[slices.IndexFunc(m.Children, func(c *epochsv1.ModuleChild) bool { return c.StudentId == student })].State
}

func (s *site) tick(ctx context.Context, offering, student string, here bool) error {
	_, err := s.svc.TickModule(ctx, &epochsv1.TickModuleRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Here: here})
	return err
}

func (s *site) finish(ctx context.Context, offering string, missing ...string) error {
	_, err := s.svc.FinishModule(ctx, &epochsv1.FinishModuleRequest{IdempotencyKey: key(), OfferingId: offering, MissingIds: missing})
	return err
}

func refused(t *testing.T, what string, err error, want codes.Code, message string) {
	t.Helper()
	if code(err) != want || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, want, message)
	}
}

// The check-in of a module (UJ-09.S100): its teacher ticks and finishes it; who is missing hear the module's teachers and the coach alone, and only they and the
// office see it; whoever comes afterwards is there.
func TestModuleCheckIn(t *testing.T) {
	s := newSite(t)
	daysheet.RegisterTopic()
	leo, samuel, mia := s.student("Leo", "Keller"), s.student("Samuel", "Rüegg"), s.student("Lea", "Pfister")
	math := s.offering("Mathematik: Prozentrechnen", 1, 1, 1)
	s.enrol(math, leo, samuel, mia)
	hooks := &presence.Hooks{}
	hooks.AddSource(away{student: mia})
	woken := 0
	s.svc.WithPresence(hooks).WithWake(func() { woken++ })
	s.at(2026, 11, 2)
	teacherID := s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, math)
	teacher, office := s.as(teacherID), s.staff(authz.RoleSecretary)
	coach := s.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE student_id = $1::uuid AND e.active_period @> '2026-11-02'::date`, leo)
	stranger := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & 4 <> 0 AND status = 'ACTIVE' AND user_id NOT IN ($1::uuid, $2::uuid) AND user_id NOT IN (SELECT coach_user_id FROM student_enrollments WHERE coach_user_id IS NOT NULL AND student_id = ANY($3::uuid[]))
		AND user_id NOT IN (SELECT c.class_teacher_user_id FROM classes c JOIN student_enrollments e USING (class_id) WHERE e.student_id = ANY($3::uuid[]) AND c.class_teacher_user_id IS NOT NULL) ORDER BY email LIMIT 1`, teacherID, coach, []string{leo, samuel, mia}))

	m := s.module(teacher, math)
	if !m.Mine || !m.MayTick || m.Done != "" || len(m.Children) != 3 || len(m.Teachers) != 1 || len(m.WindowIds) != 1 || m.WindowIds[0] != s.window(1, 1) || m.Times == "–" {
		t.Fatalf("the module of her own: %v", m)
	}
	if s.stateOf(teacher, math, leo) != tickOpen || s.stateOf(teacher, math, mia) != tickExcused {
		t.Errorf("at the beginning: %v", m.Children)
	}
	if m := s.module(stranger, math); m.Mine || m.MayTick || s.stateOf(stranger, math, leo) != tickHidden || m.Children[0].Name == "" {
		t.Errorf("a teacher of another module: %v", m)
	}
	for _, step := range []error{s.tick(teacher, math, leo, true), s.tick(teacher, math, leo, true), s.tick(teacher, math, leo, false), s.tick(office, math, samuel, true)} {
		if step != nil {
			t.Fatal(step)
		}
	}
	if s.stateOf(teacher, math, leo) != tickOpen || s.stateOf(teacher, math, samuel) != tickHere {
		t.Errorf("ticked and taken back: %v", s.module(teacher, math).Children)
	}
	refused(t, "a stranger ticks", s.tick(stranger, math, leo, true), codes.PermissionDenied, "offering")
	refused(t, "a guardian ticks", s.tick(s.staff(authz.RoleGuardian), math, leo, true), codes.PermissionDenied, "daysheet")
	refused(t, "a guardian reads", second(s.svc.ListModuleCheckIns(s.staff(authz.RoleGuardian), nil)), codes.PermissionDenied, "daysheet")
	refused(t, "no offering", s.tick(teacher, "x", leo, true), codes.InvalidArgument, "offering_id")
	refused(t, "no student", s.tick(teacher, math, "x", true), codes.InvalidArgument, "student_id")
	refused(t, "somebody who is not in it", s.tick(teacher, math, s.student("Noah", "Stucki"), true), codes.NotFound, "student")
	refused(t, "an offering of nobody", s.tick(office, key(), leo, true), codes.NotFound, "offering")
	refused(t, "no date", second(s.svc.ListModuleCheckIns(teacher, &epochsv1.ListModuleCheckInsRequest{})), codes.InvalidArgument, "date")
	refused(t, "others are missing than she saw", s.finish(teacher, math), codes.Aborted, "stale")
	if err := s.finish(teacher, math, leo); err != nil {
		t.Fatal(err)
	}
	refused(t, "finished twice", s.finish(office, math, leo), codes.FailedPrecondition, "done")
	refused(t, "a tick taken back afterwards", s.tick(teacher, math, samuel, false), codes.FailedPrecondition, "done")
	if m := s.module(teacher, math); m.Done != "08:00" || m.DoneBy == "" || s.stateOf(teacher, math, leo) != tickMissing {
		t.Errorf("finished: %v", m)
	}
	heard := func() string {
		return s.count(`SELECT coalesce(string_agg(DISTINCT user_id::text, ' '), '') FROM notifications WHERE kind = $1`, daysheet.KindModuleMissing)
	}
	want := coach
	if coach == teacherID {
		want = ""
	}
	if got := heard(); got != want {
		t.Errorf("%q hear that Leo is missing, want his coach %q", got, want)
	}
	if want != "" && (s.stateOf(s.as(coach), math, leo) != tickMissing || s.module(s.as(coach), math).MayTick) {
		t.Error("the coach sees that he is missing, and ticks nothing")
	}
	if n := s.count(`SELECT count(*)::text FROM not_there_marks`); n != "0" {
		t.Errorf("the check-in set %s marks for everybody", n)
	}
	if err := s.tick(office, math, leo, true); err != nil {
		t.Fatal(err)
	}
	if s.stateOf(teacher, math, leo) != tickHere {
		t.Error("he has come")
	}
	if n := s.count(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, daysheet.KindModuleMissing, teacherID); n != "1" {
		t.Errorf("the teacher hears %s times that he has come", n)
	}
	if woken == 0 {
		t.Error("nobody wakes the job runner")
	}
	s.at(2026, 11, 3)
	if s.module(teacher, math).MayTick {
		t.Error("a list of yesterday can be ticked")
	}
	refused(t, "a module of another weekday", s.tick(teacher, math, leo, true), codes.NotFound, "offering")
	s.at(2026, 11, 7)
	refused(t, "on a Saturday", s.tick(teacher, math, leo, true), codes.FailedPrecondition, "weekend")
	nobody := context.Background()
	for what, err := range map[string]error{"the list": second(s.svc.ListModuleCheckIns(nobody, nil)), "a tick": s.tick(nobody, math, leo, true), "the end": s.finish(nobody, math)} {
		if code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", what, err)
		}
	}
}

// days are absences as another feature reports them.
type days []presence.Span

func (a days) Away(context.Context, presence.Querier, time.Time, time.Time, []string) ([]presence.Span, error) {
	return a, nil
}

// Whoever is excused for the time of the module is not missing in it, and whoever should be back is; her coach's deputy hears of her like the coach.
func TestModuleCheckIn_theTimeAndTheDeputy(t *testing.T) {
	s := newSite(t)
	leo, samuel, lea := s.student("Leo", "Keller"), s.student("Samuel", "Rüegg"), s.student("Lea", "Pfister")
	math := s.offering("Mathematik: Prozentrechnen", 1, 1, 1)
	s.enrol(math, leo, samuel, lea)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	span := func(id, from, until string) presence.Span {
		return presence.Span{StudentID: id, Day: monday, From: from, Until: until, Why: presence.Absent}
	}
	hooks := &presence.Hooks{}
	hooks.AddSource(days{span(leo, "08:00", "09:15"), span(samuel, "08:00", "08:50"), span(lea, "09:00", "11:00")})
	s.svc.WithPresence(hooks)
	office := s.staff(authz.RoleSecretary)
	at := func(hour, minute int) {
		s.clock.Set(time.Date(2026, 11, 2, hour, minute, 0, 0, s.clock.Now().Location()))
	}
	at(8, 40)
	if s.stateOf(office, math, leo) != tickExcused || s.stateOf(office, math, samuel) != tickExcused || s.stateOf(office, math, lea) != tickOpen {
		t.Errorf("at 08:40: %v", s.module(office, math).Children)
	}
	at(9, 5)
	if s.stateOf(office, math, leo) != tickExcused || s.stateOf(office, math, samuel) != tickOpen || s.stateOf(office, math, lea) != tickExcused {
		t.Errorf("at 09:05: %v", s.module(office, math).Children)
	}
	deputy := s.id(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_by, set_at)
		SELECT x.coach, u.user_id, '[2026-11-02,2026-11-03)', x.coach, '2026-10-30' FROM (SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) AS coach FROM student_enrollments e JOIN classes c USING (class_id)
			WHERE e.student_id = $1::uuid AND e.active_period @> '2026-11-02'::date) x JOIN users u ON u.email = 'simon.hunziker@example.ch' RETURNING deputy_user_id::text`, samuel)
	if err := s.finish(office, math, samuel); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, daysheet.KindModuleMissing, deputy); n != "1" {
		t.Errorf("the deputy of the coach has %s notices", n)
	}
}

// A database that fails at any statement changes nothing.
func TestModuleCheckIn_aLostDatabase(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	math := s.offering("Mathematik: Prozentrechnen", 1, 1, 1)
	s.enrol(math, leo)
	s.at(2026, 11, 2)
	pool, cut := testfx.Faulty(t, s.pool)
	good, office := s.svc, s.staff(authz.RoleSecretary)
	broken := daysheet.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	state := `SELECT concat_ws('|', (SELECT count(*) FROM module_ticks WHERE here), (SELECT count(*) FROM module_ticks), (SELECT count(*) FROM module_checks), (SELECT count(*) FROM notifications))`
	loses := func(what string, do func() error) {
		t.Helper()
		s.svc = broken
		cut.EveryStatement(t, s.pool, what, state, do)
		s.svc = good
	}
	loses("a tick", func() error { return s.tick(office, math, leo, true) })
	loses("a tick taken back", func() error { return s.tick(office, math, leo, false) })
	loses("the end", func() error { return s.finish(office, math, leo) })
	loses("somebody who has come", func() error { return s.tick(office, math, leo, true) })
}

func second[T any](_ T, err error) error { return err }

func TestModuleCheckIn_notice(t *testing.T) {
	leo := &notify.Student{FirstName: "Leo", LastName: "Keller"}
	for after, want := range map[string]string{"": "Leo Keller fehlt im Modul Prozentrechnen (10:15).", "here": "Leo Keller ist im Modul Prozentrechnen eingetroffen (10:15)."} {
		got := daysheet.Renderer().Render(i18n.DeCH, notify.View{Student: leo, Params: notify.Params{Subject: "Prozentrechnen", Before: "10:15", After: after}})
		if got.What != want || got.Link != "/modules/daysheet?view=children" {
			t.Errorf("%q: %v", after, got)
		}
	}
	if got := daysheet.Renderer().Render(i18n.DeCH, notify.View{}); got.What != "" {
		t.Errorf("without a child: %v", got)
	}
}
