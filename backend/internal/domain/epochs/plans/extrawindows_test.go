package plans_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The extra windows of a student's week against a clone of the fixtures (REQ-CUST-ACAD-064; UJ-15.S61, UJ-16.S70, UJ-15.E61): every
// reader of her plan gets the same ones, before she enrols, and only she who sees what gives one.

func extras(list []*epochsv1.GridWindow) string {
	out := []string{}
	for _, w := range list {
		out = append(out, fmt.Sprintf("%d %s-%s", w.Weekday, w.StartsAt, w.EndsAt))
	}
	return strings.Join(out, ", ")
}

func TestExtraWindows_everyViewOfAStudent(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	coach, teacher := plans.NewCoachService(c.site.svc), plans.NewTeacherService(c.site.svc)
	before := c.count(`SELECT count(*)::integer FROM time_windows`)
	views := func(name, want string) {
		t.Helper()
		for who, ctx := range map[string]context.Context{"Nora": c.noraCtx, "Mirjam": c.mirjam} {
			got, err := c.site.svc.GetWeekGrid(ctx, &epochsv1.GetWeekGridRequest{StudentId: c.nora})
			if err != nil || extras(got.ExtraWindows) != want {
				t.Errorf("%s, %s: %q %v, want %q", name, who, extras(got.GetExtraWindows()), err, want)
			}
		}
		plan, err := coach.GetCoacheePlan(c.lukas, &epochsv1.GetCoacheePlanRequest{StudentId: c.nora})
		if err != nil || extras(plan.Grid.ExtraWindows) != want {
			t.Errorf("%s, the coach: %q %v, want %q", name, extras(plan.GetGrid().GetExtraWindows()), err, want)
		}
		read, err := teacher.GetStudentWeekPlan(c.petra, &epochsv1.GetStudentWeekPlanRequest{StudentId: c.nora})
		if err != nil || extras(read.Plan.View.Grid.ExtraWindows) != want {
			t.Errorf("%s, another teacher: %q %v, want %q", name, extras(read.GetPlan().GetView().GetGrid().GetExtraWindows()), err, want)
		}
	}
	print := func(ctx context.Context) []byte {
		t.Helper()
		got, err := c.site.svc.GetWeekPlanPdf(ctx, &epochsv1.GetWeekPlanPdfRequest{StudentId: c.nora})
		if err != nil {
			t.Fatal(err)
		}
		return got.File.Data
	}
	views("no such time", "")

	// An own time in a gap: the window is there before she enrols; the paper shows it once she holds the offering.
	held := c.offerOwn("Holzwerkstatt III", 4, "12:15", "13:15")
	views("an own time", "4 12:15-13:15")
	lacks(t, print(c.noraCtx), "12:15–13:15", "Holzwerkstatt III")
	if _, err := c.enrol(c.noraCtx, held, ""); err != nil {
		t.Fatal(err)
	}
	wants(t, print(c.noraCtx), "12:15–13:15", "Holzwerkstatt III")
	lacks(t, print(c.noraCtx), "Ohne feste Zeit")

	// A coaching appointment in another gap.
	if _, err := c.save(c.lukas, weekly("", "12:20", "12:50", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	views("with coaching", "2 12:20-12:50, 4 12:15-13:15")
	wants(t, print(c.mirjam), "12:20–12:50")

	// The settings of the grid stay as they are, and nobody was told of a window.
	if n := c.count(`SELECT count(*)::integer FROM time_windows`); n != before {
		t.Errorf("%d windows are stored, %d before", n, before)
	}
	// Another student does not get the window of Nora's appointment, only the one of the offering everyone sees.
	mael, err := coach.GetCoacheePlan(c.lukas, &epochsv1.GetCoacheePlanRequest{StudentId: c.mael})
	if err != nil || extras(mael.Grid.ExtraWindows) != "4 12:15-13:15" {
		t.Errorf("Mael: %q %v", extras(mael.GetGrid().GetExtraWindows()), err)
	}

	// UJ-15.E61: a guardian for information only reads the plan, but no appointment: no window, no card and no line on the paper.
	c.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, c.nora)
	if _, err := c.list(c.mirjam, c.nora); code(err) != codes.PermissionDenied {
		t.Errorf("the appointments for information only: %v", err)
	}
	got, err := c.site.svc.GetWeekGrid(c.mirjam, &epochsv1.GetWeekGridRequest{StudentId: c.nora})
	if err != nil || extras(got.ExtraWindows) != "4 12:15-13:15" {
		t.Errorf("for information only: %q %v", extras(got.GetExtraWindows()), err)
	}
	lacks(t, print(c.mirjam), "12:20–12:50")
	// Refused as before: a guardian of another child and a student who is not she.
	other := c.as(c.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, c.nora))
	if _, err := c.site.svc.GetWeekGrid(other, &epochsv1.GetWeekGridRequest{StudentId: c.nora}); code(err) != codes.PermissionDenied {
		t.Errorf("another student: %v", err)
	}
}

// UJ-15.S61 UJ-15.S62: an offering of an unlocked grid gives a window while she sees it, and an approved self module of her former grid one of its real time.
func TestExtraWindows_anotherGrid(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	// A grid of a level that is not hers, for every site.
	grid := c.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT l.level_id FROM school_levels l WHERE NOT EXISTS (
		SELECT 1 FROM student_enrollments se WHERE se.student_id = $1::uuid AND se.grade BETWEEN l.grade_from AND l.grade_to) ORDER BY l.grade_from LIMIT 1))
		RETURNING time_grid_id::text`, c.nora)
	c.exec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 2, 1, '12:15', '13:15', 'MODULE')`, grid)
	epoch := c.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	module := c.id(`SELECT module_id::text FROM modules WHERE title = 'Zeichnen'`)
	made, err := c.off.CreateOffering(c.admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: c.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 1, LastWindow: 1, GridId: grid}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.off.ReleaseOffering(c.admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		t.Fatal(err)
	}
	ask := func() string {
		t.Helper()
		got, err := c.site.svc.GetWeekGrid(c.noraCtx, &epochsv1.GetWeekGridRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return extras(got.ExtraWindows)
	}
	if got := ask(); got != "" {
		t.Errorf("she does not see the grid: %q", got)
	}
	c.exec(`INSERT INTO student_grid_unlocks (student_id, grid_id, academic_year_id, unlocked_at) VALUES ($1::uuid, $2::uuid, (SELECT academic_year_id FROM epochs WHERE number = 2), $3)`, c.nora, grid, c.clock.Now())
	if got := ask(); got != "2 12:15-13:15" {
		t.Errorf("unlocked: %q", got)
	}
	// UJ-15.S62: it is marked as one of another grid in every view of hers, an offering of her own grid is not.
	free := c.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	other := func(where string, o *epochsv1.Offering) {
		t.Helper()
		if want := o.Id == made.Offering.Id; o.OtherGrid != want || want && o.GridName != "Mittelstufe" {
			t.Errorf("%s, %s: other grid %v (%s)", where, o.ModuleTitle, o.OtherGrid, o.GridName)
		}
	}
	week, err := c.site.svc.GetWeekGrid(c.noraCtx, &epochsv1.GetWeekGridRequest{})
	if err != nil || len(week.Offerings) != 2 {
		t.Fatalf("the grid: %d offerings, %v", len(week.GetOfferings()), err)
	}
	for _, o := range week.Offerings {
		other("the grid", o)
	}
	// UJ-02.S100: her own *Angebote nach Zeitfenstern* hold it too, marked, in the extra window; the one of the other grid only its own offering.
	table, err := plans.NewTimetableService(c.site.svc).GetTimetable(c.noraCtx, &epochsv1.GetTimetableRequest{})
	if err != nil || len(table.Offerings) != 2 || slotTitles(table, 2, 0) != "Zeichnen" || len(table.UnplacedOfferingIds) != 1 {
		t.Fatalf("her timetable: %d offerings, %q, %v", len(table.GetOfferings()), slotTitles(table, 2, 0), err)
	}
	for _, o := range table.Offerings {
		other("the timetable", o)
	}
	theirs, err := plans.NewTimetableService(c.site.svc).GetTimetable(c.noraCtx, &epochsv1.GetTimetableRequest{GridId: grid})
	if err != nil || len(theirs.Offerings) != 1 || theirs.Offerings[0].OtherGrid || slotTitles(theirs, 2, 1) != "Zeichnen" {
		t.Errorf("the timetable of the other grid: %v %v", theirs.GetOfferings(), err)
	}
	found, err := c.site.svc.SearchOfferings(c.noraCtx, &epochsv1.SearchOfferingsRequest{})
	if err != nil || len(found.Hits) != 2 {
		t.Fatalf("the search: %d hits, %v", len(found.GetHits()), err)
	}
	for _, h := range found.Hits {
		other("the search", h.Offering)
	}
	for _, id := range []string{free, made.Offering.Id} {
		info, err := c.site.svc.GetOfferingInfo(c.noraCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		other("the page", info.Offering)
	}
	// The teacher's own week marks nothing: it is no view of a student.
	mine, err := plans.NewTeacherService(c.site.svc).GetTeacherWeek(c.as(c.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module)), &epochsv1.GetTeacherWeekRequest{})
	if err != nil || len(mine.Offerings) != 1 || mine.Offerings[0].OtherGrid {
		t.Errorf("the teacher's week: %v %v", mine.GetOfferings(), err)
	}
	c.exec(`DELETE FROM student_grid_unlocks`)
	c.exec(`INSERT INTO self_modules (student_id, epoch_id, title, goals, commitments, workload_ws, weekday, window_position, grid_id, state, submitted_at, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'Kurzfilm', '', '', 1, 2, 1, $3::uuid, 'PROPOSED', $4, $4, $4)`, c.nora, epoch, grid, c.clock.Now())
	if got := ask(); got != "" {
		t.Errorf("a proposed self module: %q", got)
	}
	c.exec(`UPDATE self_modules SET state = 'APPROVED', decided_by = $1::uuid, decided_at = $2`, c.lukasID, c.clock.Now())
	if got := ask(); got != "2 12:15-13:15" {
		t.Errorf("an approved self module: %q", got)
	}
}

// UJ-16.S72: the teacher's week has the extra windows of her own offerings and coaching appointments, and of nobody else's.
func TestExtraWindows_teachersWeek(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	teacher := plans.NewTeacherService(c.site.svc)
	ask := func(ctx context.Context) string {
		t.Helper()
		got, err := teacher.GetTeacherWeek(ctx, &epochsv1.GetTeacherWeekRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return extras(got.ExtraWindows)
	}
	c.offerOwn("Holzwerkstatt III", 4, "12:15", "13:15") // Lukas Meier
	if _, err := c.save(c.lukas, weekly("", "12:20", "12:50", c.mael), ""); err != nil {
		t.Fatal(err)
	}
	if got := ask(c.lukas); got != "2 12:20-12:50, 4 12:15-13:15" {
		t.Errorf("Lukas: %q", got)
	}
	if got := ask(c.petra); got != "" {
		t.Errorf("Petra: %q", got)
	}
	// Coaching-Termine off: the appointment is hidden, and its window with it.
	c.settings(c.grid, false, 0, true)
	if got := ask(c.lukas); got != "4 12:15-13:15" {
		t.Errorf("switched off: %q", got)
	}
}
