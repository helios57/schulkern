package yearreport_test

import (
	"context"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func (s *site) askPrint(who string, req *learningv1.RequestYearReportPrintRequest) (string, error) {
	req.IdempotencyKey, req.AcademicYearId = key(), s.year()
	r, err := s.reports.RequestYearReportPrint(s.as(who), req)
	return r.GetPrintId(), err
}

func (s *site) lastPrint(who string) *learningv1.YearReportPrint {
	s.t.Helper()
	return must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(s.t).Print
}

func (s *site) printFile(who, id string) ([]byte, error) {
	r, err := s.reports.GetYearReportPrintFile(s.as(who), &learningv1.GetYearReportPrintFileRequest{PrintId: id})
	return r.GetPart().GetData(), err
}

// UJ-02.S95, E97: all finished reports of a filter in one PDF, each beginning on a front page; two clicks make one; it belongs to who asked, is
// in the history without a name, and is gone after a day. A report under correction is not in it.
func TestPrint(t *testing.T) {
	s := newSite(t)
	s.template()
	for _, x := range []struct{ who, id string }{{coach, s.julia}, {coach, s.levin}, {"Petra Lang", s.emma}} {
		s.writeAll(x.who, x.id)
		want(t, s.finish(x.who, x.id, ""), codes.OK, "")
	}
	_, err := s.askPrint("Andrea Brunner", &learningv1.RequestYearReportPrintRequest{SiteId: s.spielhausen})
	want(t, err, codes.FailedPrecondition, "none_finished")
	_, err = s.askPrint("Andrea Brunner", &learningv1.RequestYearReportPrintRequest{SiteId: "x"})
	want(t, err, codes.InvalidArgument, "site_id")
	_, err = s.reports.RequestYearReportPrint(s.as(admin), &learningv1.RequestYearReportPrintRequest{IdempotencyKey: key()})
	want(t, err, codes.InvalidArgument, "academic_year_id")
	id, err := s.askPrint("Andrea Brunner", &learningv1.RequestYearReportPrintRequest{SiteId: s.lernwil})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.askPrint("Andrea Brunner", &learningv1.RequestYearReportPrintRequest{SiteId: s.lernwil}); err != nil || again != id {
		t.Errorf("the second click: %s, %v", again, err)
	}
	if p := s.lastPrint("Andrea Brunner"); p.GetPrintId() != id || p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_QUEUED {
		t.Errorf("%v", p)
	}
	_, err = s.printFile("Andrea Brunner", id)
	want(t, err, codes.NotFound, "print")
	_, err = s.printFile("Andrea Brunner", "x")
	want(t, err, codes.InvalidArgument, "print_id")
	job := jobs.Job{Payload: []byte(id), Attempt: 1}
	for range 2 { // a second run changes nothing
		if err := s.reports.RunPrint(bg, job); err != nil {
			t.Fatal(err)
		}
	}
	if p := s.lastPrint("Andrea Brunner"); p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_READY || p.Reports != 3 || s.lastPrint(admin) != nil {
		t.Errorf("%v %v", p, s.lastPrint(admin))
	}
	if p := s.lastPrint("Andrea Brunner"); p.Label != "2026/27 · Lernwil" || p.SiteId != s.lernwil || p.TemplateId != "" {
		t.Errorf("what was printed: %v", p)
	}
	if r := must(s.reports.GetYearReportPrintFile(s.as("Andrea Brunner"), &learningv1.GetYearReportPrintFileRequest{PrintId: id}))(t); r.Part.FileName != "jahresberichte-2026-27-lernwil.pdf" {
		t.Errorf("the name of the file: %s", r.Part.FileName)
	}
	pages := pagesOf(must(s.printFile("Andrea Brunner", id))(t))
	var fronts []int
	for i, p := range pages {
		if strings.Contains(p, "Seite 1 von") {
			fronts = append(fronts, i)
		}
	}
	if len(fronts) != 3 || slices.ContainsFunc(fronts, func(i int) bool { return i%2 != 0 }) || !strings.Contains(pages[fronts[0]], "Levin Kaufmann") ||
		!strings.Contains(pages[fronts[1]], "Emma Vogel") || !strings.Contains(pages[fronts[2]], "Julia Widmer") {
		t.Errorf("the reports begin on the pages %v of %d", fronts, len(pages))
	}
	for _, who := range []string{admin, "Petra Lang"} {
		_, err := s.printFile(who, id)
		want(t, err, codes.NotFound, "print")
	}
	if got := s.text(`SELECT string_agg(after_value, ',') FROM admin_audit_log WHERE action = 'REPORT_EXPORTED'`); got != "year-reports=2026/27 · Lernwil (3)" {
		t.Errorf("the audit trail: %s", got)
	}
	// Under correction Julia's is not printed.
	want(t, s.correct(coach, s.julia), codes.OK, "")
	two, err := s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(two), Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if p := s.lastPrint(admin); p.Reports != 2 {
		t.Errorf("%v", p)
	}
	// After a day it is gone, row and file; the reports themselves stay.
	sha := s.text(`SELECT pdf_sha256 FROM year_report_prints WHERE print_id = $1::uuid`, id)
	s.clock.Advance(24*time.Hour + time.Minute)
	_, err = s.printFile("Andrea Brunner", id)
	want(t, err, codes.NotFound, "print")
	for range 2 {
		if err := s.reports.RunPrintExpired(bg, job); err != nil {
			t.Fatal(err)
		}
	}
	if s.lastPrint("Andrea Brunner") != nil {
		t.Error("the print is still there")
	}
	if _, err := s.blobs.Get(sha); err == nil {
		t.Error("the file is still there")
	}
	must(s.file(coach, s.levin, 1))(t)
}

// withdraws finishes a correction that takes the versions before it back.
func (s *site) withdraws(who, student string) {
	s.t.Helper()
	want(s.t, s.correctWith(who, student, true), codes.OK, "")
	want(s.t, s.finish(who, student, ""), codes.OK, "")
}

// ready makes a pile and returns its ID.
func (s *site) ready(who string) string {
	s.t.Helper()
	id := must(s.askPrint(who, &learningv1.RequestYearReportPrintRequest{}))(s.t)
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// outdated checks that nobody gets a pile any more, and that the list of who asked for it says so.
func (s *site) outdated(what, who, id string) {
	s.t.Helper()
	_, err := s.printFile(who, id)
	if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "outdated" {
		s.t.Errorf("%s: %s still reads the pile: %v", what, who, err)
	}
	if p := s.lastPrint(who); p.GetPrintId() != id || !p.Outdated {
		s.t.Errorf("%s: the list of %s: %v", what, who, p)
	}
}

// UJ-02.E97, E114: a pile that holds a version withdrawn since is given out to nobody, the school leadership included; one without it stays, and so does
// one of a correction that withdraws nothing. The new pile holds the new version.
func TestPrint_withdrawnSince(t *testing.T) {
	s := newSite(t)
	s.template()
	for _, id := range []string{s.julia, s.levin} {
		s.writeAll(coach, id)
		want(t, s.finish(coach, id, ""), codes.OK, "")
	}
	office, mine := s.ready("Andrea Brunner"), s.ready(admin)
	want(t, s.correct(coach, s.levin), codes.OK, "")
	want(t, s.finish(coach, s.levin, ""), codes.OK, "")
	must(s.printFile("Andrea Brunner", office))(t)
	first := must(s.reports.GetYearReportPrintFile(s.as(admin), &learningv1.GetYearReportPrintFileRequest{PrintId: mine}))(t).Part
	s.withdraws(coach, s.julia)
	s.outdated("the pile of the office", "Andrea Brunner", office)
	s.outdated("the pile of the leadership", admin, mine)
	// Who read its first part before the finish does not get the rest after it.
	_, err := s.reports.GetYearReportPrintFile(s.as(admin), &learningv1.GetYearReportPrintFileRequest{PrintId: mine, Offset: first.Size / 2})
	want(t, err, codes.FailedPrecondition, "outdated")
	again := s.ready("Andrea Brunner")
	if s.lastPrint("Andrea Brunner").Outdated {
		t.Error("the new pile is out of date at once")
	}
	if doc := textOf(must(s.printFile("Andrea Brunner", again))(t)); !strings.Contains(doc, "Julia Widmer") {
		t.Error("the new pile lacks the new version")
	}
	s.withdraws(coach, s.levin)
	s.outdated("the new pile", "Andrea Brunner", again)
}

// A pile of the build before does not say what it holds: once something of its school year is withdrawn, nobody gets it any more.
func TestPrint_withdrawnSinceUnknown(t *testing.T) {
	s := newSite(t)
	s.template()
	for _, id := range []string{s.julia, s.levin} {
		s.writeAll(coach, id)
	}
	want(t, s.finish(coach, s.levin, ""), codes.OK, "")
	id := s.ready(admin)
	s.exec(`UPDATE year_report_prints SET holds = NULL`)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	must(s.printFile(admin, id))(t)
	s.withdraws(coach, s.julia)
	s.outdated("made by the build before", admin, id)
}

// A correction finished while the pile is being made: the job has drawn the old version already, so the pile is out of date when it is ready.
func TestPrint_withdrawnWhileMade(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	id := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t)
	// The row of the print is held, so the job stands still between drawing and saying that it is ready.
	hold := must(s.pool.Begin(bg))(t)
	defer func() { _ = hold.Rollback(bg) }()
	if _, err := hold.Exec(bg, `SELECT 1 FROM year_report_prints WHERE print_id = $1::uuid FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	made := make(chan error, 1)
	go func() { made <- s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}) }()
	testfx.Eventually(t, "the job waits for the row of the print", func() bool {
		return s.number(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'UPDATE year_report_prints%'`) == 1
	})
	s.withdraws(coach, s.julia)
	if err := hold.Rollback(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-made; err != nil {
		t.Fatal(err)
	}
	s.outdated("made during the finish", admin, id)
	must(s.printFile(admin, s.ready(admin)))(t)
}

// UJ-02.E109: a report whose copy of the signature does not open is not printed as if nobody had signed: who prints reads whose it is.
func TestPrint_unreadable(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.dated(id, &learningv1.YearReportDate{Day: on(at(2027, time.July, 1))}), codes.OK, "")
	want(t, s.signs(id, signsCoach, ""), codes.OK, "")
	s.draws(coach, 40)
	s.draws(petra, 60)
	for _, x := range []struct{ who, id string }{{coach, s.julia}, {coach, s.levin}, {petra, s.emma}} {
		s.writeAll(x.who, x.id)
		want(t, s.finish(x.who, x.id, ""), codes.OK, "")
	}
	print := func() *learningv1.YearReportPrint {
		id := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t)
		if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}); err != nil {
			t.Fatal(err)
		}
		return s.lastPrint(admin)
	}
	if p := print(); p.Reports != 3 || len(p.LeftOut) != 0 {
		t.Errorf("all open: %v", p)
	}
	s.exec(`UPDATE year_report_versions SET signature_sealed = '\x00' WHERE report_id IN (SELECT report_id FROM year_reports WHERE student_id <> $1::uuid)`, s.emma)
	p := print()
	if p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_READY || p.Reports != 1 || !slices.Equal(p.LeftOut, []string{"Levin Kaufmann", "Julia Widmer"}) {
		t.Errorf("two do not open: %v", p)
	}
	if doc := textOf(must(s.printFile(admin, p.PrintId))(t)); !strings.Contains(doc, "Emma Vogel") || strings.Contains(doc, "Julia Widmer") {
		t.Error("the pile holds the wrong reports")
	}
	if n := s.text(`SELECT string_agg(after_value, ', ' ORDER BY after_value) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED'`); n != "year-reports=2026/27 (1), year-reports=2026/27 (3)" {
		t.Errorf("the audit trail: %s", n)
	}
	s.exec(`UPDATE year_report_versions SET signature_sealed = '\x00'`)
	if p = print(); p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_FAILED || len(p.LeftOut) != 3 {
		t.Errorf("none opens: %v", p)
	}
}

// The filter of a class takes the class the report names: that of the day, not one the child joins later; and the name of a file keeps the
// letters of a name.
func TestPrint_classOfTheDay(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE students SET last_name = 'Dvořák' WHERE student_id = $1::uuid`, s.julia)
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	now := s.text(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> '2027-06-07'::date`, s.julia)
	next := s.text(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse'`)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-06-21') WHERE student_id = $1::uuid AND active_period @> '2027-06-07'::date`, s.julia)
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period, coach_user_id)
		SELECT student_id, $2::uuid, grade, '[2027-06-21,2027-08-01)', coach_user_id FROM student_enrollments WHERE student_id = $1::uuid`, s.julia, next)
	if got := s.mustReport(coach, s.julia).ClassName; got != "5./6. Klasse" {
		t.Fatalf("her report names %s", got)
	}
	must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{ClassId: now}))(t)
	_, err := s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{ClassId: next})
	want(t, err, codes.FailedPrecondition, "none_finished")
	s.clock.Set(at(2027, time.June, 21))
	must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{ClassId: next}))(t)
	r := must(s.reports.GetYearReportFile(s.as(coach), &learningv1.GetYearReportFileRequest{StudentId: s.julia, AcademicYearId: s.year(), Version: 1}))(t)
	if r.Part.FileName != "jahresbericht-julia-dvorak-2026-27.pdf" {
		t.Errorf("the name of the file: %s", r.Part.FileName)
	}
}

// A print that cannot be made is tried again, and marked after the last time, so the page can say so (UJ-02.E97).
func TestPrint_fails(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	id := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t)
	s.exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.state = 'READY' THEN RAISE EXCEPTION 'no'; END IF; RETURN NEW; END $$`)
	s.exec(`CREATE TRIGGER refuse BEFORE UPDATE ON year_report_prints FOR EACH ROW EXECUTE FUNCTION refuse()`)
	for attempt := 1; attempt <= jobs.MaxAttempts; attempt++ {
		if state := s.text(`SELECT state FROM year_report_prints`); state != "QUEUED" {
			t.Errorf("before attempt %d: %s", attempt, state)
		}
		if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: attempt}); jobs.Class(err) != "print" {
			t.Errorf("attempt %d: %v", attempt, err)
		}
	}
	if p := s.lastPrint(admin); p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_FAILED {
		t.Errorf("after the last attempt: %v", p)
	}
	if n := count(s.events(), yearreport.EventPrint); n != 1 {
		t.Errorf("%d live events", n)
	}
	// The job ran out of time: the print is marked all the same, else the page would say for ever that it is being made.
	s.exec(`UPDATE year_report_prints SET state = 'QUEUED'`)
	gone, cancel := context.WithCancel(bg)
	cancel()
	if err := s.reports.RunPrint(gone, jobs.Job{Payload: []byte(id), Attempt: jobs.MaxAttempts}); jobs.Class(err) != "print" {
		t.Errorf("without time: %v", err)
	}
	if state := s.text(`SELECT state FROM year_report_prints`); state != "FAILED" {
		t.Errorf("without time: %s", state)
	}
	// Asked again it is a new print, and the failed one is over.
	s.exec(`DROP TRIGGER refuse ON year_report_prints`)
	if again := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t); again == id {
		t.Error("the failed print is answered again")
	}
	if n := s.number(`SELECT count(*) FROM year_report_prints`); n != 1 {
		t.Errorf("%d prints, want the new one", n)
	}
	// Every report it was asked for is being corrected by now: that is no PDF without a page.
	want(t, s.correct(coach, s.julia), codes.OK, "")
	last := s.text(`SELECT print_id::text FROM year_report_prints`)
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(last), Attempt: jobs.MaxAttempts}); err == nil {
		t.Error("an empty print was made")
	}
	if p := s.lastPrint(admin); p.State != learningv1.YearReportPrintState_YEAR_REPORT_PRINT_STATE_FAILED {
		t.Errorf("%v", p)
	}
}

// 120 reports of four pages stay far below the memory of the server (ADR-03: the binary runs in 250 MB; a print takes at most 32). The heap
// the runtime holds never shrinks, so afterwards it says how much was needed at the worst moment.
func TestPrint_memory(t *testing.T) {
	s := newSite(t)
	s.template()
	long := strings.TrimSpace(strings.Repeat("Julia arbeitete aufmerksam mit und half den anderen gerne. ", 25))
	s.writeAll(coach, s.julia)
	s.exec(`UPDATE year_report_blocks SET max_length = 4000 WHERE max_length IS NOT NULL`)
	for _, name := range []string{"Gruppencoaching", "Beobachtungen aus dem Schulalltag", "Persönlicher Schlusssatz", "Weitere Rückmeldungen"} {
		s.saved(coach, s.julia, name, always(write(long+"\n"+long+"\n"+long[:900])))
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	if n := len(pagesOf(must(s.file(coach, s.julia, 1))(t))); n < 4 {
		t.Fatalf("the report has only %d pages", n)
	}
	s.children(119)
	s.exec(`INSERT INTO year_reports (student_id, academic_year_id, template_id, state, created_at) SELECT k.student_id, r.academic_year_id, r.template_id, 'FINISHED', r.created_at
		FROM students k, year_reports r WHERE k.first_name = 'Kind'`)
	s.exec(`INSERT INTO year_report_versions (report_id, version, content, content_checksum, pdf_sha256, finished_at, visible_from)
		SELECT r.report_id, 1, v.content, v.content_checksum, v.pdf_sha256, v.finished_at, v.visible_from
		FROM year_reports r, year_report_versions v WHERE r.report_id <> v.report_id`)
	id := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t)
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	debug.FreeOSMemory()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if p := s.lastPrint(admin); p.Reports != 120 {
		t.Errorf("%v", p)
	}
	if used := (int64(after.HeapSys) - int64(after.HeapReleased)) - int64(before.HeapInuse); used > 32<<20 {
		t.Errorf("the print took %d MB", used>>20)
	}
}
