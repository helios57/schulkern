package plans_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// unlockMany calls UnlockGridForStudents for the students (student IDs) in the epoch of the world.
func (s *site) unlockMany(ctx context.Context, w unlockWorld, grid string, preview bool, students ...string) (*epochsv1.UnlockGridForStudentsResponse, error) {
	return s.svc.UnlockGridForStudents(ctx, &epochsv1.UnlockGridForStudentsRequest{IdempotencyKey: key(), StudentIds: students, EpochId: w.epoch, GridId: grid, Preview: preview})
}

// coacheesOf lists the students whose coach is the user, as of today.
func (s *site) coacheesOf(coach string) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `
		SELECT se.student_id::text FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid AND se.active_period @> $2::date ORDER BY se.student_id`, coach, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func skipped(res *epochsv1.UnlockGridForStudentsResponse) map[string]string {
	out := map[string]string{}
	for _, r := range res.Results {
		out[r.StudentId] = r.Skipped
	}
	return out
}

// UJ-16.S34, E28, UJ-17.S80, REQ-CUST-ACAD-044, ADR-23, ADR-27: a coach unlocks one grid for several coachees in one step,
// the office for any students; students it does not fit are skipped with their reason; every family is told once per child,
// every coach who did not act once per run; one audit row per student; a student who is not the coach's own refuses the call.
func TestUnlockSeveral(t *testing.T) {
	s := newSite(t)
	w := s.unlockWorld()
	var mu sync.Mutex
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		mu.Lock()
		facts = append(facts, ids...)
		mu.Unlock()
	})
	// Two coachees of the grid of the class (*Mittelstufe Pavillon*).
	own := slices.DeleteFunc(s.coacheesOf(w.coach), func(id string) bool {
		return s.id(`SELECT student_grid_id($1::uuid, $2::date)::text`, id, s.clock.Now()) != w.own
	})
	if len(own) < 2 {
		t.Fatalf("the coach needs two coachees: %v", own)
	}
	own = own[:2]
	// A student of another coach and class (the class has no site: another site for every grid).
	foreign := s.id(`SELECT se.student_id::text FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE coalesce(se.coach_user_id, c.class_teacher_user_id) <> $1::uuid AND se.class_id <> (SELECT class_id FROM student_enrollments WHERE student_id = $2::uuid LIMIT 1)
		  AND c.site_id IS NULL ORDER BY se.student_id LIMIT 1`, w.coach, w.student)
	foreignCoach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, foreign)
	coach, secretary, admin := s.as(w.coach), s.as(w.secretary), s.as(w.admin)

	// Refusals first; none changes anything.
	stranger := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid AND user_id <> $3::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), w.coach, foreignCoach)
	guardian := s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id) WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, own[0])
	for who, ctx := range map[string]context.Context{"a teacher who is no coach": s.as(stranger), "the student": s.as(w.user), "a guardian": s.as(guardian)} {
		if _, err := s.unlockMany(ctx, w, w.upper, false, own...); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	if _, err := s.unlockMany(coach, w, w.upper, false, append(slices.Clone(own), foreign)...); code(err) != codes.PermissionDenied {
		t.Errorf("a student of another coach refuses the whole call: %v", err)
	}
	if _, err := s.unlockMany(coach, w, w.upper, true, foreign); code(err) != codes.PermissionDenied {
		t.Errorf("a preview refuses the same: %v", err)
	}
	if _, err := s.unlockMany(coach, w, w.def, false, own...); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "grid_not_unlockable") {
		t.Errorf("the default grid: %v", err)
	}
	if _, err := s.unlockMany(coach, w, "00000000-0000-4000-8000-000000000009", false, own...); code(err) != codes.NotFound {
		t.Errorf("an unknown grid: %v", err)
	}
	for name, req := range map[string]*epochsv1.UnlockGridForStudentsRequest{
		"no students":  {IdempotencyKey: key(), GridId: w.upper},
		"a bad ID":     {IdempotencyKey: key(), StudentIds: []string{"x"}, GridId: w.upper},
		"no grid":      {IdempotencyKey: key(), StudentIds: own},
		"a bad grid":   {IdempotencyKey: key(), StudentIds: own, GridId: "x"},
		"a bad epoch":  {IdempotencyKey: key(), StudentIds: own, GridId: w.upper, EpochId: "x"},
		"a bad key":    {IdempotencyKey: "x", StudentIds: own, GridId: w.upper},
		"too many ids": {IdempotencyKey: key(), StudentIds: slices.Repeat([]string{"x"}, plans.MaxRun+1), GridId: w.upper},
	} {
		if _, err := s.svc.UnlockGridForStudents(coach, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.UnlockGridForStudents(coach, &epochsv1.UnlockGridForStudentsRequest{IdempotencyKey: key(), StudentIds: own, GridId: w.upper, EpochId: "00000000-0000-4000-8000-000000000009"}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM student_grid_unlocks`) != 0 || s.auditRows("STUDENT_GRID_UNLOCKED") != 0 || s.count(`SELECT count(*)::integer FROM notifications WHERE kind IN ('epochs.grid_unlock', 'epochs.grid_unlocks')`) != 0 || len(facts) != 0 {
		t.Fatal("a refusal changes nothing")
	}

	// The choice: the grids at least one student may get, never the default grid; a preview writes nothing.
	pick, err := s.unlockMany(coach, w, "", true, own...)
	if err != nil || !slices.Equal(names(pick.Choices), []string{"Alle Standorte", "Oberstufe Pavillon"}) || pick.YearName == "" || len(pick.Results) != 0 {
		t.Fatalf("the choice: %v %v", pick, err)
	}
	// Her own grid is not offered for her own site's students; Mittelstufe Pavillon is the grid of the class.
	same, err := s.unlockMany(coach, w, w.own, true, own...)
	if err != nil || same.Unlocked != 0 || skipped(same)[own[0]] != plans.SkipOwnGrid || skipped(same)[own[1]] != plans.SkipOwnGrid {
		t.Fatalf("their own grid: %v %v", same, err)
	}
	if _, err := s.unlockMany(s.as(w.admin), w, w.other, true, own[0], foreign); err != nil {
		t.Fatal(err)
	}
	mixed, err := s.unlockMany(admin, w, w.upper, true, append(slices.Clone(own), foreign)...)
	if err != nil || mixed.Unlocked != 2 || skipped(mixed)[foreign] != plans.SkipOtherSite || mixed.Results[2].Name == "" || mixed.Results[0].ClassName == "" {
		t.Fatalf("the preview: %v %v", mixed, err)
	}
	if s.count(`SELECT count(*)::integer FROM student_grid_unlocks`) != 0 || s.count(`SELECT count(*)::integer FROM notifications WHERE kind IN ('epochs.grid_unlock', 'epochs.grid_unlocks')`) != 0 {
		t.Fatal("a preview writes nothing")
	}

	// The coach unlocks for her two coachees: her family is told once per child, she is told nothing, two audit rows.
	done, err := s.unlockMany(coach, w, w.upper, false, own...)
	if err != nil || done.Unlocked != 2 || skipped(done)[own[0]] != "" || skipped(done)[own[1]] != "" {
		t.Fatalf("the unlock: %v %v", done, err)
	}
	if s.auditRows("STUDENT_GRID_UNLOCKED") != 2 || s.count(`SELECT count(*)::integer FROM student_grid_unlocks WHERE grid_id = $1::uuid`, w.upper) != 2 {
		t.Error("two audit rows and two unlocks")
	}
	var wantFacts []string
	for _, st := range own {
		user := s.id(`SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, st)
		family := slices.DeleteFunc(s.concerned(w.coach, []string{user}, nil), func(u string) bool { return u == w.coach })
		for _, u := range family {
			if got := s.noticesAbout(u, plans.KindGridUnlock, st); got != 1 {
				t.Errorf("%s about %s: %d notices", u, st, got)
			}
		}
		wantFacts = append(wantFacts, family...)
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind IN ('epochs.grid_unlock', 'epochs.grid_unlocks')`, w.coach) != 0 {
		t.Error("the acting coach is told nothing")
	}
	slices.Sort(wantFacts)
	slices.Sort(facts)
	if !slices.Equal(facts, slices.Compact(wantFacts)) || slices.Contains(facts, w.coach) {
		t.Errorf("the streams of the families follow: %v, want %v", facts, slices.Compact(wantFacts))
	}
	for _, st := range own {
		if s.id(`SELECT student_sees_offering($1::uuid, $2::uuid, $3::date)::text`, st, w.offering, s.clock.Now()) != "true" {
			t.Errorf("%s sees the offering of the unlocked grid", st)
		}
	}

	// Again: nothing new, everyone is already visible; a student of the same run that is new is unlocked.
	again, err := s.unlockMany(secretary, w, w.upper, false, own...)
	if err != nil || again.Unlocked != 0 || skipped(again)[own[0]] != plans.SkipAlreadyVisible {
		t.Fatalf("again: %v %v", again, err)
	}
	if s.auditRows("STUDENT_GRID_UNLOCKED") != 2 {
		t.Error("a skipped student has no audit row")
	}

	// The office unlocks for the coach's other students and the foreign one: the other site is skipped, and each coach who did
	// not act is told once with her students, the acting secretary is told nothing.
	rest := slices.DeleteFunc(s.coacheesOf(w.coach), func(id string) bool { return slices.Contains(own, id) })
	run := append(rest, foreign)
	ran, err := s.unlockMany(secretary, w, w.upper, false, run...)
	if err != nil || skipped(ran)[foreign] != plans.SkipOtherSite {
		t.Fatalf("the office's run: %v %v", ran, err)
	}
	wantCoaches := map[string]bool{}
	for _, r := range ran.Results {
		if r.Skipped == "" {
			wantCoaches[s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, r.StudentId)] = true
		}
	}
	for coachID := range wantCoaches {
		if got := s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2 AND related_id = $3::uuid`, coachID, plans.KindGridUnlocks, w.upper); got != 1 {
			t.Errorf("coach %s: %d run notices", coachID, got)
		}
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindGridUnlocks) != len(wantCoaches) {
		t.Errorf("one run notice per coach: %d", s.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindGridUnlocks))
	}
	if s.count(`SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind IN ('epochs.grid_unlock', 'epochs.grid_unlocks')`, w.secretary) != 0 {
		t.Error("the acting secretary is told nothing")
	}
	if _, err := s.unlockMany(admin, w, w.upper, false, foreign); err != nil {
		t.Errorf("a run of skipped students only succeeds: %v", err)
	}
	// The removal stays per student (SetGridUnlock); a unlocked student is listed in her plan.
	if plan, err := s.svc.GetPlan(admin, &epochsv1.GetPlanRequest{StudentId: own[0], EpochId: w.epoch}); err != nil || !slices.Equal(names(plan.GridUnlocks.Unlocked), []string{"Oberstufe Pavillon"}) {
		t.Errorf("her plan lists it: %v %v", plan.GetGridUnlocks(), err)
	}
	// Replayed with the same key: the stored answer comes back and nothing is done twice.
	k := key()
	req := &epochsv1.UnlockGridForStudentsRequest{IdempotencyKey: k, StudentIds: own, GridId: w.allSites, EpochId: w.epoch}
	first, err := s.svc.UnlockGridForStudents(admin, req)
	if err != nil || first.Unlocked != 2 {
		t.Fatalf("a second grid: %v %v", first, err)
	}
	rows := s.auditRows("STUDENT_GRID_UNLOCKED")
	second, err := s.svc.UnlockGridForStudents(admin, req)
	if err != nil || second.Unlocked != 2 || s.auditRows("STUDENT_GRID_UNLOCKED") != rows {
		t.Fatalf("replay: %v %v", second, err)
	}
}
