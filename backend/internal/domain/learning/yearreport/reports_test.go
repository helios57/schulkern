package yearreport_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

const (
	automatic = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_AUTOMATIC
	open      = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OPEN
	written   = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_WRITTEN
	leftOut   = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OMITTED
	empty     = learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_EMPTY
)

func expect(t *testing.T, f *learningv1.YearReportField, state learningv1.YearReportFieldState, text string) {
	t.Helper()
	if f.State != state || words(f) != text {
		t.Errorf("%s: %v %q, want %v %q", f.Name, f.State, words(f), state, text)
	}
}

// UJ-02.S82: the report reads as it will be printed; the coach picks, edits, leaves out and sets back, and the number of open parts falls.
func TestReport_write(t *testing.T) {
	s := newSite(t)
	s.template()
	const daniel = "Daniel Ryser"
	r := s.mustReport(daniel, s.julia)
	expect(t, find(t, r, "Einstiegssatz"), automatic, "Julia Widmer kam am 15. August 2022 an unsere Schule (Spiel-Schule).")
	if f := find(t, r, "Einstiegssatz"); len(f.Spans) != 8 || !f.Spans[0].Filled || f.Spans[1].Filled {
		t.Errorf("the filled words are not marked: %v", f.Spans)
	}
	expect(t, find(t, r, "Persönlicher Schlusssatz"), empty, "")
	// Nothing is stored before the first save. Five sentences, Gruppencoaching and Beobachtungen are open; the text of the special weeks,
	// which the school has not written, and the optional ones do not count.
	if n := s.number(`SELECT count(*) FROM year_reports`); n != 0 || r.Total != 10 || r.Done != 3 || !r.Whole || r.Form == nil || r.CoachName != daniel {
		t.Fatalf("%d stored, %d of %d, %v", n, r.Done, r.Total, r.Form)
	}
	s.saved(daniel, s.julia, "Interesse", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 1) })
	s.saved(daniel, s.julia, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 1) })
	r = s.mustReport(daniel, s.julia)
	expect(t, find(t, r, "Interesse"), written, "Julia war an vielen Themen interessiert und arbeitete gerne mit.")
	goals := find(t, r, "Ziele")
	expect(t, goals, written, "Sie setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.")
	edited := words(goals) + " Besonders wichtig war ihr das Lesen."
	if err := s.save(daniel, s.julia, goals, write(edited)); err != nil {
		t.Fatal(err)
	}
	s.saved(daniel, s.julia, "Üben", always(leaveOut(true)))
	s.saved(daniel, s.julia, "Schlusssatz", always(write("Es war schön mit Julia.")))
	r = s.mustReport(daniel, s.julia)
	goals = find(t, r, "Ziele")
	expect(t, goals, written, edited)
	if !goals.Adapted || goals.UpdatedByName != daniel || goals.SentenceId == "" || find(t, r, "Interesse").Adapted {
		t.Errorf("%v", goals)
	}
	expect(t, find(t, r, "Üben"), leftOut, "")
	expect(t, find(t, r, "Schlusssatz"), written, "Es war schön mit Julia.")
	if r.Done != 6 || r.Total != 10 {
		t.Errorf("%d of %d", r.Done, r.Total)
	}
	// Back to the text of the school, back to the chosen sentence, and a left-out field back as it was.
	s.saved(daniel, s.julia, "Schlusssatz", always(reset))
	s.saved(daniel, s.julia, "Ziele", always(reset))
	s.saved(daniel, s.julia, "Üben", always(leaveOut(false)))
	r = s.mustReport(daniel, s.julia)
	expect(t, find(t, r, "Schlusssatz"), automatic, "Wir haben Julia gerne durch dieses Schuljahr begleitet.")
	expect(t, find(t, r, "Ziele"), written, "Sie setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.")
	expect(t, find(t, r, "Üben"), open, "")
	// An emptied field: a standard text is not printed, a sentence is open again.
	s.saved(daniel, s.julia, "Schlusssatz", always(write("  ")))
	s.saved(daniel, s.julia, "Ziele", always(write("")))
	r = s.mustReport(daniel, s.julia)
	expect(t, find(t, r, "Schlusssatz"), empty, "")
	expect(t, find(t, r, "Ziele"), open, "")
	if n := s.number(`SELECT count(*) FROM notifications`) + s.number(`SELECT count(*) FROM admin_audit_log WHERE action <> 'SETTINGS_CHANGED'`); n != 0 {
		t.Errorf("%d notices and audit rows of a draft", n)
	}
	// The stored answers and the live events hold no text.
	if n := s.number(`SELECT count(*) FROM processed_commands WHERE position('Lesen' IN encode(response, 'escape')) > 0`) +
		s.number(`SELECT count(*) FROM domain_events WHERE position('Lesen' IN encode(payload, 'escape')) > 0`); n != 0 {
		t.Errorf("%d places hold a text of the report", n)
	}
	if n := s.number(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes @> '{teachers,office}' AND NOT scopes && ARRAY['school']`, yearreport.EventReport); n != 10 {
		t.Errorf("%d live events of ten saves", n)
	}
}

// A template that changes reaches what nobody edited; a removed sentence stays where it was chosen, a removed block brings its texts back
// (UJ-02.E17).
func TestReport_followsTheTemplate(t *testing.T) {
	s := newSite(t)
	id := s.template()
	karin := s.as("Karin Tobler")
	s.saved("Daniel Ryser", s.julia, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 0) })
	s.saved("Daniel Ryser", s.julia, "Üben", always(write("Julia übte gerne.")))
	s.saved("Daniel Ryser", s.levin, "Schlusssatz", always(write("Danke, Levin.")))
	x := s.block(id, "Ziele").Sentences[0]
	must(s.templates.SaveYearReportSentence(karin, &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: key(), SentenceId: x.SentenceId, RowVersion: x.RowVersion, Text: "setzte sich Ziele."}))(t)
	closing := s.block(id, "Schlusssatz")
	must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: closing.BlockId, RowVersion: closing.RowVersion, Text: ptr("Alles Gute, {Vorname}!")}))(t)
	r := s.mustReport("Daniel Ryser", s.julia)
	expect(t, find(t, r, "Ziele"), written, "Sie setzte sich Ziele.")
	expect(t, find(t, r, "Schlusssatz"), automatic, "Alles Gute, Julia!")
	expect(t, find(t, s.mustReport("Daniel Ryser", s.levin), "Schlusssatz"), written, "Danke, Levin.")
	part := func(p learningv1.YearReportPart, x string, back bool) {
		t.Helper()
		if back {
			must(s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: p, Id: x}))(t)
			return
		}
		must(s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: p, Id: x}))(t)
	}
	practice := s.block(id, "Üben")
	if practice.ReportsWithText != 1 {
		t.Errorf("%d reports hold a text", practice.ReportsWithText)
	}
	part(learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE, x.SentenceId, false)
	part(learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK, practice.BlockId, false)
	r = s.mustReport("Daniel Ryser", s.julia)
	goals := find(t, r, "Ziele")
	expect(t, goals, written, "Sie setzte sich Ziele.")
	if len(goals.Choices) != 2 {
		t.Errorf("%d sentences to choose", len(goals.Choices))
	}
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if f.Name == "Üben" {
				t.Error("a removed block is still in the report")
			}
		}
	}
	want(t, s.save("Daniel Ryser", s.julia, &learningv1.YearReportField{Key: &learningv1.YearReportFieldKey{BlockId: practice.BlockId}, RowVersion: 1}, write("x")), codes.InvalidArgument, "field")
	part(learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK, practice.BlockId, true)
	expect(t, find(t, s.mustReport("Daniel Ryser", s.julia), "Üben"), written, "Julia übte gerne.")
	// A text copied from last year that nobody confirmed is in no report; saving it confirms it.
	s.exec(`UPDATE year_report_blocks SET check_text = true WHERE block_id = $1::uuid`, closing.BlockId)
	expect(t, find(t, s.mustReport("Daniel Ryser", s.julia), "Schlusssatz"), empty, "")
	closing = s.block(id, "Schlusssatz")
	must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: closing.BlockId, RowVersion: closing.RowVersion, Text: ptr(closing.Text)}))(t)
	expect(t, find(t, s.mustReport("Daniel Ryser", s.julia), "Schlusssatz"), automatic, "Alles Gute, Julia!")
}

// UJ-02.E80: two first saves at once make one report, of two saves of one field exactly one wins, and two fields never disturb each other;
// a repeated request writes nothing twice.
func TestReport_together(t *testing.T) {
	s := newSite(t)
	s.template()
	r := s.mustReport("Daniel Ryser", s.julia)
	closing, more := find(t, r, "Persönlicher Schlusssatz"), find(t, r, "Weitere Rückmeldungen")
	var wg sync.WaitGroup
	errs := make([]error, 12)
	who := []string{"Daniel Ryser", "Petra Lang"}
	for i := range errs {
		f := closing
		if i >= 8 {
			f = more
		}
		req := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.julia, Key: f.Key}
		write("Text " + key())(req)
		ctx := s.as(who[i%2])
		wg.Go(func() { _, errs[i] = s.reports.SaveYearReportField(ctx, req) })
	}
	wg.Wait()
	for _, part := range [][]error{errs[:8], errs[8:]} {
		ok := 0
		for _, err := range part {
			if err == nil {
				ok++
			} else {
				want(t, err, codes.Aborted, "stale")
			}
		}
		if ok != 1 {
			t.Errorf("%d saves of one field went through", ok)
		}
	}
	if n := s.number(`SELECT count(*) FROM year_reports`); n != 1 {
		t.Errorf("%d reports", n)
	}
	now := find(t, s.mustReport("Daniel Ryser", s.julia), "Persönlicher Schlusssatz")
	req := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.julia, Key: now.Key, RowVersion: now.RowVersion}
	write("Wir wünschen Julia einen guten Start.")(req)
	first := must(s.reports.SaveYearReportField(s.as("Petra Lang"), req))(t)
	again := must(s.reports.SaveYearReportField(s.as("Petra Lang"), req))(t)
	if !proto.Equal(first, again) || first.RowVersion != 2 {
		t.Errorf("%v, then %v", first, again)
	}
	f := find(t, s.mustReport("Daniel Ryser", s.julia), "Persönlicher Schlusssatz")
	if f.RowVersion != 2 || f.UpdatedByName != "Petra Lang" {
		t.Errorf("%v", f)
	}
	want(t, s.save("Daniel Ryser", s.julia, now, write("Julia war uns eine Freude.")), codes.Aborted, "stale")
}

// Acceptance criterion 8: at most 4000 characters in every part, less where the school says so; the stored text stays.
func TestReport_limits(t *testing.T) {
	s := newSite(t)
	s.template()
	for name, most := range map[string]int{"Persönlicher Schlusssatz": 1500, "Schlusssatz": 4000, "Ziele": 4000} {
		s.saved("Daniel Ryser", s.julia, name, always(write(strings.Repeat("ä", most))))
		f := find(t, s.mustReport("Daniel Ryser", s.julia), name)
		err := s.save("Daniel Ryser", s.julia, f, write(strings.Repeat("ä", most+1)))
		want(t, err, codes.InvalidArgument, "too_long:"+map[int]string{1500: "1501:1500", 4000: "4001:4000"}[most])
		if got := words(find(t, s.mustReport("Daniel Ryser", s.julia), name)); len([]rune(got)) != most || int(f.MaxLength) != most {
			t.Errorf("%s: %d characters stand there", name, len([]rune(got)))
		}
	}
	f := find(t, s.mustReport("Daniel Ryser", s.julia), "Interesse")
	want(t, s.save("Daniel Ryser", s.julia, f, func(r *learningv1.SaveYearReportFieldRequest) {
		r.Change = &learningv1.SaveYearReportFieldRequest_SentenceId{SentenceId: key()}
	}), codes.InvalidArgument, "sentence")
	want(t, s.save("Daniel Ryser", s.julia, f, func(*learningv1.SaveYearReportFieldRequest) {}), codes.InvalidArgument, "change")
}

// UJ-02.S83, E95: the pronoun follows the sex and the tick, live and never in an edited text; the coach learns which to check, nobody else
// of the tick. A day that nobody entered is missing, whatever the enrolment says.
func TestReport_facts(t *testing.T) {
	s := newSite(t)
	s.template()
	const daniel = "Daniel Ryser"
	r := s.mustReport(daniel, s.levin)
	opening := find(t, r, "Einstiegssatz")
	expect(t, opening, open, "")
	if !slices.Equal(opening.Missing, []learningv1.YearReportFact{learningv1.YearReportFact_YEAR_REPORT_FACT_ENTERED_ON}) || opening.Responsible != nil {
		t.Errorf("%v", opening)
	}
	// Also a child who came during the year: her enrolment is no answer.
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-11-02', upper(active_period)) WHERE student_id = $1::uuid`, s.emma)
	expect(t, find(t, s.mustReport("Petra Lang", s.emma), "Einstiegssatz"), open, "")
	s.saved(daniel, s.levin, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 1) })
	s.saved(daniel, s.levin, "Verstehen", always(write("Er verstand Neues schnell.")))
	expect(t, find(t, s.mustReport(daniel, s.levin), "Ziele"), written, "Er setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.")
	s.clock.Advance(time.Minute)
	tick := func(who string, on bool) error {
		_, err := s.reports.SetFirstNameForm(s.as(who), &learningv1.SetFirstNameFormRequest{IdempotencyKey: key(), StudentId: s.levin, FirstName: on})
		return err
	}
	for _, who := range []string{"Petra Lang", "Ruth Ammann", "Lukas Meier"} {
		want(t, tick(who, true), codes.PermissionDenied, "tick")
	}
	before := len(s.events())
	if err := tick(daniel, true); err != nil {
		t.Fatal(err)
	}
	if n := count(s.events()[before:], yearreport.EventReport); n != 1 {
		t.Errorf("%d live events of the tick", n)
	}
	r = s.mustReport(daniel, s.levin)
	expect(t, find(t, r, "Ziele"), written, "Levin setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.")
	expect(t, find(t, r, "Verstehen"), written, "Er verstand Neues schnell.")
	if !r.Form.GetFirstName() || r.Form.ToCheck != 1 || r.Form.First.BlockId != find(t, r, "Verstehen").Key.BlockId {
		t.Errorf("%v", r.Form)
	}
	if other := s.mustReport("Petra Lang", s.levin); other.Form != nil {
		t.Errorf("a teacher of the team learns of the tick: %v", other.Form)
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE field = 'report_first_name' AND before_value IS NULL AND after_value = 'CHANGED'`); n != 1 {
		t.Errorf("%d audit rows of the tick", n)
	}
	if sex := s.text(`SELECT sex FROM students WHERE student_id = $1::uuid`, s.levin); sex != "M" {
		t.Errorf("the sex of the statistics is %s", sex)
	}
	// Clicked away the note is gone until something changes again; a text written after the change needs no check.
	see := func(who string) error {
		_, err := s.reports.SeeYearReportFacts(s.as(who), &learningv1.SeeYearReportFactsRequest{IdempotencyKey: key(), StudentId: s.levin})
		return err
	}
	want(t, see("Petra Lang"), codes.PermissionDenied, "year_report")
	if err := see(daniel); err != nil {
		t.Fatal(err)
	}
	if f := s.mustReport(daniel, s.levin).Form; f.ToCheck != 0 {
		t.Errorf("%v", f)
	}
	s.clock.Advance(time.Minute)
	if err := tick("Andrea Brunner", false); err != nil { // the office
		t.Fatal(err)
	}
	if f := s.mustReport(daniel, s.levin).Form; f.ToCheck != 1 || f.GetFirstName() {
		t.Errorf("%v", f)
	}
	s.clock.Advance(time.Minute)
	s.saved(daniel, s.levin, "Verstehen", always(write("Er verstand Neues sehr schnell.")))
	if f := s.mustReport(daniel, s.levin).Form; f.ToCheck != 0 {
		t.Errorf("%v", f)
	}
	want(t, tick(daniel, false), codes.OK, "") // nothing changes
	_, err := s.reports.SetFirstNameForm(s.as("Karin Tobler"), &learningv1.SetFirstNameFormRequest{IdempotencyKey: key(), StudentId: key(), FirstName: true})
	want(t, err, codes.NotFound, "student")
	// Emma has no sex and no day: the overview counts her, and Levin and Dario for the day alone.
	list := must(s.reports.ListYearReports(s.as("Karin Tobler"), &learningv1.ListYearReportsRequest{}))(t)
	missing := map[string][2]bool{}
	for _, m := range list.Missing {
		missing[m.Name] = [2]bool{m.Sex, m.EnteredOn}
	}
	if missing["Levin Kaufmann"] != [2]bool{false, true} || missing["Emma Vogel"] != [2]bool{true, true} || len(missing["Julia Widmer"]) != 2 || missing["Julia Widmer"] != [2]bool{} {
		t.Errorf("%v", missing)
	}
}

// Who reads and writes a draft (PROFILES §3): the team, the coach and her deputy and the school admin all of it, a named person only her
// field with name and class, everyone else nothing (UJ-02.E82, acceptance criterion 9).
func TestReport_rights(t *testing.T) {
	s := newSite(t)
	id := s.template()
	daily := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as("Karin Tobler"), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: daily.BlockId, RowVersion: daily.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid"), s.user("Simon Hunziker")}}}))(t)
	for _, who := range []string{"Daniel Ryser", "Petra Lang", "Ruth Ammann", "Karin Tobler"} {
		if r := s.mustReport(who, s.julia); !r.Whole || len(r.Sections) != 6 {
			t.Errorf("%s: %v", who, r)
		}
	}
	for _, who := range []string{"Claudia Schmid", "Simon Hunziker"} {
		r := s.mustReport(who, s.julia)
		if r.Whole || len(r.Sections) != 1 || len(r.Sections[0].Fields) != 1 || !r.Sections[0].Fields[0].Mine || r.CoachName != "" || r.Form != nil || r.Total != 0 || r.ClassName != "5./6. Klasse" {
			t.Errorf("%s: %v", who, r)
		}
		f := r.Sections[0].Fields[0]
		if err := s.save(who, s.julia, f, write("Julia baute im Garten eine Hütte. "+who)); err != nil {
			t.Error(err)
		}
		want(t, s.save(who, s.julia, find(t, s.mustReport("Daniel Ryser", s.julia), "Ziele"), write("x")), codes.PermissionDenied, "year_report")
	}
	if got := words(find(t, s.mustReport("Daniel Ryser", s.julia), "Beobachtungen aus dem Schulalltag")); got != "Julia baute im Garten eine Hütte. Simon Hunziker" {
		t.Error(got)
	}
	for _, who := range []string{"Lukas Meier", "Miriam Hofer", "Andrea Brunner", "Katrin Widmer", "Mirjam Keller"} {
		_, err := s.report(who, s.julia)
		want(t, err, codes.PermissionDenied, "year_report")
	}
	// A deputy of the coach acts for her during her period only; the tick is hers too.
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_by, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-07,2027-06-12)', $1::uuid, '2027-06-01')`, s.user("Daniel Ryser"), s.user("Lukas Meier"))
	if r := s.mustReport("Lukas Meier", s.julia); !r.Whole || r.Form == nil {
		t.Errorf("the deputy: %v", r)
	}
	_, err := s.report("Lukas Meier", s.emma)
	want(t, err, codes.PermissionDenied, "year_report")
	s.clock.Set(at(2027, time.June, 14))
	_, err = s.report("Lukas Meier", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	// Care staff in the team need the switch of their group.
	tpl := s.get(id)
	team := func(care bool) {
		t.Helper()
		ids := []string{s.user("Claudia Schmid")}
		for _, p := range tpl.Team {
			ids = append(ids, p.UserId)
		}
		must(s.templates.SaveYearReportTeam(s.as("Karin Tobler"), &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Teachers: true, Care: care, UserIds: ids}))(t)
	}
	team(false)
	if r := s.mustReport("Claudia Schmid", s.julia); r.Whole {
		t.Error("care staff read the whole report while their group is off")
	}
	team(true)
	if r := s.mustReport("Claudia Schmid", s.julia); !r.Whole || r.Form != nil {
		t.Errorf("%v", r)
	}
	rows := func(who string) (names []string) {
		for _, r := range must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(t).Reports {
			names = append(names, r.Name)
		}
		return names
	}
	if a, b := rows("Claudia Schmid"), rows("Petra Lang"); len(a) != 9 || len(b) != 9 {
		t.Errorf("the team lists %v and %v", a, b)
	}
	if got := rows("Miriam Hofer"); got != nil {
		t.Errorf("a teacher without a part lists %v", got)
	}
	office := must(s.reports.ListYearReports(s.as("Andrea Brunner"), &learningv1.ListYearReportsRequest{}))(t)
	if len(office.Reports) != 9 || office.Reports[0].CanOpen || len(office.Classes) != 1 || len(office.Sites) != 1 || office.Sites[0].Name != "Lernwil" || len(office.Templates) != 1 {
		t.Errorf("%v", office)
	}
	// A locked account writes nothing: the coach becomes responsible.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE first_name IN ('Claudia', 'Simon')`)
	if f := find(t, s.mustReport("Daniel Ryser", s.julia), "Beobachtungen aus dem Schulalltag"); !slices.Equal(f.Responsible, []string{"Daniel Ryser"}) || !f.Mine {
		t.Errorf("%v", f.Responsible)
	}
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE name = '5./6. Klasse'`)
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, s.julia)
	if f := find(t, s.mustReport("Karin Tobler", s.julia), "Ziele"); !slices.Equal(f.Responsible, []string{"Karin Tobler"}) {
		t.Errorf("%v", f.Responsible)
	}
}

// The most specific template counts; a begun report keeps its own. Before the reports open only the school admin sees them; after the
// school year the coach of the last day writes on, the team no longer (YEAR-REPORT §1, §4, §5).
func TestReport_templateAndDays(t *testing.T) {
	s := newSite(t)
	_, err := s.report("Karin Tobler", s.julia)
	want(t, err, codes.PermissionDenied, "year_report") // no template
	if l := must(s.reports.ListYearReports(s.as("Karin Tobler"), &learningv1.ListYearReportsRequest{}))(t); !l.NoTemplate || l.YearName != "2026/27" {
		t.Errorf("%v", l)
	}
	all := s.create("", "", subjects, "de-CH")
	bySite := s.create("", s.lernwil, subjects, "fr-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03'`)
	if r := s.mustReport("Daniel Ryser", s.julia); r.Language != "fr-CH" || r.SiteName != "Lernwil" {
		t.Errorf("%v", r)
	}
	if r := s.mustReport("Lukas Meier", s.leo); r.Language != "de-CH" || find(t, r, "Einleitung").State != open {
		t.Errorf("%v", r)
	}
	level := s.create(s.level, "", sentences, "en")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03'`)
	if r := s.mustReport("Daniel Ryser", s.julia); r.Language != "en" {
		t.Errorf("%v", r)
	}
	s.saved("Daniel Ryser", s.julia, "Personal closing sentence", always(write("Well done.")))
	both := s.create(s.level, s.lernwil, sentences, "it-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-06-08' WHERE template_id = $1::uuid`, both)
	if r := s.mustReport("Daniel Ryser", s.julia); r.Language != "en" {
		t.Errorf("a begun report left its template: %v", r)
	}
	_, err = s.report("Daniel Ryser", s.levin)
	want(t, err, codes.FailedPrecondition, "not_open")
	if r := s.mustReport("Karin Tobler", s.levin); r.Language != "it-CH" {
		t.Errorf("%v", r)
	}
	list := must(s.reports.ListYearReports(s.as("Daniel Ryser"), &learningv1.ListYearReportsRequest{}))(t)
	early := 0
	for _, r := range list.Reports {
		if r.OpensOn != nil && !r.CanOpen && r.Total == 0 {
			early++
		}
	}
	if len(list.Reports) != 8 || early != 7 || len(list.Templates) != 2 || list.Templates[1].OpensOn.GetDay()+list.Templates[0].OpensOn.GetDay() != 8 {
		t.Errorf("%v", list)
	}
	s.clock.Set(at(2027, time.June, 8))
	if r := s.mustReport("Daniel Ryser", s.levin); r.Language != "it-CH" {
		t.Errorf("%v", r)
	}
	must(s.templates.SaveYearReportTeam(s.as("Karin Tobler"), &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: both, RowVersion: 1, Teachers: true, UserIds: []string{s.user("Ruth Ammann")}}))(t)
	if r := s.mustReport("Ruth Ammann", s.levin); !r.Whole {
		t.Errorf("%v", r)
	}
	// The summer: the year is over, no new one has begun.
	s.clock.Set(at(2027, time.July, 5))
	if r := s.mustReport("Daniel Ryser", s.levin); !r.Whole || r.YearName != "2026/27" {
		t.Errorf("%v", r)
	}
	_, err = s.report("Ruth Ammann", s.levin)
	want(t, err, codes.PermissionDenied, "year_report")
	// The next year: the report of the last one is asked for by its year; the new one has no template.
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.clock.Set(at(2027, time.August, 16))
	_, err = s.report("Daniel Ryser", s.levin)
	want(t, err, codes.PermissionDenied, "year_report")
	year := s.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`)
	if r := must(s.reports.GetYearReport(s.as("Daniel Ryser"), &learningv1.GetYearReportRequest{StudentId: s.levin, AcademicYearId: year}))(t).Report; !r.Whole {
		t.Errorf("%v", r)
	}
	for _, id := range []string{all, bySite, level} {
		if !s.get(id).Past {
			t.Error("a template of the last year is not past")
		}
	}
}

// A child who left: nobody but the coach of her last day has a part in her report, and the list says when she went (YEAR-REPORT §4).
func TestReport_left(t *testing.T) {
	s := newSite(t)
	id := s.template()
	daily := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as("Karin Tobler"), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: daily.BlockId, RowVersion: daily.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid")}}}))(t)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-05-15') WHERE student_id = $1::uuid`, s.julia)
	if r := s.mustReport("Daniel Ryser", s.julia); !r.Whole {
		t.Errorf("%v", r)
	}
	_, err := s.report("Claudia Schmid", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	for _, r := range must(s.reports.ListYearReports(s.as("Daniel Ryser"), &learningv1.ListYearReportsRequest{}))(t).Reports {
		if left := r.LeftOn != nil; left != (r.StudentId == s.julia) || (left && r.LeftOn.Day != 14) {
			t.Errorf("%v", r)
		}
	}
}

func TestReport_badRequests(t *testing.T) {
	s := newSite(t)
	daniel := s.as("Daniel Ryser")
	_, err := s.reports.GetYearReport(daniel, &learningv1.GetYearReportRequest{StudentId: "x"})
	want(t, err, codes.InvalidArgument, "student_id")
	_, err = s.reports.GetYearReport(daniel, &learningv1.GetYearReportRequest{StudentId: s.julia, AcademicYearId: "x"})
	want(t, err, codes.InvalidArgument, "academic_year_id")
	_, err = s.reports.GetYearReport(daniel, &learningv1.GetYearReportRequest{StudentId: s.julia, AcademicYearId: key()})
	want(t, err, codes.PermissionDenied, "year_report")
	_, err = s.reports.ListYearReports(daniel, &learningv1.ListYearReportsRequest{AcademicYearId: "x"})
	want(t, err, codes.InvalidArgument, "academic_year_id")
	_, err = s.reports.SetFirstNameForm(daniel, &learningv1.SetFirstNameFormRequest{StudentId: "x"})
	want(t, err, codes.InvalidArgument, "student_id")
	for _, err := range []error{second(s.reports.GetYearReport(bg, nil)), second(s.reports.ListYearReports(bg, nil)), second(s.reports.SaveYearReportField(bg, nil)),
		second(s.reports.SetFirstNameForm(bg, nil)), second(s.reports.SeeYearReportFacts(bg, nil))} {
		want(t, err, codes.Unauthenticated, "")
	}
}
