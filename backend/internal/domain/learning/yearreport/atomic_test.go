package yearreport_test

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// Every change is one transaction with its audit row, its live event and its answer: when one of them cannot be written, nothing is, and the
// refusal names no table and no text.
func TestCommands_allOrNothing(t *testing.T) {
	s := newSite(t)
	id := s.template()
	karin, daniel := s.as("Karin Tobler"), s.as("Daniel Ryser")
	tpl := s.get(id)
	goals, coaching := s.block(id, "Ziele"), s.block(id, "Gruppencoaching")
	sec, sentence := tpl.Sections[1], goals.Sentences[0]
	if err := s.save("Daniel Ryser", s.levin, find(t, s.mustReport("Daniel Ryser", s.levin), "Verstehen"), write("Er verstand Neues schnell.")); err != nil {
		t.Fatal(err)
	}
	must(s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE,
		Id: goals.Sentences[2].SentenceId}))(t)
	spare := s.create(s.level, "", sentences, "de-CH")
	const (
		done, trail, live = "processed_commands", "admin_audit_log", "domain_events"
		part              = learningv1.YearReportPart_YEAR_REPORT_PART_SECTION
	)
	julia := func() *learningv1.YearReportField { return find(t, s.mustReport("Daniel Ryser", s.julia), "Ziele") }
	commands := []struct {
		name   string
		tables []string
		run    func() error
	}{
		{"create", []string{done, trail, live, "year_report_templates", "year_report_sections", "year_report_blocks", "year_report_sentences"}, func() error {
			return second(s.templates.CreateYearReportTemplate(karin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), Start: sentences, Language: "de-CH"}))
		}},
		{"title and guide", []string{done, trail, live, "year_report_templates"}, func() error {
			return second(s.templates.SaveYearReportTemplate(karin, &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, Title: ptr("Bericht"), RowVersion: tpl.RowVersion}))
		}},
		{"rename a section", []string{done, trail, live, "year_report_sections"}, func() error {
			return second(s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, SectionId: sec.SectionId, Title: "Neu", RowVersion: sec.RowVersion}))
		}},
		{"add a section", []string{done, trail, live, "year_report_sections"}, func() error {
			return second(s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, Title: "Neu"}))
		}},
		{"add a block", []string{done, trail, live, "year_report_blocks"}, func() error {
			return second(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: sec.SectionId,
				Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT, Name: ptr("Neu")}))
		}},
		{"name people", []string{done, trail, live, "year_report_blocks", "year_report_people"}, func() error {
			return second(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: coaching.BlockId, RowVersion: coaching.RowVersion,
				People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid")}}}))
		}},
		{"team", []string{done, trail, live, "year_report_templates", "year_report_team"}, func() error {
			return second(s.templates.SaveYearReportTeam(karin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: tpl.RowVersion, Teachers: true,
				UserIds: []string{s.user("Daniel Ryser")}}))
		}},
		{"move", []string{done, trail, live, "year_report_sections", "year_report_templates"}, func() error {
			return second(s.templates.MoveYearReportPart(karin, &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: sec.SectionId, Up: true, OrderVersion: tpl.OrderVersion}))
		}},
		{"remove", []string{done, trail, live, "year_report_blocks"}, func() error {
			return second(s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id,
				Part: learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK, Id: goals.BlockId}))
		}},
		{"bring back", []string{done, trail, live, "year_report_sentences"}, func() error {
			return second(s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id,
				Part: learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE, Id: goals.Sentences[2].SentenceId}))
		}},
		{"delete", []string{done, trail, live, "year_report_templates", "year_report_sections"}, func() error {
			return second(s.templates.DeleteYearReportTemplate(karin, &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: spare}))
		}},
		{"add sentences", []string{done, trail, live, "year_report_sentences"}, func() error {
			return second(s.templates.AddYearReportSentences(karin, &learningv1.AddYearReportSentencesRequest{IdempotencyKey: key(), BlockId: goals.BlockId, Lines: "lernte gerne."}))
		}},
		{"change a sentence", []string{done, trail, live, "year_report_sentences"}, func() error {
			return second(s.templates.SaveYearReportSentence(karin, &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: key(), SentenceId: sentence.SentenceId, RowVersion: sentence.RowVersion, Text: "lernte."}))
		}},
		{"the first field of a report", []string{done, live, "year_reports", "year_report_fields"}, func() error {
			return s.save("Daniel Ryser", s.julia, julia(), write("Sie lernte."))
		}},
		{"the tick", []string{done, trail, live, "students", "year_reports"}, func() error {
			return second(s.reports.SetFirstNameForm(daniel, &learningv1.SetFirstNameFormRequest{IdempotencyKey: key(), StudentId: s.levin, FirstName: true}))
		}},
		{"checked", []string{done, live, "year_reports"}, func() error {
			return second(s.reports.SeeYearReportFacts(daniel, &learningv1.SeeYearReportFactsRequest{IdempotencyKey: key(), StudentId: s.levin}))
		}},
	}
	// What stands in the tables; the counters of a write that is undone are part of it.
	state := func() string {
		all := ""
		for _, table := range []string{"year_report_templates", "year_report_sections", "year_report_blocks", "year_report_sentences", "year_report_people", "year_report_team", "year_reports",
			"year_report_fields", "processed_commands", "admin_audit_log", "domain_events", "students"} {
			all += s.text(`SELECT coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM ` + table + ` x`)
		}
		return all
	}
	s.exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'a secret of the table %', TG_TABLE_NAME; END $$`)
	before := state()
	for _, c := range commands {
		for _, table := range c.tables {
			s.exec(`CREATE TRIGGER refuse BEFORE INSERT OR UPDATE OR DELETE ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION refuse()`)
			if err := c.run(); status.Code(err) != codes.Internal || strings.Contains(err.Error(), "secret") {
				t.Errorf("%s without %s: %v", c.name, table, err)
			}
			s.exec(`DROP TRIGGER refuse ON ` + table)
		}
	}
	if state() != before {
		t.Error("a command that failed left something behind")
	}
}

// The same for finishing, correcting, moving the day and printing: a family is never told about a version that is not there.
func TestFinish_allOrNothing(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	for _, x := range []string{s.julia, s.levin, s.emma} {
		s.writeAll(admin, x)
	}
	for _, x := range []string{s.levin, s.emma} {
		want(t, s.finish(admin, x, ""), codes.OK, "")
	}
	s.exec(`UPDATE year_report_templates SET visible_from = NULL`)
	sum, version := s.preview(coach, s.julia).ContentSha256, s.get(id).RowVersion
	const done, trail, live = "processed_commands", "admin_audit_log", "domain_events"
	day := func(d *learningv1.YearReportDay) func() error {
		return func() error {
			return second(s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: version, VisibleFrom: d, TellFamilies: true}))
		}
	}
	state := func() string {
		all := ""
		for _, table := range []string{"year_report_templates", "year_reports", "year_report_fields", "year_report_versions", "year_report_prints", "notifications", "background_jobs", done, trail, live} {
			all += s.text(`SELECT coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM ` + table + ` x`)
		}
		return all
	}
	s.exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'a secret of the table %', TG_TABLE_NAME; END $$`)
	before := state()
	for _, c := range []struct {
		name   string
		tables []string
		run    func() error
	}{
		{"finish", []string{done, trail, live, "year_reports", "year_report_versions", "notifications"}, func() error { return s.finishAs(coach, s.julia, sum, "") }},
		{"correct", []string{done, trail, live, "year_reports", "year_report_versions", "year_report_fields"}, func() error { return s.correct(admin, s.levin) }},
		{"another day", []string{done, trail, live, "year_report_versions", "background_jobs"}, day(&learningv1.YearReportDay{Day: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 2}})},
		{"today", []string{done, trail, live, "year_report_versions", "notifications"}, day(&learningv1.YearReportDay{Day: &commonv1.LocalDate{Year: 2027, Month: 6, Day: 7}})},
		{"print", []string{done, "year_report_prints", "background_jobs"}, func() error { return second(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{})) }},
	} {
		for _, table := range c.tables {
			s.exec(`CREATE TRIGGER a_refuse BEFORE INSERT OR UPDATE OR DELETE ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION refuse()`)
			if err := c.run(); status.Code(err) != codes.Internal || strings.Contains(err.Error(), "secret") {
				t.Errorf("%s without %s: %v", c.name, table, err)
			}
			s.exec(`DROP TRIGGER a_refuse ON ` + table)
		}
	}
	if state() != before {
		t.Error("a command that failed left something behind")
	}
	// The job of the day: nobody is told by half, and it runs again.
	s.clock.Set(at(2027, time.June, 30))
	s.exec(`CREATE TRIGGER a_refuse BEFORE UPDATE ON year_report_versions FOR EACH ROW EXECUTE FUNCTION refuse()`)
	if err := s.reports.RunVisible(bg, jobs.Job{}); jobs.Class(err) != "database" {
		t.Errorf("the job: %v", err)
	}
	equal(t, "after the job failed", s.notices("Nicole Kaufmann"))
	s.exec(`DROP TRIGGER a_refuse ON year_report_versions`)
	s.runVisible()
	equal(t, "after it ran again", s.notices("Nicole Kaufmann"), "ready")
}
