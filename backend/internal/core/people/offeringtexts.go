package people

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// What the year report (feature learning) needs to know of the modules a student attended, and what was written about them
// (YEAR-REPORT §3; REQ-CUST-ACAD-072). A feature never imports another one, so the interfaces live in core (ADR-24): epochs gives the texts,
// learning says whose year summary its template takes over. An open report follows the live events of epochs in the browser.

// ErrTextStale: another person saved the text since it was opened.
var ErrTextStale = errors.New("the text was saved by somebody else")

// OfferingTexts gives the year report what the students attended in a school year and what was written about it; epochs implements it
// (evaluation.OfferingTexts).
type OfferingTexts interface {
	// OfYear reads for many students at once their modules of the school year, in the order of their first epoch.
	OfYear(ctx context.Context, db Querier, now time.Time, yearID string, students []string) (map[string][]AttendedModule, error)
	// TaughtIn are the modules a person teaches in the school year; none for whoever is no teacher any more.
	TaughtIn(ctx context.Context, db Querier, now time.Time, yearID, userID string) (map[string]bool, error)
	// SavePersonal writes the year summary of a student in a module, SaveGeneral the description of a module for all students of the year; an
	// empty text takes it back to the draft. Both check only the version (ErrTextStale) and answer the new one: the caller has checked who
	// may write. Another last writer of a year summary is told.
	SavePersonal(ctx context.Context, tx pgx.Tx, now time.Time, by, studentID, moduleID, yearID, text string, version int64) (int64, error)
	SaveGeneral(ctx context.Context, tx pgx.Tx, now time.Time, by, moduleID, yearID, text string, version int64) (int64, error)
	// Overview is the table of the yearly evaluation of a student in the words of a language, whole: with the first part of the evaluation; nil on a level
	// without completion sheets.
	Overview(ctx context.Context, db Querier, now time.Time, lang i18n.Locale, studentID, yearID string, whole bool) (*YearOverview, error)
}

// YearOverview is the table of a student's modules of a school year as finished rows (REQ-CUST-ACAD-078): what does not count is not in it.
type YearOverview struct {
	// Columns are the headings: module, subject, and how a module can end.
	Columns []string
	Epochs  []OverviewEpoch
	// Total says how much of the year was completed.
	Total string
	// Explanation is what the school explains about it; nil for no text.
	Explanation *commonv1.FormattedText
	// Evaluation is nil for the table alone.
	Evaluation *YearEvaluation
}

// YearEvaluation is the first part of the yearly evaluation, before the lists of the modules, as it is drawn.
type YearEvaluation struct {
	Title         string
	Figures       []pdf.Figure
	EpochsTitle   string
	Epochs        []pdf.Span
	SubjectsTitle string
	Subjects      []pdf.Bar
	// Colours are those of the subjects in the palette; 0 for none.
	Colours      []int32
	ModulesTitle string
}

// OverviewEpoch is an epoch that has begun.
type OverviewEpoch struct {
	Name string
	Rows []OverviewRow
	Sums [4]string
	// Share says how much of the epoch was completed.
	Share string
}

// OverviewRow is a module with its weekly hours in the column of how it ended: completed, with an upgrade, attended, not completed.
type OverviewRow struct {
	Module, Subject string
	Cells           [4]string
}

// AttendedModule is a module a student attended in a school year: with a confirmed enrolment that is no trial, in an epoch that has begun.
type AttendedModule struct {
	ID, Title, SubjectID, Subject string
	// Epochs are the numbers of the epochs she attended it in; WholeYear: in every epoch of the school year.
	Epochs    []int
	WholeYear bool
	// Teachers taught her in it, the ones of the latest epoch first.
	Teachers []TextWriter
	// OtherLevel: an offering of the grid of another level than she had in that epoch. FromGrade is where the grade rule of the module
	// begins; nil without such a rule.
	OtherLevel bool
	FromGrade  *int
	// Self: an approved self module; it has no teacher and no text.
	Self bool
	// Counts: the module counts in the evaluation.
	Counts bool
	// Summary: her level gives feedback, so her personal text is the year summary; else the comments of the completion sheets are.
	Summary bool
	// General is the description of the module for all students, Personal her year summary; Draft is what each begins with.
	General, Personal YearText
	// Sentences are what the teachers wrote about her in the epochs, in their order.
	Sentences []EpochSentence
}

// TextWriter is a teacher.
type TextWriter struct {
	ID, Name string
	// Active: her account is active and she is a teacher on the day.
	Active bool
}

// YearText is a text of a school year. Text is nil while nobody wrote or confirmed it; then Draft stands for it. At is when what stands there was
// written: the text, or the last part of the draft.
type YearText struct {
	Text    *string
	Draft   string
	ByID    string
	By      string
	At      time.Time
	Version int64
}

// EpochSentence is what was written about a student in one epoch.
type EpochSentence struct {
	Epoch    int
	Text, By string
}

// YearReportFields says which year summaries are written in the year report; learning implements it.
type YearReportFields interface {
	// TakesOver are for each student the IDs of the modules whose summary has its own field in her report.
	TakesOver(ctx context.Context, db Querier, now time.Time, yearID string, students []string) (map[string]map[string]bool, error)
	// Writes reports whether a person writes in the reports of the current school year: a teacher, and care staff whom a template names.
	Writes(ctx context.Context, db Querier, now time.Time, userID string, teacher bool) (bool, error)
}

// OfferingTexts is nil while epochs is off: there are no modules then.
func (h *Hooks) OfferingTexts() OfferingTexts {
	if h == nil {
		return nil
	}
	return h.texts
}

// TakesOver asks the feature learning; while one of the two is off no summary is written elsewhere.
func (h *Hooks) TakesOver(ctx context.Context, db Querier, now time.Time, yearID string, students []string) (map[string]map[string]bool, error) {
	if h == nil || h.fields == nil || h.texts == nil || len(students) == 0 {
		return map[string]map[string]bool{}, nil
	}
	return h.fields.TakesOver(ctx, db, now, yearID, students)
}

// WritesReports asks the feature learning whether a person's menu has the year reports; nobody's has while it is off.
func (h *Hooks) WritesReports(ctx context.Context, db Querier, now time.Time, userID string, teacher bool) (bool, error) {
	if h == nil || h.fields == nil {
		return false, nil
	}
	return h.fields.Writes(ctx, db, now, userID, teacher)
}
