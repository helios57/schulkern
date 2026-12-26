package weekplans_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A statement that fails in the middle answers INTERNAL and leaves nothing half saved.
func TestCalls_aDatabaseThatGoesAwayInTheMiddle(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	pic := s.picture(lukas, "", false)
	school := s.picture(s.as("Karin Tobler"), "Buch", true)
	past, err := s.write(lukas, s.norah, "2027-01-04", "2027-01-08", true, area("Lesen", "Heft"))
	s.ok(err)
	plan, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", true, &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{
		{Text: "Buch", PictureId: pic, Table: &weekplansv1.WeekPlanTable{Columns: []string{"Titel"}, Rows: 1}, Steps: []*weekplansv1.NewWeekPlanStep{{Text: "lesen"}}}}})
	s.ok(err)
	draft, err := s.write(lukas, s.norah, "2027-01-18", "2027-01-22", false, area("Lesen"))
	s.ok(err)
	view := s.read(lukas, s.norah, plan.PlanId).Plan
	task := view.Areas[0].Tasks[0].Id
	own, err := s.svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: plan.PlanId, AreaId: view.Areas[0].Id, Text: "Referat"})
	s.ok(err)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	s.ok(err)
	pool, cut := testfx.Faulty(t, s.pool)
	svc := weekplans.NewService(pool, s.clock, slog.New(slog.DiscardHandler), keys, nil, s.blobs)
	admin := svc.Settings()
	open := s.read(lukas, s.norah, past.PlanId).Plan.Areas[0].Tasks[0].Id
	edit := form(s.norah, view)
	edit.Areas[0].Tasks = append(edit.Areas[0].Tasks, &weekplansv1.NewWeekPlanTask{Text: "Heft", TakenFrom: open, Steps: []*weekplansv1.NewWeekPlanStep{{Text: "a"}}})
	edit.Areas = append(edit.Areas, area("Neu"))
	karin := s.as("Karin Tobler")
	const state = `SELECT (SELECT count(*) FROM domain_events) || ' ' || (SELECT count(*) FROM processed_commands) || ' ' || (SELECT sum(row_version) FROM week_plans) || ' ' ||
		(SELECT count(*) || ' ' || count(done_at) FROM week_plan_tasks) || ' ' || (SELECT count(*) FROM week_plan_areas) || ' ' || (SELECT count(*) FROM week_plan_reflections) || ' ' ||
		(SELECT count(*) || ' ' || count(*) FILTER (WHERE school) FROM week_plan_pictures) || ' ' || (SELECT count(*) FROM week_plan_cells) || ' ' || (SELECT keep_years FROM week_plan_settings)`
	for _, x := range []struct {
		what string
		do   func() error
	}{
		{"list", func() error { _, err := svc.ListWeekPlans(lukas, &weekplansv1.ListWeekPlansRequest{}); return err }},
		{"her page", func() error { _, err := svc.GetWeekPlans(norah, nil); return err }},
		{"start", func() error {
			_, err := svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.norah, PlanId: plan.PlanId})
			return err
		}},
		{"new", func() error {
			_, err := svc.SaveWeekPlan(lukas, &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: s.leo, FirstDay: day("2027-01-11"), LastDay: day("2027-01-15"), Areas: []*weekplansv1.NewWeekPlanArea{area("Lesen", "a")}})
			return err
		}},
		{"save", func() error { edit.IdempotencyKey = key(); _, err := svc.SaveWeekPlan(lukas, edit); return err }},
		{"release", func() error {
			_, err := svc.ReleaseWeekPlan(lukas, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: draft.PlanId, RowVersion: draft.RowVersion})
			return err
		}},
		{"add", func() error {
			_, err := svc.AddTaskToWeekPlans(lukas, &weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: key(), PlanIds: []string{plan.PlanId}, Area: "Ganz neu", Task: &weekplansv1.NewWeekPlanTask{Text: "x"}})
			return err
		}},
		{"tick", func() error {
			_, err := svc.TickWeekPlanTask(norah, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: task, Done: true})
			return err
		}},
		{"own", func() error {
			_, err := svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: plan.PlanId, AreaId: view.Areas[0].Id, Text: "x"})
			return err
		}},
		{"change own", func() error {
			_, err := svc.SaveOwnWeekPlanTask(norah, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: plan.PlanId, TaskId: own.TaskId, Before: "Referat", Text: "y"})
			return err
		}},
		{"remove own", func() error {
			_, err := svc.RemoveOwnWeekPlanTask(norah, &weekplansv1.RemoveOwnWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: own.TaskId})
			return err
		}},
		{"look back", func() error {
			_, err := svc.SaveWeekPlanReflection(norah, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Progress: "x"})
			return err
		}},
		{"hide", func() error {
			_, err := svc.HideWeekPlanReflection(lukas, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Hidden: true})
			return err
		}},
		{"choice", func() error {
			_, err := svc.SaveWeekPlanChoice(lukas, &weekplansv1.SaveWeekPlanChoiceRequest{IdempotencyKey: key(), Choice: &weekplansv1.WeekPlanChoice{}})
			return err
		}},
		{"cell", func() error {
			_, err := svc.SaveWeekPlanCell(norah, &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: task, Line: 1, Position: 1, Text: "x"})
			return err
		}},
		{"add a picture", func() error {
			_, err := svc.AddWeekPlanPicture(lukas, &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Data: picture(t, 2, 2)})
			return err
		}},
		{"the collection", func() error { _, err := svc.ListWeekPlanPictures(lukas, nil); return err }},
		{"a picture", func() error {
			_, err := svc.GetWeekPlanPicture(norah, &weekplansv1.GetWeekPlanPictureRequest{PictureId: pic, TaskId: task})
			return err
		}},
		{"print", func() error {
			return svc.PrintWeekPlans(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plan.PlanId}, Paper: large}, sink[weekplansv1.PrintWeekPlansResponse]{ctx: norah, got: func(*weekplansv1.PrintWeekPlansResponse) {}})
		}},
		{"print two weeks", func() error {
			return svc.PrintWeekPlans(&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{past.PlanId}, Paper: compact}, sink[weekplansv1.PrintWeekPlansResponse]{ctx: norah, got: func(*weekplansv1.PrintWeekPlansResponse) {}})
		}},
		{"an empty form", func() error {
			return svc.PrintWeekPlans(&weekplansv1.PrintWeekPlansRequest{StudentIds: []string{s.leo}, Paper: large}, sink[weekplansv1.PrintWeekPlansResponse]{ctx: lukas, got: func(*weekplansv1.PrintWeekPlansResponse) {}})
		}},
		{"all plans", func() error {
			return svc.ExportWeekPlans(&weekplansv1.ExportWeekPlansRequest{StudentId: s.norah}, sink[weekplansv1.ExportWeekPlansResponse]{ctx: norah, got: func(*weekplansv1.ExportWeekPlansResponse) {}})
		}},
		{"settings", func() error { _, err := admin.GetWeekPlanSettings(karin, nil); return err }},
		{"save settings", func() error {
			_, err := admin.SaveWeekPlanSettings(karin, &weekplansv1.SaveWeekPlanSettingsRequest{IdempotencyKey: key(), KeepYears: 3, RowVersion: 1})
			return err
		}},
		{"out of the collection", func() error {
			_, err := admin.RemoveWeekPlanPicture(karin, &weekplansv1.RemoveWeekPlanPictureRequest{IdempotencyKey: key(), PictureId: school})
			return err
		}},
		{"levels", func() error { _, err := admin.ListWeekPlanLevels(karin, nil); return err }},
		{"level", func() error {
			_, err := admin.SaveWeekPlanLevel(karin, &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), LevelId: s.level("Kindergarten"), Areas: []string{"Basteln"}})
			return err
		}},
	} {
		cut.EveryStatement(t, s.pool, x.what, state, x.do)
	}
	removed, err := s.svc.GetWeekPlans(lukas, &weekplansv1.GetWeekPlansRequest{StudentId: s.leo})
	s.ok(err)
	cut.EveryStatement(t, s.pool, "delete", state, func() error {
		_, err := svc.DeleteWeekPlan(lukas, &weekplansv1.DeleteWeekPlanRequest{IdempotencyKey: key(), PlanId: removed.Plan.Id, RowVersion: removed.Plan.RowVersion})
		return err
	})
}

// An installation without the field keys does not start with the feature, because no look back could be sealed; with them it knows who has the menu entry.
func TestFeature_needsTheFieldKeys(t *testing.T) {
	pool := testfx.NewPool(t)
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blobs.Close() }()
	start := func(keys *crypto.Keys, hooks *people.Hooks, blobs *blob.Store) error {
		reg, err := feature.New([]feature.Feature{weekplans.Feature()}, []string{weekplans.Name})
		if err != nil {
			t.Fatal(err)
		}
		return reg.Start(feature.Deps{Pool: pool, Log: slog.New(slog.DiscardHandler), FieldKeys: keys, People: hooks, Blobs: blobs}, grpc.NewServer(), nil)
	}
	if err := start(nil, nil, blobs); err == nil || !strings.Contains(err.Error(), "SCHULKERN_FIELD_KEYS") {
		t.Errorf("without keys: %v", err)
	}
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := start(keys, nil, nil); err == nil || !strings.Contains(err.Error(), "file store") {
		t.Errorf("without a file store: %v", err)
	}
	if err := start(keys, &people.Hooks{}, blobs); err != nil {
		t.Error(err)
	}
}

// The plans of the demo read like those a coach made.
func TestWrite_theFixtures(t *testing.T) {
	s := newSite(t)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	s.ok(err)
	monday := command.Today(testfx.FixtureStart())
	x := weekplans.Fixture{StudentID: s.norah, CoachID: s.person("Lukas Meier"), First: monday, Last: monday.AddDate(0, 0, 4), Progress: "Gut", Areas: []weekplans.FixtureArea{
		{Name: "Lesen", Tasks: []weekplans.FixtureTask{{Text: "Buch", Steps: []string{"a", "b"}, DoneSteps: 1}, {Text: "Referat", Own: true, Done: true}, {Text: "Tagebuch", Columns: []string{"Titel", "Seite"}, Cells: []string{"Momo", ""}}}}}}
	s.ok(pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		if err := weekplans.Write(context.Background(), tx, keys, s.clock.Now(), x); err != nil {
			return err
		}
		x.First, x.Last, x.Draft = monday.AddDate(0, 0, 7), monday.AddDate(0, 0, 11), true
		return weekplans.Write(context.Background(), tx, nil, s.clock.Now(), x)
	}))
	svc := weekplans.NewService(s.pool, s.clock, slog.New(slog.DiscardHandler), keys, nil, s.blobs)
	out, err := svc.GetWeekPlans(s.as("Norah Keller"), &weekplansv1.GetWeekPlansRequest{})
	s.ok(err)
	same(t, "her plan", show(out.Plan)+" / "+out.Plan.Reflection.Progress, "Lesen: Buch (a[x], b), Tagebuch, Referat*[x] / Gut")
	same(t, "her table", strings.Join(out.Plan.Areas[0].Tasks[1].Table.GetCells(), "/"), "Momo/")
	if len(out.Plans) != 1 {
		t.Errorf("%d plans, the draft among them", len(out.Plans))
	}
}
