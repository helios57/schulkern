package yearreport_test

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/events"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	partSection  = learningv1.YearReportPart_YEAR_REPORT_PART_SECTION
	partBlock    = learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK
	partSentence = learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE
)

func (s *site) tick(who string) error {
	_, err := s.reports.SetFirstNameForm(s.as(who), &learningv1.SetFirstNameFormRequest{IdempotencyKey: key(), StudentId: s.julia, FirstName: true})
	return err
}

// The coach changes in the middle of the year: the new one writes and sees how the texts speak of the child, the former one no longer does
// (REQ-CUST-GOV-046), also not when the enrolment itself goes on as a second one.
func TestReport_coachChanges(t *testing.T) {
	for name, change := range map[string]string{
		"the coach of the enrolment": `UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`,
		"a second enrolment": `WITH old AS (UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-19') WHERE student_id = $1::uuid RETURNING *)
			INSERT INTO student_enrollments (student_id, class_id, grade, active_period, coach_user_id) SELECT student_id, class_id, grade, '[2027-04-19,2027-07-03)', $2::uuid FROM old`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			s.template()
			// Without the team, so only the coach has a part.
			s.exec(`DELETE FROM year_report_team`)
			s.saved("Daniel Ryser", s.julia, "Persönlicher Schlusssatz", always(write("Gut gemacht.")))
			if r := s.mustReport("Daniel Ryser", s.julia); r.Form == nil || r.Form.FirstName == nil {
				t.Fatal("the coach does not see the tick")
			}
			s.exec(change, s.julia, s.user("Lukas Meier"))
			r := s.mustReport("Lukas Meier", s.julia)
			if r.Form == nil || !r.Whole || r.CoachName != "Lukas Meier" || words(find(t, r, "Persönlicher Schlusssatz")) != "Gut gemacht." {
				t.Errorf("the new coach: %v", r)
			}
			_, err := s.report("Daniel Ryser", s.julia)
			want(t, err, codes.PermissionDenied, "year_report")
			want(t, s.tick("Daniel Ryser"), codes.PermissionDenied, "tick")
			want(t, s.tick("Lukas Meier"), codes.OK, "")
		})
	}
}

// The report of last year stays with the coach of that year, who writes on in it; how today's texts speak of the child is no longer hers. The
// open report of last year follows a change of the name live, too.
func TestReport_formerCoach(t *testing.T) {
	s := newSite(t)
	s.template()
	s.saved("Daniel Ryser", s.julia, "Persönlicher Schlusssatz", always(write("Gut gemacht.")))
	old := s.text(`SELECT academic_year_id::text FROM academic_years`)
	last := func(who string) *learningv1.YearReport {
		t.Helper()
		return must(s.reports.GetYearReport(s.as(who), &learningv1.GetYearReportRequest{StudentId: s.julia, AcademicYearId: old}))(t).Report
	}
	// The summer after the year: he is still her coach.
	s.clock.Set(at(2027, time.July, 20))
	if r := last("Daniel Ryser"); r.Form == nil || r.Form.FirstName == nil {
		t.Error("in the summer the coach does not see the tick")
	}
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	s.exec(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'OS 9', $1::uuid FROM academic_years WHERE name = '2027/28'`, s.user("Lukas Meier"))
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 9, '[2027-08-16,2028-07-08)' FROM classes WHERE name = 'OS 9'`, s.julia)
	s.clock.Set(at(2027, time.August, 20))
	if r := last("Daniel Ryser"); r.Form == nil || r.Form.FirstName != nil || !r.Whole {
		t.Errorf("the former coach: form %v, whole %t", r.Form, r.Whole)
	}
	if r := last("Karin Tobler"); r.Form == nil || r.Form.FirstName == nil {
		t.Error("the school admin does not see the tick")
	}
	want(t, s.tick("Daniel Ryser"), codes.PermissionDenied, "tick")
	before := len(s.events())
	want(t, s.tick("Lukas Meier"), codes.OK, "")
	if n := s.number(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.learning.v1.YearReportChanged' AND entity_id = $1::uuid AND payload LIKE convert_to('%' || $2 || '%', 'UTF8')`, s.julia, old); n < 2 {
		t.Errorf("the open report of last year was not told (%d events of it, %d in all)", n, len(s.events())-before)
	}
	// Which of his texts to check he learns all the same, and clicks the note away.
	if f := last("Daniel Ryser").Form; f.ToCheck != 1 || f.FirstName != nil {
		t.Errorf("the former coach after a change of the form: %v", f)
	}
	must(s.reports.SeeYearReportFacts(s.as("Daniel Ryser"), &learningv1.SeeYearReportFactsRequest{IdempotencyKey: key(), StudentId: s.julia, AcademicYearId: old}))(t)
	if f := last("Daniel Ryser").Form; f.ToCheck != 0 {
		t.Errorf("the note stays: %v", f)
	}
}

// Whoever may write something finds the report in the list, with how much of it is hers, before the reports open with the day (finding of the
// review; PROFILES §3, *Year report, a draft*).
func TestList_everybodyWhoWrites(t *testing.T) {
	s := newSite(t)
	id := s.template()
	daily := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as("Karin Tobler"), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: daily.BlockId, RowVersion: daily.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid")}}}))(t)
	list := func(who string) *learningv1.ListYearReportsResponse {
		t.Helper()
		return must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(t)
	}
	l := list("Claudia Schmid")
	if len(l.Reports) != 9 || !l.Reports[0].CanOpen || l.Reports[0].Total != 1 || l.Reports[0].Done != 0 || l.Reports[0].OpensOn != nil || l.Missing != nil || l.Reports[0].CoachName != "" {
		t.Errorf("care staff with one field: %v", l)
	}
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-06-20'`)
	for _, who := range []string{"Claudia Schmid", "Daniel Ryser"} {
		if l := list(who); len(l.Reports) != 9 || l.Reports[0].CanOpen || l.Reports[0].Total != 0 || l.Reports[0].OpensOn.GetDay() != 20 || len(l.Templates) != 1 {
			t.Errorf("%s before the reports open: %v", who, l)
		}
	}
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03'`)
	// A secretary who is care staff too and in the team opens them; another one does not.
	s.exec(`UPDATE users SET roles = roles | (SELECT roles FROM users WHERE first_name = 'Claudia') WHERE first_name = 'Andrea'`)
	if l := list("Andrea Brunner"); l.Reports[0].CanOpen {
		t.Error("the secretary opens a report without a part in it")
	}
	s.exec(`UPDATE year_report_templates SET team_care = true`)
	s.exec(`INSERT INTO year_report_team (template_id, user_id) VALUES ($1::uuid, $2::uuid)`, id, s.user("Andrea Brunner"))
	if l := list("Andrea Brunner"); !l.Reports[0].CanOpen || l.Reports[0].Total != 10 {
		t.Errorf("the secretary in the team: %v", l.Reports[0])
	}
}

// A section goes with its archived blocks and comes back with them and their texts; what comes back stands at the end of its list.
func TestTemplate_restore(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	run := func(restore bool, part learningv1.YearReportPart, x string) error {
		if restore {
			_, err := s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x})
			return err
		}
		_, err := s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x})
		return err
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const text = "Julia baute eine Hütte."
	s.saved("Daniel Ryser", s.julia, "Beobachtungen aus dem Schulalltag", always(write(text)))
	i := slices.IndexFunc(s.get(id).Sections, func(x *learningv1.YearReportSection) bool { return x.Title == "Entwicklung im Schulalltag" })
	sec := s.get(id).Sections[i]
	for _, b := range sec.Blocks {
		ok(run(false, partBlock, b.BlockId))
	}
	ok(run(false, partSection, sec.SectionId))
	tpl := s.get(id)
	if last := tpl.Sections[len(tpl.Sections)-1]; last.SectionId != sec.SectionId || !last.Archived || len(last.Blocks) != 2 {
		t.Fatalf("the archived section: %v", last)
	}
	if r := s.mustReport("Daniel Ryser", s.julia); slices.ContainsFunc(r.Sections, func(c *learningv1.YearReportChapter) bool { return c.Title == sec.Title }) {
		t.Error("an archived section stands in a report")
	}
	daily := s.block(id, "Beobachtungen aus dem Schulalltag")
	want(t, run(true, partBlock, daily.BlockId), codes.FailedPrecondition, "section_archived")
	ok(run(true, partSection, sec.SectionId))
	ok(run(true, partBlock, daily.BlockId))
	tpl = s.get(id)
	if last := tpl.Sections[len(tpl.Sections)-1]; last.SectionId != sec.SectionId || last.Archived {
		t.Errorf("the section came back as %q", titles(tpl))
	}
	if got := words(find(t, s.mustReport("Daniel Ryser", s.julia), "Beobachtungen aus dem Schulalltag")); got != text {
		t.Errorf("the text came back as %q", got)
	}
	// A sentence that comes back stands behind those that were moved meanwhile.
	goals := s.block(id, "Ziele")
	ok(run(false, partSentence, goals.Sentences[0].SentenceId))
	must(s.templates.MoveYearReportPart(karin, &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partSentence, Id: goals.Sentences[2].SentenceId, Up: true,
		OrderVersion: s.get(id).OrderVersion}))(t)
	ok(run(true, partSentence, goals.Sentences[0].SentenceId))
	got := s.block(id, "Ziele").Sentences
	if got[0].SentenceId != goals.Sentences[2].SentenceId || got[1].SentenceId != goals.Sentences[1].SentenceId || got[2].SentenceId != goals.Sentences[0].SentenceId {
		t.Errorf("%v", got)
	}
}

// A template goes while no report uses it, also one of an earlier year; afterwards its level and site can go too.
func TestTemplate_delete(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	remove := func() error {
		_, err := s.templates.DeleteYearReportTemplate(karin, &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id})
		return err
	}
	s.saved("Daniel Ryser", s.julia, "Persönlicher Schlusssatz", always(write("Gut gemacht.")))
	if n := s.get(id).Reports; n != 1 {
		t.Errorf("%d reports", n)
	}
	want(t, remove(), codes.FailedPrecondition, "reports:1")
	s.exec(`DELETE FROM year_reports`)
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	s.clock.Set(at(2027, time.August, 20))
	want(t, remove(), codes.OK, "")
	want(t, remove(), codes.NotFound, "template")
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE field = 'year_report:deleted:Mittelstufe · Lernwil' AND before_value = 'Jahresbericht'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, s.level)
	_, err := s.templates.DeleteYearReportTemplate(karin, &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: "x"})
	want(t, err, codes.InvalidArgument, "template_id")
	_, err = s.templates.DeleteYearReportTemplate(bg, nil)
	want(t, err, codes.Unauthenticated, "")
}

// Two people of one name are two people: one takes the place of the other in the team and at a block.
func TestTemplate_twoOfOneName(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	simon, petra := s.user("Simon Hunziker"), s.user("Petra Lang")
	s.exec(`UPDATE users SET first_name = 'Petra', last_name = 'Lang' WHERE user_id = $1::uuid`, simon)
	tpl := s.get(id)
	var team []string
	for _, p := range tpl.Team {
		if p.UserId != petra {
			team = append(team, p.UserId)
		}
	}
	must(s.templates.SaveYearReportTeam(karin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: tpl.RowVersion, Teachers: true, UserIds: append(team, simon)}))(t)
	if n := s.number(`SELECT count(*) FROM year_report_team WHERE user_id = $1::uuid`, simon); n != 1 {
		t.Error("the team kept the other Petra Lang")
	}
	name := func(who string) {
		t.Helper()
		b := s.block(id, "Gruppencoaching")
		must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, People: &learningv1.YearReportPeopleList{UserIds: []string{who}}}))(t)
		if got := s.block(id, "Gruppencoaching").People; len(got) != 1 || got[0].UserId != who {
			t.Errorf("%v", got)
		}
	}
	name(petra)
	name(simon)
}

// The page shows all three forms: for a girl, a boy, and with the first name (UJ-02.S81).
func TestTemplate_threeExamples(t *testing.T) {
	s := newSite(t)
	id := s.create(s.level, "", sentences, "de-CH")
	b := s.block(id, "Ziele")
	lines := must(s.templates.CheckYearReportSentences(s.as("Karin Tobler"), &learningv1.CheckYearReportSentencesRequest{BlockId: b.BlockId, Lines: "erreichte {ihre/seine/die} Ziele.\nmit {ihre/seine/Vornames} Hilfe\nmit {ihr/ihm/{Vorname}}"}))(t).Lines
	if l := lines[0]; l.Example != "Sie erreichte ihre Ziele." || !slices.Equal(l.OtherExamples, []string{"Er erreichte seine Ziele.", "Mia erreichte die Ziele."}) {
		t.Errorf("%v", l)
	}
	if p := lines[1].Problem; p != "first_word:{ihre/seine/Vornames}:Vorname:{ihre/seine/die}" {
		t.Errorf("%q", p)
	}
	if p := lines[2].Problem; p != "first_word:{ihr/ihm/}:Vorname:{ihre/seine/die}" {
		t.Errorf("%q", p)
	}
	if x := b.Sentences[0]; len(x.OtherExamples) != 2 {
		t.Errorf("%v", x)
	}
	if x := s.block(id, "Interesse").Sentences[0]; x.OtherExamples != nil {
		t.Errorf("a text that is the same for all has other examples: %v", x.OtherExamples)
	}
}

// A sentence comes back only while the list has room; a part nobody knows answers NOT_FOUND and never breaks the call.
func TestTemplate_restoreLimits(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	goals := s.block(id, "Ziele")
	first := goals.Sentences[0].SentenceId
	must(s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partSentence, Id: first}))(t)
	s.exec(`INSERT INTO year_report_sentences (block_id, position, text, updated_at) SELECT $1::uuid, 100 + n, 'Satz ' || n, now() FROM generate_series(1, 58) n`, goals.BlockId)
	restore := func(part learningv1.YearReportPart, x string) error {
		_, err := s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x})
		return err
	}
	want(t, restore(partSentence, first), codes.FailedPrecondition, "too_many")
	s.exec(`DELETE FROM year_report_sentences WHERE text = 'Satz 1'`)
	want(t, restore(partSentence, first), codes.OK, "")
	for part, what := range map[learningv1.YearReportPart]string{partSection: "section", partBlock: "block", partSentence: "sentence"} {
		want(t, restore(part, key()), codes.NotFound, what)
		_, err := s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: key()})
		want(t, err, codes.NotFound, what)
	}
	// A block of a kind that this build does not know yet is none to change, and no reason to fall over.
	s.exec(`UPDATE year_report_blocks SET kind = 'RUNNING_TEXT', max_length = 4000 WHERE block_id = $1::uuid`, s.block(id, "Gruppencoaching").BlockId)
	unknown := s.text(`SELECT block_id::text FROM year_report_blocks WHERE kind = 'RUNNING_TEXT'`)
	want(t, restore(partBlock, unknown), codes.NotFound, "block")
}

// Somebody takes a section out while another one adds a block to it: whoever comes second is refused, no block hides in an archived section.
func TestTemplate_sectionGoesMeanwhile(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	made := must(s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, Title: "Neu"}))(t).SectionId
	held, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback(bg)
	if _, err := held.Exec(bg, `SELECT 1 FROM year_report_templates WHERE template_id = $1::uuid FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := held.Exec(bg, `UPDATE year_report_sections SET archived_at = now() WHERE section_id = $1::uuid`, made); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		_, err := s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: made, Name: ptr("Text"),
			Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT})
		done <- err
	}()
	testfx.Eventually(t, "the second change waits for the lock", func() bool {
		return s.number(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	})
	if err := held.Commit(bg); err != nil {
		t.Fatal(err)
	}
	want(t, <-done, codes.NotFound, "section")
}

// A template is deleted while somebody begins the first report with it: one of the two wins, and what is left fits together.
func TestTemplate_deletedWhileAReportBegins(t *testing.T) {
	s := newSite(t)
	daniel, karin := s.as("Daniel Ryser"), s.as("Karin Tobler")
	for round := range 8 {
		id := s.template()
		f := find(t, s.mustReport("Daniel Ryser", s.julia), "Persönlicher Schlusssatz")
		start, saved, deleted := make(chan struct{}), make(chan error), make(chan error)
		go func() {
			<-start
			_, err := s.reports.SaveYearReportField(daniel, &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.julia, Key: f.Key,
				Change: &learningv1.SaveYearReportFieldRequest_Text{Text: "Gut gemacht."}})
			saved <- err
		}()
		go func() {
			<-start
			_, err := s.templates.DeleteYearReportTemplate(karin, &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id})
			deleted <- err
		}()
		close(start)
		save, remove := <-saved, <-deleted
		templates, reports := s.number(`SELECT count(*) FROM year_report_templates`), s.number(`SELECT count(*) FROM year_reports`)
		switch {
		case save == nil && remove != nil:
			if templates != 1 || reports != 1 || (status.Code(remove) != codes.FailedPrecondition && status.Code(remove) != codes.Aborted) {
				t.Errorf("round %d, the report won: %d templates, %d reports, %v", round, templates, reports, remove)
			}
		case save != nil && remove == nil:
			if c := status.Code(save); templates != 0 || reports != 0 || (c != codes.Aborted && c != codes.PermissionDenied) {
				t.Errorf("round %d, the deletion won: %d templates, %d reports, %v", round, templates, reports, save)
			}
		default:
			t.Errorf("round %d: save %v, delete %v", round, save, remove)
		}
		s.exec(`DELETE FROM year_reports`)
		s.exec(`DELETE FROM year_report_templates`)
	}
}

// Whoever is taken out of a team, or from a field, has the report open maybe: her page learns of it.
func TestTemplate_tellsTheFormerTeam(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.template()
	told := func(who string) int {
		return s.number(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.learning.v1.YearReportTemplateChanged' AND $1 = ANY(scopes)`, events.UserScope(s.user(who)))
	}
	tpl := s.get(id)
	before := told("Ruth Ammann")
	must(s.templates.SaveYearReportTeam(karin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: tpl.RowVersion, Teachers: true, UserIds: []string{s.user("Daniel Ryser")}}))(t)
	if n := told("Ruth Ammann"); n != before+1 {
		t.Errorf("Ruth Ammann, taken out of the team, was told %d times", n-before)
	}
	people := func(ids ...string) {
		t.Helper()
		b := s.block(id, "Gruppencoaching")
		must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, People: &learningv1.YearReportPeopleList{UserIds: ids}}))(t)
	}
	people(s.user("Claudia Schmid"))
	before = told("Claudia Schmid")
	people()
	if n := told("Claudia Schmid"); n != before+1 {
		t.Errorf("Claudia Schmid, no longer named for the field, was told %d times", n-before)
	}
}
