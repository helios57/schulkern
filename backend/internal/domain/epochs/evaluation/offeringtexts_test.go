package evaluation_test

import (
	"context"
	"errors"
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
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (w yearWorld) in(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), w.pool, do)
}

func (w yearWorld) attended(students ...string) map[string][]people.AttendedModule {
	w.t.Helper()
	out, err := evaluation.OfferingTexts{}.OfYear(context.Background(), w.pool, w.clock.Now(), w.year, students)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// REQ-CUST-ACAD-072, UJ-02.S84, S86: the modules of many students at once, each with its epochs, its teachers and what was written; a trial, a
// withdrawn enrolment, an epoch that has not begun and Lernzeit are none.
func TestOfferingTexts(t *testing.T) {
	w := newYear(t)
	general := "Wir haben geprobt."
	if _, err := w.write(w.author, w.offering, &general, says1(w.ben, "Ben war mutig.")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.sheets.RecordCompletions(w.author, &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: w.offering,
		Entries: []*epochsv1.CompletionEntry{{StudentId: w.olivia, Status: done, Comment: "Olivia spielt sicher."}}}); err != nil {
		t.Fatal(err)
	}
	all := w.attended(w.ben, w.olivia)
	ben, olivia := all[w.ben], all[w.olivia]
	if len(ben) != 1 || len(olivia) != 1 {
		t.Fatalf("%v", all)
	}
	m := ben[0]
	if m.ID != w.module || m.Title != "Theater" || !slices.Equal(m.Epochs, []int{2}) || m.WholeYear || !m.Counts || !m.Summary || m.OtherLevel || m.FromGrade != nil ||
		len(m.Teachers) != 1 || m.Teachers[0].Name != "Ruth Ammann" || !m.Teachers[0].Active || m.General.Draft != general || m.General.Text != nil || m.Personal.Draft != "Ben war mutig." {
		t.Errorf("Ben: %+v", m)
	}
	if m := olivia[0]; m.Summary || m.Personal.Draft != "Olivia spielt sicher." {
		t.Errorf("with a completion sheet: %+v", m)
	}
	// Each condition of a suggestion comes from the school's own settings: the level of the grid, the grade of the module's rule.
	w.exec(`INSERT INTO time_grids (name, level_id) VALUES ('Raster', (SELECT level_id FROM school_levels WHERE level_id <> $1::uuid ORDER BY level_id LIMIT 1))`, w.levelOf(w.ben))
	w.exec(`UPDATE module_offerings SET grid_id = (SELECT time_grid_id FROM time_grids WHERE name = 'Raster') WHERE offering_id = $1::uuid`, w.offering)
	w.exec(`INSERT INTO module_rules (module_id, kind, grade_from, grade_to) VALUES ($1::uuid, 'GRADE_RANGE', 8, 11)`, w.module)
	w.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE module_id = $1::uuid`, w.module)
	if m := w.attended(w.ben)[w.ben][0]; !m.OtherLevel || m.FromGrade == nil || *m.FromGrade != 8 || m.Counts {
		t.Errorf("of another level, from grade 8, not counted: %+v", m)
	}
	w.exec(`UPDATE time_grids SET level_id = $1::uuid WHERE name = 'Raster'`, w.levelOf(w.ben))
	if m := w.attended(w.ben)[w.ben][0]; m.OtherLevel {
		t.Error("the grid of her own level is another one")
	}
	enrolment := w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, w.ben, w.offering)
	w.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = $1::uuid`, enrolment)
	if got := w.attended(w.ben)[w.ben]; len(got) != 0 {
		t.Errorf("a trial is attended: %v", got)
	}
	w.exec(`UPDATE enrolments SET trial = false WHERE enrolment_id = $1::uuid`, enrolment)
	w.at(2026, 10, 20, 9) // before Epoch 2 begins
	if got := w.attended(w.ben)[w.ben]; len(got) != 0 {
		t.Errorf("an epoch that has not begun: %v", got)
	}
	if out, err := (evaluation.OfferingTexts{}).OfYear(context.Background(), w.pool, w.clock.Now(), key(), []string{w.ben}); err != nil || len(out) != 0 {
		t.Errorf("an unknown year: %v %v", out, err)
	}
	taught, err := evaluation.OfferingTexts{}.TaughtIn(context.Background(), w.pool, w.clock.Now(), w.year, w.authorID)
	if err != nil || !taught[w.module] {
		t.Errorf("%v %v", taught, err)
	}
	if taught, _ = (evaluation.OfferingTexts{}).TaughtIn(context.Background(), w.pool, w.clock.Now(), w.year, w.userID("Petra", "Lang")); taught[w.module] {
		t.Error("Petra Lang teaches the theatre")
	}
}

// UJ-02.S85: the year summary and the description of an offering written in the year report: the version decides, the last writer is told, and
// an empty text gives way to the draft again.
func TestOfferingTexts_written(t *testing.T) {
	w := newYear(t)
	x := evaluation.OfferingTexts{}
	general := "Wir haben geprobt."
	if _, err := w.write(w.author, w.offering, &general, says1(w.ben, "Ben war mutig.")); err != nil {
		t.Fatal(err)
	}
	personal := func(by, text string, version int64) (v int64, err error) {
		err = w.in(func(tx pgx.Tx) error {
			v, err = x.SavePersonal(context.Background(), tx, w.clock.Now(), by, w.ben, w.module, w.year, text, version)
			return err
		})
		return v, err
	}
	forAll := func(by, text string, version int64) (v int64, err error) {
		err = w.in(func(tx pgx.Tx) error {
			v, err = x.SaveGeneral(context.Background(), tx, w.clock.Now(), by, w.module, w.year, text, version)
			return err
		})
		return v, err
	}
	coach := w.coachOf(w.ben)
	long := strings.Repeat("ä", 4000)
	for i, save := range []func(by, text string, version int64) (int64, error){personal, forAll} {
		if v, err := save(w.authorID, "Erster Text.", 0); err != nil || v != 1 {
			t.Fatalf("%d: %d %v", i, v, err)
		}
		if _, err := save(coach, "Zu spät.", 0); !errors.Is(err, people.ErrTextStale) {
			t.Errorf("%d: an old version: %v", i, err)
		}
		if v, err := save(coach, "Erster Text.", 1); err != nil || v != 1 {
			t.Errorf("%d: the same text: %d %v", i, v, err)
		}
		if v, err := save(coach, long, 1); err != nil || v != 2 {
			t.Errorf("%d: 4000 characters: %d %v", i, v, err)
		}
	}
	if n := w.told(evaluation.KindYearSummaryChanged, w.authorID, w.offering); n != 1 {
		t.Errorf("the author of the summary has %d notices", n)
	}
	m := w.attended(w.ben)[w.ben][0]
	if *m.Personal.Text != long || m.Personal.By != "Daniel Ryser" || m.Personal.Version != 2 || m.Personal.Draft != "Ben war mutig." || *m.General.Text != long || m.General.Draft != general {
		t.Errorf("%d %+v", m.Personal.Version, m.General.Version)
	}
	for _, save := range []func(by, text string, version int64) (int64, error){personal, forAll} {
		if _, err := save(coach, "", 2); err != nil {
			t.Fatal(err)
		}
	}
	if m = w.attended(w.ben)[w.ben][0]; m.Personal.Text != nil || m.Personal.Version != 3 || m.General.Text != nil {
		t.Errorf("taken back: %+v", m)
	}
	// Two people at once: one of them is told that the text moved.
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, by := range []string{w.authorID, coach} {
		wg.Go(func() { _, results[i] = forAll(by, "Text "+by, 3) })
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) || !errors.Is(errors.Join(results...), people.ErrTextStale) {
		t.Errorf("both at once: %v", results)
	}
}

// taken says that the summaries of a module have their field in the year report.
type taken map[string]bool

func (x taken) TakesOver(_ context.Context, _ people.Querier, _ time.Time, _ string, students []string) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	for _, s := range students {
		out[s] = x
	}
	return out, nil
}

// REQ-CUST-ACAD-052, UJ-02.S85: a summary that has its field in the year report is read where it was and written only there; also on a level
// that has feedback without a summary.
func TestYearSummary_inTheYearReport(t *testing.T) {
	w := newYear(t)
	if _, err := w.save(w.author, w.ben, "Ben war mutig."); err != nil {
		t.Fatal(err)
	}
	hooks := &people.Hooks{}
	hooks.SetOfferingTexts(evaluation.OfferingTexts{})
	x := taken{w.module: true}
	hooks.SetYearReportFields(x)
	w.svc = evaluation.NewService(w.pool, w.clock, quietLog(), plans.PlanFor, hooks)
	w.evaluate(w.ben, feedback)
	got, err := w.read(w.author, w.ben)
	if err != nil || got.Text != "Ben war mutig." || got.CanEdit || !got.InYearReport || got.FirstDay != nil {
		t.Errorf("%v %v", got, err)
	}
	if got, err = w.read(w.outsider, w.ben); err != nil || got.InYearReport {
		t.Errorf("for a teacher who does not write it: %v %v", got, err)
	}
	if _, err := w.save(w.author, w.ben, "Anders."); code(err) != codes.FailedPrecondition || says(err) != "in_year_report" {
		t.Errorf("written here: %v", err)
	}
	if r, err := w.svc.GetStudentFeedback(w.coach, &epochsv1.GetStudentFeedbackRequest{StudentId: w.ben, EpochId: w.epoch(2)}); err != nil || len(r.Summaries) != 1 || !r.Summaries[0].InYearReport {
		t.Errorf("in the coach's plan: %v %v", r, err)
	}
	if f, err := w.feedbackOf(w.author, w.offering); err != nil || !slices.ContainsFunc(f.Rows, func(r *epochsv1.FeedbackRow) bool { return r.StudentId == w.ben && r.InYearReport }) {
		t.Errorf("in the tab: %v %v", f, err)
	}
	delete(x, w.module)
	if _, err := w.read(w.author, w.ben); code(err) != codes.FailedPrecondition || says(err) != "no_year_summary" {
		t.Errorf("without a field there is no summary on this level: %v", err)
	}
}

// UJ-02.S97: the approved self modules of the epochs that have begun, those of one title together; no proposal, and none of an epoch to come.
func TestOfferingTexts_selfModules(t *testing.T) {
	w := newYear(t)
	add := func(title, state string, epoch int) {
		w.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, decided_at, decision_comment, created_at, updated_at)
			SELECT $1::uuid, epoch_id, $2, 2, $3, $5, $5, 'ja', $5, $5 FROM epochs WHERE number = $4 AND academic_year_id = $6::uuid`, w.ben, title, state, epoch, w.clock.Now(), w.year)
	}
	add("Wetterstation", "APPROVED", 1)
	add("Wetterstation", "APPROVED", 2)
	add("Roman", "PROPOSED", 1)
	add("Garten", "APPROVED", 5)
	// In Epoch 2.
	all, err := evaluation.OfferingTexts{}.OfYear(context.Background(), w.pool, time.Date(2026, time.November, 10, 9, 0, 0, 0, clock.Zurich), w.year, []string{w.ben, w.olivia})
	if err != nil {
		t.Fatal(err)
	}
	var self []people.AttendedModule
	for _, m := range all[w.ben] {
		if m.Self {
			self = append(self, m)
		}
	}
	if len(self) != 1 || self[0].Title != "Wetterstation" || !slices.Equal(self[0].Epochs, []int{1, 2}) || len(self[0].Teachers) != 0 {
		t.Errorf("%+v", self)
	}
	if o, err := (evaluation.OfferingTexts{}).Overview(context.Background(), w.pool, w.clock.Now(), "de-CH", w.ben, w.year, true); o != nil || err != nil {
		t.Errorf("a table that nobody computes: %v %v", o, err)
	}
}

// A teacher whose role has ended teaches nothing any more for the year report, also while she keeps another role and before the job took the bit.
func TestOfferingTexts_formerTeacher(t *testing.T) {
	w := newYear(t)
	look := func() (active, taught bool) {
		t.Helper()
		m := w.attended(w.ben)[w.ben][0]
		all, err := evaluation.OfferingTexts{}.TaughtIn(context.Background(), w.pool, w.clock.Now(), w.year, w.authorID)
		if err != nil {
			t.Fatal(err)
		}
		return m.Teachers[0].Active, all[w.module]
	}
	if active, taught := look(); !active || !taught {
		t.Fatalf("active %v, taught %v", active, taught)
	}
	w.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, w.authorID, int32(authz.RoleSecretary))
	w.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, $2, $3::date - 1, '2026-08-01')`, w.authorID, int32(authz.RoleTeacher), w.clock.Now().Format(time.DateOnly))
	if active, taught := look(); active || taught {
		t.Errorf("active %v, taught %v", active, taught)
	}
}

func (taken) Writes(context.Context, people.Querier, time.Time, string, bool) (bool, error) {
	return false, nil
}
