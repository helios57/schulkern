package yearreport_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The template first, then its reports (lockReport): a change of a template holds it and then moves reports, so whoever writes in a report waits for the
// template before it takes the report. The other way round the two wait for each other, and the database ends one of them.
func TestLocks_theTemplateFirst(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	s.saved(coach, s.julia, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 0) })
	section := s.mustReport(coach, s.julia).Sections[1].SectionId
	seen := func() string { return s.preview(coach, s.julia).ContentSha256 }
	for _, c := range []struct {
		name string
		run  func() error
	}{
		{"a field", func() error {
			return s.save(coach, s.julia, find(t, s.mustReport(coach, s.julia), "Verstehen"), write("Sie fragte nach."))
		}},
		{"an extra field", func() error {
			return second(s.reports.SaveYearReportExtraField(s.as(coach), &learningv1.SaveYearReportExtraFieldRequest{IdempotencyKey: key(), StudentId: s.julia, AcademicYearId: s.year(), SectionId: section, Title: "Velo"}))
		}},
		{"handing on", func() error { return s.handOn(coach, s.julia) }},
		{"a note", func() error { return second(s.note(petra, s.julia, "", section, "Kürzer.")) }},
		{"finishing", func() error { return s.finishAs(coach, s.julia, seen(), "Fertig.") }},
		{"correcting", func() error { return s.correct(coach, s.julia) }},
	} {
		// What Templates.edit does: the template, then a report of it.
		tx, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(bg) }) // a test that ends early leaves no lock
		if _, err := tx.Exec(bg, `SELECT 1 FROM year_report_templates WHERE template_id = $1::uuid FOR UPDATE`, id); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.run() }()
		testfx.Eventually(t, c.name+" waits", func() bool {
			return s.number(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
		})
		if _, err := tx.Exec(bg, `UPDATE year_reports SET row_version = row_version + 1 WHERE template_id = $1::uuid`, id); err != nil {
			t.Errorf("%s holds the report while it waits for the template: %v", c.name, err)
		}
		if err := tx.Commit(bg); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		want(t, <-done, codes.OK, "")
	}
}

// The same with the real calls side by side: another reader again and again while the coach writes. Nobody gets an internal error.
func TestLocks_together(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	admins, writer := s.as(admin), s.as(coach)
	ids := map[string]string{petra: s.user(petra), "Ruth Ammann": s.user("Ruth Ammann"), coach: s.user(coach)}
	f := find(t, s.mustReport(coach, s.julia), "Verstehen")
	var wg sync.WaitGroup
	wg.Go(func() {
		reader, next := petra, "Ruth Ammann"
		for range 15 {
			if _, err := s.templates.SaveYearReportReader(admins, &learningv1.SaveYearReportReaderRequest{IdempotencyKey: key(), TemplateId: id, CoachUserId: ids[coach], ReaderUserId: ids[next], SeenUserId: ids[reader]}); err != nil {
				t.Errorf("another reader: %v", err)
			}
			reader, next = next, reader
		}
	})
	wg.Go(func() {
		version := f.RowVersion
		for i := range 15 {
			out, err := s.reports.SaveYearReportField(writer, &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.julia, Key: f.Key, RowVersion: version,
				Change: &learningv1.SaveYearReportFieldRequest_Text{Text: strings.Repeat("Ja. ", i+1)}})
			if err != nil {
				t.Errorf("a field: %v", err)
				return
			}
			version = out.RowVersion
		}
	})
	wg.Wait()
}

// The reports open three days before the first stage ends: its reminder of seven days waits for that day, and does not go missing.
func TestReminder_notBeforeTheReportsOpen(t *testing.T) {
	s := newSite(t)
	s.clock.Set(at(2027, time.May, 10))
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", s.writer("Simon Hunziker")))}
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.OpensOn = on(at(2027, time.May, 28)) }), codes.OK, "")
	s.clock.Set(at(2027, time.May, 25))
	s.run(yearreport.JobOpens)
	s.run(yearreport.JobReminder)
	equal(t, "before the day", s.notices("Simon Hunziker"))
	// A job of an earlier timeline that runs now does nothing either.
	if err := s.reports.RunReminder(bg, jobs.Job{Payload: []byte(id + ":0")}); err != nil {
		t.Fatal(err)
	}
	equal(t, "an old job", s.notices("Simon Hunziker"))
	s.clock.Set(at(2027, time.May, 28))
	s.run(yearreport.JobOpens)
	s.run(yearreport.JobReminder)
	equal(t, "on the day", s.notices("Simon Hunziker"), "opens", "due")
}

// The description of an offering is one text for all its children: who was reminded of it at one child is not reminded again at the next.
func TestRemind_theDescriptionOnce(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	for _, id := range []string{s.julia, s.levin} {
		l.of[id] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", s.writer("Simon Hunziker")))}
	}
	partOf := func(name string, p learningv1.YearReportFieldPart) *learningv1.YearReportMissingPart {
		t.Helper()
		all := coacheeOf(t, s.open(coach), name).Missing
		i := slices.IndexFunc(all, func(m *learningv1.YearReportMissingPart) bool { return m.Name == "Theater" && m.Key.Part == p })
		if i < 0 {
			t.Fatalf("%s: %v", name, all)
		}
		return all[i]
	}
	want(t, s.remind(coach, s.julia, partOf("Julia Widmer", general).Key), codes.OK, "")
	if !partOf("Levin Kaufmann", general).Reminded || partOf("Levin Kaufmann", personal).Reminded {
		t.Error("Levin's page: the description was asked for, his sentences were not")
	}
	want(t, s.remind(coach, s.levin, partOf("Levin Kaufmann", general).Key), codes.FailedPrecondition, "already_reminded")
	want(t, s.remind(coach, s.levin, partOf("Levin Kaufmann", personal).Key), codes.OK, "")
}

// While somebody reads the report it cannot get another template, so none is offered; and a template that holds a note of it stays.
func TestSwitchTemplate_andTheReading(t *testing.T) {
	s := newSite(t)
	middle := s.template()
	want(t, s.pair(middle, coach, petra, ""), codes.OK, "")
	upper := s.create(s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Oberstufe'`), "", subjects, "de-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03'`)
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	must(s.note(petra, s.julia, "", s.mustReport(petra, s.julia).Sections[1].SectionId, "Kürzer."))(t)
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_at) SELECT $1::uuid, $2::uuid, level_id, '2027-05-10', '2027-05-10' FROM school_levels WHERE name = 'Oberstufe'`, s.julia, s.year())
	if o := s.mustReport(coach, s.julia).OtherTemplate; o != nil {
		t.Errorf("offered while it is being read: %v", o)
	}
	want(t, s.closeReading(petra, s.julia), codes.OK, "")
	if s.mustReport(coach, s.julia).OtherTemplate == nil {
		t.Error("not offered after the reading")
	}
	want(t, s.switchTo(coach, s.julia, upper), codes.OK, "")
	_, err := s.templates.DeleteYearReportTemplate(s.as(admin), &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: middle})
	want(t, err, codes.FailedPrecondition, "reports:1")
}
