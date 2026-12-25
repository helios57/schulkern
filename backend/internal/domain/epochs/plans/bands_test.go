package plans_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The workload target per level and per student (slice 2D.25; REQ-CUST-ACAD-048; UJ-17.S83, UJ-16.S40, S41, E32, E33) against
// a clone of the fixtures: the bands of the student's level, an individual target, the minimum of the plan, the target of a
// new plan, and who may set it.

func target(lo, hi int32) *epochsv1.TargetRange {
	return &epochsv1.TargetRange{FromTenths: lo, ToTenths: hi}
}

func (s *site) saveBands(level string, v ...int32) {
	s.t.Helper()
	svc := catalog.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	admin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	var list []*epochsv1.LevelBand
	for i := 0; i+1 < len(v); i += 2 {
		list = append(list, &epochsv1.LevelBand{FromTenths: v[i], ToTenths: v[i+1]})
	}
	if _, err := svc.SaveLevelWorkloadBands(s.as(admin), &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level, Bands: list}); err != nil {
		s.t.Fatal(err)
	}
}

func TestTargets_perLevel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	petra := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	karin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	secretary := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	mirjam := s.user("mirjam@example.ch")
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	oberstufe := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	mittel := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	ctx, other, admin := s.as(lukas), s.as(petra), s.as(karin)
	set := func(c context.Context, req *epochsv1.SetTargetBandRequest) (*epochsv1.Plan, error) {
		req.IdempotencyKey, req.StudentId = key(), nora
		got, err := coach.SetTargetBand(c, req)
		if err != nil {
			return nil, err
		}
		return got.Plan, nil
	}
	view := func(student, epoch string) *epochsv1.GetCoacheePlanResponse {
		t.Helper()
		got, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: student, EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	same := func(p *epochsv1.Plan, lo, hi int32, individual bool) bool {
		return p.TargetMinTenths == lo && p.TargetMaxTenths == hi && p.TargetIndividual == individual
	}

	// The level of Nora (*Orientierungsschule*) has two bands, the level of Leo (*Primarschule*) the defaults.
	s.saveBands(oberstufe, 160, 180, 200, 220)
	if v := view(nora, ""); len(v.Bands) != 2 || v.MinimumTenths != 160 || v.Band != 1 || !same(v.Plan, 160, 180, false) {
		t.Fatalf("Nora's view: %v", v)
	}
	if v := view(leo, ""); len(v.Bands) != 3 || v.MinimumTenths != 160 || v.Band != 1 {
		t.Fatalf("Leo's view: %v", v)
	}
	// A band of another level is refused: Nora's level has two.
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Band: 3}); code(err) != codes.InvalidArgument || err.Error() != "rpc error: code = InvalidArgument desc = band" {
		t.Fatalf("a third band: %v", err)
	}
	if p, err := set(ctx, &epochsv1.SetTargetBandRequest{Band: 2}); err != nil || !same(p, 200, 220, false) {
		t.Fatalf("band 2: %v %v", p, err)
	}
	if s.notices(noraUser, plans.KindPlanBand) != 1 || s.notices(mirjam, plans.KindPlanBand) != 1 || s.notices(lukas, plans.KindPlanBand) != 0 {
		t.Fatal("the band notices")
	}

	// An individual target: saved, with its own notice to the family and none to the coach who set it.
	p, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(200, 210)})
	if err != nil || !same(p, 200, 210, true) {
		t.Fatalf("an individual target: %v %v", p, err)
	}
	if s.notices(noraUser, plans.KindPlanBandOwn) != 1 || s.notices(mirjam, plans.KindPlanBandOwn) != 1 || s.notices(lukas, plans.KindPlanBandOwn) != 0 {
		t.Fatal("the notices of the individual target")
	}
	if v := view(nora, ""); v.Band != 0 || v.MinimumTenths != 200 || !v.Plan.TargetIndividual || len(v.Bands) != 2 {
		t.Fatalf("the view of an individual target: %v", v)
	}
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(200, 210)}); err != nil || s.notices(noraUser, plans.KindPlanBandOwn) != 1 {
		t.Fatalf("the same target again tells nobody: %v", err)
	}
	if v := first(coach.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{})); v == nil {
		t.Fatal("no list")
	} else {
		for _, c := range v.Coachees {
			switch c.StudentId {
			case nora:
				if !c.TargetIndividual || c.MinimumTenths != 200 || len(c.Bands) != 2 || c.TargetMinTenths != 200 {
					t.Errorf("Nora in the list: %v", c)
				}
			case leo:
				if c.TargetIndividual || c.MinimumTenths != 160 || len(c.Bands) != 3 {
					t.Errorf("Leo in the list: %v", c)
				}
			}
		}
	}

	// Refused: from not above 0, above its to, over 99.9 WS, both a band and a target, neither.
	for name, req := range map[string]*epochsv1.SetTargetBandRequest{
		"above to": {Target: target(210, 200)}, "zero from": {Target: target(0, 180)}, "zero": {Target: target(0, 0)}, "over": {Target: target(10, 1000)},
	} {
		if _, err := set(ctx, req); code(err) != codes.InvalidArgument || err.Error() != "rpc error: code = InvalidArgument desc = target" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, req := range map[string]*epochsv1.SetTargetBandRequest{"both": {Band: 1, Target: target(100, 120)}, "neither": {}} {
		if _, err := set(ctx, req); code(err) != codes.InvalidArgument || err.Error() != "rpc error: code = InvalidArgument desc = band" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if v := view(nora, ""); !same(v.Plan, 200, 210, true) {
		t.Fatalf("a refused target changes nothing: %v", v.Plan)
	}
	// Refused for everyone but her coach, her coach's deputy and the school admin; nobody is told.
	told := s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlanBandOwn)
	for name, c := range map[string]context.Context{
		"teacher": other, "secretary": s.as(secretary), "student": s.as(noraUser), "guardian": s.as(mirjam),
	} {
		if _, err := set(c, &epochsv1.SetTargetBandRequest{Target: target(200, 220)}); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindPlanBandOwn) != told {
		t.Fatal("a refused call tells nobody")
	}
	// The school admin sets one: the coach is told too.
	if _, err := set(admin, &epochsv1.SetTargetBandRequest{Target: target(190, 210)}); err != nil || s.notices(lukas, plans.KindPlanBandOwn) != 1 {
		t.Fatalf("the admin's target: %v", err)
	}
	// An individual target with the values of a band is that band.
	if p, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(160, 180)}); err != nil || !same(p, 160, 180, false) {
		t.Fatalf("the values of band 1: %v %v", p, err)
	}

	// The minimum of the plan is the from of its individual target: 1.5 WS pass at 1 WS and fail at the level's 16.
	if _, err := s.enrol(s.as(noraUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SubmitPlan(s.as(noraUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora}); code(err) != codes.FailedPrecondition {
		t.Fatalf("below the level's minimum: %v", err)
	}
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(10, 12)}); err != nil {
		t.Fatal(err)
	}
	if got, err := coach.ConfirmPlan(ctx, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: nora}); err != nil || got.Plan.Override || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("at the individual minimum: %v %v", got, err)
	}
	if _, err := coach.ReturnPlan(ctx, &epochsv1.ReturnPlanRequest{IdempotencyKey: key(), StudentId: nora, Note: "n"}); err != nil {
		t.Fatal(err)
	}

	// A new plan: the individual target of the same level is copied; a band by value; else the lowest band of her level.
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(200, 210)}); err != nil {
		t.Fatal(err)
	}
	if v := view(nora, epoch3); !same(v.Plan, 200, 210, true) || v.MinimumTenths != 200 {
		t.Fatalf("copied for the same level: %v", v.Plan)
	}
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Band: 2}); err != nil {
		t.Fatal(err)
	}
	if v := view(nora, epoch3); !same(v.Plan, 200, 220, false) {
		t.Fatalf("copied by value: %v", v.Plan)
	}
	// A band that her level has lost is not copied: the lowest band of her level.
	s.saveBands(oberstufe, 160, 180)
	if v := view(nora, epoch3); !same(v.Plan, 160, 180, false) || len(v.Bands) != 1 {
		t.Fatalf("the band is gone: %v", v.Plan)
	}
	// The plan of Epoch 2 keeps the target set on it, which is no band of her level any more.
	if v := view(nora, ""); !same(v.Plan, 200, 220, false) || v.Band != 0 || v.MinimumTenths != 160 {
		t.Fatalf("the plan keeps its target: %v", v.Plan)
	}
	// An individual target set for the Oberstufe is not copied after her level was changed by hand (UJ-16.E33).
	if _, err := set(ctx, &epochsv1.SetTargetBandRequest{Target: target(200, 210)}); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		VALUES ($1::uuid, (SELECT academic_year_id FROM academic_years LIMIT 1), $2::uuid, $3)`, nora, mittel, s.clock.Now())
	if v := view(nora, epoch3); !same(v.Plan, 160, 180, false) || len(v.Bands) != 3 || v.Level == nil || v.Level.LevelId != mittel {
		t.Fatalf("the level by hand: %v %v", v.Plan, v.Level)
	}
	if v := view(nora, ""); !same(v.Plan, 200, 210, true) || v.MinimumTenths != 200 {
		t.Fatalf("an individual target stays as it was set: %v", v.Plan)
	}
	// The flag of a plan whose values equal a band of her level is stale (a plan set by the previous binary).
	s.exec(`UPDATE epoch_plans SET target_min_ws = 16, target_max_ws = 18, target_individual = true WHERE student_id = $1::uuid`, nora)
	if v := view(nora, ""); v.Plan.TargetIndividual || v.Band != 1 || v.MinimumTenths != 160 {
		t.Fatalf("a stale flag: %v", v)
	}
	// A student without a level reads the defaults.
	s.exec(`DELETE FROM student_levels WHERE student_id = $1::uuid`, nora)
	s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, oberstufe)
	if v := view(nora, ""); len(v.Bands) != 3 || v.MinimumTenths != 160 {
		t.Fatalf("no level: %v", v)
	}
}

func first[T any](v T, err error) T {
	if err != nil {
		var zero T
		return zero
	}
	return v
}

// The notice of an individual target reads in every language.
func TestTargets_renderer(t *testing.T) {
	t.Parallel()
	r := plans.CoachRenderers()
	v := notify.View{Kind: plans.KindPlanBandOwn, Student: &notify.Student{FirstName: "Mael", LastName: "Wyss"}, Params: notify.Params{Before: "160-180", After: "200-210"}}
	v.Student.Sight.Guardian = true
	for l, want := range map[i18n.Locale]string{
		i18n.DeCH: "Ziel von Mael: 16–18 → 20–21 WS (eigene Vorgabe).",
		i18n.En:   "Target of Mael: 16–18 → 20–21 WS (individual target).",
		i18n.FrCH: "Objectif de Mael : 16–18 → 20–21 HS (cible individuelle).",
		i18n.ItCH: "Obiettivo di Mael: 16–18 → 20–21 OS (obiettivo individuale).",
	} {
		if got := r[plans.KindPlanBandOwn].Render(l, v); got.What != want {
			t.Errorf("%s: %q", l, got.What)
		}
	}
}

// The targets of students without a plan (slice 2G.1) are those of the plan each would get: the lowest band of the level, the band she had last
// when the level still has it, and an individual target as it was.
func TestTargetsWithoutPlan(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	level := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	read := func() map[string]plans.Target {
		t.Helper()
		got, err := plans.TargetsWithoutPlan(context.Background(), s.pool, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), map[string]string{nora: level, leo: ""})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	s.exec(`DELETE FROM epoch_plans WHERE student_id = ANY($1::uuid[])`, []string{nora, leo})
	if got := read(); got[nora] != got[leo] || got[nora].Individual || got[nora].Min != 160 {
		t.Errorf("nobody had a plan: %+v, the lowest band is 16-18", got)
	}
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, target_individual, target_level_id, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 18, 20, true, $2::uuid, '2026-08-17', '2026-08-17' FROM epochs WHERE number = 1`, nora, level)
	if got := read(); got[nora] != (plans.Target{Min: 180, Max: 200, Individual: true}) || got[leo].Individual {
		t.Errorf("after an individual target: %+v", got)
	}
}

// UJ-16.S89, S90, E83 (#475): an individual target holds from its epoch to the end of the school year, whichever plans exist already; an epoch that is
// over keeps its own; the next school year begins with a band of the level and names the one of the year before.
func TestTargets_holdFromTheirEpochOn(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
	coach := plans.NewCoachService(s.svc)
	ctx := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	mael := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	level := s.id(`SELECT student_level_id($1::uuid, '2026-10-06', '2026-10-06')::text`, mael)
	epochs := map[int]string{}
	for n := 1; n <= 5; n++ {
		epochs[n] = s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, n)
	}
	epoch := func(n int) string { return epochs[n] }
	plan := func(n, from, to int, own bool) {
		s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, target_individual, target_level_id, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::uuid, $7, $7)`, mael, epoch(n), from, to, own, level, s.clock.Now())
	}
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid`, mael)
	// Epoch 1 is over, Epoch 4 has a plan already; it was made last, and says nothing about Epoch 3.
	plan(1, 16, 18, false)
	plan(4, 22, 24, false)
	set := func(n int, req *epochsv1.SetTargetBandRequest) error {
		req.IdempotencyKey, req.StudentId, req.EpochId = key(), mael, epoch(n)
		_, err := coach.SetTargetBand(ctx, req)
		return err
	}
	read := func(want ...string) {
		t.Helper()
		var got []string
		for n := 1; n <= 5; n++ {
			v, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: mael, EpochId: epoch(n)})
			if err != nil {
				t.Fatal(err)
			}
			x := fmt.Sprintf("%d-%d", v.Plan.TargetMinTenths/10, v.Plan.TargetMaxTenths/10)
			if v.Plan.TargetIndividual {
				x += "!"
			}
			got = append(got, x)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
	}
	read("16-18", "16-18", "16-18", "22-24", "22-24")
	own := &epochsv1.SetTargetBandRequest{Target: &epochsv1.TargetRange{FromTenths: 120, ToTenths: 140}}
	if err := set(2, own); err != nil {
		t.Fatal(err)
	}
	read("16-18", "12-14!", "12-14!", "12-14!", "12-14!")
	guardian := s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid ORDER BY g.user_id LIMIT 1`, mael)
	if n := s.notices(guardian, plans.KindPlanBandOwn); n != 1 {
		t.Errorf("%d notices for one change", n)
	}
	// Back to a band from Epoch 5 on.
	if err := set(5, &epochsv1.SetTargetBandRequest{Band: 1}); err != nil {
		t.Fatal(err)
	}
	read("16-18", "12-14!", "12-14!", "12-14!", "16-18")
	if err := set(1, own); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "epoch_over" {
		t.Errorf("an epoch that is over: %v", err)
	}
	// Only a later plan differs: it changes, and the family is told from which epoch.
	s.exec(`UPDATE epoch_plans SET target_min_ws = 22, target_max_ws = 24, target_individual = false WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, mael, epoch(4))
	if err := set(2, own); err != nil {
		t.Fatal(err)
	}
	if got := s.id(`SELECT encode(payload, 'escape') FROM notifications WHERE user_id = $1::uuid AND kind = $2 ORDER BY notification_id DESC LIMIT 1`, guardian, plans.KindPlanBandOwn); !strings.Contains(got, "220-240") || !strings.HasSuffix(got, "4") {
		t.Errorf("the notice: %q", got)
	}

	// The next school year.
	next := s.id(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id)
		INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-08-16T00:00+02', '2027-08-25T12:00+02'), '[2027-09-27,2027-10-02)', 1 FROM y RETURNING epoch_id::text`)
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period, coach_user_id) SELECT student_id, class_id, grade, daterange('2027-08-16', '2028-07-08'), coach_user_id
		FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, mael)
	s.clock.Set(time.Date(2027, 8, 17, 9, 0, 0, 0, clock.Zurich))
	view := func() *epochsv1.GetCoacheePlanResponse {
		t.Helper()
		v, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: mael, EpochId: next})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := view()
	if v.Plan.TargetIndividual || v.Plan.TargetMinTenths != 160 || v.LastYearTarget.GetFromTenths() != 120 || v.LastYearTarget.GetToTenths() != 140 {
		t.Errorf("the new year: %v, the year before %v", v.Plan, v.LastYearTarget)
	}
	own.IdempotencyKey, own.EpochId = key(), next
	if _, err := coach.SetTargetBand(ctx, own); err != nil {
		t.Fatal(err)
	}
	if v = view(); !v.Plan.TargetIndividual || v.LastYearTarget != nil {
		t.Errorf("taken over: %v, %v", v.Plan, v.LastYearTarget)
	}
	// The school has a band of the same from and to by now: *Wieder übernehmen* saves the band, and the reminder ends all the same.
	s.exec(`UPDATE epoch_plans SET target_min_ws = 16, target_max_ws = 18, target_individual = false WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, mael, next)
	s.saveBands(s.id(`SELECT student_level_in_epoch($1::uuid, $2::uuid, '2027-08-17')::text`, mael, next), 120, 140, 160, 180)
	if v = view(); v.LastYearTarget.GetFromTenths() != 120 {
		t.Errorf("before the click: %v", v.LastYearTarget)
	}
	own.IdempotencyKey = key()
	if _, err := coach.SetTargetBand(ctx, own); err != nil {
		t.Fatal(err)
	}
	if v = view(); v.Plan.TargetIndividual || v.Plan.TargetMinTenths != 120 || v.LastYearTarget != nil {
		t.Errorf("taken over as a band: %v, %v", v.Plan, v.LastYearTarget)
	}
	// Without a plan yet the band is taken over by itself.
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, mael, next)
	if v = view(); v.Plan.TargetMinTenths != 120 || v.LastYearTarget != nil {
		t.Errorf("without a plan: %v, %v", v.Plan, v.LastYearTarget)
	}
}

// UJ-16.S89 (#475): a band belongs to a level, so it does not reach an epoch in which she is on another one; an individual target is hers and does.
func TestTargets_ofAnEpochWithAnotherLevel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
	coach := plans.NewCoachService(s.svc)
	ctx := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	mael := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	upper := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	epoch := func(n int) string { return s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, n) }
	s.saveBands(upper, 200, 220, 260, 280)
	// From the first day of Epoch 4 on she is on the upper level.
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_at)
		SELECT $1::uuid, e.academic_year_id, $2::uuid, lower(e.active_period), $4 FROM epochs e WHERE e.epoch_id = $3::uuid`, mael, upper, epoch(4), s.clock.Now())
	s.exec(`DELETE FROM epoch_plans WHERE student_id = $1::uuid`, mael)
	for n, band := range map[int][2]int{2: {16, 18}, 3: {16, 18}, 4: {20, 22}} {
		s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, target_level_id, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, student_level_in_epoch($1::uuid, $2::uuid, '2026-10-20'), $5, $5)`, mael, epoch(n), band[0], band[1], s.clock.Now())
	}
	set := func(req *epochsv1.SetTargetBandRequest) {
		t.Helper()
		req.IdempotencyKey, req.StudentId, req.EpochId = key(), mael, epoch(2)
		if _, err := coach.SetTargetBand(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want string) {
		t.Helper()
		if got := s.id(`SELECT string_agg(e.number || ':' || trim_scale(pl.target_min_ws) || '-' || trim_scale(pl.target_max_ws) || CASE WHEN pl.target_individual THEN '!' ELSE '' END, ' ' ORDER BY e.number)
			FROM epoch_plans pl JOIN epochs e USING (epoch_id) WHERE pl.student_id = $1::uuid`, mael); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	set(&epochsv1.SetTargetBandRequest{Band: 2})
	read("2:22-24 3:22-24 4:20-22")
	set(&epochsv1.SetTargetBandRequest{Target: target(120, 140)})
	read("2:12-14! 3:12-14! 4:12-14!")
	// It goes on in Epoch 5, whose plan is made later.
	v, err := coach.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: mael, EpochId: epoch(5)})
	if err != nil || v.Plan.TargetMinTenths != 120 || !v.Plan.TargetIndividual {
		t.Errorf("Epoch 5: %v %v", v.GetPlan(), err)
	}
}
