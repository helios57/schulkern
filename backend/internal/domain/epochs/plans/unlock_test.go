package plans_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// unlockWorld is a student at the second site with the grids of UJ-16.S33: her own grid, another grid of her site with a
// level, a grid of all sites with another level, a grid of the first site, the default grid and an offering on the grid of
// her site with the level.
type unlockWorld struct {
	student, user, coach, secretary, admin string
	site, first                            string
	own, upper, allSites, other, def       string
	offering                               string
	year, epoch                            string
}

func (s *site) unlockWorld() unlockWorld {
	s.t.Helper()
	var w unlockWorld
	w.user = s.students(1)[0]
	w.student = s.studentOf(w.user)
	w.first = s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	w.site = s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.site)
	own := s.id(`SELECT l.level_id::text FROM student_enrollments se JOIN school_levels l ON se.grade BETWEEN l.grade_from AND l.grade_to WHERE se.student_id = $1::uuid LIMIT 1`, w.student)
	level := func(n int) string {
		return s.id(`SELECT level_id::text FROM school_levels WHERE level_id <> $1::uuid ORDER BY grade_from OFFSET $2 LIMIT 1`, own, n)
	}
	w.own = s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Mittelstufe Spielhausen', $1::uuid) RETURNING time_grid_id::text`, w.site)
	w.upper = s.id(`INSERT INTO time_grids (name, site_id, level_id) VALUES ('Oberstufe Spielhausen', $1::uuid, $2::uuid) RETURNING time_grid_id::text`, w.site, level(0))
	w.allSites = s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Alle Standorte', $1::uuid) RETURNING time_grid_id::text`, level(1))
	w.other = s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Mittelstufe Lernwil', $1::uuid) RETURNING time_grid_id::text`, w.first)
	w.def = s.id(`SELECT default_time_grid_id()::text`)
	s.mustExec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '13:15', '14:45', 'MODULE')`, w.upper)
	w.coach = s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, w.student)
	w.secretary = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary))
	w.admin = s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	w.epoch = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	w.year = s.id(`SELECT academic_year_id::text FROM epochs WHERE number = 2`)
	admin := s.as(w.admin)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher,
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		Fields:   &epochsv1.OfferingFields{EpochId: w.epoch, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: w.upper}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatal(err)
	}
	w.offering = made.Offering.Id
	return w
}

func (s *site) unlock(ctx context.Context, w unlockWorld, grid string, on bool) (*epochsv1.SetGridUnlockResponse, error) {
	return s.svc.SetGridUnlock(ctx, &epochsv1.SetGridUnlockRequest{IdempotencyKey: key(), StudentId: w.student, EpochId: w.epoch, GridId: grid, Unlock: on})
}

func (s *site) seesOffering(user, offering string) bool {
	s.t.Helper()
	grid, err := s.svc.GetWeekGrid(s.as(user), &epochsv1.GetWeekGridRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return slices.ContainsFunc(grid.Offerings, func(o *epochsv1.Offering) bool { return o.Id == offering })
}

func names(list []*epochsv1.GridOption) []string {
	var out []string
	for _, g := range list {
		out = append(out, g.Name)
	}
	return out
}

// UJ-16.S33, E24, E25, UJ-17.S75, REQ-CUST-ACAD-042, ADR-23, ADR-27: the coach unlocks one grid for a student for the school
// year, her family sees its offerings and can enrol, the grids that cannot be unlocked are refused, everyone concerned is
// told once, and the removal keeps her enrolments.
func TestUnlock_showsTheOfferingsOfAnotherGrid(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	var mu sync.Mutex
	var facts []string
	s.svc.OnFactsChanged(func(_ context.Context, ids []string) {
		mu.Lock()
		facts = append(facts, ids...)
		mu.Unlock()
	})
	coach, secretary, admin, student := s.as(w.coach), s.as(w.secretary), s.as(w.admin), s.as(w.user)

	// Before: a student of the other grid does not see the offering, and staff cannot enrol her in it (other_grid).
	if s.seesOffering(w.user, w.offering) {
		t.Fatal("the offering of another grid is hidden")
	}
	if _, err := s.enrol(student, w.offering, ""); code(err) != codes.NotFound {
		t.Errorf("enrol: %v", err)
	}
	if _, err := s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: w.offering, StudentId: w.student}); code(err) != codes.FailedPrecondition || msg(err) != "other_grid" {
		t.Errorf("enrol on her behalf: %v", err)
	}

	// Who may not: the student, a guardian, a teacher who is not her coach.
	stranger := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), w.coach)
	guardian := s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id) WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, w.student)
	for who, ctx := range map[string]context.Context{"student": student, "guardian": s.as(guardian), "teacher": s.as(stranger)} {
		if _, err := s.unlock(ctx, w, w.upper, true); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	// What cannot be unlocked: another site, the default grid, her own grid; an unknown grid; a bad ID.
	for name, grid := range map[string]string{"another site": w.other, "the default grid": w.def, "her own grid": w.own} {
		if _, err := s.unlock(coach, w, grid, true); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "grid_not_unlockable") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.unlock(coach, w, "00000000-0000-4000-8000-000000000009", true); code(err) != codes.NotFound {
		t.Errorf("an unknown grid: %v", err)
	}
	if _, err := s.unlock(coach, w, "x", true); code(err) != codes.InvalidArgument {
		t.Errorf("a bad ID: %v", err)
	}
	if _, err := s.unlock(coach, w, w.upper, false); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "unlock_same") {
		t.Errorf("a removal without an unlock: %v", err)
	}
	if s.count(`SELECT count(*)::integer FROM student_grid_unlocks`) != 0 || s.auditRows("STUDENT_GRID_UNLOCKED") != 0 || len(facts) != 0 {
		t.Fatal("a refusal changes nothing")
	}
	// The choice: the other grid of her site with a level and the grid of all sites, never the default grid, her own grid
	// or another site's.
	plan, err := s.svc.GetPlan(admin, &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch})
	if err != nil || !plan.GridUnlocks.CanUnlock || len(plan.GridUnlocks.Unlocked) != 0 ||
		!slices.Equal(names(plan.GridUnlocks.Unlockable), []string{"Alle Standorte", "Oberstufe Spielhausen"}) {
		t.Fatalf("the choice of the office: %v %v", plan.GetGridUnlocks(), err)
	}

	// The coach unlocks: the answer lists it and offers the rest; she is not told, her family is, once.
	got, err := s.unlock(coach, w, w.upper, true)
	if err != nil || !slices.Equal(names(got.GridUnlocks.Unlocked), []string{"Oberstufe Spielhausen"}) ||
		!slices.Equal(names(got.GridUnlocks.Unlockable), []string{"Alle Standorte"}) || got.GridUnlocks.YearName == "" {
		t.Fatalf("unlock: %v %v", got, err)
	}
	if _, err := s.unlock(coach, w, w.upper, true); code(err) != codes.FailedPrecondition {
		t.Errorf("twice: %v", err)
	}
	family := s.concerned(w.coach, []string{w.user}, nil)
	s.toldOnce(w.upper, family, plans.KindGridUnlock)
	if s.auditRows("STUDENT_GRID_UNLOCKED") != 1 {
		t.Errorf("one audit row")
	}
	slices.Sort(facts)
	if want := slices.DeleteFunc(slices.Clone(family), func(u string) bool { return u == w.coach }); !slices.Equal(facts, want) || slices.Contains(facts, w.coach) {
		t.Errorf("the streams of the family follow: %v, want %v", facts, want)
	}

	// After: she and her family see the offering (placed by its real times), the search finds it, and she can enrol; another
	// student of the other grid still does not see it.
	if !s.seesOffering(w.user, w.offering) {
		t.Fatal("the unlocked grid's offering is visible")
	}
	hits, err := s.svc.SearchOfferings(student, &epochsv1.SearchOfferingsRequest{Query: "Töpfern"})
	if err != nil || len(hits.Hits) == 0 {
		t.Errorf("search: %v %v", hits, err)
	}
	if _, err := s.svc.GetOfferingInfo(student, &epochsv1.GetOfferingInfoRequest{OfferingId: w.offering}); err != nil {
		t.Errorf("info: %v", err)
	}
	if _, err := s.enrol(student, w.offering, ""); err != nil {
		t.Fatalf("enrol: %v", err)
	}
	if guardianSees, err := s.svc.GetWeekGrid(s.as(guardian), &epochsv1.GetWeekGridRequest{StudentId: w.student}); err != nil ||
		!slices.ContainsFunc(guardianSees.Offerings, func(o *epochsv1.Offering) bool { return o.Id == w.offering }) {
		t.Errorf("her guardian sees it too: %v", err)
	}
	other := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, w.student)
	if s.seesOffering(other, w.offering) {
		t.Error("another student still does not see it")
	}
	if plan, err := s.svc.GetPlan(admin, &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch}); err != nil || !slices.Equal(names(plan.GridUnlocks.Unlocked), []string{"Oberstufe Spielhausen"}) {
		t.Errorf("her plan lists it: %v %v", plan.GetGridUnlocks(), err)
	}
	if own, err := s.svc.GetPlan(student, &epochsv1.GetPlanRequest{EpochId: w.epoch}); err != nil || own.GridUnlocks != nil {
		t.Errorf("her family's plan carries no choice: %v %v", own.GetGridUnlocks(), err)
	}

	// The secretary takes it back: her enrolment stays, the offering is still on her plan, and the coach is told as well.
	facts = nil
	gone, err := s.unlock(secretary, w, w.upper, false)
	if err != nil || len(gone.GridUnlocks.Unlocked) != 0 || !slices.Equal(names(gone.GridUnlocks.Unlockable), []string{"Alle Standorte", "Oberstufe Spielhausen"}) {
		t.Fatalf("removal: %v %v", gone, err)
	}
	if !s.seesOffering(w.user, w.offering) {
		t.Error("an enrolment keeps the offering visible")
	}
	s.mustExec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = created_at WHERE offering_id = $1::uuid`, w.offering)
	if s.seesOffering(w.user, w.offering) {
		t.Error("without the unlock and an enrolment it is hidden again")
	}
	if !slices.Contains(s.concerned(w.secretary, []string{w.user}, nil), w.coach) {
		t.Error("the coach is part of the circle that is told when someone else acted")
	}
	if s.noticesAbout(w.coach, plans.KindGridUnlock, w.student) != 1 || s.auditRows("STUDENT_GRID_UNLOCK_REMOVED") != 1 {
		t.Errorf("the coach's notice and the audit row of the removal")
	}
	if s.noticesAbout(w.user, plans.KindGridUnlock, w.student) != 2 {
		t.Errorf("the student: one notice for the unlock, one for the removal")
	}
}

// ADR-27 *Offerings of another level for one student*: an unlock holds only for its school year and only while the grid
// covers the site of her class; the unlock of the grid that is her own has no effect while it is hers and applies again
// when her grid changes back; other school years are not touched.
func TestUnlock_holdsForYearSiteAndGrid(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	coach := s.as(w.coach)
	if _, err := s.unlock(coach, w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	if !s.seesOffering(w.user, w.offering) {
		t.Fatal("unlocked")
	}

	// Her class moves to the first site: the grid of the Spielhausen no longer covers her, without a notice.
	notices := s.count(`SELECT count(*)::integer FROM notifications`)
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.first)
	if s.seesOffering(w.user, w.offering) {
		t.Error("the unlock of the old site lapses")
	}
	plan, err := s.svc.GetPlan(s.as(w.admin), &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch})
	if err != nil || len(plan.GridUnlocks.Unlocked) != 0 {
		t.Errorf("it is not listed any more: %v %v", plan.GetGridUnlocks(), err)
	}
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.site)
	if !s.seesOffering(w.user, w.offering) {
		t.Error("and applies again when she is back")
	}
	if s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Error("a move of the class tells nobody about the unlock")
	}

	// A level by hand makes the unlocked grid her own: no double effect, and it is not listed; the reset brings it back.
	s.mustExec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, $2::uuid, level_id, $3 FROM time_grids WHERE time_grid_id = $4::uuid`, w.student, w.year, s.clock.Now(), w.upper)
	if got := s.id(`SELECT student_grid_id($1::uuid, '2026-12-01')::text`, w.student); got != w.upper {
		t.Fatalf("her grid is the unlocked one: %s", got)
	}
	plan, err = s.svc.GetPlan(s.as(w.admin), &epochsv1.GetPlanRequest{StudentId: w.student, EpochId: w.epoch})
	if err != nil || len(plan.GridUnlocks.Unlocked) != 0 || slices.Contains(names(plan.GridUnlocks.Unlockable), "Oberstufe Spielhausen") {
		t.Errorf("her own grid is neither listed nor offered: %v %v", plan.GetGridUnlocks(), err)
	}
	s.mustExec(`DELETE FROM student_levels`)
	if !s.seesOffering(w.user, w.offering) {
		t.Error("the unlock holds again after the reset")
	}

	// An unlock of another school year does not count in this one.
	s.mustExec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-14'), '2026-08-17')`)
	s.mustExec(`UPDATE student_grid_unlocks SET academic_year_id = (SELECT academic_year_id FROM academic_years WHERE name = '2027/28')`)
	if s.seesOffering(w.user, w.offering) {
		t.Error("a row of another school year adds nothing")
	}
}

// A year that is over takes no unlock (the plan of an earlier school year is read-only).
func TestUnlock_notInAnotherSchoolYear(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	s.mustExec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2025/26', daterange('2025-08-17', '2026-07-12'), '2026-08-17')`)
	old := s.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, 1, daterange('2025-08-17', '2025-10-04'), tstzrange('2025-08-01', '2025-08-10'), daterange('2025-09-29', '2025-10-04'), 1
		FROM academic_years WHERE name = '2025/26' RETURNING epoch_id::text`)
	_, err := s.svc.SetGridUnlock(s.as(w.coach), &epochsv1.SetGridUnlockRequest{IdempotencyKey: key(), StudentId: w.student, EpochId: old, GridId: w.upper, Unlock: true})
	if code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "year_over") {
		t.Errorf("an epoch of another school year: %v", err)
	}
}

// REALTIME-AND-TRANSPORT §2 and §3: the grid scopes of a family follow the unlock (the grid source of the epochs feature), and
// nobody else gets it.
func TestUnlock_streamsFollow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	svc := events.NewService(s.pool, events.NewHub()).WithClock(clocktest.NewFakeClock(s.clock.Now()))
	svc.AddGridSource(plans.UnlockedGrids)
	guardian := s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg USING (guardian_id) WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, w.student)
	other := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, w.student)
	scope := events.GridScope(w.upper, w.year)
	has := func(user string) bool {
		return slices.Contains(svc.ScopesOf(context.Background(), session.Principal{UserID: user, SessionID: "s", Roles: authz.RoleGuardian}), scope)
	}
	for _, u := range []string{w.user, guardian, other, w.coach} {
		if has(u) {
			t.Fatalf("%s has the scope before", u)
		}
	}
	if _, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	if !has(w.user) || !has(guardian) || has(other) || has(w.coach) {
		t.Errorf("after the unlock: student %t, guardian %t, another student %t, coach %t", has(w.user), has(guardian), has(other), has(w.coach))
	}
	// An information-only link does not carry it.
	s.mustExec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, w.student)
	if has(guardian) {
		t.Error("an information-only guardian has no scope")
	}
	s.mustExec(`UPDATE student_guardians SET custody = true, info_only = false WHERE student_id = $1::uuid`, w.student)
	// A move of her class to another site ends it; the removal ends it too.
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.first)
	if has(w.user) {
		t.Error("the unlock of the old site does not count after a move")
	}
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, w.student, w.site)
	if _, err := s.unlock(s.as(w.admin), w, w.upper, false); err != nil {
		t.Fatal(err)
	}
	if has(w.user) || has(guardian) {
		t.Error("after the removal")
	}
}

// UJ-16.S33, E24: the notice names the child by her first name, the student reads "Für dich", and the removal says that the
// enrolments stay; every locale has the text and the topic of the neutral email.
func TestUnlock_noticeTexts(t *testing.T) {
	t.Parallel()
	render := plans.GridUnlockRenderers()[plans.KindGridUnlock]
	if !render.AboutStudent {
		t.Fatal("the notice is about a student")
	}
	leo := func(own, guardian bool) *notify.Student {
		return &notify.Student{FirstName: "Leo", LastName: "Weber", Sight: authz.StudentSight{Own: own, Guardian: guardian}}
	}
	unlocked := notify.Params{Before: "unlocked", After: "Oberstufe Spielhausen", Subject: "2026/27"}
	removed := notify.Params{Before: "unlock_removed", After: "Oberstufe Spielhausen", Subject: "2026/27"}
	for _, c := range []struct {
		l      i18n.Locale
		own    bool
		params notify.Params
		want   string
	}{
		{i18n.DeCH, false, unlocked, "Für Leo sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar, bis Ende Schuljahr 2026/27."},
		{i18n.DeCH, true, unlocked, "Für dich sind jetzt auch die Angebote von «Oberstufe Spielhausen» sichtbar, bis Ende Schuljahr 2026/27."},
		{i18n.DeCH, false, removed, "Für Leo sind die Angebote von «Oberstufe Spielhausen» nicht mehr sichtbar. Die Einschreibungen bleiben."},
		{i18n.DeCH, true, removed, "Für dich sind die Angebote von «Oberstufe Spielhausen» nicht mehr sichtbar. Deine Einschreibungen bleiben."},
		{i18n.FrCH, false, unlocked, "Pour Leo, les offres de «Oberstufe Spielhausen» sont maintenant aussi visibles, jusqu'à la fin de l'année scolaire 2026/27."},
		{i18n.ItCH, false, removed, "Per Leo le offerte di «Oberstufe Spielhausen» non sono più visibili. Le iscrizioni restano."},
		{i18n.En, false, unlocked, "The offerings of «Oberstufe Spielhausen» are now also visible for Leo, until the end of school year 2026/27."},
	} {
		got := render.Render(c.l, notify.View{Params: c.params, Student: leo(c.own, !c.own)})
		if got.What != c.want || got.Topic == "" || got.Link != "/plan" {
			t.Errorf("%s: %+v, want %q", c.l, got, c.want)
		}
	}
	if got := render.Render(i18n.DeCH, notify.View{Params: unlocked}); got.What != "" || got.Topic == "" {
		t.Errorf("a notice without a student: %+v", got)
	}
}

// The coach's and the teacher's views carry the unlocks (UJ-16.S33, E25): the coach's with the choice, a teacher's read-only
// view of another epoch of the school year (read on the first day of that epoch) without it; a student who is not enrolled
// and a bad epoch ID are refused.
func TestUnlock_viewsAndRefusals(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	coachSvc, teacherSvc := plans.NewCoachService(s.svc), plans.NewTeacherService(s.svc)
	if _, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil {
		t.Fatal(err)
	}
	later := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 5`)
	view, err := coachSvc.GetCoacheePlan(s.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.student, EpochId: later})
	if err != nil || !view.GridUnlocks.CanUnlock || !slices.Equal(names(view.GridUnlocks.Unlocked), []string{"Oberstufe Spielhausen"}) {
		t.Fatalf("the coach's view: %v %v", view.GetGridUnlocks(), err)
	}
	stranger := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), w.coach)
	read, err := teacherSvc.GetStudentWeekPlan(s.as(stranger), &epochsv1.GetStudentWeekPlanRequest{StudentId: w.student, EpochId: later})
	if err != nil || read.Plan.View.GridUnlocks.CanUnlock || len(read.Plan.View.GridUnlocks.Unlocked) != 1 || len(read.Plan.View.GridUnlocks.Unlockable) != 0 {
		t.Fatalf("a teacher reads: %v %v", read.GetPlan().GetView().GetGridUnlocks(), err)
	}
	if _, err := s.svc.SetGridUnlock(s.as(w.coach), &epochsv1.SetGridUnlockRequest{IdempotencyKey: key(), StudentId: w.student, EpochId: "x", GridId: w.allSites, Unlock: true}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad epoch ID: %v", err)
	}
	left := s.id(`SELECT student_id::text FROM students WHERE student_id <> $1::uuid ORDER BY student_id LIMIT 1`, w.student)
	s.mustExec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-01') WHERE student_id = $1::uuid`, left)
	if _, err := s.svc.SetGridUnlock(s.as(w.admin), &epochsv1.SetGridUnlockRequest{IdempotencyKey: key(), StudentId: left, EpochId: w.epoch, GridId: w.allSites, Unlock: true}); code(err) != codes.PermissionDenied {
		t.Errorf("a student who is not enrolled: %v", err)
	}
	// The retry of a command with the same key answers the first answer and tells nobody twice.
	req := &epochsv1.SetGridUnlockRequest{IdempotencyKey: key(), StudentId: w.student, EpochId: w.epoch, GridId: w.allSites, Unlock: true}
	if _, err := s.svc.SetGridUnlock(s.as(w.coach), req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SetGridUnlock(s.as(w.coach), req); err != nil || s.auditRows("STUDENT_GRID_UNLOCKED") != 2 {
		t.Errorf("a retry: %v", err)
	}
}

// A student who joins later (her enrolment begins after today) can have a grid unlocked like any other, as the buttons of
// GetPlan and GetCoacheePlan promise (slice 2D.27; UJ-16.S33).
func TestUnlock_forAStudentWhoJoinsLater(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	s.mustExec(`UPDATE student_enrollments SET active_period = daterange(($2::date), upper(active_period)) WHERE student_id = $1::uuid`,
		w.student, catalogDay(s, 20))
	if got, err := s.unlock(s.as(w.coach), w, w.upper, true); err != nil || len(got.GridUnlocks.Unlocked) != 1 {
		t.Fatalf("the coach unlocks a grid for a student who joins later: %v %v", got, err)
	}
	if _, err := s.unlock(s.as(w.secretary), w, w.upper, false); err != nil {
		t.Fatalf("the secretary takes it back: %v", err)
	}
}

// catalogDay is the day n days after today of the site's clock.
func catalogDay(s *site, n int) string {
	return s.clock.Now().AddDate(0, 0, n).Format("2006-01-02")
}
