package people_test

import (
	"context"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A coach's deputy (slice 2D.19; REQ-CUST-GOV-030; UJ-17.S81, E59, E60, E61). The core alone: the feature epochs is off
// in this package, so appointing, changing, removing and the notices work without it.

func day(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func (s *site) setDeputy(ctx context.Context, n int, req *corev1.SetCoachDeputyRequest) (*corev1.SetCoachDeputyResponse, error) {
	req.IdempotencyKey = key(n)
	req.TellFamilies = true // as every appointment before issue #519; TestCoachDeputy_byTheCoach has the others
	return s.svc.SetCoachDeputy(ctx, req)
}

// actsAs asks the authz fact whether the user acts as the coach on the day: she is the coach of every coachee of the coach
// (CoachOf over people.CoachRelations), and the coach has coachees.
func (s *site) actsAs(coach, user, on string) bool {
	s.t.Helper()
	d, _ := time.Parse(time.DateOnly, on)
	rows, err := s.pool.Query(context.Background(), `
		SELECT e.student_id::text FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		WHERE e.active_period @> $2::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid`, coach, on)
	if err != nil {
		s.t.Fatal(err)
	}
	coachees, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Fatal(err)
	}
	r, err := people.CoachRelations(context.Background(), s.pool, d, user)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, id := range coachees {
		if !r.CoachOf(id) {
			return false
		}
	}
	return len(coachees) > 0
}

// UJ-17.S81, E60, E61 (Go): the secretary appoints Petra Lang for Lukas Meier from 02.11. to 13.11.2026, shortens it
// and removes it. Each change is one audit row and tells Petra Lang, Lukas Meier and the family of each of his ten
// coachees once per child; the rule holds from the first to the last day.
func TestCoachDeputy_setChangeRemove(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	ctx := s.as("UP-12")
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	lukas, petra := s.user("Lukas", "Meier"), s.user("Petra", "Lang")

	got, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)})
	if err != nil || got.GetDeputy().GetName() != "Petra Lang" || got.GetDeputy().GetLastDay().GetDay() != 13 {
		t.Fatalf("set: %v %v", got, err)
	}
	id := got.GetDeputy().GetId()
	// The same key again answers the same and does nothing twice.
	if again, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil || again.GetDeputy().GetId() != id {
		t.Fatalf("repeat: %v %v", again, err)
	}
	if !slices.Contains(facts, petra) || !slices.Contains(facts, lukas) {
		t.Fatalf("facts %v", facts)
	}
	staff := s.notices(notify.KindCoachDeputy)
	if !slices.Equal(staff, []string{"Lukas Meier: core.coach_deputy", "Petra Lang: core.coach_deputy"}) {
		t.Fatalf("staff notices %v", staff)
	}
	// One notice per child: Mirjam Keller is told for Leo and for Nora.
	families := s.notices(notify.KindCoachDeputyFamily)
	if n := strings.Count(strings.Join(families, "\n"), "Mirjam Keller:"); n != 2 {
		t.Fatalf("Mirjam %d: %v", n, families)
	}
	if s.count(`SELECT count(DISTINCT subject_id) FROM notifications WHERE kind = $1`, notify.KindCoachDeputyFamily) != 10 {
		t.Fatalf("not ten coachees: %v", families)
	}
	// The neutral email names the topic only: its job carries the account and the kind, never a child (AGENTS §5).
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND position($2::bytea IN payload) > 0`, notify.JobNoticeEmail, []byte(notify.KindCoachDeputyFamily)); n == 0 {
		t.Fatal("no email of the family notice")
	}
	if n := s.count(`SELECT count(*) FROM background_jobs j JOIN students st ON position(convert_to(st.first_name, 'UTF8') IN j.payload) > 0
		WHERE j.kind = $1`, notify.JobNoticeEmail); n != 0 {
		t.Fatalf("%d email jobs name a child", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_DEPUTY_SET' AND before_value IS NULL
		AND after_value = 'Petra Lang · 2026-11-02|2026-11-13' AND subject_id = $1::uuid AND related_id = $2::uuid`, lukas, petra); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	// The class list shows the deputy under her coach; a locked or non-teacher account cannot be one.
	list, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.GetCoaches() {
		if c.GetUserId() == lukas && (len(c.GetDeputies()) != 1 || c.GetDeputies()[0].GetName() != "Petra Lang" || !c.GetCanDeputize()) {
			t.Fatalf("Lukas Meier: %v", c)
		}
		if c.GetUserId() != lukas && len(c.GetDeputies()) != 0 {
			t.Fatalf("%s has a deputy", c.GetName())
		}
	}
	// The rule: from the first day to the end of the last day, not before, not after; the coach always.
	for on, want := range map[string]bool{"2026-11-01": false, "2026-11-02": true, "2026-11-13": true, "2026-11-14": false} {
		if s.actsAs(lukas, petra, on) != want {
			t.Fatalf("%s: want %v", on, want)
		}
	}
	if !s.actsAs(lukas, lukas, "2026-11-05") {
		t.Fatal("the coach herself")
	}
	// She stands in for her coach only: for none of the other coaches with coachees, and they not for him.
	others := s.ids(`SELECT DISTINCT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		WHERE e.active_period @> '2026-11-05'::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) NOT IN ($1::uuid, $2::uuid)`, lukas, petra)
	if len(others) == 0 {
		t.Fatal("the seed has no other coach")
	}
	for _, other := range others {
		if !s.actsAs(other, other, "2026-11-05") || s.actsAs(other, petra, "2026-11-05") || s.actsAs(lukas, other, "2026-11-05") {
			t.Fatalf("the deputy acts for the coach %s, or that coach for Lukas Meier", other)
		}
	}

	// UJ-17.E60: on 05.11. the last day moves to 06.11.
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.setDeputy(ctx, 2, &corev1.SetCoachDeputyRequest{DeputyId: id, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 6)}); err != nil {
		t.Fatal(err)
	}
	if s.actsAs(lukas, petra, "2026-11-09") || !s.actsAs(lukas, petra, "2026-11-06") {
		t.Fatal("the shortened period")
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindCoachDeputyFamily); n != 2*len(families) {
		t.Fatalf("the change was not told to the same families: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_DEPUTY_SET' AND before_value = 'Petra Lang · 2026-11-02|2026-11-13'
		AND after_value = 'Petra Lang · 2026-11-02|2026-11-06'`); n != 1 {
		t.Fatalf("%d change rows", n)
	}

	// UJ-17.E61: removed; the rule holds no more, and the row of the class list has none.
	if _, err := s.svc.RemoveCoachDeputy(ctx, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(3), DeputyId: id}); err != nil {
		t.Fatal(err)
	}
	if s.actsAs(lukas, petra, "2026-11-05") {
		t.Fatal("still a deputy")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_DEPUTY_SET' AND after_value IS NULL`); n != 1 {
		t.Fatalf("%d removal rows", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindCoachDeputy); n != 6 {
		t.Fatalf("%d staff notices", n)
	}
	if _, err := s.svc.RemoveCoachDeputy(ctx, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(4), DeputyId: id}); code(err) != codes.NotFound {
		t.Fatalf("removed twice: %v", err)
	}
}

// UJ-17.E59 (Go): an overlap names the deputy already set; the coach herself, the secretary and an unknown account are
// no deputy, a locked one is refused, a period that ends before it starts or before today; nothing is saved or told.
func TestCoachDeputy_refusals(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	ctx := s.as("UP-12")
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	daniel, miriam, ruth := s.user("Daniel", "Ryser"), s.user("Miriam", "Hofer"), s.user("Ruth", "Ammann")
	andrea := s.user("Andrea", "Brunner")
	first, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, ruth); err != nil {
		t.Fatal(err)
	}
	notices, audits := s.count(`SELECT count(*) FROM notifications`), s.count(`SELECT count(*) FROM admin_audit_log`)
	for i, c := range []struct {
		req  *corev1.SetCoachDeputyRequest
		code codes.Code
		msg  string
	}{
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: simon, FirstDay: day(2026, 11, 10), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "deputy_overlap:" + first.GetDeputy().GetId() + "|Petra Lang|2026-11-02|2026-11-13"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: daniel, DeputyUserId: miriam, FirstDay: day(2026, 11, 13), LastDay: day(2026, 11, 12)}, codes.InvalidArgument, "period"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: daniel, DeputyUserId: miriam, FirstDay: day(2026, 10, 26), LastDay: day(2026, 10, 29)}, codes.InvalidArgument, "period"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: lukas, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "deputy_invalid"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: andrea, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "deputy_invalid"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: "00000000-0000-4000-8000-000000000000", FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "deputy_invalid"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: ruth, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.FailedPrecondition, "teacher_locked"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: andrea, DeputyUserId: petra, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "coach"},
		{&corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 2, 30), LastDay: day(2026, 11, 20)}, codes.InvalidArgument, "period"},
		{&corev1.SetCoachDeputyRequest{DeputyId: "00000000-0000-4000-8000-000000000000", DeputyUserId: petra, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}, codes.NotFound, ""},
	} {
		_, err := s.setDeputy(ctx, 10+i, c.req)
		if code(err) != c.code || (c.msg != "" && status.Convert(err).Message() != c.msg) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if s.count(`SELECT count(*) FROM notifications`) != notices || s.count(`SELECT count(*) FROM admin_audit_log`) != audits ||
		s.count(`SELECT count(*) FROM coach_deputies`) != 1 {
		t.Fatal("something was saved or told")
	}
	// A second deputy after the first is fine; another deputy on the same appointment tells the old one that hers ended.
	if _, err := s.setDeputy(ctx, 30, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: simon, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}); err != nil {
		t.Fatal(err)
	}
	before := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, petra)
	if _, err := s.setDeputy(ctx, 31, &corev1.SetCoachDeputyRequest{DeputyId: first.GetDeputy().GetId(), DeputyUserId: miriam, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, petra) != before+1 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, miriam) != 1 {
		t.Fatal("the old and the new deputy")
	}
	// A change to the same values does nothing.
	n := s.count(`SELECT count(*) FROM notifications`)
	if _, err := s.setDeputy(ctx, 32, &corev1.SetCoachDeputyRequest{DeputyId: first.GetDeputy().GetId(), DeputyUserId: miriam, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil || s.count(`SELECT count(*) FROM notifications`) != n {
		t.Fatalf("no change: %v", err)
	}
}

// The deputy holds the coach's rights of the core on his coachees of the day (SetStudentLevel, IsCoachOf), only in her
// period; malformed IDs are refused before anything is read.
func TestCoachDeputy_coreRights(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	ctx := s.as("UP-12")
	lukas, petra := s.user("Lukas", "Meier"), s.user("Petra", "Lang")
	tim := s.student("Tim", "Aebi")
	if _, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil {
		t.Fatal(err)
	}
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	s.svc.WithHooks(hooks)
	is := func() bool {
		ok, err := people.IsCoachOf(context.Background(), s.pool, s.clock.Now(), tim, petra)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if is() {
		t.Fatal("before the first day")
	}
	if _, err := s.setLevel(s.asTeacher(petra), 2, tim, s.levelID("Kindergarten")); code(err) != codes.PermissionDenied {
		t.Fatalf("a level before the first day: %v", err)
	}
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	if !is() {
		t.Fatal("in the period")
	}
	if _, err := s.setLevel(s.asTeacher(petra), 3, tim, s.levelID("Kindergarten")); err != nil {
		t.Fatalf("a level in the period: %v", err)
	}
	// The coach is told, as when another person acted.
	if !slices.Contains(s.notices(notify.KindStudentLevel), "Lukas Meier: core.student_level") {
		t.Fatalf("the coach: %v", s.notices(notify.KindStudentLevel))
	}
	if ok, err := people.IsCoachOf(context.Background(), s.pool, s.clock.Now(), "00000000-0000-4000-8000-000000000000", petra); err != nil || ok {
		t.Fatalf("an unknown student: %v %v", ok, err)
	}
	s.clock.Set(time.Date(2026, 11, 14, 0, 0, 1, 0, clock.Zurich))
	if is() {
		t.Fatal("after the last day")
	}

	// Malformed IDs.
	if _, err := s.setDeputy(ctx, 4, &corev1.SetCoachDeputyRequest{DeputyId: "x", DeputyUserId: petra, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}); code(err) != codes.NotFound {
		t.Fatalf("a malformed deputy_id: %v", err)
	}
	if _, err := s.setDeputy(ctx, 5, &corev1.SetCoachDeputyRequest{CoachUserId: "x", DeputyUserId: petra, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a malformed coach: %v", err)
	}
	if _, err := s.svc.RemoveCoachDeputy(ctx, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(6), DeputyId: "x"}); code(err) != codes.NotFound {
		t.Fatalf("remove a malformed one: %v", err)
	}
	if (&people.DeputyOverlapError{}).Error() == "" {
		t.Fatal("no text")
	}
}

// A change keeps a started first day and never moves a first day into the past; a coach change in the period revises the
// deputy's streams too (REALTIME-AND-TRANSPORT §3).
func TestCoachDeputy_editAndCoachChange(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	ctx := s.as("UP-12")
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	got, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)})
	if err != nil {
		t.Fatal(err)
	}
	id := got.GetDeputy().GetId()
	// Before the period: the first day may not move into the past.
	if _, err := s.setDeputy(ctx, 2, &corev1.SetCoachDeputyRequest{DeputyId: id, DeputyUserId: petra, FirstDay: day(2026, 10, 29), LastDay: day(2026, 11, 13)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a first day in the past: %v", err)
	}
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	// In the period: the started first day stays, another one in the past is refused.
	if _, err := s.setDeputy(ctx, 3, &corev1.SetCoachDeputyRequest{DeputyId: id, DeputyUserId: petra, FirstDay: day(2026, 11, 3), LastDay: day(2026, 11, 13)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a started first day moved: %v", err)
	}
	if _, err := s.setDeputy(ctx, 4, &corev1.SetCoachDeputyRequest{DeputyId: id, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 12)}); err != nil {
		t.Fatalf("the last day of a started period: %v", err)
	}
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(5), StudentIds: []string{s.nora()}, CoachUserId: simon}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(facts, petra) || !slices.Contains(facts, lukas) || !slices.Contains(facts, simon) {
		t.Fatalf("facts %v", facts)
	}
}

// Handing a running period (on 05.11.) to another teacher: the old deputy keeps her days until the switch, the new one
// starts on the first day entered, at the earliest today; everyone is told the right days.
func TestCoachDeputy_handOver(t *testing.T) {
	for _, c := range []struct {
		name     string
		first    *commonv1.LocalDate
		switchOn string
		oldEnds  string
	}{
		{"today", day(2026, 11, 2), "2026-11-05", "2026-11-04"},
		{"later", day(2026, 11, 10), "2026-11-10", "2026-11-09"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
			ctx := s.as("UP-12")
			lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
			got, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)})
			if err != nil {
				t.Fatal(err)
			}
			s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
			families := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindCoachDeputyFamily)
			moved, err := s.setDeputy(ctx, 2, &corev1.SetCoachDeputyRequest{DeputyId: got.GetDeputy().GetId(), DeputyUserId: simon, FirstDay: c.first, LastDay: day(2026, 11, 13)})
			if err != nil {
				t.Fatal(err)
			}
			if moved.GetDeputy().GetId() == got.GetDeputy().GetId() || moved.GetDeputy().GetName() != "Simon Hunziker" {
				t.Fatalf("the new period: %v", moved)
			}
			// The rows: the old deputy until the day before the switch, the new one from it.
			if s.count(`SELECT count(*) FROM coach_deputies WHERE deputy_user_id = $1::uuid AND period = daterange('2026-11-02', $2::date, '[]')`, petra, c.oldEnds) != 1 ||
				s.count(`SELECT count(*) FROM coach_deputies WHERE deputy_user_id = $1::uuid AND period = daterange($2::date, '2026-11-13', '[]')`, simon, c.switchOn) != 1 {
				t.Fatal("the ranges")
			}
			// Each acts as the coach on her own days only; Petra's decisions of the days before keep their coach.
			for _, on := range []string{"2026-11-02", c.oldEnds} {
				if !s.actsAs(lukas, petra, on) || s.actsAs(lukas, simon, on) {
					t.Fatalf("%s: Petra Lang's day", on)
				}
			}
			for _, on := range []string{c.switchOn, "2026-11-13"} {
				if s.actsAs(lukas, petra, on) || !s.actsAs(lukas, simon, on) {
					t.Fatalf("%s: Simon Hunziker's day", on)
				}
			}
			// One audit row with both.
			if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_DEPUTY_SET' AND before_value = 'Petra Lang · 2026-11-02|2026-11-13'
				AND after_value = 'Simon Hunziker · ' || $1 || '|2026-11-13'`, c.switchOn) != 1 {
				t.Fatal("the audit row")
			}
			// The old deputy, the new one and each family, with the days of the switch.
			newDays := []byte(c.switchOn + "|2026-11-13")
			if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND position($3::bytea IN payload) > 0`, notify.KindCoachDeputy, simon, newDays) != 1 {
				t.Fatal("the new deputy")
			}
			if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND position($2::bytea IN payload) > 0`, notify.KindCoachDeputyFamily, newDays); n != families {
				t.Fatalf("%d family notices with the new days, want %d", n, families)
			}
			oldDays := []byte("2026-11-02|" + c.oldEnds)
			told := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND position($3::bytea IN payload) > 0`, notify.KindCoachDeputy, petra, oldDays)
			if c.name == "later" && told != 1 || c.name == "today" && told != 0 {
				t.Fatalf("the old deputy's notice: %d", told)
			}
			if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, petra) != 2 {
				t.Fatal("the old deputy is told once more")
			}
		})
	}
}

// A running period handed to another teacher who starts after its last day changes nothing for the old deputy: nobody tells
// her a new end. The same deputy keeps a started period's first day: a later one is refused (the passed days stay covered).
func TestCoachDeputy_handOverAfterTheEndAndALaterFirstDay(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	ctx := s.as("UP-12")
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	got, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)})
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	// The same deputy with a later first day: refused, the days 02.11. to 04.11. stay hers.
	if _, err := s.setDeputy(ctx, 2, &corev1.SetCoachDeputyRequest{DeputyId: got.GetDeputy().GetId(), DeputyUserId: petra, FirstDay: day(2026, 11, 9), LastDay: day(2026, 11, 13)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a later first day of a started period: %v", err)
	}
	// The boundary: a first day of today is later than the started first day, so it is refused too.
	if _, err := s.setDeputy(ctx, 4, &corev1.SetCoachDeputyRequest{DeputyId: got.GetDeputy().GetId(), DeputyUserId: petra, FirstDay: day(2026, 11, 5), LastDay: day(2026, 11, 13)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a first day of today on a started period: %v", err)
	}
	if !s.actsAs(lukas, petra, "2026-11-03") {
		t.Fatal("the passed days lost their deputy")
	}
	before := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, petra)
	if _, err := s.setDeputy(ctx, 5, &corev1.SetCoachDeputyRequest{DeputyId: got.GetDeputy().GetId(), DeputyUserId: simon, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20)}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM coach_deputies WHERE deputy_user_id = $1::uuid AND period = daterange('2026-11-02', '2026-11-13', '[]')`, petra) != 1 {
		t.Fatal("the old period changed")
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachDeputy, petra); n != before {
		t.Fatalf("the old deputy was told %d more times, her days did not change", n-before)
	}
}

// The coach fact of authz (people.CoachRelations, authz.Relations.CoachOf) decides every coach check: the deputy holds it
// only from her first to her last day, a coach of another student never holds it for this one, and a former coach and her
// deputy lose it with the move.
func TestCoachRelations_denies(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	bg := context.Background()
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	tim := s.student("Tim", "Aebi")
	anna := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1013'`)
	if _, err := s.setDeputy(s.as("UP-12"), 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil {
		t.Fatal(err)
	}
	coachOf := func(user, student string) bool {
		t.Helper()
		r, err := people.CoachRelations(bg, s.pool, s.clock.Now(), user, student)
		if err != nil {
			t.Fatal(err)
		}
		return r.CoachOf(student)
	}
	if !coachOf(lukas, tim) || coachOf(petra, tim) {
		t.Fatal("before the first day: only the coach")
	}
	s.clock.Set(time.Date(2026, 11, 2, 0, 0, 1, 0, clock.Zurich))
	if !coachOf(petra, tim) || !coachOf(lukas, tim) || !coachOf(petra, s.nora()) {
		t.Fatal("on the first day: the deputy and the coach")
	}
	if coachOf(lukas, anna) || coachOf(petra, anna) || coachOf(simon, tim) {
		t.Fatal("a coach of another student, or her deputy, is not this student's coach")
	}
	if coachOf(petra, "x") || coachOf("x", tim) {
		t.Fatal("malformed IDs")
	}
	// A coach change: Lukas is a former coach of Tim, and his deputy no longer acts for Tim either.
	if _, err := s.svc.MoveCoachees(s.as("UP-09"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(2), StudentIds: []string{tim}, CoachUserId: simon}); err != nil {
		t.Fatal(err)
	}
	if coachOf(lukas, tim) || coachOf(petra, tim) || !coachOf(simon, tim) {
		t.Fatal("after the move: only the new coach")
	}
	s.clock.Set(time.Date(2026, 11, 14, 0, 0, 1, 0, clock.Zurich))
	if coachOf(petra, s.nora()) || s.actsAs(lukas, petra, "2026-11-14") || !coachOf(lukas, s.nora()) {
		t.Fatal("after the last day: only the coach")
	}
}

// ids reads the text column of a query.
func (s *site) ids(sql string, args ...any) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), sql, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// UJ-17.E106: a coach change during the deputy's period tells the old coach's deputy as it tells the old coach, one notice per
// student, also when the class is left without a class teacher (no coach any more); before and after her period she hears nothing.
//
// @UJ-17.E106
func TestCoachChange_tellsTheOldCoachsDeputy(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	told := func() int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindCoachChanged, petra)
	}
	coachees := s.ids(`SELECT e.student_id::text FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
		WHERE e.active_period @> '2026-11-02'::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY 1`, lukas)
	if len(coachees) < 4 {
		t.Fatalf("Lukas Meier has %d coachees", len(coachees))
	}
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.setDeputy(ctx, 1, &corev1.SetCoachDeputyRequest{CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 13)}); err != nil {
		t.Fatal(err)
	}
	move := func(n int, students ...string) {
		t.Helper()
		if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(n), StudentIds: students, CoachUserId: simon}); err != nil {
			t.Fatal(err)
		}
	}
	move(2, coachees[0])
	if n := told(); n != 0 {
		t.Fatalf("before her period: %d notices", n)
	}
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	move(3, coachees[1], coachees[2])
	if n := told(); n != 2 {
		t.Fatalf("during her period: %d notices, want one per student", n)
	}
	s.clock.Set(time.Date(2026, 11, 14, 9, 0, 0, 0, clock.Zurich))
	move(4, coachees[3])
	if n := told(); n != 2 {
		t.Fatalf("after her period: %d notices", n)
	}

	// The class teacher of a class is taken away: its students without an own coach have none any more.
	os89 := s.class("OS 8/9")
	follow := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL`, os89)
	if follow == 0 {
		t.Fatal("the seed has no student that follows the class teacher")
	}
	if _, err := s.setDeputy(ctx, 5, &corev1.SetCoachDeputyRequest{CoachUserId: simon, DeputyUserId: petra, FirstDay: day(2026, 11, 14), LastDay: day(2026, 11, 20)}); err != nil {
		t.Fatal(err)
	}
	s.mustSaveClass(s.as("UP-09"), 6, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ConfirmNoCoach: true})
	if n := told(); n != 2+follow {
		t.Fatalf("no coach any more: %d notices, want %d", n-2, follow)
	}
}

// UJ-16.S95, S96, E85, issue #519: a coach enters her own deputy, for single coachees and without a word to the families; the school admins hear of it.
func TestCoachDeputy_byTheCoach(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 30, 9, 0, 0, 0, clock.Zurich))
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	own := s.asTeacher(lukas)
	page, err := s.svc.GetOwnDeputies(own, &corev1.GetOwnDeputiesRequest{})
	if err != nil || len(page.Coachees) != 10 || len(page.Deputies) != 0 || slices.ContainsFunc(page.Teachers, func(c *corev1.DeputyChoice) bool { return c.Id == lukas }) {
		t.Fatalf("his page: %v %v", page, err)
	}
	leo := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)[0]
	mael := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)[0]
	req := func(n int, change func(*corev1.SetCoachDeputyRequest)) (*corev1.SetCoachDeputyResponse, error) {
		r := &corev1.SetCoachDeputyRequest{IdempotencyKey: key(n), CoachUserId: lukas, DeputyUserId: petra, FirstDay: day(2026, 11, 2), LastDay: day(2026, 11, 4), StudentIds: []string{leo}}
		change(r)
		return s.svc.SetCoachDeputy(own, r)
	}
	set, err := req(1, func(*corev1.SetCoachDeputyRequest) {})
	if err != nil || !set.Deputy.Selected || !slices.Equal(set.Deputy.StudentIds, []string{leo}) || set.Deputy.TellFamilies {
		t.Fatalf("set: %v %v", set, err)
	}
	if got := s.notices(notify.KindCoachDeputy); !slices.Equal(got, []string{"Petra Lang: core.coach_deputy"}) {
		t.Fatalf("staff: %v", got)
	}
	if got := s.notices(notify.KindCoachDeputyOffice); len(got) == 0 || !strings.HasPrefix(got[0], "Karin Tobler:") {
		t.Fatalf("school admins: %v", got)
	}
	children := func() int {
		return s.count(`SELECT count(DISTINCT subject_id) FROM notifications WHERE kind = $1`, notify.KindCoachDeputyFamily)
	}
	covers := func(student, on string) bool {
		return s.count(`SELECT count(*) WHERE acts_as_coach_of($1::uuid, $2::uuid, $3::uuid, $4::date)`, student, lukas, petra, on) == 1
	}
	if children() != 0 || !covers(leo, "2026-11-04") || covers(mael, "2026-11-04") || covers(leo, "2026-11-05") {
		t.Fatalf("told %d families; Leo %v, Mael %v, the day after %v", children(), covers(leo, "2026-11-04"), covers(mael, "2026-11-04"), covers(leo, "2026-11-05"))
	}
	s.clock.Set(time.Date(2026, 11, 3, 9, 0, 0, 0, clock.Zurich))
	today := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	if rel, err := people.CoachRelations(context.Background(), s.pool, today, petra); err != nil || !rel.CoachOf(leo) || rel.CoachOf(mael) {
		t.Fatalf("her rights: %v", err)
	}
	mirjam := s.user("Mirjam", "Keller")
	seen := func() string {
		t.Helper()
		list, err := people.MyChildren(context.Background(), s.pool, today, mirjam)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, c := range list {
			out = append(out, c.FirstName+":"+c.DeputyName)
		}
		return strings.Join(out, " ")
	}
	if got := seen(); got != "Leo: Norah:" {
		t.Errorf("a family that was not told sees %q", got)
	}
	// With *Eltern informieren* the family hears of this child alone, and sees who stands in.
	if _, err := req(2, func(r *corev1.SetCoachDeputyRequest) { r.DeputyId, r.TellFamilies = set.Deputy.Id, true }); err != nil {
		t.Fatal(err)
	}
	if got := seen(); children() != 1 || got != "Leo:Petra Lang Norah:" {
		t.Errorf("told: %d children, she sees %q", children(), got)
	}
	// Another child instead: his family hears of it, Leo's that it is over.
	leoHeard := func() int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid AND user_id = $3::uuid`, notify.KindCoachDeputyFamily, leo, mirjam)
	}
	if _, err := req(3, func(r *corev1.SetCoachDeputyRequest) {
		r.DeputyId, r.TellFamilies, r.StudentIds = set.Deputy.Id, true, []string{mael}
	}); err != nil {
		t.Fatal(err)
	}
	if got := seen(); children() != 2 || leoHeard() != 2 || got != "Leo: Norah:" {
		t.Errorf("another child: %d children, Leo's family %d times, she sees %q", children(), leoHeard(), got)
	}
	for name, c := range map[string]struct {
		change func(*corev1.SetCoachDeputyRequest)
		code   codes.Code
		msg    string
	}{
		"for a colleague": {func(r *corev1.SetCoachDeputyRequest) { r.CoachUserId = simon }, codes.PermissionDenied, "coach"},
		"no coachee of his": {func(r *corev1.SetCoachDeputyRequest) {
			r.StudentIds = s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Julia' AND last_name = 'Widmer'`)
		}, codes.InvalidArgument, "student_ids"},
		"no ID":                    {func(r *corev1.SetCoachDeputyRequest) { r.StudentIds = []string{"x"} }, codes.InvalidArgument, "student_ids"},
		"an unknown one to change": {func(r *corev1.SetCoachDeputyRequest) { r.DeputyId = key(99) }, codes.PermissionDenied, "coach"},
	} {
		if _, err := req(20, func(r *corev1.SetCoachDeputyRequest) {
			r.FirstDay, r.LastDay = day(2026, 12, 1), day(2026, 12, 2)
			c.change(r)
		}); code(err) != c.code || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The deputy neither changes nor ends it; he does.
	if _, err := s.svc.RemoveCoachDeputy(s.asTeacher(petra), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(30), DeputyId: set.Deputy.Id}); code(err) != codes.PermissionDenied {
		t.Errorf("the deputy ends it: %v", err)
	}
	if _, err := s.svc.RemoveCoachDeputy(own, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(31), DeputyId: set.Deputy.Id}); err != nil {
		t.Fatal(err)
	}
	if covers(mael, "2026-11-03") || !covers(mael, "2026-11-02") {
		t.Error("after the end she has no right, and the day before stays hers")
	}
	if _, err := s.svc.GetOwnDeputies(s.as("UP-12"), &corev1.GetOwnDeputiesRequest{}); code(err) != codes.PermissionDenied {
		t.Errorf("the secretary's own deputies: %v", err)
	}
}

// An appointment for single coachees that is changed later: whoever left the coach meanwhile goes out of it without a question, and it never becomes one for
// all of them. A reader asks whom she stands in for.
func TestCoachDeputy_aChosenCoacheeLeaves(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 11, 3, 9, 0, 0, 0, clock.Zurich))
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	leo := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)[0]
	mael := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)[0]
	set := func(n int, id string, last *commonv1.LocalDate, students ...string) (*corev1.CoachDeputy, error) {
		out, err := s.svc.SetCoachDeputy(s.asTeacher(lukas), &corev1.SetCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: id, CoachUserId: lukas, DeputyUserId: petra,
			FirstDay: day(2026, 11, 3), LastDay: last, StudentIds: students})
		return out.GetDeputy(), err
	}
	d, err := set(1, "", day(2026, 11, 6), leo, mael)
	if err != nil {
		t.Fatal(err)
	}
	ctx, today := context.Background(), time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	in, err := people.StandsInFor(ctx, s.pool, today, petra)
	if err != nil || !in.Covers(lukas, leo) || in.Covers(lukas, s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Tim' AND last_name = 'Aebi'`)[0]) || in.Covers(simon, leo) {
		t.Errorf("whom she stands in for: %v %v", in, err)
	}
	if _, err := s.svc.MoveCoachees(s.as("UP-12"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(2), StudentIds: []string{leo}, CoachUserId: simon}); err != nil {
		t.Fatal(err)
	}
	if d, err = set(3, d.Id, day(2026, 11, 10), leo, mael); err != nil || !slices.Equal(d.StudentIds, []string{mael}) {
		t.Errorf("without Leo: %v %v", d, err)
	}
	if _, err := set(4, d.Id, day(2026, 11, 11), leo); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "student_ids" {
		t.Errorf("only somebody who left: %v", err)
	}
	for name, id := range map[string]string{"no ID": "x", "an unknown one": key(50)} {
		if _, err := s.svc.RemoveCoachDeputy(s.asTeacher(lukas), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(5), DeputyId: id}); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := people.StandsInFor(gone, s.pool, today, petra); err == nil {
		t.Error("whom she stands in for, without an answer of the database")
	}
	if _, err := people.DeputyFor(gone, s.pool, today, lukas, mael); err == nil {
		t.Error("who stands in, without an answer of the database")
	}
	if _, err := s.svc.GetOwnDeputies(session.WithPrincipal(gone, session.Principal{UserID: lukas, Roles: authz.RoleTeacher}), &corev1.GetOwnDeputiesRequest{}); err == nil {
		t.Error("his page, without an answer of the database")
	}
	if _, err := s.svc.GetOwnDeputies(ctx, &corev1.GetOwnDeputiesRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("nobody: %v", err)
	}
}

// A family hears of the end only when nobody stands in for its child any more, and only when it heard of the beginning: whoever takes the tick away, or gives the
// days to somebody else without it, tells the families nothing, because their child still has a deputy. The end that comes later is told all the same.
func TestCoachDeputy_familiesHearOfTheEndOnce(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 11, 3, 9, 0, 0, 0, clock.Zurich))
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	leo := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)[0]
	mael := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)[0]
	n, year, month, first, last := 0, 2026, 11, 3, 20
	own := s.asTeacher(lukas)
	set := func(id, deputy string, tell bool, students ...string) string {
		t.Helper()
		n++
		out, err := s.svc.SetCoachDeputy(own, &corev1.SetCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: id, CoachUserId: lukas, DeputyUserId: deputy,
			FirstDay: day(year, month, first), LastDay: day(year, month, last), StudentIds: students, TellFamilies: tell})
		if err != nil {
			t.Fatal(err)
		}
		return out.Deputy.Id
	}
	end := func(id string) {
		t.Helper()
		n++
		if _, err := s.svc.RemoveCoachDeputy(own, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: id}); err != nil {
			t.Fatal(err)
		}
	}
	heard := s.familyReads()
	want := func(what, ofLeo, ofMael string) {
		t.Helper()
		if l, m := heard(leo), heard(mael); l != ofLeo || m != ofMael {
			t.Errorf("%s: Leo %q, Mael %q; want %q, %q", what, l, m, ofLeo, ofMael)
		}
	}

	id := set("", petra, true)
	want("told", "Petra Lang from", "Petra Lang from")
	id = set(id, petra, false)
	want("the tick goes, she goes on", "", "")
	end(id)
	want("ended on the first day", "Petra Lang does not come", "Petra Lang does not come")

	id = set("", petra, true)
	want("told again", "Petra Lang from", "Petra Lang from")
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	id = set(id, simon, false)
	want("somebody else takes over without the tick", "", "")
	end(id)
	want("nobody stands in any more", "Petra Lang ends", "Petra Lang ends")

	month = 12
	id = set("", petra, true, leo, mael)
	want("two of them", "Petra Lang from", "Petra Lang from")
	id = set(id, petra, false, mael)
	want("Leo goes out of it, Mael stays without the tick", "Petra Lang does not come", "")
	end(id)
	want("the end for Mael", "", "Petra Lang does not come")

	end(set("", petra, false))
	want("never told", "", "")

	// The days that were told get shorter: by the coach, or because somebody else takes over later for the others alone.
	year, month, last = 2027, 2, 20
	s.clock.Set(time.Date(2027, 2, 3, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM coach_deputies`); err != nil {
		t.Fatal(err)
	}
	id = set("", petra, true)
	want("told once more", "Petra Lang from", "Petra Lang from")
	last = 10
	id = set(id, petra, false)
	want("until the 10th without the tick", "Petra Lang until 2027-02-10", "Petra Lang until 2027-02-10")
	last = 20
	id = set(id, petra, false)
	want("longer again without the tick", "", "")
	id = set(id, petra, true)
	want("and told", "Petra Lang until 2027-02-20", "Petra Lang until 2027-02-20")

	s.clock.Set(time.Date(2027, 2, 5, 9, 0, 0, 0, clock.Zurich))
	first = 10
	simons := set(id, simon, false)
	want("Simon follows from the 10th without the tick", "", "")
	s.clock.Set(time.Date(2027, 2, 6, 9, 0, 0, 0, clock.Zurich))
	end(simons)
	want("he does not, and she goes on until the 9th", "Petra Lang until 2027-02-09", "Petra Lang until 2027-02-09")
	end(id)
	want("she ends", "Petra Lang ends", "Petra Lang ends")

	first = 6
	id = set("", petra, true)
	want("a last time", "Petra Lang from", "Petra Lang from")
	s.clock.Set(time.Date(2027, 2, 7, 9, 0, 0, 0, clock.Zurich))
	first = 10
	simons = set(id, simon, false, mael)
	want("Simon follows for Mael alone", "Petra Lang until 2027-02-09", "")
	s.clock.Set(time.Date(2027, 2, 11, 9, 0, 0, 0, clock.Zurich))
	end(simons)
	want("his end, when hers is over", "", "Petra Lang ends")
}

// familyReads answers, for a child, what her family read about deputies since the last look: "Petra Lang from", "Petra Lang until 2026-11-10", "Petra Lang ends"
// (she stood in, and the coach is the coach again) or "Petra Lang does not come" (she never began).
func (s *site) familyReads() func(child string) string {
	seen := map[string]int{}
	return func(child string) string {
		s.t.Helper()
		var out []string
		all := s.ids(`SELECT encode(payload, 'hex') FROM notifications n JOIN guardians g USING (user_id) JOIN student_guardians sg USING (guardian_id)
			WHERE n.kind = $1 AND n.subject_id = $2::uuid AND sg.student_id = $2::uuid AND g.guardian_id = (SELECT guardian_id FROM student_guardians WHERE student_id = $2::uuid AND custody ORDER BY guardian_id LIMIT 1)
			ORDER BY n.created_at, n.notification_id`, notify.KindCoachDeputyFamily, child)
		for _, x := range all[seen[child]:] {
			b, err := hex.DecodeString(x)
			if err != nil {
				s.t.Fatal(err)
			}
			p, err := notify.ParseParams(b)
			if err != nil {
				s.t.Fatal(err)
			}
			switch _, last, _ := strings.Cut(p.After, "|"); {
			case p.After == "" && p.Before != "":
				out = append(out, p.Subject+" does not come")
			case p.After == "":
				out = append(out, p.Subject+" ends")
			case p.Before != "":
				out = append(out, p.Subject+" until "+last)
			default:
				out = append(out, p.Subject+" from")
			}
		}
		seen[child] = len(all)
		return strings.Join(out, ", ")
	}
}

// What each family reads after every way to change a deputy: hand over today, later or for a shorter time, shorten, lengthen or end; with the tick, without it or
// with the tick set later; for all coachees or for single ones. Petra stands in from the 3rd to the 20th; it is the 5th. The rules are
// those of familyNews; this is what they come to for the coach who changes his deputy.
func TestCoachDeputy_whatEachFamilyReads(t *testing.T) {
	s := newSite(t)
	lukas, petra, simon := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	leo := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)[0]
	mael := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)[0]
	own, n := s.asTeacher(lukas), 0
	const (
		tick, quiet = true, false
		P, S        = "Petra Lang", "Simon Hunziker"
		from, ends  = " from", " ends"
		until4      = " until 2026-11-04"
		until9      = " until 2026-11-09"
		until10     = " until 2026-11-10"
		off         = " does not come"
	)
	all, onlyLeo, onlyMael := []string(nil), []string{leo}, []string{mael}
	// A step on a day of November: deputy "" ends the appointment. It changes the last one; a day below 0 ends the first one.
	type step struct {
		on          int
		deputy      string
		first, last int
		tell        bool
		who         []string
		leo, mael   string
	}
	begin := step{3, petra, 3, 20, tick, all, P + from, P + from}
	beginQuiet := step{3, petra, 3, 20, quiet, all, "", ""}
	beginLeo := step{3, petra, 3, 20, tick, onlyLeo, P + from, ""}
	today := step{3, petra, 5, 20, tick, all, P + from, P + from}
	later := step{3, petra, 10, 20, tick, all, P + from, P + from}
	for name, steps := range map[string][]step{
		"today, tick":                           {begin, {5, simon, 5, 20, tick, all, S + from, S + from}, {on: 9, leo: S + ends, mael: S + ends}},
		"today, no tick":                        {begin, {5, simon, 5, 20, quiet, all, "", ""}, {on: 9, leo: P + ends, mael: P + ends}},
		"today, tick two days later":            {begin, {5, simon, 5, 20, quiet, all, "", ""}, {7, simon, 5, 20, tick, all, S + from, S + from}, {on: 9, leo: S + ends, mael: S + ends}},
		"today, tick, Mael alone":               {begin, {5, simon, 5, 20, tick, onlyMael, P + ends, S + from}, {on: 9, mael: S + ends}},
		"today, no tick, Mael alone":            {begin, {5, simon, 5, 20, quiet, onlyMael, P + ends, ""}, {7, simon, 5, 20, tick, onlyMael, "", S + from}},
		"today, tick, from Leo to all":          {beginLeo, {5, simon, 5, 20, tick, all, S + from, S + from}},
		"today, no tick, from Leo to all":       {beginLeo, {5, simon, 5, 20, quiet, all, "", ""}, {on: 9, leo: P + ends}},
		"today, tick, from Leo to Mael":         {beginLeo, {5, simon, 5, 20, tick, onlyMael, P + ends, S + from}},
		"today and shorter, tick":               {begin, {5, simon, 5, 10, tick, all, S + from + ", " + P + until4, S + from + ", " + P + until4}, {on: 9, leo: S + ends, mael: S + ends}},
		"today and shorter, no tick":            {begin, {5, simon, 5, 10, quiet, all, P + until4, P + until4}, {7, simon, 5, 10, tick, all, S + from, S + from}},
		"today, nobody was told, tick":          {beginQuiet, {5, simon, 5, 20, tick, all, S + from, S + from}},
		"today, nobody was told, no tick":       {beginQuiet, {5, simon, 5, 20, quiet, all, "", ""}, {on: 9}},
		"later, tick, and he does not come":     {begin, {5, simon, 10, 20, tick, all, S + from, S + from}, {on: 6, leo: S + off, mael: S + off}},
		"later, tick, and he ends":              {begin, {5, simon, 10, 20, tick, all, S + from, S + from}, {on: 12, leo: S + ends, mael: S + ends}},
		"later, no tick, and he does not come":  {begin, {5, simon, 10, 20, quiet, all, "", ""}, {on: 6, leo: P + until9, mael: P + until9}},
		"later, no tick, and he ends":           {begin, {5, simon, 10, 20, quiet, all, "", ""}, {on: 12, leo: P + ends, mael: P + ends}},
		"later, tick before his first day":      {begin, {5, simon, 10, 20, quiet, all, "", ""}, {6, simon, 10, 20, tick, all, S + from, S + from}},
		"later, tick after his first day":       {begin, {5, simon, 10, 20, quiet, all, "", ""}, {12, simon, 10, 20, tick, all, S + from, S + from}},
		"later, tick, Mael alone":               {begin, {5, simon, 10, 20, tick, onlyMael, P + until9, S + from}},
		"later, no tick, Mael alone":            {begin, {5, simon, 10, 20, quiet, onlyMael, P + until9, ""}, {12, simon, 10, 20, tick, onlyMael, "", S + from}},
		"later, tick, from Leo to all":          {beginLeo, {5, simon, 10, 20, tick, all, S + from, S + from}},
		"after her last day, tick":              {begin, {5, simon, 25, 28, tick, all, S + from, S + from}, {on: 6, leo: S + off, mael: S + off}},
		"after her last day, no tick":           {begin, {5, simon, 25, 28, quiet, all, "", ""}, {on: 6}},
		"not begun, on the same days, tick":     {later, {5, simon, 10, 20, tick, all, S + from, S + from}},
		"not begun, on the same days, no tick":  {later, {5, simon, 10, 20, quiet, all, "", ""}, {on: 6, leo: P + off, mael: P + off}},
		"not begun, for Mael alone, tick":       {later, {5, simon, 12, 20, tick, onlyMael, P + off, S + from + ", " + P + off}},
		"not begun, to other days, tick":        {later, {5, simon, 25, 28, tick, all, S + from + ", " + P + off, S + from + ", " + P + off}},
		"not begun, to other days, no tick":     {later, {5, simon, 25, 28, quiet, all, P + off, P + off}},
		"not begun, she herself later, tick":    {later, {5, petra, 25, 28, tick, all, P + " until 2026-11-28", P + " until 2026-11-28"}},
		"begins today, he takes later, tick":    {today, {5, simon, 10, 20, tick, all, S + from + ", " + P + off, S + from + ", " + P + off}},
		"begins today, he takes a part, tick":   {today, {5, simon, 5, 10, tick, all, S + from + ", " + P + off, S + from + ", " + P + off}},
		"begins today, ended":                   {today, {on: 5, leo: P + off, mael: P + off}},
		"shorter, tick":                         {begin, {5, petra, 3, 10, tick, all, P + until10, P + until10}},
		"shorter, no tick":                      {begin, {5, petra, 3, 10, quiet, all, P + until10, P + until10}, {6, petra, 3, 10, tick, all, "", ""}},
		"shorter, tick, Mael alone":             {begin, {5, petra, 3, 10, tick, onlyMael, P + ends, P + until10}},
		"shorter, no tick, Mael alone":          {begin, {5, petra, 3, 10, quiet, onlyMael, P + ends, P + until10}},
		"shorter, nobody was told, no tick":     {beginQuiet, {5, petra, 3, 10, quiet, all, "", ""}},
		"longer, no tick, then tick":            {begin, {5, petra, 3, 25, quiet, all, "", ""}, {6, petra, 3, 25, tick, all, P + " until 2026-11-25", P + " until 2026-11-25"}},
		"the same days, tick later":             {beginQuiet, {5, petra, 3, 20, tick, all, P + from, P + from}},
		"ended":                                 {begin, {on: 5, leo: P + ends, mael: P + ends}},
		"ended, Leo alone":                      {beginLeo, {on: 5, leo: P + ends}},
		"ended, nobody was told":                {beginQuiet, {on: 5}},
		"ended before the first day":            {later, {on: 5, leo: P + off, mael: P + off}},
		"twice today, tick and tick":            {begin, {5, simon, 5, 20, tick, all, S + from, S + from}, {7, petra, 7, 20, tick, all, P + from, P + from}, {on: 9, leo: P + ends, mael: P + ends}},
		"twice, back to her without the tick":   {begin, {5, simon, 5, 20, tick, all, S + from, S + from}, {7, petra, 7, 20, quiet, all, "", ""}, {on: 9, leo: S + ends, mael: S + ends}},
		"both told, and the first one is ended": {begin, {5, simon, 10, 20, tick, all, S + from, S + from}, {on: -6, leo: P + ends, mael: P + ends}},
	} {
		s.exec(`DELETE FROM coach_deputies`)
		s.exec(`DELETE FROM notifications`)
		heard := s.familyReads()
		first, id := "", ""
		for i, x := range steps {
			day1 := x.on
			if day1 < 0 { // ends the first appointment, not the last one
				day1, id = -day1, first
			}
			s.clock.Set(time.Date(2026, 11, day1, 9, 0, 0, 0, clock.Zurich))
			n++
			var err error
			if x.deputy == "" {
				_, err = s.svc.RemoveCoachDeputy(own, &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: id})
			} else {
				var out *corev1.SetCoachDeputyResponse
				if out, err = s.svc.SetCoachDeputy(own, &corev1.SetCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: id, CoachUserId: lukas, DeputyUserId: x.deputy,
					FirstDay: day(2026, 11, x.first), LastDay: day(2026, 11, x.last), StudentIds: x.who, TellFamilies: x.tell}); err == nil {
					if id = out.Deputy.Id; i == 0 {
						first = id
					}
				}
			}
			if err != nil {
				t.Fatalf("%s, step %d: %v", name, i, err)
			}
			if l, m := heard(leo), heard(mael); l != x.leo || m != x.mael {
				t.Errorf("%s, step %d: Leo %q, Mael %q; want %q, %q", name, i, l, m, x.leo, x.mael)
			}
		}
	}
}

// Another coach: the family reads who the coach is now, so what it knew of the deputies of the one before is over without a word, and it hears who stands in for the
// new one. What becomes of the old deputy later is nothing to it.
func TestCoachDeputy_theCoachChanges(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 11, 3, 9, 0, 0, 0, clock.Zurich))
	lukas, petra, simon, miriam := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Simon", "Hunziker"), s.user("Miriam", "Hofer")
	leo := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)[0]
	mael := s.ids(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)[0]
	heard, n := s.familyReads(), 0
	set := func(coach, deputy string) string {
		t.Helper()
		n++
		out, err := s.svc.SetCoachDeputy(s.asTeacher(coach), &corev1.SetCoachDeputyRequest{IdempotencyKey: key(n), CoachUserId: coach, DeputyUserId: deputy,
			FirstDay: day(2026, 11, 3), LastDay: day(2026, 11, 20), TellFamilies: true})
		if err != nil {
			t.Fatal(err)
		}
		return out.Deputy.Id
	}
	move := func(coach string) {
		t.Helper()
		n++
		if _, err := s.svc.MoveCoachees(s.as("UP-12"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(n), StudentIds: []string{leo}, CoachUserId: coach}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what, ofLeo, ofMael string) {
		t.Helper()
		if l, m := heard(leo), heard(mael); l != ofLeo || m != ofMael {
			t.Errorf("%s: Leo %q, Mael %q; want %q, %q", what, l, m, ofLeo, ofMael)
		}
	}
	hers := set(lukas, petra)
	want("told", "Petra Lang from", "Petra Lang from")
	set(miriam, simon)
	want("the deputy of another coach", "", "")
	move(miriam)
	want("Leo has another coach", "Simon Hunziker from", "")
	move(petra)
	want("and one without a deputy", "", "")
	move(lukas)
	want("and the first one again", "Petra Lang from", "")
	move(petra)
	s.clock.Set(time.Date(2026, 11, 5, 9, 0, 0, 0, clock.Zurich))
	n++
	if _, err := s.svc.RemoveCoachDeputy(s.asTeacher(lukas), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(n), DeputyId: hers}); err != nil {
		t.Fatal(err)
	}
	want("the end of the deputy of the former coach", "", "Petra Lang ends")
	move(miriam)
	want("two days later the other coach again", "Simon Hunziker from", "")
	if got := s.lastTold(leo); got != "2026-11-05|2026-11-20" {
		t.Errorf("the family reads of the days %q, want them from the change on", got)
	}
}

// nextYear enters the school year 2027/28 with a class of each coach and the children of each; it begins on 16 August 2027. It returns the last day of this one.
func (s *site) nextYear(classes map[string][]string) time.Time {
	s.t.Helper()
	end, err := time.Parse(time.DateOnly, s.id(`SELECT max(upper(active_period) - 1)::text FROM student_enrollments`))
	if err != nil {
		s.t.Fatal(err)
	}
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	for coach, children := range classes {
		class := s.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Neu ' || $1, $1::uuid FROM academic_years WHERE name = '2027/28' RETURNING class_id::text`, coach)
		s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT unnest($1::uuid[]), $2::uuid, 5, '[2027-08-16,2028-07-08)'`, children, class)
	}
	return end
}

// lastTold is the period in the newest notice about a deputy of a child, "" for none.
func (s *site) lastTold(child string) string {
	s.t.Helper()
	for _, x := range s.ids(`SELECT encode(payload, 'hex') FROM notifications WHERE kind = $1 AND subject_id = $2::uuid ORDER BY created_at DESC, notification_id DESC LIMIT 1`, notify.KindCoachDeputyFamily, child) {
		b, _ := hex.DecodeString(x)
		p, err := notify.ParseParams(b)
		if err != nil {
			s.t.Fatal(err)
		}
		return p.After
	}
	return ""
}

// Who the coach of a child is depends on the day. Leo stays with Lukas in the next school year, Lara comes to him, Mael goes to Miriam: each family reads of his
// deputy on the days on which the child is with him, and of every change of what it was told, in June, in the holidays and after a move of this year.
func TestCoachDeputy_acrossTheSchoolYears(t *testing.T) {
	type step struct {
		on, first, last   time.Time // no first day: the appointment ends
		leo, lara, mael   string
		toLeo, toLara, to string // the days in the newest notice of Leo, Lara and Mael, "" for not asked
	}
	d := func(m time.Month, day int) time.Time { return time.Date(2027, m, day, 0, 0, 0, 0, time.UTC) }
	const from, off, ends = "Petra Lang from", "Petra Lang does not come", "Petra Lang ends"
	for name, steps := range map[string][]step{
		"for the first weeks, then removed": {{on: d(6, 14), first: d(8, 20), last: d(8, 31), leo: from, lara: from}, {on: d(6, 21), leo: off, lara: off}},
		"for the first weeks, then shorter": {{on: d(6, 14), first: d(8, 20), last: d(8, 31), leo: from, lara: from},
			{on: d(6, 21), first: d(8, 20), last: d(8, 25), leo: "Petra Lang until 2027-08-25", lara: "Petra Lang until 2027-08-25"}},
		"removed in the holidays": {{on: d(6, 14), first: d(8, 20), last: d(8, 31), leo: from, lara: from}, {on: d(8, 2), leo: off, lara: off}},
		"over the holidays, then ended in them": {
			{on: d(6, 14), first: d(6, 21), last: d(8, 31), leo: from, lara: from, mael: from, toLeo: "2027-06-21|2027-08-31", toLara: "2027-08-16|2027-08-31", to: "2027-06-21|2027-08-15"},
			{on: d(8, 2), leo: ends, lara: off, mael: ends}},
	} {
		s := newSite(t)
		lukas, petra, miriam := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer")
		leo, mael, lara := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Lara", "Wenger")
		s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, miriam)
		s.nextYear(map[string][]string{lukas: {leo, lara}, miriam: {mael}})
		heard, id := s.familyReads(), ""
		for i, x := range steps {
			s.clock.Set(time.Date(2027, x.on.Month(), x.on.Day(), 9, 0, 0, 0, clock.Zurich))
			if x.first.IsZero() {
				if _, err := s.svc.RemoveCoachDeputy(s.asTeacher(lukas), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(i + 1), DeputyId: id}); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			} else {
				out, err := s.svc.SetCoachDeputy(s.asTeacher(lukas), &corev1.SetCoachDeputyRequest{IdempotencyKey: key(i + 1), DeputyId: id, CoachUserId: lukas, DeputyUserId: petra,
					FirstDay: day(2027, int(x.first.Month()), x.first.Day()), LastDay: day(2027, int(x.last.Month()), x.last.Day()), TellFamilies: true})
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				id = out.Deputy.Id
				// The form of the next change names the families the server compares.
				own, err := s.svc.GetOwnDeputies(s.asTeacher(lukas), &corev1.GetOwnDeputiesRequest{})
				if err != nil {
					t.Fatal(err)
				}
				for child, told := range map[string]bool{leo: x.leo != "", lara: x.lara != "", mael: x.mael != ""} {
					if slices.Contains(own.Deputies[0].ToldStudentIds, child) != told {
						t.Errorf("%s, step %d: the form says %v, and a family told is %t", name, i, own.Deputies[0].ToldStudentIds, told)
					}
				}
			}
			if a, b, c := heard(leo), heard(lara), heard(mael); a != x.leo || b != x.lara || c != x.mael {
				t.Errorf("%s, step %d: Leo %q, Lara %q, Mael %q; want %q, %q, %q", name, i, a, b, c, x.leo, x.lara, x.mael)
			}
			for child, want := range map[string]string{leo: x.toLeo, lara: x.toLara, mael: x.to} {
				if got := s.lastTold(child); want != "" && got != want {
					t.Errorf("%s, step %d: the days %q, want %q", name, i, got, want)
				}
			}
		}
	}
}

// Leo moves to Miriam for the rest of this school year; in the next one Lukas is his coach again. Nobody tells his family of Miriam's deputy of August, and what
// it knows of the one of Lukas stays and is corrected.
func TestCoachDeputy_aMoveOfThisYearAlone(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2027, 6, 14, 9, 0, 0, 0, clock.Zurich))
	lukas, petra, miriam, simon, leo := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer"), s.user("Simon", "Hunziker"), s.student("Leo", "Keller")
	s.nextYear(map[string][]string{lukas: {leo}})
	set := func(n int, coach, deputy string) string {
		t.Helper()
		out, err := s.setDeputy(s.as("UP-12"), n, &corev1.SetCoachDeputyRequest{CoachUserId: coach, DeputyUserId: deputy, FirstDay: day(2027, 8, 20), LastDay: day(2027, 8, 31)})
		if err != nil {
			t.Fatal(err)
		}
		return out.Deputy.Id
	}
	heard := s.familyReads()
	his := set(1, lukas, petra)
	set(2, miriam, simon)
	if got := heard(leo); got != "Petra Lang from" {
		t.Fatalf("before the move the family reads %q", got)
	}
	if _, err := s.svc.MoveCoachees(s.as("UP-12"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(3), StudentIds: []string{leo}, CoachUserId: miriam}); err != nil {
		t.Fatal(err)
	}
	if got := heard(leo); got != "" {
		t.Errorf("with the move the family reads %q", got)
	}
	if _, err := s.svc.RemoveCoachDeputy(s.as("UP-12"), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(4), DeputyId: his}); err != nil {
		t.Fatal(err)
	}
	if got := heard(leo); got != "Petra Lang does not come" {
		t.Errorf("after the end of the one it knew of the family reads %q", got)
	}
}

// A change of the coach and one of her deputy at the same moment, in both orders: the later one waits and knows of the first, so the family reads of the deputy
// it has, with the last day that holds.
func TestCoachDeputy_whileTheCoachChanges(t *testing.T) {
	bg := context.Background()
	for _, moveFirst := range []bool{true, false} {
		s := newSite(t)
		now := time.Date(2026, 11, 3, 9, 0, 0, 0, clock.Zurich)
		s.clock.Set(now)
		today := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
		miriam, simon, leo := s.user("Miriam", "Hofer"), s.user("Simon", "Hunziker"), s.student("Leo", "Keller")
		karin := s.user("Karin", "Tobler")
		actor := people.Actor{UserID: karin, Roles: authz.RoleSchoolAdmin}
		in := people.DeputyInput{CoachUserID: miriam, DeputyUserID: simon, First: today, Last: today.AddDate(0, 0, 17), Tell: true}
		move := func(tx pgx.Tx) error {
			batch := notify.NewBatch(karin, now)
			if _, err := people.MoveCoachees(bg, tx, now, today, actor, []string{leo}, miriam, "", batch); err != nil {
				return err
			}
			return batch.Close(bg, tx)
		}
		set := func(tx pgx.Tx) error {
			batch := notify.NewBatch(karin, now)
			if _, err := people.SetCoachDeputy(bg, tx, now, today, actor, in, batch); err != nil {
				return err
			}
			return batch.Close(bg, tx)
		}
		first, second, want := move, set, "2026-11-03|2026-11-20"
		if !moveFirst {
			// She has the deputy already; he stays for a shorter time.
			var c people.DeputyChange
			if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) (err error) {
				batch := notify.NewBatch(karin, now)
				if c, err = people.SetCoachDeputy(bg, tx, now, today, actor, in, batch); err != nil {
					return err
				}
				return batch.Close(bg, tx)
			}); err != nil {
				t.Fatal(err)
			}
			in.ID, in.Last = c.Deputy.ID, today.AddDate(0, 0, 7)
			first, second, want = set, move, "2026-11-03|2026-11-10"
		}
		tx, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(bg) }()
		if err := first(tx); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- pgx.BeginFunc(bg, s.pool, second) }()
		testfx.Eventually(t, "the second change waits or is done", func() bool {
			return len(done) == 1 || s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
		})
		if err := tx.Commit(bg); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := s.lastTold(leo); got != want {
			t.Errorf("the move first %t: the family reads of the days %q, want %q", moveFirst, got, want)
		}
		if n := s.count(`SELECT count(DISTINCT payload) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, notify.KindCoachDeputyFamily, leo); n != 1 {
			t.Errorf("the move first %t: %d different notices", moveFirst, n)
		}
	}
}

// In May nobody knows the next school year yet. A child whose enrolment ends with this one stays with its coach as far as anybody knows, so its family reads the
// whole period; one that leaves before has no days after that. Once the next year is released, its enrolments count.
func TestCoachDeputy_beforeTheNextYearIsReleased(t *testing.T) {
	const across, after = "2027-06-01|2027-09-30", "2027-08-20|2027-08-31"
	const ends, off, silent = "Petra Lang ends", "Petra Lang does not come", ""
	for _, c := range []struct {
		state, period      string
		entered            string // the days Leo's family reads in May
		shortened, removed string // what it reads on 7 June
	}{
		{"not released", across, across, "Petra Lang until 2027-09-15", ends},
		{"not released", after, after, "Petra Lang until 2027-08-25", off},
		{"he leaves on 18 June", across, "2027-06-01|2027-06-18", silent, ends},
		{"he leaves on 18 June", after, "", silent, silent},
		{"released with the same coach", across, across, "Petra Lang until 2027-09-15", ends},
		{"released with the same coach", after, after, "Petra Lang until 2027-08-25", off},
		// That Miriam is the coach from August on is for the release to say; until then nothing is told of these days.
		{"released with another coach", across, across, silent, ends},
		{"released with another coach", after, after, silent, silent},
	} {
		for _, remove := range []bool{false, true} {
			s := newSite(t)
			s.clock.Set(time.Date(2027, 5, 10, 9, 0, 0, 0, clock.Zurich))
			lukas, petra, miriam, leo := s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer"), s.student("Leo", "Keller")
			if strings.HasPrefix(c.state, "he leaves") {
				s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-06-19') WHERE student_id = $1::uuid`, leo)
			}
			set := func(n int, id, period string) string {
				t.Helper()
				first, last, _ := strings.Cut(period, "|")
				a, _ := time.Parse(time.DateOnly, first)
				b, _ := time.Parse(time.DateOnly, last)
				out, err := s.setDeputy(s.as("UP-12"), n, &corev1.SetCoachDeputyRequest{DeputyId: id, CoachUserId: lukas, DeputyUserId: petra,
					FirstDay: day(2027, int(a.Month()), a.Day()), LastDay: day(2027, int(b.Month()), b.Day())})
				if err != nil {
					t.Fatal(err)
				}
				return out.Deputy.Id
			}
			heard := s.familyReads()
			id := set(1, "", c.period)
			if got := s.lastTold(leo); got != c.entered {
				t.Errorf("%s, %s: the family reads of the days %q, want %q", c.state, c.period, got, c.entered)
			}
			heard(leo)
			list, err := people.ReadDeputies(context.Background(), s.pool, time.Date(2027, 5, 10, 0, 0, 0, 0, time.UTC))
			if err != nil || len(list) != 1 || slices.Contains(list[0].Told, leo) != (c.entered != "") {
				t.Errorf("%s, %s: the form names %v, %v", c.state, c.period, list, err)
			}
			switch c.state {
			case "released with the same coach":
				s.nextYear(map[string][]string{lukas: {leo}})
			case "released with another coach":
				s.nextYear(map[string][]string{miriam: {leo}})
			}
			s.clock.Set(time.Date(2027, 6, 7, 9, 0, 0, 0, clock.Zurich))
			want := c.shortened
			if remove {
				want = c.removed
				if _, err := s.svc.RemoveCoachDeputy(s.as("UP-12"), &corev1.RemoveCoachDeputyRequest{IdempotencyKey: key(2), DeputyId: id}); err != nil {
					t.Fatal(err)
				}
			} else if c.period == across {
				set(2, id, "2027-06-01|2027-09-15")
			} else {
				set(2, id, "2027-08-20|2027-08-25")
			}
			if got := heard(leo); got != want {
				t.Errorf("%s, %s, removed %t: the family reads %q, want %q", c.state, c.period, remove, got, want)
			}
		}
	}
}
