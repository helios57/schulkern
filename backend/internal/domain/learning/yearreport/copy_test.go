package yearreport_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The next school year (slice 6B.9; UJ-02.E89, E91, E92): a template that comes along, its days on the same weekday (slice 9B.51), a child who left, and the reports that
// wait over the summer.

// nextYear makes the school year 2027/28 with a class for a child and its coach, and goes to the day.
func (s *site) nextYear(day time.Time, student, coachName string) {
	s.t.Helper()
	s.exec(`INSERT INTO academic_years (name, period, released_at) SELECT '2027/28', '[2027-08-02,2028-07-01)', '2026-08-17' WHERE NOT EXISTS (SELECT 1 FROM academic_years WHERE name = '2027/28')`)
	s.exec(`INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id) SELECT academic_year_id, 'Neue Klasse', $1::uuid, $2::uuid FROM academic_years WHERE name = '2027/28'`, s.lernwil, s.user(coachName))
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period, coach_user_id)
		SELECT $1::uuid, (SELECT class_id FROM classes WHERE name = 'Neue Klasse'), 8, period, $2::uuid FROM academic_years WHERE name = '2027/28'`, student, s.user(coachName))
	s.clock.Set(day)
}

func (s *site) copy(from, site string) (string, error) {
	out, err := s.templates.CreateYearReportTemplate(s.as(admin), &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), LevelId: s.level, SiteId: site, CopyFrom: from})
	return out.GetTemplateId(), err
}

func TestCopy(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(maths, "Algebra", []int{1}, inSubject(s.subject(), ""))}
	s.nameClaudia(id)
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) {
		r.Stages[1].Name, r.RemindDays = "Schreiben", 5
		r.Dated = &learningv1.YearReportDate{Day: on(at(2027, time.July, 9)), MonthOnly: true}
	}), codes.OK, "")
	want(t, s.signs(id, signsLeadership, "für das Team"), codes.OK, "")
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-07-05' WHERE template_id = $1::uuid`, id)
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	must(s.suggest(id, &learningv1.SaveYearReportTextSuggestionRequest{Title: "Garten", Text: "Im Garten pflanzte {Vorname}."}))(t)
	gone := s.block(id, "Üben")
	must(s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partBlock, Id: gone.BlockId}))(t)
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	s.nextYear(at(2028, time.April, 10), s.julia, petra)
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user("Claudia Schmid"))

	_, err := s.copy(s.year(), s.lernwil)
	want(t, err, codes.InvalidArgument, "copy_from")
	_, err = s.copy("x", s.lernwil)
	want(t, err, codes.InvalidArgument, "copy_from")
	next := must(s.copy(id, s.lernwil))(t)
	_, err = s.copy(id, s.lernwil)
	want(t, err, codes.AlreadyExists, "template")

	was, is := s.get(id), s.get(next)
	if is.YearName != "2027/28" || is.CopiedFromYear != "2026/27" || is.Title != was.Title || is.Guide != was.Guide || is.RemindDays != 5 || is.Stages[1].Name != "Schreiben" || !is.TeamTeachers ||
		len(is.Team) != len(was.Team) || iso(is.VisibleFrom) != "2028-07-03" || iso(is.OpensOn) != "2028-05-01" || is.Signer != signsLeadership || is.SignLine != "für das Team" || is.Past || !was.Past {
		t.Errorf("the copy: %v", is)
	}
	// 52 weeks on, as the dates of the school year move; a month stays that month.
	for i, day := range []string{"2028-05-29", "2028-06-12", "2028-06-19", "2028-06-26"} {
		if got := iso(is.Stages[i].DueOn); got != day {
			t.Errorf("stage %d is due on %s, not %s", i+1, got, day)
		}
	}
	if iso(is.Dated.GetDay()) != "2028-07-01" || !is.Dated.GetMonthOnly() {
		t.Errorf("the date of the reports: %v", is.Dated)
	}
	if n := s.number(`SELECT count(*) FROM background_jobs WHERE kind = 'learning.year_report_reminder' AND convert_from(payload, 'UTF8') LIKE $1 || ':%'`, next); n != 4 {
		t.Errorf("%d reminders of the copy are planned", n)
	}
	names := func(tpl *learningv1.YearReportTemplate) (out []string) {
		for _, sec := range tpl.Sections {
			for _, b := range sec.Blocks {
				if !b.Archived {
					out = append(out, sec.Title+": "+b.Name)
				}
			}
		}
		return out
	}
	equal(t, "the blocks", names(is), names(was)...)
	if slices.ContainsFunc(names(is), func(n string) bool { return n == "Lernen und Arbeiten: Üben" }) {
		t.Error("a block that was taken out came along")
	}
	for _, sec := range is.Sections {
		for _, b := range sec.Blocks {
			if b.CheckText != (b.Text != "") {
				t.Errorf("%s: %q, to check %t", b.Name, b.Text, b.CheckText)
			}
		}
	}
	if b := s.block(next, "Beobachtungen aus dem Schulalltag"); len(b.People) != 1 || b.People[0].Active {
		t.Errorf("who left is not marked: %v", b.People)
	}
	if a, b := s.block(id, "Interesse"), s.block(next, "Interesse"); len(a.Sentences) != len(b.Sentences) || a.Sentences[0].Text != b.Sentences[0].Text {
		t.Errorf("the sentences: %v", b.Sentences)
	}
	if len(is.Suggestions) != 1 || !is.Suggestions[0].Draft {
		t.Errorf("the suggestions: %v", is.Suggestions)
	}
	if len(is.Pairs) != 1 || is.Pairs[0].CoachName != petra {
		t.Errorf("the pairs are those of the coaches now: %v", is.Pairs)
	}
	if n := s.number(`SELECT count(*) FROM year_report_readers WHERE template_id = $1::uuid`, next); n != 2 {
		t.Errorf("%d pairs came along", n)
	}
	// Nothing of last year stands in a report before the school admin has confirmed it.
	s.exec(`UPDATE year_report_templates SET opens_on = '2028-04-01' WHERE template_id = $1::uuid`, next)
	closing := s.block(next, "Schlusssatz")
	if f := find(t, s.mustReport(admin, s.julia), "Schlusssatz"); f.State != stateEmpty || words(f) != "" {
		t.Errorf("not confirmed: %v", f)
	}
	must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: closing.BlockId, RowVersion: closing.RowVersion, Text: &closing.Text}))(t)
	if f := find(t, s.mustReport(admin, s.julia), "Schlusssatz"); f.State != stateAutomatic {
		t.Errorf("confirmed: %v", f)
	}
	// The template of last year only to read, and the report of last year for the new coach and every teacher, not for care staff.
	b := s.block(id, "Schlusssatz")
	_, err = s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, Name: ptr("X")})
	want(t, err, codes.FailedPrecondition, "past_year")
	for _, who := range []string{petra, "Simon Hunziker", "Andrea Brunner"} {
		list := must(s.reports.ListStudentYearReports(s.as(who), &learningv1.ListStudentYearReportsRequest{StudentId: s.julia}))(t).Reports
		if len(list) != 1 || list[0].YearName != "2026/27" || list[0].Title != "Jahresbericht" || iso(list[0].FinishedOn) != "2027-06-07" {
			t.Errorf("%s: %v", who, list)
		}
	}
	for _, who := range []string{"Claudia Schmid", "Katrin Widmer"} {
		_, err := s.reports.ListStudentYearReports(s.as(who), &learningv1.ListStudentYearReportsRequest{StudentId: s.julia})
		want(t, err, codes.PermissionDenied, "year_report")
	}
	_, err = s.reports.ListStudentYearReports(s.as(petra), &learningv1.ListStudentYearReportsRequest{StudentId: "x"})
	want(t, err, codes.InvalidArgument, "student_id")
}

// Over the change of the school year (UJ-02.E92): the coach of its last day writes and finishes, the new one only reads what is finished.
func TestSummer(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.timeline(id, nil), codes.OK, "")
	year := s.year()
	s.clock.Set(at(2027, time.July, 30))
	get := func(who string) error {
		_, err := s.reports.GetYearReport(s.as(who), &learningv1.GetYearReportRequest{StudentId: s.emma, AcademicYearId: year})
		return err
	}
	want(t, get(petra), codes.OK, "")
	s.nextYear(at(2027, time.August, 16), s.emma, coach)
	want(t, get(petra), codes.OK, "")
	want(t, get(coach), codes.PermissionDenied, "year_report")
	if got := s.open(petra).Earlier; len(got) != 1 || got[0].StudentId != s.emma {
		t.Errorf("what Petra Lang still has: %v", got)
	}
	if got := s.open(coach).Earlier; slices.ContainsFunc(got, func(c *learningv1.YearReportCoachee) bool { return c.StudentId == s.emma }) {
		t.Error("the new coach is asked for last year's report")
	}
	r := must(s.reports.GetYearReport(s.as(petra), &learningv1.GetYearReportRequest{StudentId: s.emma, AcademicYearId: year}))(t).Report
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if f.State == stateOpen && len(f.Choices) > 0 {
				req := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.emma, AcademicYearId: year, Key: f.Key, RowVersion: f.RowVersion}
				pick(f, 0)(req)
				must(s.reports.SaveYearReportField(s.as(petra), req))(t)
			}
		}
	}
	finish := func(who string) error {
		p, err := s.reports.PreviewYearReport(s.as(who), &learningv1.PreviewYearReportRequest{StudentId: s.emma, AcademicYearId: year})
		if err != nil {
			return err
		}
		_, err = s.reports.FinishYearReport(s.as(who), &learningv1.FinishYearReportRequest{IdempotencyKey: key(), StudentId: s.emma, AcademicYearId: year, ContentSha256: p.ContentSha256,
			VisibleFrom: p.VisibleFrom, OverrideReason: "Im Sommer fertig."})
		return err
	}
	want(t, finish(coach), codes.PermissionDenied, "year_report")
	want(t, finish(petra), codes.OK, "")
	want(t, get(coach), codes.OK, "")
	if got := s.open(petra).Earlier; len(got) != 0 {
		t.Errorf("after finishing: %v", got)
	}
}

// Every change of the timeline, the pairs, the reading and the copy is one transaction too (TestCommands_allOrNothing), and so are the notices of the days.
func TestReading_allOrNothing(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.nameClaudia(id)
	must(s.suggest(id, &learningv1.SaveYearReportTextSuggestionRequest{Title: "Garten", Text: "Im Garten."}))(t)
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	want(t, s.timeline(id, nil), codes.OK, "")
	want(t, s.handOn(coach, s.levin), codes.OK, "")
	section := s.mustReport(coach, s.levin).Sections[1].SectionId
	n := must(s.note(petra, s.levin, "", section, "Kürzer."))(t)
	want(t, s.pair(id, petra, "Simon Hunziker", coach), codes.OK, "")
	want(t, s.handOn(petra, s.emma), codes.OK, "")
	want(t, s.closeReading("Simon Hunziker", s.emma), codes.OK, "")
	k := missingPart(t, coacheeOf(t, s.open(coach), "Julia Widmer"), "Beobachtungen aus dem Schulalltag").Key
	const done, trail, live, told, queue = "processed_commands", "admin_audit_log", "domain_events", "notifications", "background_jobs"
	commands := map[string]struct {
		tables []string
		run    func() error
	}{
		"copy": {[]string{done, trail, live, queue, "year_report_templates", "year_report_sections", "year_report_blocks", "year_report_sentences", "year_report_people", "year_report_suggestions",
			"year_report_stages", "year_report_team"}, func() error { return second(s.copy(id, "")) }},
		"timeline": {[]string{done, trail, live, queue, "year_report_templates", "year_report_stages", "year_reports"}, func() error {
			return s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.RemindDays, r.Stages[2].Used = 3, false })
		}},
		"another reader": {[]string{done, trail, live, told, "year_report_readers", "year_reports"}, func() error { return s.pair(id, coach, "Simon Hunziker", petra) }},
		"nobody":         {[]string{done, trail, live, "year_report_readers"}, func() error { return s.pair(id, coach, "", petra) }},
		"hand on":        {[]string{done, live, told, "year_reports"}, func() error { return s.handOn(coach, s.julia) }},
		"done reading":   {[]string{done, live, told, "year_reports"}, func() error { return s.closeReading(petra, s.levin) }},
		"read on":        {[]string{done, live, told, "year_reports"}, func() error { return s.reopen("Simon Hunziker", s.emma) }},
		"note":           {[]string{done, live, "year_report_notes"}, func() error { return second(s.note(petra, s.levin, "", section, "Mehr.")) }},
		"change a note":  {[]string{done, live, "year_report_notes"}, func() error { return second(s.note(petra, s.levin, n, "", "Weniger.")) }},
		"tick":           {[]string{done, live, "year_report_notes"}, func() error { return s.tickNote(coach, s.levin, n, true) }},
		"remind":         {[]string{done, live, told, "year_report_reminders"}, func() error { return s.remind(coach, s.julia, k) }},
		"the day they open": {[]string{told, "year_report_templates"}, func() error {
			return s.reports.RunOpens(bg, jobs.Job{Payload: []byte(id)})
		}},
	}
	s.exec(`UPDATE year_report_templates SET opened_told_at = NULL WHERE template_id = $1::uuid`, id)
	state := func() (all string) {
		for _, table := range []string{done, trail, live, told, queue, "year_report_templates", "year_report_blocks", "year_report_stages", "year_report_readers", "year_report_notes", "year_reports", "year_report_reminders"} {
			all += s.text(`SELECT coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM ` + table + ` x`)
		}
		return all
	}
	s.exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'a secret of the table %', TG_TABLE_NAME; END $$`)
	before := state()
	for name, c := range commands {
		for _, table := range c.tables {
			s.exec(`CREATE TRIGGER refuse BEFORE INSERT OR UPDATE OR DELETE ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION refuse()`)
			if err := c.run(); err == nil || (name != "the day they open" && strings.Contains(err.Error(), "secret")) {
				t.Errorf("%s without %s: %v", name, table, err)
			}
			s.exec(`DROP TRIGGER refuse ON ` + table)
		}
	}
	if state() != before {
		t.Error("a command that failed left something behind")
	}
	// Nobody without a session, and no ID that is none.
	for name, err := range map[string]error{
		"remind": second(s.reports.RemindYearReportField(bg, nil)), "switch": second(s.reports.SwitchYearReportTemplate(bg, nil)), "hand on": second(s.reports.HandOnYearReport(bg, nil)),
		"close": second(s.reports.CloseYearReportReading(bg, nil)), "reopen": second(s.reports.ReopenYearReportReading(bg, nil)), "note": second(s.reports.SaveYearReportNote(bg, nil)), "tick": second(s.reports.TickYearReportNote(bg, nil)),
		"reader": second(s.templates.SaveYearReportReader(bg, nil)), "timeline": second(s.templates.SaveYearReportTimeline(bg, nil)), "list": second(s.reports.ListStudentYearReports(bg, nil)),
	} {
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
	}
	want(t, s.tickNote(coach, s.levin, "x", true), codes.InvalidArgument, "note_id")
	_, err := s.note(petra, s.levin, "x", "", "Ja.")
	want(t, err, codes.InvalidArgument, "note_id")
	want(t, second(s.templates.SaveYearReportReader(s.as(admin), &learningv1.SaveYearReportReaderRequest{IdempotencyKey: key(), TemplateId: id, CoachUserId: "x"})), codes.InvalidArgument, "coach_user_id")
	want(t, s.remind(coach, "x", k), codes.InvalidArgument, "student_id")
}
