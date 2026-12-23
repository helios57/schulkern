package yearreport_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The running text with the suggestions of the school and the feedback beside it (slice 6B.5; UJ-02.S96, S18, E94).

const (
	running = learningv1.YearReportStart_YEAR_REPORT_START_RUNNING_TEXT

	workedIn = learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_WORKED_IN
	notUsed  = learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_NOT_USED
	noMark   = learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_UNSPECIFIED

	partSuggestion = learningv1.YearReportPart_YEAR_REPORT_PART_SUGGESTION
)

// runningText is the template *Mittelstufe · Lernwil* with one running text; Julia attended two offerings of Lukas Meier.
func (s *site) runningText() (*lessons, string) {
	s.t.Helper()
	l := &lessons{s: s, of: map[string][]people.AttendedModule{}}
	s.hooks.SetOfferingTexts(l)
	id := s.create(s.level, s.lernwil, running, "de-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03' WHERE template_id = $1::uuid`, id)
	before := s.clock.Now().Add(-time.Hour)
	l.of[s.julia] = []people.AttendedModule{
		s.lesson(theater, "Theater", []int{2}, func(m *people.AttendedModule) {
			m.General, m.Personal = people.YearText{Draft: "Wir spielten.", At: before}, people.YearText{Draft: "Sie spielte mutig.", At: before}
		}),
		s.lesson(photo, "Fotografie", []int{3}, nil),
	}
	return l, id
}

func (s *site) suggest(id string, x *learningv1.SaveYearReportTextSuggestionRequest) (string, error) {
	x.IdempotencyKey, x.TemplateId = key(), id
	out, err := s.templates.SaveYearReportTextSuggestion(s.as(admin), x)
	return out.GetSuggestionId(), err
}

func (s *site) mark(who, student, module string, mark learningv1.YearReportFeedbackMark) error {
	_, err := s.reports.MarkYearReportFeedback(s.as(who), &learningv1.MarkYearReportFeedbackRequest{IdempotencyKey: key(), StudentId: student, ModuleId: module, Mark: mark})
	return err
}

func TestSuggestions(t *testing.T) {
	s := newSite(t)
	_, id := s.runningText()
	type req = learningv1.SaveYearReportTextSuggestionRequest
	water, err := s.suggest(id, &req{Title: " Projektwoche  Wasser", SiteId: s.spielhausen, Text: "Im Juni verbrachte {Vorname} eine Woche am Wasser."})
	want(t, err, codes.OK, "")
	circus, err := s.suggest(id, &req{Title: "Zirkuswoche", SiteId: s.lernwil, Text: "{sie/er} balancierte."})
	want(t, err, codes.OK, "")
	garden, err := s.suggest(id, &req{Title: "Unser Garten", Text: "{Vorname} goss."})
	want(t, err, codes.OK, "")
	for _, x := range []struct {
		r    *req
		code codes.Code
		text string
	}{
		{&req{Text: "x"}, codes.InvalidArgument, "title"},
		{&req{Title: strings.Repeat("a", 81), Text: "x"}, codes.InvalidArgument, "title"},
		{&req{Title: "x", SiteId: "?", Text: "x"}, codes.InvalidArgument, "site_id"},
		{&req{Title: "x", SiteId: theater, Text: "x"}, codes.InvalidArgument, "site_id"},
		{&req{Title: "x", SuggestionId: "?", Text: "x"}, codes.InvalidArgument, "suggestion_id"},
		{&req{Title: "x", SuggestionId: theater, Text: "x"}, codes.NotFound, "suggestion"},
		{&req{Title: "x"}, codes.InvalidArgument, "text:empty"},
		{&req{Title: "x", Text: "{Vornahme}"}, codes.InvalidArgument, "text:unknown:{Vornahme}:{Vorname}"},
		{&req{Title: "Garten", SuggestionId: garden, Text: "x", RowVersion: 7}, codes.Aborted, "stale"},
	} {
		_, err := s.suggest(id, x.r)
		want(t, err, x.code, x.text)
	}
	_, err = s.templates.SaveYearReportTextSuggestion(s.as(admin), &req{IdempotencyKey: key(), TemplateId: theater, Title: "x", Text: "x"})
	want(t, err, codes.NotFound, "template")

	list := func() []string {
		var out []string
		for _, x := range s.get(id).Suggestions {
			name := x.Title + "/" + x.SiteName
			if x.Archived {
				name += " (weg)"
			}
			out = append(out, name)
		}
		return out
	}
	move := func(which string, up bool) {
		t.Helper()
		_, err := s.templates.MoveYearReportPart(s.as(admin), &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partSuggestion, Id: which, Up: up, OrderVersion: s.get(id).OrderVersion})
		want(t, err, codes.OK, "")
	}
	move(garden, true)
	move(garden, true)
	equal(t, "the suggestions", list(), "Unser Garten/", "Projektwoche Wasser/Spielhausen", "Zirkuswoche/Lernwil")
	if x := s.get(id).Suggestions[1]; x.Example != "Im Juni verbrachte Mia eine Woche am Wasser." {
		t.Errorf("the example: %q", x.Example)
	}

	// The coach reads those for her site and for all, in the words of the child; never a draft.
	offered := func() []string {
		var out []string
		for _, x := range find(t, s.mustReport(coach, s.julia), "Fliesstext").Offered {
			out = append(out, x.Text)
		}
		return out
	}
	equal(t, "offered to Julia", offered(), "Julia goss.", "Sie balancierte.")
	s.exec(`UPDATE year_report_suggestions SET draft = true WHERE suggestion_id = $1::uuid`, garden)
	equal(t, "without the draft", offered(), "Sie balancierte.")
	_, err = s.suggest(id, &req{SuggestionId: garden, Title: "Unser Garten", Text: "{Vorname} goss.", RowVersion: 1})
	want(t, err, codes.OK, "")
	equal(t, "released by saving it", offered(), "Julia goss.", "Sie balancierte.")

	// Put in, it is the coach's text: a correction of the suggestion does not reach it.
	f := find(t, s.mustReport(coach, s.julia), "Fliesstext")
	want(t, s.save(coach, s.julia, f, write(f.Offered[1].Text)), codes.OK, "")
	_, err = s.suggest(id, &req{SuggestionId: circus, Title: "Zirkuswoche", SiteId: s.lernwil, Text: "{sie/er} jonglierte.", RowVersion: 1})
	want(t, err, codes.OK, "")
	if f = find(t, s.mustReport(coach, s.julia), "Fliesstext"); words(f) != "Sie balancierte." || f.Offered[1].Text != "Sie jonglierte." || f.Adapted {
		t.Errorf("%q beside %v", words(f), f.Offered)
	}

	// Taken out and brought back.
	part := func(back bool) error {
		var err error
		if back {
			_, err = s.templates.RestoreYearReportPart(s.as(admin), &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partSuggestion, Id: water})
		} else {
			_, err = s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partSuggestion, Id: water})
		}
		return err
	}
	want(t, part(false), codes.OK, "")
	equal(t, "one is out", list(), "Unser Garten/", "Zirkuswoche/Lernwil", "Projektwoche Wasser/Spielhausen (weg)")
	s.exec(`INSERT INTO year_report_suggestions (template_id, position, title, text, updated_at) SELECT $1::uuid, n, 'Nr. ' || n, 'x', '2027-01-01' FROM generate_series(10, 67) n`, id)
	want(t, part(true), codes.FailedPrecondition, "too_many")
	_, err = s.suggest(id, &req{Title: "x", Text: "x"})
	want(t, err, codes.InvalidArgument, "too_many")
	s.exec(`DELETE FROM year_report_suggestions WHERE position >= 10`)
	want(t, part(true), codes.OK, "")
	equal(t, "it is back at the end", list(), "Unser Garten/", "Zirkuswoche/Lernwil", "Projektwoche Wasser/Spielhausen")
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE field LIKE 'year_report:suggestion:%'`); n != 7 {
		t.Errorf("%d audit rows of suggestions, want 7", n)
	}
}

func TestRunningText_feedback(t *testing.T) {
	s := newSite(t)
	s.runningText()
	text := func(who string) *learningv1.YearReportField { return find(t, s.mustReport(who, s.julia), "Fliesstext") }
	f := text(coach)
	if len(f.Feedback) != 2 || f.State != stateOpen || f.MaxLength != 6000 {
		t.Fatalf("%v", f)
	}
	a, b := f.Feedback[0], f.Feedback[1]
	if a.Title != "Theater" || a.Opening != "Julia machte in der 2. Epoche beim Angebot «Theater» mit." || a.General != "Wir spielten." || a.Personal != "Sie spielte mutig." || !a.Draft || a.Mark != noMark || a.Changed ||
		!slices.Equal(a.Teachers, []string{"Lukas Meier"}) || b.Personal != "" || b.Draft {
		t.Errorf("%v", f.Feedback)
	}
	done := func(of, total int32) {
		t.Helper()
		if r := s.mustReport(coach, s.julia); r.Done != of || r.Total != total {
			t.Errorf("%d of %d written, want %d of %d", r.Done, r.Total, of, total)
		}
	}
	done(0, 3)

	// Its teacher has her parts as fields, there and in *Noch offen*, and not the text of the coach.
	his := s.mustReport("Lukas Meier", s.julia)
	if has(his, "Fliesstext") || part(t, his, "Theater", personal).State != stateDraft {
		t.Errorf("he reads %v", his.Sections)
	}
	open := must(s.reports.ListOpenFields(s.as("Lukas Meier"), &learningv1.ListOpenFieldsRequest{}))(t)
	if len(open.Groups) != 2 || open.Groups[1].Title != "Theater" || !open.Groups[1].General.Draft {
		t.Errorf("his open fields: %v", open.Groups)
	}
	p := part(t, his, "Theater", personal)
	want(t, s.save("Lukas Meier", s.julia, p, write(strings.Repeat("a", 4001))), codes.InvalidArgument, "too_long:4001:4000")
	want(t, s.save("Lukas Meier", s.julia, p, write("Sie spielte mutig.")), codes.OK, "")
	want(t, s.save("Lukas Meier", s.julia, f, write("x")), codes.PermissionDenied, "")

	// The number follows the click alone, whatever the text says.
	want(t, s.save(coach, s.julia, f, write("Julia war im Theater und in der Fotografie.")), codes.OK, "")
	done(1, 3)
	want(t, s.mark("Lukas Meier", s.julia, theater, workedIn), codes.PermissionDenied, "year_report")
	want(t, s.mark("Miriam Hofer", s.julia, theater, workedIn), codes.PermissionDenied, "year_report")
	want(t, s.mark(coach, s.julia, maths, workedIn), codes.InvalidArgument, "module_id")
	want(t, s.mark(coach, s.julia, "?", workedIn), codes.InvalidArgument, "module_id")
	want(t, s.mark(coach, s.julia, theater, workedIn), codes.OK, "")
	want(t, s.mark(coach, s.julia, photo, notUsed), codes.OK, "")
	done(3, 3)
	if f = text(coach); f.Feedback[0].Mark != workedIn || f.Feedback[0].Changed || f.Feedback[1].Mark != notUsed {
		t.Errorf("%v", f.Feedback)
	}

	// A change after the tick keeps it and says so; ticking again has seen it.
	s.clock.Set(s.clock.Now().Add(time.Hour))
	want(t, s.save("Lukas Meier", s.julia, part(t, s.mustReport("Lukas Meier", s.julia), "Theater", personal), write("Sie spielte sehr mutig.")), codes.OK, "")
	if x := text(coach).Feedback[0]; x.Mark != workedIn || !x.Changed || x.Personal != "Sie spielte sehr mutig." {
		t.Errorf("%v", x)
	}
	s.clock.Set(s.clock.Now().Add(time.Minute))
	want(t, s.mark(coach, s.julia, theater, workedIn), codes.OK, "")
	if x := text(coach).Feedback[0]; x.Changed {
		t.Errorf("%v", x)
	}

	// Without a tick it needs a reason at the finish; the report is the text alone.
	want(t, s.mark(coach, s.julia, theater, noMark), codes.OK, "")
	done(2, 3)
	preview := s.preview(coach, s.julia)
	if len(preview.Gaps) != 1 || !preview.Gaps[0].Feedback || preview.Gaps[0].Draft || preview.Gaps[0].Name != "Theater" || preview.Gaps[0].Responsible[0] != "Lukas Meier" {
		t.Errorf("%v", preview.Gaps)
	}
	want(t, s.finish(coach, s.julia, ""), codes.FailedPrecondition, "gaps")
	want(t, s.finish(coach, s.julia, "Steht im Gespräch."), codes.OK, "")
	r := s.mustReport(coach, s.julia)
	if len(r.Text) != 1 || len(r.Text[0].Paragraphs) != 1 || r.Text[0].Paragraphs[0].Text != "Julia war im Theater und in der Fotografie." {
		t.Errorf("%v", r.Text)
	}
	want(t, s.mark(coach, s.julia, theater, workedIn), codes.FailedPrecondition, "finished")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	if f = text(coach); f.MaxLength != 6000 || len(f.Feedback) != 0 || words(f) != "Julia war im Theater und in der Fotografie." {
		t.Errorf("the correction: %v", f)
	}

	// While the modules are off there is the text alone.
	s.hooks.SetOfferingTexts(nil)
	if f := find(t, s.mustReport("Petra Lang", s.emma), "Fliesstext"); len(f.Feedback) != 0 {
		t.Errorf("%v", f.Feedback)
	}

}

func TestRunningText_settings(t *testing.T) {
	s := newSite(t)
	_, id := s.runningText()
	set := func(change func(*learningv1.SaveYearReportBlockRequest)) error {
		b := s.block(id, "Fliesstext")
		r := &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion}
		change(r)
		_, err := s.templates.SaveYearReportBlock(s.as(admin), r)
		return err
	}
	length := func(n int32) error {
		return set(func(r *learningv1.SaveYearReportBlockRequest) { r.MaxLength = &n })
	}
	want(t, length(12001), codes.InvalidArgument, "max_length")
	want(t, length(12000), codes.OK, "")
	f := find(t, s.mustReport(coach, s.julia), "Fliesstext")
	want(t, s.save(coach, s.julia, f, write(strings.Repeat("a", 12001))), codes.InvalidArgument, "too_long:12001:12000")
	want(t, s.save(coach, s.julia, f, write(strings.TrimSpace(strings.Repeat("Sie lernte. ", 999)))), codes.OK, "")

	// The feedback of an offering stands in one place of a report.
	add := func(kind learningv1.YearReportBlockKind) (string, error) {
		name := kind.String()
		out, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: s.get(id).Sections[0].SectionId, Kind: kind, Name: &name})
		return out.GetBlockId(), err
	}
	_, err := add(learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_OFFERINGS)
	want(t, err, codes.FailedPrecondition, "twice")
	off, on := false, true
	want(t, set(func(r *learningv1.SaveYearReportBlockRequest) { r.ShowsFeedback = &off }), codes.OK, "")
	offers, err := add(learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_OFFERINGS)
	want(t, err, codes.OK, "")
	want(t, set(func(r *learningv1.SaveYearReportBlockRequest) { r.ShowsFeedback = &on }), codes.FailedPrecondition, "twice")
	block := learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK
	_, err = s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: block, Id: offers})
	want(t, err, codes.OK, "")
	want(t, set(func(r *learningv1.SaveYearReportBlockRequest) { r.ShowsFeedback = &on }), codes.OK, "")
	_, err = s.templates.RestoreYearReportPart(s.as(admin), &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: block, Id: offers})
	want(t, err, codes.FailedPrecondition, "twice")
	// A second running text comes without the feedback.
	second, err := add(learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT)
	want(t, err, codes.OK, "")
	for _, b := range s.get(id).Sections[0].Blocks {
		if b.BlockId == second && b.ShowsFeedback {
			t.Error("both show the feedback")
		}
	}
	free, err := add(learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT)
	want(t, err, codes.OK, "")
	_, err = s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: free, RowVersion: 1, ShowsFeedback: &on})
	want(t, err, codes.InvalidArgument, "kind")

}
