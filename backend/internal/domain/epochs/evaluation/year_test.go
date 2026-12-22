package evaluation_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// yearWorld is the Theater with Ben and Levin (*Rückmeldung, im Jahresbericht*) and Olivia (sheets) in Epoch 2, on the first day of the
// school year's last epoch. Daniel Ryser coaches Ben, so Ruth Ammann teaches the offering here.
type yearWorld struct {
	theatre
	module, year string
	author       context.Context
	authorID     string
	coach        context.Context
	first, last  time.Time
}

func newYear(t *testing.T) yearWorld {
	t.Helper()
	w := yearWorld{theatre: newTheatre(t)}
	w.evaluate(w.ben, yearReport)
	w.authorID = w.userID("Ruth", "Ammann")
	w.exec(`UPDATE module_offering_teachers SET user_id = $1::uuid WHERE offering_id = $2::uuid`, w.authorID, w.offering)
	w.author, w.coach = w.as(w.authorID), w.as(w.coachOf(w.ben))
	w.module = w.id(`SELECT module_id::text FROM module_offerings WHERE offering_id = $1::uuid`, w.offering)
	w.year = w.id(`SELECT academic_year_id::text FROM epochs WHERE epoch_id = $1::uuid`, w.epoch(2))
	if err := w.pool.QueryRow(context.Background(), `SELECT max(lower(active_period)), (SELECT upper(period) - 1 FROM academic_years WHERE academic_year_id = $1::uuid)
		FROM epochs WHERE academic_year_id = $1::uuid`, w.year).Scan(&w.first, &w.last); err != nil {
		t.Fatal(err)
	}
	if w.coachOf(w.ben) == w.authorID {
		t.Fatal("the fixtures: the author is not the coach")
	}
	w.on(w.first)
	return w
}

func (w yearWorld) on(day time.Time) {
	w.clock.Set(time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, clock.Zurich))
}

func (w yearWorld) save(ctx context.Context, student, text string) (*epochsv1.YearSummary, error) {
	// As the screen sends it: with the version that holds now.
	return w.saveAt(ctx, student, text, int64(w.n(`SELECT coalesce((SELECT row_version FROM year_summaries
		WHERE student_id = $1::uuid AND module_id = $2::uuid AND academic_year_id = $3::uuid), 0)`, student, w.module, w.year)))
}

func (w yearWorld) saveAt(ctx context.Context, student, text string, version int64) (*epochsv1.YearSummary, error) {
	r, err := w.svc.SaveYearSummary(ctx, &epochsv1.SaveYearSummaryRequest{IdempotencyKey: key(), StudentId: student, ModuleId: w.module, AcademicYearId: w.year, Text: text,
		RowVersion: version})
	return r.GetSummary(), err
}

func (w yearWorld) read(ctx context.Context, student string) (*epochsv1.YearSummary, error) {
	r, err := w.svc.GetYearSummary(ctx, &epochsv1.GetYearSummaryRequest{StudentId: student, OfferingId: w.offering})
	return r.GetSummary(), err
}

// UJ-16.S54: the teacher writes, the coach changes, the author is told once and the family never; the feedback of the epochs is beside it.
func TestYearSummary(t *testing.T) {
	w := newYear(t)
	general := "Wir haben ein Stück geprobt."
	if _, err := w.write(w.author, w.offering, &general, says1(w.ben, "Ben war mutig.")); err != nil {
		t.Fatal(err)
	}
	got, err := w.read(w.author, w.ben)
	if err != nil || got.Text != "" || !got.CanEdit || got.Informs || len(got.Epochs) != 1 || got.Epochs[0].EpochNumber != 2 || got.Epochs[0].Text != "Ben war mutig." ||
		got.Epochs[0].GeneralText != general {
		t.Fatalf("before the first text: %v %v", got, err)
	}
	if got, err = w.save(w.author, w.ben, " Ben hat viel Mut gezeigt. "); err != nil || got.Text != "Ben hat viel Mut gezeigt." || got.Changed || got.WrittenByName != "Ruth Ammann" {
		t.Fatalf("written: %v %v", got, err)
	}
	if n := w.all(evaluation.KindYearSummaryChanged); n != 0 {
		t.Fatalf("the author's own text told %d", n)
	}
	plan, err := w.svc.GetStudentFeedback(w.coach, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)})
	if err != nil || len(plan.Summaries) != 1 || !plan.Summaries[0].CanEdit || !plan.Summaries[0].Informs {
		t.Fatalf("in the coach's plan: %v %v", plan, err)
	}
	k := key()
	for range 2 {
		r, err := w.svc.SaveYearSummary(w.coach, &epochsv1.SaveYearSummaryRequest{IdempotencyKey: k, StudentId: w.ben, ModuleId: w.module, AcademicYearId: w.year, Text: "Ben hat grossen Mut gezeigt.", RowVersion: 1})
		if err != nil || !r.Summary.Changed || r.Summary.UpdatedByName != "Daniel Ryser" || r.Summary.WrittenByName != "Ruth Ammann" {
			t.Fatalf("changed by the coach: %v %v", r, err)
		}
	}
	if w.told(evaluation.KindYearSummaryChanged, w.authorID, w.offering) != 1 || w.all(evaluation.KindYearSummaryChanged) != 1 {
		t.Errorf("the author has %d notices of %d", w.told(evaluation.KindYearSummaryChanged, w.authorID), w.all(evaluation.KindYearSummaryChanged))
	}
	// The same text again tells nobody; the author who answers tells the coach.
	if _, err := w.save(w.author, w.ben, "Ben hat grossen Mut gezeigt."); err != nil || w.all(evaluation.KindYearSummaryChanged) != 1 {
		t.Errorf("the same text: %v", err)
	}
	if _, err := w.save(w.author, w.ben, "Ben war sehr mutig."); err != nil || w.told(evaluation.KindYearSummaryChanged, w.coachOf(w.ben), w.ben) != 1 {
		t.Errorf("the coach is not told: %v", err)
	}
	if n := w.n(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes && (SELECT array_agg('user:' || user_id) FROM users)`, evaluation.SummaryEventType); n != 0 {
		t.Error("the family's stream carries the event")
	}
	if other, err := w.read(w.outsider, w.ben); err != nil || other.CanEdit || other.Text == "" {
		t.Errorf("another teacher reads: %v %v", other, err)
	}
	// The setting decides when it is read: without *im Jahresbericht* the plan shows none, and the text is kept.
	w.evaluate(w.ben, feedback)
	if plan, err := w.svc.GetStudentFeedback(w.coach, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)}); err != nil || len(plan.Summaries) != 0 {
		t.Errorf("on Rückmeldung alone: %v %v", plan, err)
	}
	if w.n(`SELECT count(*) FROM year_summaries`) != 1 {
		t.Error("the text is gone")
	}
}

// UJ-16.E44: the limit, the time from the last epoch's first day to the year's last day, the rights and the children without a summary.
func TestYearSummaryRefused(t *testing.T) {
	w := newYear(t)
	if _, err := w.save(w.author, w.ben, strings.Repeat("ä", evaluation.MaxSummary)); err != nil {
		t.Fatalf("1000 characters: %v", err)
	}
	if _, err := w.save(w.author, w.ben, strings.Repeat("ä", evaluation.MaxSummary+1)); code(err) != codes.InvalidArgument || says(err) != "text" {
		t.Errorf("1001 characters: %v", err)
	}
	mother := w.as(w.parents(w.ben)[0])
	for name, ctx := range map[string]context.Context{"another teacher": w.outsider, "the mother": mother, "the secretary": w.staff(authz.RoleSecretary)} {
		if _, err := w.save(ctx, w.ben, "x"); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	if _, err := w.read(mother, w.ben); code(err) != codes.PermissionDenied {
		t.Errorf("the mother reads: %v", err)
	}
	for student, says_ := range map[string]string{w.olivia: "no_year_summary", w.student("Tim", "Aebi"): "summary"} {
		if _, err := w.save(w.author, student, "x"); says(err) != says_ {
			t.Errorf("%s: %v", says_, err)
		}
		if _, err := w.read(w.author, student); says(err) != says_ {
			t.Errorf("%s: %v", says_, err)
		}
	}
	for _, r := range []*epochsv1.SaveYearSummaryRequest{{StudentId: "x", ModuleId: w.module, AcademicYearId: w.year}, {StudentId: w.ben, ModuleId: "x", AcademicYearId: w.year},
		{StudentId: w.ben, ModuleId: w.module, AcademicYearId: "x"}} {
		r.IdempotencyKey = key()
		if _, err := w.svc.SaveYearSummary(w.author, r); code(err) != codes.InvalidArgument {
			t.Errorf("%v: %v", r, err)
		}
	}
	if _, err := w.svc.SaveYearSummary(w.author, &epochsv1.SaveYearSummaryRequest{IdempotencyKey: key(), StudentId: w.ben, ModuleId: w.module, AcademicYearId: key()}); code(err) != codes.NotFound {
		t.Errorf("an unknown school year: %v", err)
	}
	for _, r := range []*epochsv1.GetYearSummaryRequest{{StudentId: "x", OfferingId: w.offering}, {StudentId: w.ben, OfferingId: "x"}, {StudentId: w.ben, OfferingId: key()}} {
		if _, err := w.svc.GetYearSummary(w.author, r); err == nil {
			t.Errorf("%v is read", r)
		}
	}
	for _, c := range []struct {
		day  time.Time
		open bool
	}{{w.first.AddDate(0, 0, -1), false}, {w.first, true}, {w.last, true}, {w.last.AddDate(0, 0, 1), false}} {
		w.on(c.day)
		_, err := w.save(w.author, w.ben, "Text vom "+c.day.Format(time.DateOnly))
		if (err == nil) != c.open || (err != nil && says(err) != "summary_closed") {
			t.Errorf("%s: %v", c.day.Format(time.DateOnly), err)
		}
		if got, err := w.read(w.author, w.ben); err != nil || got.CanEdit != c.open {
			t.Errorf("%s: can_edit %v, %v", c.day.Format(time.DateOnly), got.GetCanEdit(), err)
		}
	}
	w.on(w.last)
	for table, op := range map[string]string{"year_summaries": "INSERT", "domain_events": "INSERT", "notifications": "INSERT"} {
		unplant := w.plant(table, op)
		if _, err := w.save(w.coach, w.ben, "Anders."); code(err) != codes.Internal {
			t.Errorf("%s failing: %v", table, err)
		}
		unplant()
	}
}

// The teacher and the coach who save the first text at the same moment: one stays, the other one is refused as stale and nobody is told; saved
// again on the text that holds, it goes through and tells the first writer.
func TestYearSummaryWrittenByTwoAtOnce(t *testing.T) {
	w := newYear(t)
	for round := range 6 {
		w.exec(`DELETE FROM year_summaries`)
		w.exec(`DELETE FROM notifications WHERE kind = $1`, evaluation.KindYearSummaryChanged)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		ctxs, texts := []context.Context{w.author, w.coach}, []string{"von der Lehrperson", "vom Coach"}
		for i := range ctxs {
			wg.Go(func() { _, errs[i] = w.saveAt(ctxs[i], w.ben, texts[i], 0) })
		}
		wg.Wait()
		won := slices.Index(errs, nil)
		if won < 0 || code(errs[1-won]) != codes.Aborted || says(errs[1-won]) != "stale" || w.all(evaluation.KindYearSummaryChanged) != 0 {
			t.Fatalf("round %d: %v, %d notices", round, errs, w.all(evaluation.KindYearSummaryChanged))
		}
		if got, err := w.read(w.author, w.ben); err != nil || got.Text != texts[won] || got.RowVersion != 1 {
			t.Fatalf("round %d: %v %v", round, got, err)
		}
		if _, err := w.saveAt(ctxs[1-won], w.ben, texts[1-won], 1); err != nil || w.all(evaluation.KindYearSummaryChanged) != 1 {
			t.Fatalf("round %d, on what holds: %v, %d notices", round, err, w.all(evaluation.KindYearSummaryChanged))
		}
	}
}

// A child who left before the year's last day keeps her year summary: her last level of the year decides.
func TestYearSummaryOfAChildWhoLeft(t *testing.T) {
	w := newYear(t)
	if _, err := w.save(w.author, w.ben, "Ben war mutig."); err != nil {
		t.Fatal(err)
	}
	left := w.first.AddDate(0, 0, 10)
	w.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid AND active_period @> $2::date`,
		w.ben, left.Format(time.DateOnly))
	for _, on := range []time.Time{left, w.last} {
		w.on(on)
		if got, err := w.read(w.author, w.ben); err != nil || got.Text != "Ben war mutig." || !got.CanEdit {
			t.Errorf("%s: %v %v", on.Format(time.DateOnly), got, err)
		}
		if r, err := w.svc.GetStudentFeedback(w.outsider, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)}); err != nil || len(r.Summaries) != 1 {
			t.Errorf("%s, in the plan: %v %v", on.Format(time.DateOnly), r, err)
		}
	}
}

// What the *Jahresbericht* prints by the evaluation of the level: the comments of the sheets, the year summaries, or nothing.
func TestCompletionComments(t *testing.T) {
	w := newYear(t)
	if _, err := w.sheets.RecordCompletions(w.author, &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: w.offering,
		Entries: []*epochsv1.CompletionEntry{{StudentId: w.olivia, Status: done, Comment: "Olivia spielt sicher."}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.save(w.author, w.ben, "Ben war mutig."); err != nil {
		t.Fatal(err)
	}
	general := "Allgemein."
	if _, err := w.write(w.author, w.offering, &general, says1(w.ben, "Persönlich.")); err != nil {
		t.Fatal(err)
	}
	comments := func(c people.CompletionComments, student, year string) (out []people.CompletionComment) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) (err error) {
			out, err = c.CommentsOf(context.Background(), tx, w.clock.Now(), student, year)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := comments(evaluation.Comments{}, w.olivia, w.year); len(got) != 1 || got[0] != (people.CompletionComment{Epoch: 2, Module: "Theater", Text: "Olivia spielt sicher."}) {
		t.Errorf("sheets: %v", got)
	}
	if got := comments(evaluation.Comments{}, w.ben, w.year); len(got) != 1 || got[0] != (people.CompletionComment{Module: "Theater", Text: "Ben war mutig."}) {
		t.Errorf("im Jahresbericht: %v", got)
	}
	w.evaluate(w.ben, feedback)
	if got := comments(evaluation.Comments{}, w.ben, w.year); len(got) != 0 {
		t.Errorf("Rückmeldung alone: %v", got)
	}
	if got := comments(evaluation.Comments{}, w.ben, key()); len(got) != 0 {
		t.Errorf("an unknown year: %v", got)
	}
	if got := comments(people.NoCompletionComments{}, w.olivia, w.year); len(got) != 0 {
		t.Errorf("the default: %v", got)
	}
}

// A read that fails is INTERNAL, never an empty answer.
func TestEvaluationReadsThatFail(t *testing.T) {
	w := newYear(t)
	if _, err := w.save(w.author, w.ben, "Ben war mutig."); err != nil {
		t.Fatal(err)
	}
	mother, epoch := w.as(w.parents(w.ben)[0]), w.epoch(2)
	plan := func() error {
		_, err := w.svc.GetStudentFeedback(w.coach, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: epoch})
		return err
	}
	mine := func() error {
		_, err := w.svc.GetMyEvaluation(mother, &epochsv1.GetMyEvaluationRequest{StudentId: w.ben})
		return err
	}
	feedbackRead := func() error { _, err := w.feedbackOf(w.author, w.offering); return err }
	general := "x"
	feedbackSave := func() error {
		_, err := w.writeAt(w.author, w.offering, &general, 0, says1(w.ben, general))
		return err
	}
	summary := func() error { _, err := w.read(w.author, w.ben); return err }
	list := func() error { _, err := w.svc.ListLevelEvaluations(w.admin, nil); return err }
	for _, c := range []struct {
		table string
		calls []func() error
	}{{"level_evaluations", []func() error{plan, mine, feedbackRead, feedbackSave, summary, list}}, {"offering_feedback", []func() error{plan, feedbackRead, feedbackSave, summary}},
		{"offering_feedback_entries", []func() error{plan, feedbackRead, feedbackSave, summary}}, {"year_summaries", []func() error{plan, summary}},
		{"student_enrollments", []func() error{plan, mine, feedbackRead, summary}}, {"school_levels", []func() error{plan, mine, list}},
		{"module_offerings", []func() error{plan, feedbackRead, summary}}, {"academic_years", []func() error{summary}}} {
		back := w.gone(c.table)
		for i, call := range c.calls {
			if err := call(); code(err) != codes.Internal {
				t.Errorf("call %d without %s: %v", i, c.table, err)
			}
		}
		back()
	}
	for _, table := range []string{"offering_feedback", "offering_feedback_entries", "domain_events"} {
		unplant := w.plant(table, "INSERT")
		if err := feedbackSave(); code(err) != codes.Internal {
			t.Errorf("%s failing: %v", table, err)
		}
		unplant()
	}
}
