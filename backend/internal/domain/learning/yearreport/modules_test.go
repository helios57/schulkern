package yearreport_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The fields that come from modules (slice 6B.4; UJ-02.S84-S86, E16, E18, E81). A feature never imports another one, so here a small feature
// stands in the place of epochs behind the interface of core; epochs' own answer is tested in evaluation, both together in the journeys.

const (
	opening  = learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_OPENING
	general  = learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_GENERAL
	personal = learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_PERSONAL
	whole    = learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_UNSPECIFIED

	stateDraft     = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_DRAFT
	stateOpen      = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OPEN
	stateWritten   = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_WRITTEN
	stateAutomatic = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_AUTOMATIC
	stateEmpty     = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_EMPTY
	stateOmitted   = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OMITTED

	maths   = "11111111-1111-4111-8111-111111111111"
	theater = "22222222-2222-4222-8222-222222222222"
	photo   = "33333333-3333-4333-8333-333333333333"
)

// lessons are the modules of the children, as the other feature has them.
type lessons struct {
	s  *site
	of map[string][]people.AttendedModule
	// table is the yearly evaluation.
	table *people.YearOverview
}

func (l *lessons) OfYear(_ context.Context, _ people.Querier, _ time.Time, _ string, students []string) (map[string][]people.AttendedModule, error) {
	out := map[string][]people.AttendedModule{}
	for _, id := range students {
		out[id] = slices.Clone(l.of[id])
	}
	return out, nil
}

func (l *lessons) Overview(_ context.Context, _ people.Querier, _ time.Time, _ i18n.Locale, _, _ string, whole bool) (*people.YearOverview, error) {
	if l.table == nil || whole {
		return l.table, nil
	}
	o := *l.table
	o.Evaluation = nil
	return &o, nil
}

func (l *lessons) TaughtIn(_ context.Context, _ people.Querier, _ time.Time, _, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, list := range l.of {
		for _, m := range list {
			for _, w := range m.Teachers {
				out[m.ID] = out[m.ID] || (w.ID == userID && w.Active)
			}
		}
	}
	return out, nil
}

func set(t *people.YearText, text, by string, at time.Time, version int64) (int64, error) {
	if t.Version != version {
		return 0, people.ErrTextStale
	}
	was := ""
	if t.Text != nil {
		was = *t.Text
	}
	if version > 0 && was == text {
		return version, nil // as the real ones: a text that is the same keeps its version
	}
	t.Version, t.Text, t.ByID, t.At = version+1, &text, by, at
	if text == "" {
		t.Text = nil
	}
	return t.Version, nil
}

func (l *lessons) SavePersonal(_ context.Context, _ pgx.Tx, now time.Time, by, student, module, _, text string, version int64) (int64, error) {
	for i, m := range l.of[student] {
		if m.ID == module {
			return set(&l.of[student][i].Personal, text, by, now, version)
		}
	}
	return 0, people.ErrTextStale
}

func (l *lessons) SaveGeneral(_ context.Context, _ pgx.Tx, now time.Time, by, module, _, text string, version int64) (out int64, err error) {
	for _, list := range l.of {
		for i, m := range list {
			if m.ID == module {
				if out, err = set(&list[i].General, text, by, now, version); err != nil {
					return 0, err
				}
			}
		}
	}
	return out, nil
}

// lesson is a module Lukas Meier teaches, unless somebody else is named.
func (s *site) lesson(id, title string, epochs []int, change func(*people.AttendedModule)) people.AttendedModule {
	m := people.AttendedModule{ID: id, Title: title, Epochs: epochs, Counts: true, Summary: true, Teachers: []people.TextWriter{{ID: s.user("Lukas Meier"), Name: "Lukas Meier", Active: true}}}
	if change != nil {
		change(&m)
	}
	return m
}

// withModules is the template of the site with a block for the first subject, one for modules of another level, and one for all offerings.
func (s *site) withModules() (*lessons, string) {
	s.t.Helper()
	l := &lessons{s: s, of: map[string][]people.AttendedModule{}}
	s.hooks.SetOfferingTexts(l)
	s.hooks.SetYearReportFields(yearreport.YearReportFields{Reports: s.reports})
	id := s.template()
	section := s.get(id).Sections[2].SectionId
	s.addModules(section, "Mathematik", &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, SubjectId: s.subject(),
		OpeningOne: "{Vorname} war {Dauer} im Modul {Module}.", OpeningMany: "{Vorname} war in diesen Modulen: {Module}."})
	s.addModules(section, "Andere Stufe", &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_OTHER_LEVEL,
		OpeningOne: "{Vorname} war {Dauer} im Modul {Module}."})
	return l, id
}

func (s *site) subject() string {
	s.t.Helper()
	return s.text(`SELECT subject_id::text FROM subjects ORDER BY name LIMIT 1`)
}

func (s *site) addModules(section, name string, x *learningv1.YearReportModuleSettings) string {
	s.t.Helper()
	return must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: section,
		Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_MODULES, Name: &name, ModuleSettings: x}))(s.t).BlockId
}

// part is a part of the field with a name.
func part(t *testing.T, r *learningv1.YearReport, name string, p learningv1.YearReportFieldPart) *learningv1.YearReportField {
	t.Helper()
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if f.Name == name && f.Key.Part == p {
				return f
			}
		}
	}
	t.Fatalf("no %v of %s in the report", p, name)
	return nil
}

func has(r *learningv1.YearReport, name string) bool {
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if f.Name == name {
				return true
			}
		}
	}
	return false
}

func is(t *testing.T, f *learningv1.YearReportField, state learningv1.YearReportFieldState, text string) {
	t.Helper()
	if f.State != state || words(f) != text {
		t.Errorf("%s %v: %v %q, want %v %q", f.Name, f.Key.Part, f.State, words(f), state, text)
	}
}

// UJ-02.S84: the modules of a subject have one opening sentence and one text, in which all their teachers write; who is in no team sees nothing
// else of the report.
func TestModules_oneFieldForASubject(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	sub := s.subject()
	hunziker := []people.TextWriter{{ID: s.user("Simon Hunziker"), Name: "Simon Hunziker", Active: true}}
	l.of[s.julia] = []people.AttendedModule{
		s.lesson(maths, "Bruchrechnen", []int{1, 2}, func(m *people.AttendedModule) {
			m.SubjectID, m.Teachers = sub, hunziker
			m.Personal.Draft = "Sie rechnete gern."
		}),
		s.lesson(theater, "Prozentrechnen", []int{3}, func(m *people.AttendedModule) { m.SubjectID = sub; m.Personal.Draft = "Sie zeichnete viel." }),
		s.lesson(photo, "Fotografie", []int{4}, func(m *people.AttendedModule) { m.OtherLevel = true }),
	}
	r := s.mustReport(coach, s.julia)
	is(t, part(t, r, "Mathematik", opening), stateAutomatic, "Julia war in diesen Modulen: «Bruchrechnen» in der 1. und 2. Epoche und «Prozentrechnen» in der 3. Epoche.")
	is(t, part(t, r, "Mathematik", whole), stateDraft, "Sie rechnete gern. Sie zeichnete viel.")
	is(t, part(t, r, "Andere Stufe", opening), stateAutomatic, "Julia war in der 4. Epoche im Modul «Fotografie».")
	is(t, part(t, r, "Andere Stufe", whole), stateOpen, "")
	if has(r, "Bruchrechnen") || has(r, "Fotografie") {
		t.Error("a module stands in two blocks")
	}
	for _, who := range []string{"Simon Hunziker", "Lukas Meier"} {
		own := s.mustReport(who, s.julia)
		if own.Whole || has(own, "Ziele") || !has(own, "Mathematik") || has(own, "Andere Stufe") != (who == "Lukas Meier") {
			t.Errorf("%s reads %v", who, own.Sections)
		}
	}
	f := part(t, s.mustReport("Simon Hunziker", s.julia), "Mathematik", whole)
	want(t, s.save("Simon Hunziker", s.julia, f, write("Julia rechnete genau.")), codes.OK, "")
	want(t, s.save("Lukas Meier", s.julia, f, write("Julia zeichnete.")), codes.Aborted, "stale")
	f = part(t, s.mustReport("Lukas Meier", s.julia), "Mathematik", whole)
	want(t, s.save("Lukas Meier", s.julia, f, write(words(f)+" Das Zeichnen half ihr.")), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Mathematik", whole)
	is(t, f, stateWritten, "Julia rechnete genau. Das Zeichnen half ihr.")
	if f.UpdatedByName != "Lukas Meier" || f.Adapted {
		t.Errorf("%v", f)
	}
	// Somebody who teaches none of it has no part in the report, and a child without a module has no such field.
	_, err := s.report("Miriam Hofer", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	if has(s.mustReport(coach, s.levin), "Mathematik") {
		t.Error("Levin has a field for modules he never attended")
	}
	// She leaves both modules: the written words stay, without an opening sentence.
	l.of[s.julia] = nil
	r = s.mustReport(coach, s.julia)
	is(t, part(t, r, "Mathematik", whole), stateWritten, "Julia rechnete genau. Das Zeichnen half ihr.")
}

// UJ-02.S85: an offering is described once for all children and can be another text for one; the personal sentences are the year summary, on a
// level with completion sheets the comments that the family knows.
func TestModules_offerings(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	draft := "Sie spielte mutig."
	for _, id := range []string{s.julia, s.emma} {
		l.of[id] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2, 4}, func(m *people.AttendedModule) { m.Personal.Draft, m.General.Draft = draft, "Wir spielten." })}
	}
	l.of[s.levin] = []people.AttendedModule{
		s.lesson(theater, "Theater", []int{2}, func(m *people.AttendedModule) { m.Summary = false; m.General.Draft = "Wir spielten." }),
		s.lesson(photo, "Garten", []int{1}, func(m *people.AttendedModule) { m.Counts = false }),
	}
	r := s.mustReport(coach, s.julia)
	is(t, part(t, r, "Theater", opening), stateAutomatic, "Julia machte während zwei Epochen beim Angebot «Theater» mit.")
	is(t, part(t, r, "Theater", general), stateAutomatic, "Wir spielten.")
	is(t, part(t, r, "Theater", personal), stateDraft, draft)

	open := func(who string) *learningv1.ListOpenFieldsResponse {
		return must(s.reports.ListOpenFields(s.as(who), &learningv1.ListOpenFieldsRequest{}))(t)
	}
	o := open("Lukas Meier")
	if len(o.Groups) != 1 || o.Groups[0].Title != "Theater" || !o.Groups[0].General.Draft || len(o.Groups[0].Children) != 3 || o.Groups[0].Children[0].Lead == "" {
		t.Fatalf("his open fields: %v", o)
	}
	if got := open("Andrea Brunner"); len(got.Groups) != 0 {
		t.Errorf("somebody without a module: %v", got)
	}
	save := func(who, text string, version int64) error {
		_, err := s.reports.SaveGeneralDescription(s.as(who), &learningv1.SaveGeneralDescriptionRequest{IdempotencyKey: key(), ModuleId: theater, AcademicYearId: s.year(), Text: text, RowVersion: version})
		return err
	}
	live := count(s.events(), yearreport.EventReport)
	want(t, save("Lukas Meier", "Wir haben zwei Stücke geprobt.", 0), codes.OK, "")
	if n := count(s.events(), yearreport.EventReport) - live; n != 3 {
		t.Errorf("%d live events, want one for each child", n)
	}
	want(t, save("Lukas Meier", "Anders.", 0), codes.Aborted, "stale")
	want(t, save("Simon Hunziker", "Anders.", 1), codes.PermissionDenied, "offering")
	want(t, save(admin, strings.Repeat("ä", 4001), 1), codes.InvalidArgument, "too_long:4001:4000")
	is(t, part(t, s.mustReport("Petra Lang", s.emma), "Theater", general), stateAutomatic, "Wir haben zwei Stücke geprobt.")

	// *Passt so* saves the draft as it stands; a coach who changes it changes the year summary, for everybody who reads it.
	want(t, s.save("Lukas Meier", s.julia, part(t, s.mustReport("Lukas Meier", s.julia), "Theater", personal), write(draft)), codes.OK, "")
	f := part(t, s.mustReport(coach, s.julia), "Theater", personal)
	is(t, f, stateWritten, draft)
	want(t, s.save(coach, s.julia, f, write("Sie spielte sehr mutig.")), codes.OK, "")
	want(t, s.save("Lukas Meier", s.julia, f, write("Alt.")), codes.Aborted, "stale")
	if m := l.of[s.julia][0].Personal; *m.Text != "Sie spielte sehr mutig." || m.ByID != s.user(coach) || m.Version != 2 {
		t.Errorf("the year summary: %v", m)
	}
	if n := s.number(`SELECT count(*) FROM year_report_fields WHERE part = 'PERSONAL'`); n != 0 {
		t.Error("the summary has a second copy in the report")
	}
	// Left out and taken back: the summary stays.
	f = part(t, s.mustReport(coach, s.julia), "Theater", personal)
	want(t, s.save(coach, s.julia, f, leaveOut(true)), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Theater", personal)
	is(t, f, stateOmitted, "")
	want(t, s.save(coach, s.julia, f, leaveOut(false)), codes.OK, "")
	is(t, part(t, s.mustReport(coach, s.julia), "Theater", personal), stateWritten, "Sie spielte sehr mutig.")

	// Shorter for Julia only.
	want(t, s.save(coach, s.julia, part(t, s.mustReport(coach, s.julia), "Theater", general), write("Wir haben geprobt.")), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Theater", general)
	is(t, f, stateWritten, "Wir haben geprobt.")
	if !f.Adapted {
		t.Error("it is not marked as adapted")
	}
	is(t, part(t, s.mustReport("Petra Lang", s.emma), "Theater", general), stateAutomatic, "Wir haben zwei Stücke geprobt.")

	// With completion sheets nothing is open: the family knows the comments. A module that does not count and has no text is not there.
	r = s.mustReport(coach, s.levin)
	is(t, part(t, r, "Theater", personal), stateEmpty, "")
	if has(r, "Garten") {
		t.Error("a module that does not count and has no text stands in the report")
	}
	l.of[s.levin][0].Personal.Draft, l.of[s.levin][1].Personal.Draft = "Gut gespielt.", "Er grub um."
	r = s.mustReport(coach, s.levin)
	is(t, part(t, r, "Theater", personal), stateAutomatic, "Gut gespielt.")
	is(t, part(t, r, "Garten", personal), stateDraft, "Er grub um.")
	want(t, s.save(coach, s.levin, part(t, r, "Theater", personal), write("Er spielte gut.")), codes.OK, "")
	is(t, part(t, s.mustReport(coach, s.levin), "Theater", personal), stateWritten, "Er spielte gut.")
	if l.of[s.levin][0].Personal.Version != 0 {
		t.Error("the comments of a sheet were written over")
	}

	// Whose summary is written here: the one among the offerings, of nobody else.
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	taken, err := s.hooks.TakesOver(bg, tx, s.clock.Now(), s.year(), []string{s.julia, s.leo})
	if err != nil || !taken[s.julia][theater] || taken[s.leo][theater] {
		t.Errorf("%v %v", taken, err)
	}
}

// UJ-02.E81: an opening sentence nobody edited follows the enrolments; an edited one stays, with the new one beside it.
func TestModules_newEnrolment(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	one := s.lesson(maths, "Bruchrechnen", []int{1}, func(m *people.AttendedModule) { m.SubjectID = s.subject() })
	l.of[s.julia] = []people.AttendedModule{one, s.lesson(theater, "Theater", []int{2, 4}, nil)}
	f := part(t, s.mustReport(coach, s.julia), "Mathematik", opening)
	want(t, s.save(coach, s.julia, f, write("Julia rechnete.")), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Mathematik", opening)
	if is(t, f, stateWritten, "Julia rechnete."); f.Suggestion != nil || !f.Adapted {
		t.Errorf("%v", f)
	}
	l.of[s.julia] = []people.AttendedModule{one, s.lesson(photo, "Geometrie", []int{5}, func(m *people.AttendedModule) { m.SubjectID = s.subject() }), s.lesson(theater, "Theater", []int{2, 4, 5}, nil)}
	r := s.mustReport(coach, s.julia)
	is(t, part(t, r, "Theater", opening), stateAutomatic, "Julia machte während drei Epochen beim Angebot «Theater» mit.")
	f = part(t, r, "Mathematik", opening)
	is(t, f, stateWritten, "Julia rechnete.")
	if got := f.Suggestion.GetText(); got != "Julia war in diesen Modulen: «Bruchrechnen» in der 1. Epoche und «Geometrie» in der 5. Epoche." {
		t.Errorf("the suggestion: %q", got)
	}
	l.of[s.julia] = []people.AttendedModule{one}
	if f = part(t, s.mustReport(coach, s.julia), "Mathematik", opening); f.Suggestion != nil {
		t.Errorf("the enrolment is gone, the suggestion is not: %v", f.Suggestion)
	}
	want(t, s.save(coach, s.julia, f, reset), codes.OK, "")
	is(t, part(t, s.mustReport(coach, s.julia), "Mathematik", opening), stateAutomatic, "Julia war in der 1. Epoche im Modul «Bruchrechnen».")
}

// UJ-02.S86: each condition alone suggests a sentence, with the module it is for; nothing stands in the report before somebody takes it.
func TestModules_suggestion(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	grade := func(n int) *int { return &n }
	l.of[s.julia] = []people.AttendedModule{s.lesson(photo, "Fotografie", []int{4}, func(m *people.AttendedModule) { m.OtherLevel = true })}
	l.of[s.emma] = []people.AttendedModule{s.lesson(maths, "Algebra", []int{4}, func(m *people.AttendedModule) { m.FromGrade = grade(8) })}
	l.of[s.levin] = []people.AttendedModule{s.lesson(theater, "Theater", []int{4}, func(m *people.AttendedModule) { m.FromGrade = grade(5) })}
	x := s.block(id, "Planen").Sentences[2]
	set := func(other *bool, from *int32) error {
		x := s.block(id, "Planen").Sentences[2]
		_, err := s.templates.SaveYearReportSentence(s.as(admin), &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: key(), SentenceId: x.SentenceId, RowVersion: x.RowVersion, Text: x.Text,
			SuggestOtherLevel: other, SuggestFromGrade: from})
		return err
	}
	yes, no, eight, none, wrong := true, false, int32(8), int32(-1), int32(13)
	because := func(who, student string) string {
		g := find(t, s.mustReport(who, student), "Planen").Suggestion
		if g != nil && g.SentenceId != x.SentenceId {
			t.Errorf("another sentence: %v", g)
		}
		return g.GetBecause()
	}
	check := func(julia, emma, levin string) {
		t.Helper()
		if a, b, c := because(coach, s.julia), because("Petra Lang", s.emma), because(coach, s.levin); a != julia || b != emma || c != levin {
			t.Errorf("suggested for %q, %q, %q, want %q, %q, %q", a, b, c, julia, emma, levin)
		}
	}
	check("", "", "")
	want(t, set(&yes, nil), codes.OK, "")
	check("Fotografie", "", "")
	want(t, set(&no, &eight), codes.OK, "")
	check("", "Algebra", "")
	want(t, set(&yes, nil), codes.OK, "")
	check("Fotografie", "Algebra", "")
	want(t, set(nil, &wrong), codes.InvalidArgument, "suggest_from_grade")
	f := find(t, s.mustReport(coach, s.julia), "Planen")
	if is(t, f, stateOpen, ""); f.Suggestion.Text != "Julia besuchte auch Module einer anderen Stufe." {
		t.Errorf("%v", f.Suggestion)
	}
	want(t, s.save(coach, s.julia, f, pick(f, 2)), codes.OK, "")
	if f = find(t, s.mustReport(coach, s.julia), "Planen"); f.Suggestion != nil {
		t.Errorf("it is suggested after it was taken: %v", f)
	}
	want(t, set(&no, &none), codes.OK, "")
	check("", "", "")
}

// Finishing with a draft nobody confirmed names it and needs a reason; the draft is printed whole, however long it is (UJ-02.E18), and what is
// finished does not change with the summary.
func TestModules_finish(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	long := strings.TrimSpace(strings.Repeat("Sie rechnete. ", 293)) // 4101 characters
	l.of[s.julia] = []people.AttendedModule{
		s.lesson(maths, "Bruchrechnen", []int{1}, func(m *people.AttendedModule) { m.SubjectID = s.subject(); m.Personal.Draft = long }),
		s.lesson(theater, "Theater", []int{2}, func(m *people.AttendedModule) {
			m.General.Draft, m.Personal.Draft = "Wir spielten.", "Sie spielte mutig."
		}),
	}
	f := part(t, s.mustReport(coach, s.julia), "Mathematik", whole)
	is(t, f, stateDraft, long)
	want(t, s.save(coach, s.julia, f, write(words(f))), codes.InvalidArgument, "too_long:4101:4000")
	s.writeAll(coach, s.julia)
	p := s.preview(coach, s.julia)
	var drafts []string
	for _, g := range p.Gaps {
		if g.Draft {
			drafts = append(drafts, g.Name+" "+strings.Join(g.Responsible, ","))
		}
	}
	equal(t, "drafts nobody confirmed", drafts, "Mathematik Lukas Meier", "Theater Lukas Meier")
	want(t, s.finish(coach, s.julia, ""), codes.FailedPrecondition, "gaps")
	want(t, s.finish(coach, s.julia, "Lukas Meier ist krank."), codes.OK, "")
	text := func() []string {
		var out []string
		for _, sec := range s.mustReport(coach, s.julia).Text {
			for _, x := range sec.Paragraphs {
				out = append(out, x.Text)
			}
		}
		return out
	}
	for _, want := range []string{"Julia war in der 1. Epoche im Modul «Bruchrechnen». " + long, "Julia machte in der 2. Epoche beim Angebot «Theater» mit. Wir spielten. Sie spielte mutig."} {
		if !slices.Contains(text(), want) {
			t.Errorf("no paragraph %.80q", want)
		}
	}
	later := "Später."
	l.of[s.julia][1].Personal = people.YearText{Text: &later, Version: 7}
	if slices.Contains(text(), "Julia machte in der 2. Epoche beim Angebot «Theater» mit. Wir spielten. Später.") {
		t.Error("a summary that changed later reached the finished report")
	}
	// A correction has the texts as they were, and saves them in the report, not in the summary.
	want(t, s.correct(coach, s.julia), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Theater", personal)
	want(t, s.save(coach, s.julia, f, write("Sie spielte sehr mutig.")), codes.OK, "")
	if l.of[s.julia][1].Personal.Version != 7 {
		t.Error("the correction wrote the year summary")
	}
}

// UJ-02.E16: while the modules are off, their blocks keep their settings and are in no report; none can be added.
func TestModules_off(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, nil)}
	if tp := s.get(id); !tp.ModulesOn || len(tp.Subjects) == 0 {
		t.Errorf("%v", tp)
	}
	s.hooks.SetOfferingTexts(nil)
	tp := s.get(id)
	b := s.block(id, "Mathematik")
	if tp.ModulesOn || b.ModuleSettings.GetSubjectId() != s.subject() || b.Example != "Mia war während zwei Epochen im Modul «Bruchrechnen»." ||
		b.ExampleMany != "Mia war in diesen Modulen: «Bruchrechnen» in der 1. und 2. Epoche und «Geometrie» in der 3. Epoche." {
		t.Errorf("%v", b)
	}
	if r := s.mustReport(coach, s.julia); has(r, "Theater") || has(r, "Mathematik") {
		t.Error("a field of a module stands in the report")
	}
	name := "Neu"
	_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: tp.Sections[0].SectionId,
		Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_OFFERINGS, Name: &name})
	want(t, err, codes.FailedPrecondition, "no_modules")
	_, err = s.reports.SaveGeneralDescription(s.as(admin), &learningv1.SaveGeneralDescriptionRequest{IdempotencyKey: key(), ModuleId: theater, AcademicYearId: s.year()})
	want(t, err, codes.FailedPrecondition, "no_modules")
}

// The settings of a block of modules, and the placeholders that only its sentences know.
func TestModules_settings(t *testing.T) {
	s := newSite(t)
	_, id := s.withModules()
	b := s.block(id, "Mathematik")
	want(t, func() error {
		_, err := s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partBlock, Id: s.block(id, "Andere Stufe").BlockId})
		return err
	}(), codes.OK, "")
	set := func(x *learningv1.YearReportModuleSettings) error {
		b := s.block(id, "Mathematik")
		_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, ModuleSettings: x})
		return err
	}
	bySubject, other := learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, learningv1.YearReportModules_YEAR_REPORT_MODULES_OTHER_LEVEL
	want(t, set(&learningv1.YearReportModuleSettings{Modules: bySubject}), codes.InvalidArgument, "modules")
	want(t, set(&learningv1.YearReportModuleSettings{}), codes.InvalidArgument, "modules")
	want(t, set(&learningv1.YearReportModuleSettings{Modules: other, OpeningOne: "{Modul}"}), codes.InvalidArgument, "")
	want(t, set(&learningv1.YearReportModuleSettings{Modules: other, OpeningOne: strings.Repeat("a", 601)}), codes.InvalidArgument, "")
	want(t, set(&learningv1.YearReportModuleSettings{Modules: other, OpeningMany: "{Vorname}: {Module}"}), codes.OK, "")
	if now := s.block(id, "Mathematik").ModuleSettings; now.Modules != other || now.SubjectId != "" || now.OpeningOne != "" {
		t.Errorf("%v", now)
	}
	text := "In {Module}."
	std := s.block(id, "Einstiegssatz")
	_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: std.BlockId, RowVersion: std.RowVersion, Text: &text})
	want(t, err, codes.InvalidArgument, "text:opening_only:{Module}")
	coachToo := learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_COACH
	_, err = s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: s.block(id, "Mathematik").RowVersion, Responsible: &coachToo})
	want(t, err, codes.InvalidArgument, "responsible")
}

// The words of the opening sentences in the four languages, for one module and for several.
func TestModules_languages(t *testing.T) {
	s := newSite(t)
	s.hooks.SetOfferingTexts(&lessons{s: s})
	name, bySubject := "x", learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT
	for i, x := range []struct{ language, one, many, saysOne, saysMany string }{
		{"fr-CH", "{Prénom} a suivi le module {Modules} {Durée}.", "{Prénom} a suivi ces modules : {Modules}.",
			"Mia a suivi le module «Fractions» durant deux époques.", "Mia a suivi ces modules : «Fractions» durant les 1re et 2e époques et «Géométrie» durant la 3e époque."},
		{"it-CH", "{Nome} ha seguito il modulo {Moduli} {Durata}.", "{Nome} ha seguito questi moduli: {Moduli}.",
			"Mia ha seguito il modulo «Frazioni» per due epoche.", "Mia ha seguito questi moduli: «Frazioni» nelle epoche 1ª e 2ª e «Geometria» nella 3ª epoca."},
		{"en", "{First name} attended the module {Modules} {Duration}.", "{First name} attended these modules: {Modules}.",
			"Mia attended the module «Fractions» for two epochs.", "Mia attended these modules: «Fractions» in the 1st and 2nd epochs and «Geometry» in the 3rd epoch."},
	} {
		id := s.create("", []string{"", s.lernwil, s.spielhausen}[i], sentences, x.language)
		must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: s.get(id).Sections[2].SectionId,
			Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_MODULES, Name: &name,
			ModuleSettings: &learningv1.YearReportModuleSettings{Modules: bySubject, SubjectId: s.subject(), OpeningOne: x.one, OpeningMany: x.many}}))(t)
		if b := s.block(id, name); b.Example != x.saysOne || b.ExampleMany != x.saysMany {
			t.Errorf("%s: %q, %q", x.language, b.Example, b.ExampleMany)
		}
	}
}
