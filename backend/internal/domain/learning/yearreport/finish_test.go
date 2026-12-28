package yearreport_test

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

const (
	coach = "Daniel Ryser"
	admin = "Karin Tobler"
)

var (
	streams = regexp.MustCompile(`(?s)>>\nstream\n(.*?)endstream`)
	shown   = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)
)

// pagesOf is the text of each page of a PDF, its lines joined by spaces.
func pagesOf(doc []byte) []string {
	var out []string
	for _, page := range streams.FindAllSubmatch(pdftest.Plain(doc), -1) {
		if bytes.Contains(page[1], []byte("/Subtype /Image")) {
			continue
		}
		var lines []string
		for _, m := range shown.FindAllSubmatch(page[1], -1) {
			var line strings.Builder
			for _, c := range bytes.ReplaceAll(m[1], []byte(`\`), nil) {
				line.WriteRune(rune(c)) // the letters of the tests are the same in Latin-1 and Windows-1252
			}
			lines = append(lines, line.String())
		}
		out = append(out, strings.Join(lines, " "))
	}
	return out
}

func textOf(doc []byte) string { return strings.Join(pagesOf(doc), "\n") }

func (s *site) year() string {
	return s.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`)
}

// writeAll writes every open field of a child's report.
func (s *site) writeAll(who, student string) {
	s.t.Helper()
	for _, sec := range s.mustReport(who, student).Sections {
		for _, f := range sec.Fields {
			if f.State != open {
				continue
			}
			change := write("Text zu " + f.Name + ".")
			if len(f.Choices) > 0 {
				change = pick(f, 0)
			}
			if err := s.save(who, student, f, change); err != nil {
				s.t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
}

func (s *site) preview(who, student string) *learningv1.PreviewYearReportResponse {
	s.t.Helper()
	return must(s.reports.PreviewYearReport(s.as(who), &learningv1.PreviewYearReportRequest{StudentId: student, AcademicYearId: s.year()}))(s.t)
}

func (s *site) finish(who, student, reason string) error {
	s.t.Helper()
	return s.finishAs(who, student, s.preview(who, student).ContentSha256, reason)
}

// finishAs finishes with a checksum, on the day the template gives now.
func (s *site) finishAs(who, student, sum, reason string) error {
	var day *commonv1.LocalDate
	if d := s.text(`SELECT coalesce(max(visible_from), '2000-01-01')::text FROM year_report_templates`); d > s.clock.Now().Format(time.DateOnly) {
		at, err := time.Parse(time.DateOnly, d)
		if err != nil {
			s.t.Fatal(err)
		}
		day = &commonv1.LocalDate{Year: int32(at.Year()), Month: int32(at.Month()), Day: int32(at.Day())}
	}
	return s.finishOn(who, student, sum, reason, day)
}

func (s *site) finishOn(who, student, sum, reason string, day *commonv1.LocalDate) error {
	_, err := s.reports.FinishYearReport(s.as(who), &learningv1.FinishYearReportRequest{IdempotencyKey: key(), StudentId: student, AcademicYearId: s.year(),
		ContentSha256: sum, OverrideReason: reason, VisibleFrom: day, WithdrawsEarlier: s.text(`SELECT coalesce(bool_or(withdraws_earlier), false)::text FROM year_reports WHERE student_id = $1::uuid`, student) == "true"})
	return err
}

func (s *site) correct(who, student string) error {
	_, err := s.reports.CorrectYearReport(s.as(who), &learningv1.CorrectYearReportRequest{IdempotencyKey: key(), StudentId: student, AcademicYearId: s.year()})
	return err
}

// file reads a whole PDF in its parts.
func (s *site) file(who, student string, version int32) ([]byte, error) {
	var out []byte
	for {
		r, err := s.reports.GetYearReportFile(s.as(who), &learningv1.GetYearReportFileRequest{StudentId: student, AcademicYearId: s.year(), Version: version, Offset: int32(len(out))})
		if err != nil {
			return nil, err
		}
		if out = append(out, r.Part.Data...); len(out) >= int(r.Part.Size) {
			return out, nil
		}
	}
}

// mine is what the family finds: "Julia 2026/27 v1 new".
func (s *site) mine(who string) []string {
	s.t.Helper()
	var out []string
	for _, r := range must(s.reports.ListMyYearReports(s.as(who), &learningv1.ListMyYearReportsRequest{}))(s.t).Reports {
		x := fmt.Sprintf("%s %s v%d", r.FirstName, r.YearName, r.Version.Version)
		for word, on := range map[string]bool{" earlier": r.Earlier, " info": r.InfoOnly, " new": r.Fresh} {
			if on {
				x += word
			}
		}
		if r.Version.FinishedByName != "" || r.Version.Exception {
			s.t.Errorf("the family learns who finished it, or how: %v", r.Version)
		}
		out = append(out, x)
	}
	return out
}

func (s *site) readFinished(who, student string, version int32) (*learningv1.GetFinishedYearReportResponse, error) {
	return s.reports.GetFinishedYearReport(s.as(who), &learningv1.GetFinishedYearReportRequest{StudentId: student, AcademicYearId: s.year(), Version: version})
}

func (s *site) notices(who string) []string {
	s.t.Helper()
	all := s.text(`SELECT coalesce(string_agg(replace(kind, 'learning.year_report_', ''), ',' ORDER BY created_at), '') FROM notifications WHERE user_id = $1::uuid AND kind LIKE 'learning.%'`, s.user(who))
	if all == "" {
		return nil
	}
	return strings.Split(all, ",")
}

func (s *site) runVisible() {
	s.t.Helper()
	if err := s.reports.RunVisible(bg, jobs.Job{}); err != nil {
		s.t.Fatal(err)
	}
}

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// UJ-02.S93: the preview is the PDF as a draft; what is empty needs a reason; what changed since the preview finishes nothing; a finished
// report is a copy of its own that no later change reaches and no statement alters.
func TestFinish_frozen(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.clock.Set(at(2027, time.June, 25))
	s.saved(coach, s.julia, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 1) })
	p := s.preview(coach, s.julia)
	if len(p.Gaps) == 0 || p.Gaps[0].Name != "Interesse" || !slices.Equal(p.Gaps[0].Responsible, []string{coach}) || !slices.Equal(p.Readers, []string{"Katrin Widmer"}) ||
		p.VisibleFrom.GetDay() != 30 {
		t.Errorf("%v %v %v", p.Gaps, p.Readers, p.VisibleFrom)
	}
	draft := textOf(p.Pdf)
	for _, x := range []string{"Entwurf ", "Spiel-Schule", "Jahresbericht Julia Widmer", "Schuljahr 2026/27", "Sie setzte sich gemeinsam mit uns Ziele", "Entwurf vom 25.06.2027", "Seite 1 von"} {
		if !strings.Contains(draft, x) {
			t.Errorf("the preview has no %q: %s", x, draft)
		}
	}
	if strings.Contains(draft, "Mittelstufe") {
		t.Error("the preview names the level")
	}
	want(t, s.finish(coach, s.julia, " "), codes.FailedPrecondition, "gaps")
	want(t, s.finish(coach, s.julia, strings.Repeat("x", 501)), codes.InvalidArgument, "override_reason")
	s.writeAll(coach, s.julia)
	// Somebody of the team changes a text after he read the preview.
	old := s.preview(coach, s.julia).ContentSha256
	s.saved("Petra Lang", s.julia, "Gruppencoaching", always(write("Julia half anderen.")))
	want(t, s.finishAs(coach, s.julia, old, ""), codes.Aborted, "stale")
	for _, who := range []string{"Petra Lang", "Lukas Meier", "Andrea Brunner", "Katrin Widmer"} {
		_, err := s.reports.PreviewYearReport(s.as(who), &learningv1.PreviewYearReportRequest{StudentId: s.julia})
		want(t, err, codes.PermissionDenied, "year_report")
		want(t, s.finishAs(who, s.julia, old, ""), codes.PermissionDenied, "year_report")
	}
	want(t, s.finish(coach, s.julia, "nicht nötig"), codes.OK, "")
	want(t, s.finishAs(coach, s.julia, old, ""), codes.FailedPrecondition, "finished")

	r := s.mustReport(coach, s.julia)
	if len(r.Sections) != 0 || len(r.Text) < 5 || r.Version.Version != 1 || r.Version.FinishedByName != coach || r.Version.Exception || !r.CanFinish || r.Form != nil || r.Guide != "" {
		t.Errorf("the finished report: %v", r)
	}
	file := must(s.file(coach, s.julia, 0))(t)
	if text := textOf(file); strings.Contains(text, "Entwurf") || !strings.Contains(text, "Fertig am 25.06.2027 · Coach: Daniel Ryser") || !strings.Contains(text, "Julia half anderen.") {
		t.Errorf("the PDF: %s", text)
	}
	// Later changes of the template, a sentence, the child's name and the school's do not reach it.
	goal := s.block(id, "Ziele").Sentences[1]
	must(s.templates.SaveYearReportSentence(s.as(admin), &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: key(), SentenceId: goal.SentenceId, RowVersion: goal.RowVersion, Text: "änderte alles."}))(t)
	s.exec(`UPDATE year_report_templates SET title = 'Etwas anderes'`)
	s.exec(`UPDATE students SET first_name = 'Juliane' WHERE student_id = $1::uuid`, s.julia)
	s.exec(`UPDATE school_settings SET name = 'Andere Schule'`)
	after := s.mustReport(coach, s.julia)
	if fmt.Sprint(after.Text) != fmt.Sprint(r.Text) || after.Title != "Jahresbericht" || !bytes.Equal(must(s.file(coach, s.julia, 1))(t), file) {
		t.Errorf("a later change reached the finished report: %v", after)
	}
	f := &learningv1.YearReportField{Key: &learningv1.YearReportFieldKey{BlockId: s.block(id, "Ziele").BlockId}, RowVersion: 1}
	want(t, s.save(coach, s.julia, f, write("x")), codes.FailedPrecondition, "finished")
	want(t, s.save("Lukas Meier", s.julia, f, write("x")), codes.PermissionDenied, "year_report")
	_, err := s.reports.SeeYearReportFacts(s.as(coach), &learningv1.SeeYearReportFactsRequest{IdempotencyKey: key(), StudentId: s.julia})
	want(t, err, codes.FailedPrecondition, "finished")
	for _, sql := range []string{`UPDATE year_report_versions SET content = ''`, `UPDATE year_report_versions SET pdf_sha256 = 'x'`, `UPDATE year_report_versions SET override_reason = 'x'`,
		`UPDATE year_report_versions SET finished_by = (SELECT user_id FROM users WHERE first_name = 'Karin')`, `DELETE FROM year_report_versions`, `DELETE FROM year_reports`, `TRUNCATE year_report_versions`} {
		if _, err := s.pool.Exec(bg, sql); err == nil {
			t.Errorf("%s went through", sql)
		}
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE action = 'YEAR_REPORT_FINISHED' AND after_value = '2026/27=1' AND NOT override AND reason IS NULL`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// Every teacher and the office read it, the family not before its day, care staff only in the team.
	for _, who := range []string{"Lukas Meier", "Andrea Brunner", admin} {
		if x := s.mustReport(who, s.julia); fmt.Sprint(x.Text) != fmt.Sprint(r.Text) || x.CanFinish != (who == admin) {
			t.Errorf("%s: %v", who, x)
		}
	}
	for _, who := range []string{"Claudia Schmid", "Katrin Widmer"} {
		_, err := s.report(who, s.julia)
		want(t, err, codes.PermissionDenied, "year_report")
		_, err = s.file(who, s.julia, 0)
		want(t, err, codes.PermissionDenied, "year_report")
	}
	// An account that goes leaves the version without a name; the retention job says so first, then it may delete.
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	for _, sql := range []string{`UPDATE year_report_versions SET finished_by = NULL`, `SELECT set_config('schulkern.retention', 'on', true)`, `DELETE FROM year_report_versions`} {
		if _, err := tx.Exec(bg, sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

// With a reason a report is finished although something is empty: an exception in the overview and the trail, of which the family learns nothing.
func TestFinish_exception(t *testing.T) {
	s := newSite(t)
	s.template()
	want(t, s.finish(coach, s.levin, "Levin war lange krank."), codes.OK, "")
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE action = 'YEAR_REPORT_FINISHED' AND override AND reason = 'Levin war lange krank.'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	for _, r := range must(s.reports.ListYearReports(s.as(admin), &learningv1.ListYearReportsRequest{}))(t).Reports {
		if want := r.Name == "Levin Kaufmann"; r.Finished != want || r.Exception != want || r.Correcting || !r.CanOpen {
			t.Errorf("%v", r)
		}
	}
	// Without a day in the timeline they read it and are told at once.
	equal(t, "his mother", s.mine("Nicole Kaufmann"), "Levin 2026/27 v1 new")
	equal(t, "her notices", s.notices("Nicole Kaufmann"), "ready")
}

// UJ-02.S94, E88: nothing says that a report exists before its day; on it the job tells everybody with custody or academic view once, however
// often it runs. Somebody entered for information only reads it untold; when a link ends every report is closed at once.
func TestFamily(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.exec(`UPDATE student_guardians sg SET custody = false, academic_view = false, info_only = true, billing = false, pickup = false, consent_authority = false
		FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = sg.guardian_id AND u.first_name = 'Peter' AND sg.student_id = $1::uuid`, s.levin)
	s.clock.Set(at(2027, time.June, 25))
	for _, x := range []string{s.julia, s.levin} {
		s.writeAll(coach, x)
		want(t, s.finish(coach, x, ""), codes.OK, "")
	}
	s.clock.Set(at(2027, time.June, 29))
	s.runVisible()
	for _, who := range []string{"Katrin Widmer", "Peter Kaufmann"} {
		equal(t, who+" before the day", s.mine(who))
	}
	_, err := s.readFinished("Katrin Widmer", s.julia, 0)
	want(t, err, codes.PermissionDenied, "year_report")
	equal(t, "notices before the day", s.notices("Katrin Widmer"))
	if n := s.number(`SELECT count(*) FROM background_jobs WHERE kind = 'learning.year_report_visible' AND run_at = '2027-06-30 07:00:00+02'`); n != 1 {
		t.Errorf("%d jobs for the day", n)
	}
	s.clock.Set(time.Date(2027, time.June, 30, 7, 0, 0, 0, s.clock.Now().Location()))
	s.runVisible()
	s.runVisible()
	equal(t, "Julia's mother", s.notices("Katrin Widmer"), "ready")
	equal(t, "Levin's mother", s.notices("Nicole Kaufmann"), "ready")
	equal(t, "the father for information only", s.notices("Peter Kaufmann"))
	if got := s.mine("Peter Kaufmann"); len(got) != 1 || !strings.Contains(got[0], "info") {
		t.Errorf("he does not find it: %v", got)
	}
	_, err = s.readFinished("Peter Kaufmann", s.levin, 0)
	want(t, err, codes.OK, "")
	for student, version := range map[string]int32{s.levin: 0, s.julia: 2} {
		_, err = s.readFinished("Katrin Widmer", student, version)
		want(t, err, codes.PermissionDenied, "year_report")
	}
	_, err = s.readFinished("Katrin Widmer", "x", 0)
	want(t, err, codes.InvalidArgument, "student_id")
	out := must(s.readFinished("Katrin Widmer", s.julia, 0))(t)
	if out.Title != "Jahresbericht Julia Widmer" || out.SchoolName != "Spiel-Schule" || out.Language != "de-CH" || len(out.Sections) < 5 || len(out.Others) != 0 {
		t.Errorf("%v", out)
	}
	if strings.Contains(fmt.Sprint(out), coach) {
		t.Error("the page of the family names a writer")
	}
	if !strings.Contains(textOf(must(s.file("Katrin Widmer", s.julia, 0))(t)), "Jahresbericht Julia Widmer") {
		t.Error("the family gets another file")
	}
	// A report of the year before stands behind it, no longer marked as new.
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2025/26', '[2025-08-18,2026-08-01)')`)
	s.exec(`INSERT INTO year_reports (student_id, academic_year_id, template_id, state, created_at)
		SELECT $1::uuid, y.academic_year_id, r.template_id, 'FINISHED', '2026-06-25' FROM academic_years y, year_reports r WHERE y.name = '2025/26' AND r.student_id = $1::uuid`, s.julia)
	s.exec(`INSERT INTO year_report_versions (report_id, version, content, content_checksum, pdf_sha256, finished_at, visible_from, told_at)
		SELECT r.report_id, 1, v.content, v.content_checksum, v.pdf_sha256, '2026-06-25', '2026-06-30', '2026-06-30' FROM year_reports r, year_report_versions v JOIN year_reports o USING (report_id)
		WHERE r.created_at = '2026-06-25' AND o.student_id = $1::uuid AND o.report_id <> r.report_id`, s.julia)
	equal(t, "both years", s.mine("Katrin Widmer"), "Julia 2026/27 v1 new", "Julia 2025/26 v1")
	if out := must(s.readFinished("Katrin Widmer", s.julia, 0))(t); len(out.Others) != 1 || out.Others[0].YearName != "2025/26" || out.YearLine != "Schuljahr 2026/27" {
		t.Errorf("the reports beside it: %v", out.Others)
	}
	// No email names the child, and no text of a report is anywhere but in the report.
	for what, sql := range map[string]string{
		"an email names the child":               `SELECT count(*) FROM background_jobs WHERE position('Julia' in encode(payload, 'escape')) > 0`,
		"a live event carries a text":            `SELECT count(*) FROM domain_events WHERE position('Text zu' in encode(payload, 'escape')) > 0`,
		"the store of commands carries a text":   `SELECT count(*) FROM processed_commands WHERE position('Text zu' in encode(response, 'escape')) > 0`,
		"a notice carries a text":                `SELECT count(*) FROM notifications n WHERE position('Text zu' in n::text) > 0`,
		"the audit trail carries a text":         `SELECT count(*) FROM admin_audit_log a WHERE position('Text zu' in a::text) > 0`,
		"nobody else was told of Julia's report": `SELECT count(*) - 2 FROM notifications WHERE kind LIKE 'learning.%'`,
	} {
		if n := s.number(sql); n != 0 {
			t.Errorf("%s (%d)", what, n)
		}
	}
	// The link ends: the list, the page and the file close at once.
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2027-06-30')
		WHERE student_id = $1::uuid AND guardian_id IN (SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE first_name = 'Peter' AND last_name = 'Kaufmann')`, s.levin)
	equal(t, "after his link ended", s.mine("Peter Kaufmann"))
	_, err = s.readFinished("Peter Kaufmann", s.levin, 0)
	want(t, err, codes.PermissionDenied, "year_report")
	_, err = s.file("Peter Kaufmann", s.levin, 1)
	want(t, err, codes.PermissionDenied, "year_report")
}

// The day of the timeline moves: reports nobody was told about follow it, one a family knows stays with her.
func TestFinish_dayMoves(t *testing.T) {
	s := newSite(t)
	id := s.template()
	move := func(day *commonv1.LocalDate) error {
		_, err := s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion,
			VisibleFrom: &learningv1.YearReportDay{Day: day}, TellFamilies: day == nil})
		return err
	}
	want(t, move(&commonv1.LocalDate{Year: 2027, Month: 2, Day: 30}), codes.InvalidArgument, "visible_from")
	want(t, move(&commonv1.LocalDate{Year: 2027, Month: 6, Day: 30}), codes.OK, "")
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	want(t, move(&commonv1.LocalDate{Year: 2027, Month: 7, Day: 2}), codes.OK, "")
	s.clock.Set(at(2027, time.June, 30))
	s.runVisible()
	equal(t, "the report follows the later day", s.mine("Katrin Widmer"))
	want(t, move(nil), codes.OK, "") // none: at once
	equal(t, "told at once", s.notices("Katrin Widmer"), "ready")
	want(t, move(&commonv1.LocalDate{Year: 2027, Month: 7, Day: 9}), codes.OK, "")
	equal(t, "what she knows of stays", s.mine("Katrin Widmer"), "Julia 2026/27 v1 new")
	if s.get(id).VisibleFrom.GetDay() != 9 {
		t.Error("the template does not hold the day")
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log WHERE field = 'year_report:visible_from:Mittelstufe · Lernwil'`); n != 4 {
		t.Errorf("%d audit rows", n)
	}
}

// UJ-02.E87: a correction begins with every text word for word, whatever the template says by then; the family reads version 1 until version
// 2 is finished, is told, and finds the earlier one behind it.
func TestCorrect_afterTheDay(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.correct(coach, s.julia), codes.FailedPrecondition, "not_finished")
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	first := s.mustReport(coach, s.julia).Text
	v1 := must(s.file(coach, s.julia, 1))(t)
	// Meanwhile the school takes a block out and renames the sections.
	must(s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partBlock, Id: s.block(id, "Ziele").BlockId}))(t)
	s.exec(`UPDATE year_report_sections SET title = 'Anders'`)
	s.clock.Set(at(2027, time.July, 1))
	want(t, s.correct("Petra Lang", s.julia), codes.PermissionDenied, "year_report")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	want(t, s.correct(coach, s.julia), codes.FailedPrecondition, "not_finished")
	r := s.mustReport(coach, s.julia)
	if len(r.Text) != 0 || r.Version.Version != 1 || len(r.Sections) == 0 {
		t.Fatalf("the correction: %v", r)
	}
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if sec.Title == "Anders" || f.Kind != learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT || f.Choices != nil {
				t.Errorf("%s: %s is not a text of its own: %v", sec.Title, f.Name, f)
			}
		}
	}
	if got := words(find(t, r, "Ziele")); got != "Sie setzte sich eigene Ziele und erreichte sie meistens ohne Hilfe." {
		t.Errorf("the correction begins with %q", got)
	}
	for _, x := range must(s.reports.ListYearReports(s.as(admin), &learningv1.ListYearReportsRequest{}))(t).Reports {
		if x.StudentId == s.julia && (x.Finished || !x.Correcting) {
			t.Errorf("under correction it counts as finished: %v", x)
		}
	}
	// A teacher outside the team reads version 1 meanwhile, and so does the family.
	if other := s.mustReport("Lukas Meier", s.julia); fmt.Sprint(other.Text) != fmt.Sprint(first) || other.Sections != nil {
		t.Errorf("%v", other)
	}
	s.saved(coach, s.julia, "Ziele", always(write("Sie setzte sich hohe Ziele.")))
	equal(t, "until it is finished", s.mine("Katrin Widmer"), "Julia 2026/27 v1")
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	equal(t, "both versions", s.mine("Katrin Widmer"), "Julia 2026/27 v2 new", "Julia 2026/27 v1 earlier")
	equal(t, "her notices", s.notices("Katrin Widmer"), "ready", "corrected")
	if !bytes.Equal(must(s.file("Katrin Widmer", s.julia, 1))(t), v1) {
		t.Error("version 1 changed")
	}
	second := textOf(must(s.file("Katrin Widmer", s.julia, 0))(t))
	if !strings.Contains(second, "Version 2 vom 01.07.2027, ersetzt Version 1 vom 07.06.2027") || !strings.Contains(second, "hohe Ziele") || strings.Contains(second, "Anders") {
		t.Errorf("version 2: %s", second)
	}
	// All but the one text is word for word what it was; the sentences still run on in one paragraph.
	now := s.mustReport(coach, s.julia).Text
	if len(now) != len(first) || len(now[1].Paragraphs) != len(first[1].Paragraphs) || fmt.Sprint(now[2:]) != fmt.Sprint(first[2:]) {
		t.Errorf("%v\nwas\n%v", now, first)
	}
}

// A correction begun before the day takes version 1 back for good, also when the day comes while it is open; nothing says that there was one.
func TestCorrect_beforeTheDay(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	s.clock.Set(at(2027, time.June, 28))
	want(t, s.correct(coach, s.julia), codes.OK, "")
	s.clock.Set(at(2027, time.June, 30))
	s.runVisible()
	equal(t, "version 1 on its day", s.mine("Katrin Widmer"))
	equal(t, "notices", s.notices("Katrin Widmer"))
	s.clock.Set(at(2027, time.July, 1))
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	equal(t, "the first she hears of", s.mine("Katrin Widmer"), "Julia 2026/27 v1 new")
	equal(t, "her notice", s.notices("Katrin Widmer"), "ready")
	if text := textOf(must(s.file("Katrin Widmer", s.julia, 0))(t)); strings.Contains(text, "ersetzt") || strings.Contains(text, "Version") {
		t.Errorf("the PDF tells of an earlier version: %s", text)
	}
	must(s.file("Katrin Widmer", s.julia, 1))(t)
	_, err := s.file("Katrin Widmer", s.julia, 2)
	want(t, err, codes.PermissionDenied, "year_report")
	if v := s.mustReport(coach, s.julia).Version; v.Version != 2 || v.FamilyVersion != 1 {
		t.Errorf("the staff sees version %d, the family %d", v.Version, v.FamilyVersion)
	}
	// Corrected after she read it, the next one is her second, on her page and in the PDF.
	want(t, s.correct(coach, s.julia), codes.OK, "")
	if r := s.mustReport(coach, s.julia); r.FamilyReads != 1 || !r.Correcting {
		t.Errorf("during the second correction the family reads version %d", r.FamilyReads)
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	equal(t, "after another correction", s.mine("Katrin Widmer"), "Julia 2026/27 v2 new", "Julia 2026/27 v1 earlier")
	if text := textOf(must(s.file("Katrin Widmer", s.julia, 2))(t)); !strings.Contains(text, "Version 2 vom 01.07.2027, ersetzt Version 1 vom 01.07.2027") {
		t.Errorf("the PDF counts otherwise: %s", text)
	}
}

// A correction asks for what was empty again: finished with a reason once, it is no complete report the second time.
func TestCorrect_keepsTheGaps(t *testing.T) {
	s := newSite(t)
	s.template()
	want(t, s.finish(coach, s.levin, "Levin war lange krank."), codes.OK, "")
	want(t, s.correct(coach, s.levin), codes.OK, "")
	gaps := s.preview(coach, s.levin).Gaps
	if len(gaps) == 0 || gaps[0].Name != "Einstiegssatz" { // the day he came is not entered either
		t.Fatalf("the gaps of the correction: %v", gaps)
	}
	want(t, s.finish(coach, s.levin, ""), codes.FailedPrecondition, "gaps")
	want(t, s.finish(coach, s.levin, "Er war lange krank."), codes.OK, "")
	if v := s.mustReport(coach, s.levin).Version; !v.Exception {
		t.Error("the second version is no exception any more")
	}
	// What might stay empty is no gap, and what is emptied in a correction is one.
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	if gaps := s.preview(coach, s.julia).Gaps; len(gaps) != 0 {
		t.Errorf("a complete report has gaps in its correction: %v", gaps)
	}
	s.saved(coach, s.julia, "Ziele", always(write("")))
	if gaps := s.preview(coach, s.julia).Gaps; len(gaps) != 1 || gaps[0].Name != "Ziele" {
		t.Errorf("an emptied text is no gap: %v", gaps)
	}
}

// What was typed into the last version without a connection never replaces a text of the correction, whatever version it was opened with; and a
// name that changed after the report was finished is checked in its correction.
func TestCorrect_goesOn(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	before := map[string]*learningv1.YearReportField{}
	for _, name := range []string{"Ziele", "Einstiegssatz"} { // one that was written, one that is automatic
		before[name] = find(t, s.mustReport(coach, s.julia), name)
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	s.clock.Advance(time.Hour)
	if _, err := s.reports.SetFirstNameForm(s.as(coach), &learningv1.SetFirstNameFormRequest{IdempotencyKey: key(), StudentId: s.julia, FirstName: true}); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Hour)
	want(t, s.correct(coach, s.julia), codes.OK, "")
	for name, f := range before {
		want(t, s.save(coach, s.julia, f, write("Alte Worte.")), codes.Aborted, "stale")
		if now := find(t, s.mustReport(coach, s.julia), name); now.RowVersion <= f.RowVersion {
			t.Errorf("%s goes from version %d to %d", name, f.RowVersion, now.RowVersion)
		}
	}
	if form := s.mustReport(coach, s.julia).Form; form.GetToCheck() == 0 || form.FirstName != nil {
		t.Errorf("the coach is not asked to check the texts: %v", form)
	}
	must(s.reports.SeeYearReportFacts(s.as(coach), &learningv1.SeeYearReportFactsRequest{IdempotencyKey: key(), StudentId: s.julia, AcademicYearId: s.year()}))(t)
	if form := s.mustReport(coach, s.julia).Form; form.GetToCheck() != 0 {
		t.Errorf("the note is still there: %v", form)
	}
	// Without a change in between there is nothing to check.
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	if form := s.mustReport(coach, s.julia).Form; form.GetToCheck() != 0 {
		t.Errorf("%v", form)
	}
}

// What the family reads follows from every version: version 2, taken back before its day, changes nothing for whoever reads version 1.
func TestCorrect_familyReads(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	reads := func(want int32) {
		t.Helper()
		if got := s.mustReport(coach, s.julia).FamilyReads; got != want {
			t.Errorf("the family reads version %d, want %d", got, want)
		}
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	reads(1)
	want(t, s.correct(coach, s.julia), codes.OK, "")
	reads(1)
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-07-02'`)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	reads(1)
	want(t, s.correct(coach, s.julia), codes.OK, "")
	reads(1)
	equal(t, "her documents", s.mine("Katrin Widmer"), "Julia 2026/27 v1 new")
}

// While a correction is open the others read the version that stands, marked as being corrected, also a teacher with a field of her own; only
// who answers for the report writes.
func TestCorrect_whoReadsMeanwhile(t *testing.T) {
	s := newSite(t)
	id := s.template()
	b := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Lukas Meier"), s.user("Claudia Schmid")}}}))(t)
	s.writeAll(coach, s.julia)
	f := find(t, s.mustReport("Lukas Meier", s.julia), "Beobachtungen aus dem Schulalltag")
	opens := func(who string) bool {
		for _, r := range must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(t).Reports {
			if r.StudentId == s.julia {
				_, err := s.report(who, s.julia)
				if (err == nil) != r.CanOpen {
					t.Errorf("%s: the list says %v, the report %v", who, r.CanOpen, err)
				}
				return r.CanOpen
			}
		}
		_, err := s.report(who, s.julia)
		want(t, err, codes.PermissionDenied, "year_report")
		return false
	}
	for who, can := range map[string]bool{"Lukas Meier": true, "Claudia Schmid": true, "Andrea Brunner": false, "Simon Hunziker": false} {
		if opens(who) != can {
			t.Errorf("the draft for %s: %v", who, !can)
		}
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	for who, can := range map[string]bool{"Lukas Meier": true, "Claudia Schmid": false, "Andrea Brunner": true, "Simon Hunziker": true} {
		if opens(who) != can {
			t.Errorf("the finished report for %s: %v", who, !can)
		}
	}
	want(t, s.correct(coach, s.julia), codes.OK, "")
	for _, who := range []string{"Lukas Meier", "Andrea Brunner", "Simon Hunziker"} {
		if r := s.mustReport(who, s.julia); len(r.Text) == 0 || len(r.Sections) != 0 || !r.Correcting || r.CanFinish {
			t.Errorf("%s during the correction: %v", who, r)
		}
	}
	want(t, s.save("Lukas Meier", s.julia, f, write("Noch etwas.")), codes.PermissionDenied, "year_report")
	if opens("Claudia Schmid") {
		t.Error("care staff open a correction because of a field of the draft")
	}
}

// The day is moved at the same moment as a report is finished: whatever comes first, the version ends on the day of the template or is not
// finished, and no family learns of it early.
func TestFinish_whileTheDayMoves(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.writeAll(coach, s.julia)
	sum, version := s.preview(coach, s.julia).ContentSha256, s.get(id).RowVersion
	june30 := &commonv1.LocalDate{Year: 2027, Month: 6, Day: 30}
	want(t, s.finishOn(coach, s.julia, sum, "", nil), codes.Aborted, "stale")
	want(t, s.finishOn(coach, s.julia, sum, "", &commonv1.LocalDate{Year: 2027, Month: 6, Day: 29}), codes.Aborted, "stale")
	start := make(chan struct{})
	var wg sync.WaitGroup
	var finished, moved error
	wg.Go(func() { <-start; finished = s.finishOn(coach, s.julia, sum, "", june30) })
	wg.Go(func() {
		<-start
		_, moved = s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: version,
			VisibleFrom: &learningv1.YearReportDay{Day: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 2}}})
	})
	close(start)
	wg.Wait()
	want(t, moved, codes.OK, "")
	if finished != nil {
		want(t, finished, codes.Aborted, "stale")
	}
	if n := s.number(`SELECT count(*) FROM year_report_versions WHERE visible_from <> '2027-07-02'`); n != 0 {
		t.Errorf("a version kept the old day")
	}
	s.clock.Set(at(2027, time.July, 1))
	s.runVisible()
	equal(t, "before the new day", s.notices("Katrin Widmer"))
}

// The page asks before a day tells families at once: the template says how many reports wait and how many families would be told.
func TestTemplate_waitingReports(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.exec(`UPDATE users SET status = 'INVITED' WHERE last_name = 'Vogel'`)
	for _, x := range []string{s.julia, s.levin, s.emma} {
		s.writeAll(admin, x)
		want(t, s.finish(admin, x, ""), codes.OK, "")
	}
	move := func(day *commonv1.LocalDate, tell bool) error {
		_, err := s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion,
			VisibleFrom: &learningv1.YearReportDay{Day: day}, TellFamilies: tell})
		return err
	}
	june := func(d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: 2027, Month: 6, Day: d} }
	// It is the 7th: the day itself, one before it, and none tell at once. Nobody of Emma's family has an account.
	for _, day := range []*commonv1.LocalDate{june(7), june(6), nil} {
		want(t, move(day, false), codes.FailedPrecondition, "tells:3:2")
	}
	want(t, move(june(8), false), codes.OK, "")
	equal(t, "nothing told yet", s.notices("Katrin Widmer"))
	want(t, move(nil, true), codes.OK, "")
	if len(s.notices("Katrin Widmer")) != 1 {
		t.Error("she is not told")
	}
	// Told is told: nothing waits any more, so nothing is asked.
	want(t, move(june(7), false), codes.OK, "")
}

// A finished report of an earlier school year stays findable for every teacher, also for a new coach, and for the office.
func TestList_earlierYears(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	before := s.year()
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17')`)
	s.clock.Set(at(2027, time.September, 6))
	for _, who := range []string{"Lukas Meier", coach, admin, "Andrea Brunner"} {
		now := must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(t)
		if now.YearName != "2027/28" || !now.NoTemplate || len(now.Years) != 1 { // a year without a template still leads to the earlier ones
			t.Fatalf("the new year: %v", now)
		}
		old := must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{AcademicYearId: before}))(t)
		if len(old.Years) != 1 || old.Years[0].Name != "2026/27" || !slices.ContainsFunc(old.Reports, func(r *learningv1.YearReportRow) bool { return r.StudentId == s.julia && r.CanOpen && r.Finished }) {
			t.Errorf("%s does not find the report of 2026/27: %v", who, old)
		}
	}
	if r := must(s.reports.ListYearReports(s.as("Claudia Schmid"), &learningv1.ListYearReportsRequest{AcademicYearId: before}))(t); len(r.Reports) != 0 {
		t.Errorf("care staff outside the team find %v", r.Reports)
	}
}
