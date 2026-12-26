package weekplans_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// sink takes the pieces of a file.
type sink[T any] struct {
	grpc.ServerStream
	ctx context.Context
	got func(*T)
}

func (s sink[T]) Context() context.Context { return s.ctx }
func (s sink[T]) Send(x *T) error          { s.got(x); return nil }

const (
	large   = weekplansv1.WeekPlanPaper_WEEK_PLAN_PAPER_LARGE
	compact = weekplansv1.WeekPlanPaper_WEEK_PLAN_PAPER_COMPACT
)

func (s *site) print(ctx context.Context, req *weekplansv1.PrintWeekPlansRequest) (file []byte, name string, err error) {
	err = s.svc.PrintWeekPlans(req, sink[weekplansv1.PrintWeekPlansResponse]{ctx: ctx, got: func(x *weekplansv1.PrintWeekPlansResponse) {
		file, name = append(file, x.File.Data...), x.File.FileName
	}})
	return file, name, err
}

func (s *site) export(ctx context.Context, student string) (file []byte, err error) {
	err = s.svc.ExportWeekPlans(&weekplansv1.ExportWeekPlansRequest{StudentId: student}, sink[weekplansv1.ExportWeekPlansResponse]{ctx: ctx, got: func(x *weekplansv1.ExportWeekPlansResponse) {
		file = append(file, x.File.Data...)
	}})
	return file, err
}

var (
	shown  = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)
	page   = regexp.MustCompile(`/Type /Page /`)
	placed = regexp.MustCompile(`/P\d+ Do`)
)

// words are the lines of a file without its foot, pages how many it has, pictured how often one is shown.
func words(file []byte) string {
	var out []string
	for _, m := range shown.FindAllSubmatch(pdftest.Plain(file), -1) {
		if text := string(m[1]); !strings.HasPrefix(text, "Gedruckt am") && !strings.HasPrefix(text, "Seite ") {
			out = append(out, text)
		}
	}
	return strings.Join(out, "|")
}

func pages(file []byte) int    { return len(page.FindAll(file, -1)) }
func pictured(file []byte) int { return len(placed.FindAll(pdftest.Plain(file), -1)) }

func has(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s has no %q:\n%s", what, w, text)
		}
	}
}

func hasNot(t *testing.T, what, text string, never ...string) {
	t.Helper()
	for _, w := range never {
		if strings.Contains(text, w) {
			t.Errorf("%s has %q:\n%s", what, w, text)
		}
	}
}

// A hidden look back is on no paper, for nobody, and the paper is the same as without one. Whoever may not read a plan gets none, a draft is there for whoever
// makes it alone, and an empty form too.
//
// @UJ-16.E104
func TestPaper_aHiddenLookBackIsOnNone(t *testing.T) {
	s := newSite(t)
	lukas, mirjam := s.as("Lukas Meier"), s.as("Mirjam Keller")
	s.deputy("Lukas Meier", "Petra Lang", "[2027-01-10,2027-01-20)")
	plan, err := s.write(lukas, s.norah, "2027-01-04", "2027-01-08", true, area("Lesen", "Buch"))
	s.ok(err)
	draft, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", false, area("Lesen", "GEHEIMER ENTWURF"))
	s.ok(err)
	of := func(ctx context.Context) string {
		var all []string
		for _, paper := range []weekplansv1.WeekPlanPaper{large, compact} {
			file, name, err := s.print(ctx, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plan.PlanId}, Paper: paper, Reflection: true})
			s.ok(err)
			same(t, "the name", name, "wochenplan-2027-01-11.pdf")
			all = append(all, words(file))
		}
		file, err := s.export(ctx, s.norah)
		s.ok(err)
		return strings.Join(append(all, words(file)), "\n")
	}
	readers := []string{"Lukas Meier", "Petra Lang", "Karin Tobler", "Mirjam Keller", "Norah Keller"}
	without := map[string]string{}
	for _, name := range readers {
		without[name] = of(s.as(name))
		has(t, name, without[name], "Wochenplan von Norah K., OS 7/8", "04.01.2027 bis 08.01.2027", "Coach: Lukas Meier", "Buch", "Herausforderungen")
		hasNot(t, name, without[name], "ENTWURF")
	}
	_, err = s.svc.SaveWeekPlanReflection(lukas, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Challenges: "SEHR PERSOENLICH"})
	s.ok(err)
	for _, name := range readers {
		if got := of(s.as(name)); strings.Count(got, "SEHR PERSOENLICH") != 3 {
			t.Errorf("%s reads the look back that everybody may read %d times on three papers", name, strings.Count(got, "SEHR PERSOENLICH"))
		}
	}
	_, err = s.svc.HideWeekPlanReflection(lukas, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Hidden: true})
	s.ok(err)
	for _, name := range readers {
		same(t, "the paper of "+name+" with a hidden look back is the one without any", of(s.as(name)), without[name])
	}

	both := []string{plan.PlanId, draft.PlanId}
	_, _, err = s.print(mirjam, &weekplansv1.PrintWeekPlansRequest{PlanIds: both, Paper: large})
	s.want("a draft for her mother", err, codes.NotFound, "plan")
	file, _, err := s.print(lukas, &weekplansv1.PrintWeekPlansRequest{PlanIds: both, Paper: large})
	s.ok(err)
	has(t, "for the coach", words(file), "GEHEIMER ENTWURF", "Entwurf")
	for _, name := range []string{"Claudia Schmid", "Marc Bühler"} {
		_, _, err = s.print(s.as(name), &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plan.PlanId}, Paper: large})
		s.want(name, err, codes.PermissionDenied, "student")
		_, err = s.export(s.as(name), s.norah)
		s.want(name+", all plans", err, codes.PermissionDenied, "student")
	}
	for _, ctx := range []context.Context{mirjam, s.as("Norah Keller")} {
		_, _, err = s.print(ctx, &weekplansv1.PrintWeekPlansRequest{StudentIds: []string{s.norah}, Paper: large})
		s.want("an empty form for the family", err, codes.PermissionDenied, "student")
	}
	s.ban("Mirjam Keller", s.norah)
	_, _, err = s.print(mirjam, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{plan.PlanId}, Paper: large})
	s.want("whom a restriction names", err, codes.PermissionDenied, "student")
	_, err = s.export(mirjam, s.norah)
	s.want("all plans for whom a restriction names", err, codes.PermissionDenied, "student")
}

// picture is a PNG of one colour.
func picture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xAA
	}
	img.Set(0, 0, color.Black)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (s *site) picture(ctx context.Context, name string, school bool) string {
	s.t.Helper()
	out, err := s.svc.AddWeekPlanPicture(ctx, &weekplansv1.AddWeekPlanPictureRequest{IdempotencyKey: key(), Name: name, School: school, Data: picture(s.t, 40, 20)})
	s.ok(err)
	return out.PictureId
}

// Large is a page for each plan with its picture; compact two weeks to a page, the plan and the next one or a form for it, without pictures. A plan that is long
// goes on, and nothing of it is lost.
func TestPaper_largeCompactAndEmpty(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	pic := s.picture(lukas, "", false)
	tasks := []*weekplansv1.NewWeekPlanTask{
		{Text: "Einmaleins (6er-Reihe)", Important: true, Goal: "Ich rechne im Kopf.", Material: "Karten", Link: "https://lernen.example.ch/6", PictureId: pic, Steps: []*weekplansv1.NewWeekPlanStep{{Text: "lernen"}, {Text: "abfragen"}}},
		{Text: "Lesetagebuch", Table: &weekplansv1.WeekPlanTable{Columns: []string{"gelesen", "Titel"}, Rows: 3}},
	}
	leo, err := s.write(lukas, s.leo, "2027-01-04", "2027-01-08", true, &weekplansv1.NewWeekPlanArea{Name: "Rechnen", Tasks: tasks}, area("Lesen"))
	s.ok(err)
	diary := s.read(lukas, s.leo, leo.PlanId).Plan.Areas[0].Tasks[1]
	_, err = s.svc.SaveWeekPlanCell(lukas, &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: diary.Id, Line: 2, Position: 2, Text: "Momo"})
	s.ok(err)
	mael, err := s.write(lukas, s.mael, "2027-01-04", "2027-01-08", true, area("Lesen", "Heft"))
	s.ok(err)
	next, err := s.write(lukas, s.mael, "2027-01-11", "2027-01-15", true, area("Lesen", "SPAETER"))
	s.ok(err)

	file, _, err := s.print(lukas, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{mael.PlanId, leo.PlanId}, Paper: large})
	s.ok(err)
	text := words(file)
	has(t, "large", text, `Wichtig: Einmaleins \(6er-Reihe\)`, "abfragen", "Lernziel: Ich rechne im Kopf.", "Material: Karten", "Link: https://lernen.example.ch/6", "gelesen|Titel|", "Momo", "Heft")
	hasNot(t, "large", text, "SPAETER", "Herausforderungen")
	if pages(file) != 2 || pictured(file) != 1 || strings.Index(text, "Leo K.") > strings.Index(text, "Mael W.") {
		t.Errorf("%d pages, %d pictures: %s", pages(file), pictured(file), text)
	}
	file, _, err = s.print(lukas, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{mael.PlanId, leo.PlanId}, Paper: compact, Reflection: true})
	s.ok(err)
	text = words(file)
	has(t, "compact", text, "SPAETER", "11.01.2027 bis 15.01.2027", "vom ____")
	if pages(file) != 2 || pictured(file) != 0 || strings.Count(text, "vom ____") != 1 {
		t.Errorf("compact: %d pages, %d pictures: %s", pages(file), pictured(file), text)
	}
	file, name, err := s.print(lukas, &weekplansv1.PrintWeekPlansRequest{StudentIds: []string{s.leo, s.norah}, Paper: compact})
	s.ok(err)
	text = words(file)
	same(t, "the name of the forms", name, "wochenplan-leer-2027-01-11.pdf")
	hasNot(t, "an empty form", text, "Einmaleins", "Erkenntnisse")
	if pages(file) != 2 || strings.Count(text, "vom ____") != 4 || strings.Count(text, "Rechnen") != 4 {
		t.Errorf("empty: %d pages: %s", pages(file), text) // Leo's areas are those of his plan, Norah's those of her level
	}
	file, _, err = s.print(lukas, &weekplansv1.PrintWeekPlansRequest{StudentIds: []string{s.leo}, Paper: large, Reflection: true})
	s.ok(err)
	has(t, "large and empty", words(file), "Erkenntnisse", "Fortschritte")
	if pages(file) != 1 {
		t.Errorf("a large empty form has %d pages", pages(file))
	}

	// Twelve areas with many long tasks.
	var areas []*weekplansv1.NewWeekPlanArea
	for i := range 12 {
		a := area(fmt.Sprintf("Bereich %d", i+1))
		for k := range 12 {
			a.Tasks = append(a.Tasks, &weekplansv1.NewWeekPlanTask{Text: fmt.Sprintf("T%d-%d ", i+1, k+1) + strings.Repeat("lang ", 40), PictureId: pic})
		}
		areas = append(areas, a)
	}
	long, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", true, areas...)
	s.ok(err)
	for _, paper := range []weekplansv1.WeekPlanPaper{large, compact} {
		file, _, err = s.print(lukas, &weekplansv1.PrintWeekPlansRequest{PlanIds: []string{long.PlanId, next.PlanId}, Paper: paper, Reflection: true})
		s.ok(err)
		text = words(file)
		for i := range 12 {
			for k := range 12 {
				has(t, "a long plan", text, fmt.Sprintf("T%d-%d ", i+1, k+1))
			}
		}
		has(t, "after a long plan", text, "SPAETER")
	}
	if file, err = s.export(s.as("Norah Keller"), s.norah); err != nil || pages(file) < 5 || pictured(file) != 144 || bytes.Count(file, []byte("/DCTDecode")) != 1 {
		t.Errorf("all plans: %v, %d pages, %d pictures, %d files", err, pages(file), pictured(file), bytes.Count(file, []byte("/DCTDecode")))
	}

	for what, x := range map[string]struct {
		req  *weekplansv1.PrintWeekPlansRequest
		want string
	}{
		"nothing":          {&weekplansv1.PrintWeekPlansRequest{Paper: large}, "plan_ids"},
		"both":             {&weekplansv1.PrintWeekPlansRequest{Paper: large, PlanIds: []string{leo.PlanId}, StudentIds: []string{s.leo}}, "plan_ids"},
		"one twice":        {&weekplansv1.PrintWeekPlansRequest{Paper: large, PlanIds: []string{leo.PlanId, strings.ToUpper(leo.PlanId)}}, "plan_ids"},
		"no id of a child": {&weekplansv1.PrintWeekPlansRequest{Paper: large, StudentIds: []string{"x"}}, "student_ids"},
		"no paper":         {&weekplansv1.PrintWeekPlansRequest{PlanIds: []string{leo.PlanId}}, "paper"},
	} {
		_, _, err := s.print(lukas, x.req)
		s.want(what, err, codes.InvalidArgument, x.want)
	}
	many := &weekplansv1.PrintWeekPlansRequest{Paper: large}
	for range 101 {
		many.PlanIds = append(many.PlanIds, key())
	}
	_, _, err = s.print(lukas, many)
	s.want("too many", err, codes.InvalidArgument, "plan_ids")
	_, _, err = s.print(lukas, &weekplansv1.PrintWeekPlansRequest{Paper: large, PlanIds: []string{key()}})
	s.want("an unknown plan", err, codes.NotFound, "plan")
	_, err = s.export(lukas, "x")
	s.want("all plans of nobody", err, codes.InvalidArgument, "student_id")
	s.exec(`DELETE FROM week_plan_tasks WHERE plan_id = $1::uuid`, long.PlanId)
	s.exec(`DELETE FROM week_plans WHERE plan_id = $1::uuid`, long.PlanId)
	_, err = s.export(lukas, s.norah)
	s.want("all plans of a child without one", err, codes.NotFound, "plan")
}

// Who has left longer ago than the school keeps the plans loses them with everything in them, also while the feature is off; nobody else does. Until then her
// family reads the day and has the file. A picture goes with its last task, one of the collection stays.
//
// @UJ-16.E105
func TestMaintain_deletesThePlansOfWhoHasLeft(t *testing.T) {
	s := newSite(t)
	lukas, karin, mirjam := s.as("Lukas Meier"), s.as("Karin Tobler"), s.as("Mirjam Keller")
	mine, school := s.picture(lukas, "", false), s.picture(karin, "Buch", true)
	s.picture(karin, "Ball", true) // in no plan
	for student, pic := range map[string]string{s.leo: mine, s.norah: school} {
		plan, err := s.write(lukas, student, "2027-01-04", "2027-01-08", true, &weekplansv1.NewWeekPlanArea{Name: "Lesen", Tasks: []*weekplansv1.NewWeekPlanTask{
			{Text: "Buch", PictureId: pic, Table: &weekplansv1.WeekPlanTable{Columns: []string{"Titel"}, Rows: 1}, Steps: []*weekplansv1.NewWeekPlanStep{{Text: "lesen"}}}}})
		s.ok(err)
		_, err = s.svc.SaveWeekPlanReflection(lukas, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Progress: "x"})
		s.ok(err)
		_, err = s.svc.SaveWeekPlanCell(lukas, &weekplansv1.SaveWeekPlanCellRequest{IdempotencyKey: key(), TaskId: s.read(lukas, student, plan.PlanId).Plan.Areas[0].Tasks[0].Id, Line: 1, Position: 1, Text: "Momo"})
		s.ok(err)
	}
	if d := s.read(mirjam, s.leo, "").DeletedOn; d != nil {
		t.Errorf("a child at the school: deleted on %v", d)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-16') WHERE student_id = $1::uuid`, s.leo)
	night := func(on string) string {
		s.t.Helper()
		at, err := time.ParseInLocation(time.DateOnly, on, clock.Zurich)
		s.ok(err)
		s.clock.Set(at.Add(3 * time.Hour))
		s.ok(weekplans.Maintain(context.Background(), s.pool, s.clock.Now()))
		return s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM week_plans), (SELECT count(*) FROM week_plan_areas), (SELECT count(*) FROM week_plan_tasks), (SELECT count(*) FROM week_plan_steps),
			(SELECT count(*) FROM week_plan_cells), (SELECT count(*) FROM week_plan_reflections), (SELECT count(*) FROM week_plan_pictures), (SELECT count(*) FROM unused_files))`)
	}
	same(t, "the night after he has left", night("2027-01-20"), "2 2 2 2 2 2 3 0")
	same(t, "the day his mother reads", iso(s.read(mirjam, s.leo, "").DeletedOn), "2028-01-16")
	if _, err := s.export(mirjam, s.leo); err != nil {
		t.Errorf("his mother and the file: %v", err)
	}
	same(t, "the last night of the year", night("2028-01-15"), "2 2 2 2 2 2 3 0")

	set := func(years int32, version int64) error {
		_, err := s.admin.SaveWeekPlanSettings(karin, &weekplansv1.SaveWeekPlanSettingsRequest{IdempotencyKey: key(), KeepYears: years, RowVersion: version})
		return err
	}
	s.ok(set(2, 1))
	s.want("two people at once", set(3, 1), codes.Aborted, "stale")
	s.want("no time", set(0, 2), codes.InvalidArgument, "keep_years")
	s.want("too long", set(11, 2), codes.InvalidArgument, "keep_years")
	s.ok(set(2, 2)) // nothing changes
	same(t, "two years", night("2028-01-16"), "2 2 2 2 2 2 3 0")
	out, err := s.admin.GetWeekPlanSettings(karin, nil)
	s.ok(err)
	s.ok(set(1, out.RowVersion))
	same(t, "a year after his last day", night("2028-01-16"), "1 1 1 1 1 1 2 1")
	same(t, "whose are left", s.text(`SELECT student_id::text FROM week_plans`), s.norah)
	if _, err := s.blobs.Get(s.text(`SELECT file_key FROM unused_files`)); err != nil {
		t.Errorf("the file waits its time: %v", err)
	}
}
