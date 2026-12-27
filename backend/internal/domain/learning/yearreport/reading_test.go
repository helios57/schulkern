package yearreport_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The second reading, the stages and the notices of the timeline (slice 6B.8; UJ-02.S90-S92, E84-E86).

const petra = "Petra Lang"

const (
	feedbackStage = learningv1.YearReportStage_YEAR_REPORT_STAGE_FEEDBACK
	writingStage  = learningv1.YearReportStage_YEAR_REPORT_STAGE_WRITING
	readingStage  = learningv1.YearReportStage_YEAR_REPORT_STAGE_READING
	finishedStage = learningv1.YearReportStage_YEAR_REPORT_STAGE_FINISHED
)

func (s *site) pair(id, coachName, reader, seen string) error {
	req := &learningv1.SaveYearReportReaderRequest{IdempotencyKey: key(), TemplateId: id, CoachUserId: s.user(coachName)}
	if reader != "" {
		req.ReaderUserId = s.user(reader)
	}
	if seen != "" {
		req.SeenUserId = s.user(seen)
	}
	_, err := s.templates.SaveYearReportReader(s.as(admin), req)
	return err
}

func (s *site) handOn(who, student string) error {
	_, err := s.reports.HandOnYearReport(s.as(who), &learningv1.HandOnYearReportRequest{IdempotencyKey: key(), StudentId: student})
	return err
}

func (s *site) closeReading(who, student string) error {
	_, err := s.reports.CloseYearReportReading(s.as(who), &learningv1.CloseYearReportReadingRequest{IdempotencyKey: key(), StudentId: student})
	return err
}

func (s *site) note(who, student, id, section, text string) (string, error) {
	out, err := s.reports.SaveYearReportNote(s.as(who), &learningv1.SaveYearReportNoteRequest{IdempotencyKey: key(), StudentId: student, NoteId: id, SectionId: section, Text: text})
	return out.GetNoteId(), err
}

func (s *site) tickNote(who, student, id string, done bool) error {
	_, err := s.reports.TickYearReportNote(s.as(who), &learningv1.TickYearReportNoteRequest{IdempotencyKey: key(), StudentId: student, NoteId: id, Done: done})
	return err
}

func (s *site) rows(who string) map[string]*learningv1.YearReportRow {
	s.t.Helper()
	out := map[string]*learningv1.YearReportRow{}
	for _, r := range must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(s.t).Reports {
		out[r.Name] = r
	}
	return out
}

// UJ-02.S91, S123, E112: the reading, its notes, and who reads them once the report is finished.
//
// @UJ-02.E112
func TestReading(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.nameClaudia(id)
	// Without a day and without a pair the template has no second reading: nobody is asked for a reason.
	if r := s.mustReport(coach, s.julia); r.Reading != nil {
		t.Errorf("a second reading nobody set up: %v", r.Reading)
	}
	want(t, s.handOn(coach, s.julia), codes.FailedPrecondition, "no_reader")
	want(t, s.pair(id, coach, "Claudia Schmid", ""), codes.InvalidArgument, "reader_user_id")
	want(t, s.pair(id, coach, coach, ""), codes.InvalidArgument, "reader_user_id")
	want(t, s.pair(id, "Ruth Ammann", petra, ""), codes.InvalidArgument, "coach_user_id") // she coaches nobody here
	want(t, s.pair(id, coach, "Simon Hunziker", ""), codes.OK, "")
	want(t, s.pair(id, coach, petra, ""), codes.Aborted, "stale")
	want(t, s.pair(id, coach, petra, "Simon Hunziker"), codes.OK, "")
	pairs := map[string]string{}
	for _, p := range s.get(id).Pairs {
		pairs[p.CoachName] = p.ReaderName
	}
	if pairs[coach] != petra || pairs[petra] != coach {
		t.Errorf("the pairs: %v", pairs)
	}

	want(t, s.handOn(petra, s.julia), codes.PermissionDenied, "year_report")
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	want(t, s.handOn(coach, s.julia), codes.FailedPrecondition, "reading")
	equal(t, petra, s.notices(petra), "handed_on")
	r := s.mustReport(petra, s.julia)
	if !r.Whole || !r.Reading.GetMine() || !r.Reading.WithReader || r.Reading.ReaderName != petra || r.Stage.Stage != readingStage {
		t.Fatalf("the reader reads: %v, %v", r.Reading, r.Stage)
	}
	section := r.Sections[1].SectionId
	s.saved(petra, s.julia, "Persönlicher Schlusssatz", always(write("Alles Gute.")))
	for _, who := range []string{coach, "Claudia Schmid", "Simon Hunziker"} {
		_, err := s.note(who, s.julia, "", section, "Fremd.")
		want(t, err, codes.PermissionDenied, "year_report")
	}
	_, err := s.note(petra, s.julia, "", s.year(), "Wo?")
	want(t, err, codes.InvalidArgument, "section_id")
	_, err = s.note(petra, s.julia, "", section, " ")
	want(t, err, codes.InvalidArgument, "text")
	first := must(s.note(petra, s.julia, "", section, "Hier fehlt mir ein Beispiel."))(t)
	other := must(s.note(petra, s.julia, "", section, "Weg."))(t)
	must(s.note(petra, s.julia, first, "", "Hier fehlt ein Beispiel."))(t)
	must(s.note(petra, s.julia, other, "", ""))(t)
	_, err = s.note(petra, s.julia, other, "", "Zurück.")
	want(t, err, codes.NotFound, "note")
	if n := s.mustReport(coach, s.julia).Reading.Notes; len(n) != 1 || n[0].Text != "Hier fehlt ein Beispiel." || n[0].ByName != petra || n[0].Done {
		t.Errorf("the notes: %v", n)
	}
	if care := s.mustReport("Claudia Schmid", s.julia); care.Reading != nil || care.Stage != nil {
		t.Errorf("care staff with a field of their own see %v", care.Reading)
	}
	want(t, s.switchTo(coach, s.julia, id), codes.FailedPrecondition, "reading")

	want(t, s.closeReading(coach, s.julia), codes.PermissionDenied, "year_report")
	want(t, s.closeReading(petra, s.julia), codes.OK, "")
	equal(t, coach, s.notices(coach), "read")
	want(t, s.closeReading(petra, s.julia), codes.PermissionDenied, "year_report")
	_, err = s.note(petra, s.julia, "", section, "Zu spät.")
	want(t, err, codes.PermissionDenied, "year_report")
	want(t, s.tickNote(petra, s.julia, first, true), codes.PermissionDenied, "year_report")
	want(t, s.tickNote(coach, s.julia, other, true), codes.NotFound, "note")
	want(t, s.tickNote(coach, s.julia, first, true), codes.OK, "")
	r = s.mustReport(coach, s.julia)
	if !r.Reading.Notes[0].Done || r.Reading.WithReader || iso(r.Reading.ReadOn) != "2027-06-07" {
		t.Errorf("after the reading: %v", r.Reading)
	}

	// UJ-02.S123: finished, the notes stay for the coach and the school leadership to read, for nobody else, and stand in no paper.
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	after := func(when string) {
		t.Helper()
		for _, who := range []string{coach, admin} {
			r := s.mustReport(who, s.julia).Reading
			if n := r.GetNotes(); len(n) != 1 || n[0].Text != "Hier fehlt ein Beispiel." || !n[0].Done || n[0].Mine || n[0].SectionTitle == "" || r.WithReader || r.Mine || r.CanReopen {
				t.Errorf("%s, %s reads %v", when, who, r)
			}
		}
		for _, who := range []string{petra, "Ruth Ammann", "Simon Hunziker", "Andrea Brunner"} {
			if r := s.mustReport(who, s.julia).Reading; r != nil {
				t.Errorf("%s, %s reads %v", when, who, r)
			}
		}
	}
	after("finished")
	want(t, s.tickNote(coach, s.julia, first, false), codes.FailedPrecondition, "finished")
	if doc := textOf(must(s.file(coach, s.julia, 0))(t)); strings.Contains(doc, "Beispiel") {
		t.Error("the note stands in the PDF")
	}
	want(t, s.correct(coach, s.julia), codes.OK, "")
	after("corrected")
	want(t, s.tickNote(coach, s.julia, first, false), codes.FailedPrecondition, "correcting")
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	after("finished again")
	// Emma's coach has a reader too, and finishes without her only with a reason; a correction needs no second reading.
	s.writeAll(petra, s.emma)
	if p := s.preview(petra, s.emma); !p.NotRead || len(p.Gaps) != 0 {
		t.Errorf("the preview: %t, %v", p.NotRead, p.Gaps)
	}
	want(t, s.finish(petra, s.emma, ""), codes.FailedPrecondition, "gaps")
	want(t, s.finish(petra, s.emma, "Daniel ist krank."), codes.OK, "")
	want(t, s.correct(petra, s.emma), codes.OK, "")
	want(t, s.handOn(petra, s.emma), codes.FailedPrecondition, "correcting")
	want(t, s.finish(petra, s.emma, ""), codes.OK, "")
}

// Two clicks at once hand a report on once, and a reader who is no teacher of the team reads only while she has it.
func TestReading_together(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.pair(id, coach, "Simon Hunziker", ""), codes.OK, "")
	_, err := s.report("Simon Hunziker", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = s.handOn(coach, s.julia) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if status.Code(err) != codes.FailedPrecondition {
			t.Error(err)
		}
	}
	if done != 1 || len(s.notices("Simon Hunziker")) != 1 {
		t.Errorf("%d handed on, %v", done, s.notices("Simon Hunziker"))
	}
	if r := s.mustReport("Simon Hunziker", s.julia); !r.Whole {
		t.Error("the reader does not read the whole report")
	}
	// UJ-02.E85: another reader. The report, its corrections and its notes go to her, and she is told.
	section := s.mustReport(coach, s.julia).Sections[1].SectionId
	must(s.note("Simon Hunziker", s.julia, "", section, "Bitte kürzen."))(t)
	s.saved("Simon Hunziker", s.julia, "Verstehen", always(write("Sie verstand viel.")))
	want(t, s.pair(id, coach, "Ruth Ammann", "Simon Hunziker"), codes.OK, "")
	equal(t, "Ruth Ammann", s.notices("Ruth Ammann"), "handed_on")
	_, err = s.report("Simon Hunziker", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	r := s.mustReport("Ruth Ammann", s.julia)
	// The note of the reader before her is hers to read, not to take out.
	if n := r.Reading.Notes[0]; n.Mine {
		t.Error("the note of somebody else is hers")
	}
	own := must(s.note("Ruth Ammann", s.julia, "", section, "Schön."))(t)
	if n := s.mustReport("Ruth Ammann", s.julia).Reading.Notes[1]; n.NoteId != own || !n.Mine {
		t.Errorf("her own note: %v", n)
	}
	if n := s.mustReport(coach, s.julia).Reading.Notes; n[0].Mine || n[1].Mine {
		t.Error("the coach may take a note out")
	}
	if !r.Reading.Mine || len(r.Reading.Notes) != 1 || words(find(t, r, "Verstehen")) != "Sie verstand viel." {
		t.Errorf("the new reader: %v", r.Reading)
	}
	// Nobody reads for him any more: what is with her stays with her. Without the stage it is a draft again.
	want(t, s.pair(id, coach, "", "Ruth Ammann"), codes.OK, "")
	if !s.mustReport(coach, s.julia).Reading.GetWithReader() || s.number(`SELECT count(*) FROM year_reports WHERE state = 'READING'`) != 1 {
		t.Error("the report left its reader")
	}
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.Stages[2].Used = false }), codes.OK, "")
	if n := s.number(`SELECT count(*) FROM year_reports WHERE state = 'READING'`); n != 0 {
		t.Errorf("%d reports are still being read", n)
	}
}

// withoutCoach takes the coach of a child and the teacher of her class, whose place the coaches of the others keep.
func (s *site) withoutCoach(student string) {
	s.t.Helper()
	s.exec(`UPDATE student_enrollments e SET coach_user_id = c.class_teacher_user_id FROM classes c WHERE c.class_id = e.class_id AND e.coach_user_id IS NULL`)
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid ORDER BY lower(active_period) DESC LIMIT 1)`, student)
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, student)
}

func TestStages(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", s.writer("Simon Hunziker")))}
	want(t, s.timeline(id, nil), codes.OK, "")
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	s.withoutCoach(s.levin)
	rows := s.rows(admin)
	julia, emma, levin := rows["Julia Widmer"], rows["Emma Vogel"], rows["Levin Kaufmann"]
	if julia.Stage != feedbackStage || !julia.Overdue || julia.ReaderName != petra || !slices.Contains(julia.Missing, "Theater (Simon Hunziker)") || !slices.Contains(julia.Missing, "Ziele") {
		t.Errorf("Julia: %v", julia)
	}
	if emma.Stage != writingStage || emma.Overdue || emma.ReaderName != coach || emma.NoCoach {
		t.Errorf("Emma: %v", emma)
	}
	if !levin.NoCoach || levin.Stage != writingStage {
		t.Errorf("Levin has no coach: %v", levin)
	}
	if r := s.rows("Andrea Brunner"); r["Julia Widmer"].GetStage() != feedbackStage || len(r["Julia Widmer"].Missing) != 0 || r["Julia Widmer"].ReaderName != "" {
		t.Errorf("the secretary reads more than the stage: %v", r["Julia Widmer"])
	}
	if r := s.rows("Simon Hunziker")["Julia Widmer"]; r.GetStage() != 0 || len(r.GetMissing()) != 0 {
		t.Errorf("a teacher with a field of his own reads %v", r)
	}
	s.writeAll("Simon Hunziker", s.julia)
	s.writeAll(coach, s.julia)
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	want(t, s.closeReading(petra, s.julia), codes.OK, "")
	if r := s.rows(coach)["Julia Widmer"]; r.Stage != writingStage || len(r.Missing) != 0 || r.Overdue {
		t.Errorf("read, and not finished: %v", r)
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	if r := s.rows(admin)["Julia Widmer"]; r.Stage != finishedStage || r.Overdue {
		t.Errorf("finished: %v", r)
	}
	// Without the first stage the open parts of others belong to the writing.
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.Stages[0].Used = false }), codes.OK, "")
	l.of[s.emma] = l.of[s.julia]
	if r := s.rows(admin)["Emma Vogel"]; r.Stage != writingStage {
		t.Errorf("without Rückmeldungen: %v", r)
	}
}

func (s *site) run(kind string) {
	s.t.Helper()
	rows, err := s.pool.Query(bg, `SELECT convert_from(payload, 'UTF8') FROM background_jobs WHERE kind = $1 AND run_at <= $2 ORDER BY run_at`, kind, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	var payloads []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			s.t.Fatal(err)
		}
		payloads = append(payloads, p)
	}
	for _, p := range payloads {
		do := s.reports.RunOpens
		if kind == yearreport.JobReminder {
			do = s.reports.RunReminder
		}
		if err := do(bg, jobs.Job{Payload: []byte(p)}); err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestTimeline_notices(t *testing.T) {
	s := newSite(t)
	s.clock.Set(at(2027, time.April, 12))
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", s.writer("Simon Hunziker")))}
	want(t, s.timeline(id, nil), codes.OK, "")
	s.run(yearreport.JobOpens)
	if n := s.number(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices before the day", n)
	}
	s.clock.Set(at(2027, time.May, 3))
	s.run(yearreport.JobOpens)
	s.run(yearreport.JobOpens)
	equal(t, "Simon Hunziker", s.notices("Simon Hunziker"), "opens")
	equal(t, coach, s.notices(coach), "opens")
	equal(t, "Ruth Ammann", s.notices("Ruth Ammann")) // in the team, but nothing asks for her
	// The first stage moves by a week: its reminder goes with it, and once it went out it does not go out again.
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.Stages[0].DueOn = on(at(2027, time.June, 7)) }), codes.OK, "")
	s.clock.Set(at(2027, time.May, 24))
	s.run(yearreport.JobReminder)
	equal(t, "Simon Hunziker", s.notices("Simon Hunziker"), "opens")
	s.clock.Set(at(2027, time.May, 31))
	s.run(yearreport.JobReminder)
	s.run(yearreport.JobReminder)
	equal(t, "Simon Hunziker", s.notices("Simon Hunziker"), "opens", "due")
	equal(t, coach, s.notices(coach), "opens") // his parts belong to the next stage
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.Stages[0].DueOn = on(at(2027, time.June, 8)) }), codes.OK, "")
	s.clock.Set(at(2027, time.June, 1))
	s.run(yearreport.JobReminder)
	equal(t, "Simon Hunziker", s.notices("Simon Hunziker"), "opens", "due")
	// The reader, and who has to finish.
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	s.clock.Set(at(2027, time.June, 14))
	s.run(yearreport.JobReminder)
	if got := s.notices(petra); !slices.Contains(got, "due_reading") {
		t.Errorf("the reader: %v", got)
	}
	s.clock.Set(at(2027, time.June, 21))
	s.run(yearreport.JobReminder)
	if got := s.notices(coach); !slices.Contains(got, "due_finish") {
		t.Errorf("the coach: %v", got)
	}
	if err := s.reports.RunReminder(bg, jobs.Job{Payload: []byte("x")}); err != nil {
		t.Error(err)
	}
	if err := s.reports.RunOpens(bg, jobs.Job{Payload: []byte(s.year())}); err != nil {
		t.Error("a template that is gone:", err)
	}
	// With 0 days nobody is reminded.
	want(t, s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.RemindDays = 0 }), codes.OK, "")
	before := s.number(`SELECT count(*) FROM notifications`)
	s.run(yearreport.JobReminder)
	if n := s.number(`SELECT count(*) FROM notifications`); n != before {
		t.Errorf("%d notices more", n-before)
	}
}
