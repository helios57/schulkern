package weekplans_test

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// A picture is there for whoever reads the plan it stands in, and before that for whoever added it; the collection of the school for every coach.
func TestPictures_whoSeesOne(t *testing.T) {
	s := newSite(t)
	lukas, karin, mirjam := s.as("Lukas Meier"), s.as("Karin Tobler"), s.as("Mirjam Keller")
	mine, school := s.picture(lukas, "", false), s.picture(karin, "Buch", true)
	get := func(ctx context.Context, picture, task string) error {
		out, err := s.svc.GetWeekPlanPicture(ctx, &weekplansv1.GetWeekPlanPictureRequest{PictureId: picture, TaskId: task})
		if err == nil {
			if _, err := jpeg.Decode(bytes.NewReader(out.Data)); err != nil {
				t.Errorf("no picture: %v", err)
			}
		}
		return err
	}
	s.ok(get(lukas, mine, ""))
	s.ok(get(lukas, school, ""))
	for _, name := range []string{"Karin Tobler", "Ruth Ammann", "Mirjam Keller", "Claudia Schmid"} {
		s.want(name+" and the picture of somebody else", get(s.as(name), mine, ""), codes.NotFound, "picture")
	}
	s.want("the collection for a mother", get(mirjam, school, ""), codes.NotFound, "picture")
	list, err := s.svc.ListWeekPlanPictures(lukas, nil)
	s.ok(err)
	if len(list.Pictures) != 1 || list.Pictures[0].Name != "Buch" {
		t.Errorf("the collection: %v", list.Pictures)
	}

	with := func(picture string) *weekplansv1.NewWeekPlanArea {
		return &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Buch", PictureId: picture}}}
	}
	plan, err := s.write(lukas, s.leo, "2027-01-11", "2027-01-15", false, with(mine))
	s.ok(err)
	task := s.read(lukas, s.leo, plan.PlanId).Plan.Areas[0].Tasks[0].Id
	s.ok(get(karin, mine, task))
	s.want("a draft", get(mirjam, mine, task), codes.NotFound, "picture")
	_, err = s.svc.ReleaseWeekPlan(lukas, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: plan.PlanId, RowVersion: plan.RowVersion})
	s.ok(err)
	s.ok(get(mirjam, mine, task))
	s.want("another picture at the task", get(mirjam, school, task), codes.NotFound, "picture")
	s.want("a mother of another child", get(s.as("Marc Bühler"), mine, task), codes.NotFound, "picture")
	s.want("no picture", get(lukas, "x", ""), codes.InvalidArgument, "picture_id")
	s.want("no task", get(lukas, mine, "x"), codes.InvalidArgument, "task_id")

	// Another coach has no way to it; the school admin changes the plan and keeps it.
	petra, emma := s.as("Petra Lang"), s.student("Emma Vogel")
	_, err = s.write(petra, emma, "2027-01-11", "2027-01-15", true, with(mine))
	s.want("the picture of somebody else in a plan", err, codes.NotFound, "picture")
	edit := form(s.leo, s.read(karin, s.leo, plan.PlanId).Plan)
	edit.Areas[0].Tasks[0].PictureId = mine
	_, err = s.svc.SaveWeekPlan(karin, edit)
	s.ok(err)

	// Out of the collection it is no choice any more, and stays where it is.
	kept, err := s.write(lukas, s.mael, "2027-01-11", "2027-01-15", true, with(school))
	s.ok(err)
	remove := func(id string) error {
		_, err := s.admin.RemoveWeekPlanPicture(karin, &weekplansv1.RemoveWeekPlanPictureRequest{IdempotencyKey: key(), PictureId: id})
		return err
	}
	s.ok(remove(school))
	s.want("again", remove(school), codes.NotFound, "picture")
	s.want("nothing", remove("x"), codes.InvalidArgument, "picture_id")
	s.ok(get(lukas, school, s.read(lukas, s.mael, kept.PlanId).Plan.Areas[0].Tasks[0].Id))
	_, err = s.write(petra, emma, "2027-01-11", "2027-01-15", true, with(school))
	s.want("one that was taken out", err, codes.NotFound, "picture")

	add := func(ctx context.Context, name string, school bool, data []byte) error {
		_, err := s.svc.AddWeekPlanPicture(ctx, &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Name: name, School: school, Data: data})
		return err
	}
	good := picture(t, 4, 4)
	s.want("the collection by a coach", add(lukas, "Buch", true, good), codes.PermissionDenied, "school")
	s.want("the collection without a name", add(karin, " ", true, good), codes.InvalidArgument, "name")
	s.want("a long name", add(karin, strings.Repeat("x", 81), true, good), codes.InvalidArgument, "name")
	s.want("no picture", add(lukas, "", false, []byte("GIF89a")), codes.InvalidArgument, "data")
	s.want("too large", add(lukas, "", false, make([]byte, 200<<10+1)), codes.InvalidArgument, "data")
	s.want("who makes no plans", add(s.as("Claudia Schmid"), "", false, good), codes.PermissionDenied, "student")
	s.exec(`INSERT INTO week_plan_pictures (file_sha256, width, height, uploaded_by, uploaded_at) SELECT repeat('0', 64), 1, 1, $1::uuid, '2027-01-11' FROM generate_series(1, 50)`, s.person("Lukas Meier"))
	s.want("too many that stand nowhere", add(lukas, "", false, good), codes.FailedPrecondition, "too_many")
}

// The child fills in a table, the coach too; nothing that stands in one is lost by a save of the plan, and it comes along to the next one.
func TestTables_filledInAndKept(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	table := func(rows int32, columns ...string) *weekplansv1.NewWeekPlanArea {
		return &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Lesetagebuch", Table: &weekplansv1.WeekPlanTable{Columns: columns, Rows: rows}}}}
	}
	plan, err := s.write(lukas, s.norah, "2027-01-04", "2027-01-08", true, table(2, "gelesen", "Titel"))
	s.ok(err)
	view := func(id string) string {
		x := s.read(lukas, s.norah, id).Plan.Areas[0].Tasks[0].Table
		return strings.Join(x.Columns, "/") + ": " + strings.Join(x.Cells, ",")
	}
	task := s.read(lukas, s.norah, plan.PlanId).Plan.Areas[0].Tasks[0].Id
	fill := func(ctx context.Context, line, position int32, before, text string) error {
		_, err := s.svc.SaveWeekPlanCell(ctx, &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: task, Line: line, Position: position, Before: before, Text: text})
		return err
	}
	s.ok(fill(norah, 2, 2, "", " Momo "))
	s.ok(fill(norah, 2, 2, "", "Momo")) // the answer was lost, she sends it again
	s.ok(fill(lukas, 1, 1, "", "S. 5"))
	s.want("over a word she did not see", fill(norah, 1, 1, "", "S. 7"), codes.Aborted, "stale")
	s.want("emptied over a word she did not see", fill(norah, 1, 1, "S. 4", ""), codes.Aborted, "stale")
	same(t, "nothing is written over", view(plan.PlanId), "gelesen/Titel: S. 5,,,Momo")
	s.ok(fill(norah, 1, 1, " S. 5", "S. 6"))
	same(t, "the table", view(plan.PlanId), "gelesen/Titel: S. 6,,,Momo")
	s.want("her mother", fill(s.as("Mirjam Keller"), 1, 1, "", "x"), codes.PermissionDenied, "student")
	for _, at := range [][2]int32{{0, 1}, {3, 1}, {1, 0}, {1, 3}} {
		s.want("beside the table", fill(norah, at[0], at[1], "", "x"), codes.InvalidArgument, "cell")
	}
	s.want("too long", fill(norah, 1, 1, "", strings.Repeat("x", 101)), codes.InvalidArgument, "text")
	s.want("too long before", fill(norah, 1, 1, strings.Repeat("x", 101), ""), codes.InvalidArgument, "before")
	_, err = s.svc.SaveWeekPlanCell(norah, &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: "x"})
	s.want("no task", err, codes.InvalidArgument, "task_id")

	save := func(change func(*weekplansv1.NewWeekPlanTask)) error {
		edit := form(s.norah, s.read(lukas, s.norah, plan.PlanId).Plan)
		edit.Areas[0].Tasks[0].Table = &weekplansv1.WeekPlanTable{Columns: []string{"gelesen", "Titel"}, Rows: 2}
		change(edit.Areas[0].Tasks[0])
		_, err := s.svc.SaveWeekPlan(lukas, edit)
		return err
	}
	for what, change := range map[string]func(*weekplansv1.NewWeekPlanTask){
		"fewer lines":   func(t *weekplansv1.NewWeekPlanTask) { t.Table.Rows = 1 },
		"fewer columns": func(t *weekplansv1.NewWeekPlanTask) { t.Table.Columns = t.Table.Columns[:1] },
		"no table":      func(t *weekplansv1.NewWeekPlanTask) { t.Table = nil },
	} {
		s.want(what, save(change), codes.FailedPrecondition, "table_filled")
	}
	s.ok(save(func(t *weekplansv1.NewWeekPlanTask) {
		t.Table.Columns, t.Table.Rows = []string{"Seiten", "Titel", "Sterne"}, 3
	}))
	same(t, "a larger one", view(plan.PlanId), "Seiten/Titel/Sterne: S. 6,,,,Momo,,,,")
	start, err := s.svc.GetWeekPlanStart(lukas, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.norah})
	s.ok(err)
	same(t, "the open task", strings.Join(start.Open[0].Task.Table.Cells, ","), "S. 6,,,,Momo,,,,")
	next := table(3, "Seiten")
	next.Tasks[0].TakenFrom = task
	after, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", true, next)
	s.ok(err)
	same(t, "taken over", view(after.PlanId), "Seiten: S. 6,,")
	same(t, "the old one", view(plan.PlanId), "Seiten/Titel/Sterne: S. 6,,,,Momo,,,,")
	s.ok(fill(norah, 1, 1, "S. 6", ""))
	same(t, "emptied", view(plan.PlanId), "Seiten/Titel/Sterne: ,,,,Momo,,,,")

	for what, bad := range map[string]*weekplansv1.WeekPlanTable{
		"no heading": {Rows: 2}, "no line": {Columns: []string{"a"}}, "too many lines": {Columns: []string{"a"}, Rows: 16},
		"five columns": {Columns: []string{"a", "b", "c", "d", "e"}, Rows: 1}, "an empty heading": {Columns: []string{" "}, Rows: 1}, "a long heading": {Columns: []string{strings.Repeat("x", 41)}, Rows: 1},
	} {
		_, err := s.write(lukas, s.leo, "2027-01-11", "2027-01-15", true, &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "a", Table: bad}}})
		s.want(what, err, codes.InvalidArgument, "table")
	}
	bad := area("Lesen", "a")
	bad.Tasks[0].PictureId = "x"
	_, err = s.write(lukas, s.leo, "2027-01-11", "2027-01-15", true, bad)
	s.want("no picture", err, codes.InvalidArgument, "picture_id")
}

// Two fill in the same cell at the same moment, each over the word she saw: one word stands there, and whoever comes second hears of it.
func TestTables_twoWritersInOneCell(t *testing.T) {
	s := newSite(t)
	writers := []context.Context{s.as("Lukas Meier"), s.as("Norah Keller")}
	diary := &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{{Text: "Lesetagebuch", Table: &weekplansv1.WeekPlanTable{Columns: []string{"Titel"}, Rows: 1}}}}
	_, err := s.write(writers[0], s.norah, "2027-01-11", "2027-01-15", true, diary)
	s.ok(err)
	stands := ""
	for round := range 5 {
		words, errs := []string{fmt.Sprint("Momo ", round), fmt.Sprint("Heidi ", round)}, make([]error, 2)
		task := s.read(writers[0], s.norah, "").Plan.Areas[0].Tasks[0].Id
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				_, errs[i] = s.svc.SaveWeekPlanCell(writers[i], &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: task, Line: 1, Position: 1, Before: stands, Text: words[i]})
			})
		}
		wg.Wait()
		first := 0
		if errs[0] != nil {
			first = 1
		}
		s.ok(errs[first])
		s.want("the second", errs[1-first], codes.Aborted, "stale")
		stands = words[first]
		same(t, "the cell", s.read(writers[0], s.norah, "").Plan.Areas[0].Tasks[0].Table.Cells[0], stands)
	}
}
