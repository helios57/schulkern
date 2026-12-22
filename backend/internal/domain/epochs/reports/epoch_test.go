package reports_test

import (
	"context"
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

const (
	under   = epochsv1.TargetStanding_TARGET_STANDING_UNDER
	reached = epochsv1.TargetStanding_TARGET_STANDING_REACHED
	judging = epochsv1.TargetStanding_TARGET_STANDING_OPEN
)

func titles(r *epochsv1.EpochReport) (counted, listed []string) {
	for _, m := range r.Modules {
		counted = append(counted, m.Title)
	}
	for _, u := range r.Uncounted {
		listed = append(listed, u.Title)
	}
	return counted, listed
}

// UJ-02.S8: the sums of the fixture, by hand: 13 modules of 19 WS and a self module of 1.5 WS are 20.5 WS; without the 1.5 WS of Deutsch:
// Rechtschreibung 19 WS and 13 of 14 modules; 19 / 20.5 = 92.7 %, so 93 %; 3 WS are missing to the band 22–24.
func TestTheFixtureOfNora(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	r, err := s.svc.GetEpochReport(s.account(nora), &epochsv1.GetEpochReportRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := r.Report
	if got.Epoch.Number != 2 || len(r.Epochs) != 5 || r.YearFirst == nil || r.YearLast == nil {
		t.Fatalf("it opens with the epoch that just ended: %v of %d", got.Epoch.Number, len(r.Epochs))
	}
	if f := figures(got.Figures); f != "205/190/0/15 14/13/0/1 93% ws" {
		t.Errorf("figures %s", f)
	}
	if got.State != epochsv1.ReportState_REPORT_STATE_ENDED || got.Target.MinTenths != 220 || got.Target.MaxTenths != 240 || got.Target.Individual ||
		got.Target.Standing != under || got.Target.MissingTenths != 30 {
		t.Errorf("state %v, target %v", got.State, got.Target)
	}
	if got.Name != "Norah Keller" || got.FirstName != "Norah" || got.ClassName != "OS 7/8" || got.CoachName != "Lukas Meier" {
		t.Errorf("head %q %q %q", got.Name, got.ClassName, got.CoachName)
	}
	want := "Deutsch 15/30, Mathematik 25/25, Theater 20/20, Werken 20/20, Englisch 15/15, Französisch 15/15, Geografie 15/15, Geschichte 15/15, Naturlehre 15/15, NONE 20/20, SELF 15/15"
	if by := subjects(got.Subjects); by != want {
		t.Errorf("subjects %s", by)
	}
	i := slices.IndexFunc(got.Modules, func(m *epochsv1.ReportModule) bool { return m.Title == "Holzwerkstatt II" })
	holz := got.Modules[i]
	if holz.GetTestsPercent() != 85 || holz.GetAssignmentsPercent() != 90 || holz.WorkloadTenths != 20 || holz.SubjectName != "Werken" ||
		holz.Kind != epochsv1.ModuleKind_MODULE_KIND_GUIDED || holz.Teachers != "Petra Lang" || holz.Comment != "Sorgfältig gearbeitet." ||
		holz.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED || holz.EnrolmentId == "" {
		t.Errorf("Holzwerkstatt II: %v", holz)
	}
	last := got.Modules[len(got.Modules)-1]
	if last.Title != "Solar-Wetterstation" || last.SelfModuleId == "" || last.Kind != epochsv1.ModuleKind_MODULE_KIND_SELF || last.Teachers != "Lukas Meier" {
		t.Errorf("the self module stands last: %v", last)
	}
	if _, listed := titles(got); !slices.Equal(listed, []string{"Lernzeit"}) || got.Uncounted[0].Reason != epochsv1.UncountedReason_UNCOUNTED_REASON_STUDY_TIME {
		t.Errorf("not counted: %v", got.Uncounted)
	}
}

// Besucht counts as completed, LK oder Produkt fehlt as not completed; Bitte abmelden is open and shows nothing of the sheet; a sheet of
// the previous binary with a second attempt is an upgrade (REQ-CUST-ACAD-018). By hand: 10 + 10 + 10 of 60 WS-tenths are 50 %.
func TestEveryStatus(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	for title, st := range map[string]string{"A": attended, "B": upgraded, "C": missing, "D": notDone} {
		s.take(nora, 2, mod{title, "", "", 10}, st)
	}
	asked := s.take(nora, 2, mod{"E", "", "", 10}, removal)
	s.exec(`UPDATE module_completions SET comment = 'Versehen', tests_percent = 5 WHERE enrolment_id = $1::uuid`, asked)
	old := s.take(nora, 2, mod{"F", "", "", 10}, done)
	s.exec(`UPDATE module_completions SET upgrades = NULL, retake_on = '2026-12-17' WHERE enrolment_id = $1::uuid`, old)
	r := s.must(nora, 2)
	if f := figures(r.Figures); f != "60/30/10/20 6/3/1/2 50% ws" {
		t.Errorf("figures %s", f)
	}
	for _, m := range r.Modules {
		switch m.Title {
		case "E":
			if m.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || m.Comment != "" || m.TestsPercent != nil {
				t.Errorf("Bitte abmelden stays between the teacher and the coach: %v", m)
			}
		case "F":
			if m.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE {
				t.Errorf("the second attempt: %v", m.Status)
			}
		}
	}
}

// UJ-15.E11, E13: a module withdrawn after the epoch started is listed with its WS, the day and who approved it; a trial without WS; both
// count nowhere. An enrolment moved, removed before the epoch, rejected, waiting or on the waitlist is no part of the report.
func TestListedAndNotCounted(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.take(nora, 2, mod{"Chor", "Musik", "", 10}, done)
	band := s.offer(2, mod{"Schulband", "Musik", "", 10})
	gone := s.enrol(nora, band, 2, open)
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'WITHDRAWN', cancelled_at = '2026-11-10 09:30+01' WHERE enrolment_id = $1::uuid`, gone)
	s.exec(`INSERT INTO override_requests (kind, payload, status, student_id, target_id, requested_by, requested_at, decided_by, decided_at, decision_reason)
		VALUES ($1, '', 'APPROVED', $2::uuid, $3::uuid, $4::uuid, $5, $4::uuid, $5, 'gut')`, plans.KindWithdrawRequest, nora, band, s.user("Lukas Meier"), s.clock.Now())
	trial := s.take(nora, 2, mod{"Handarbeit", "", "", 20}, open)
	s.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = $1::uuid`, trial)
	for title, set := range map[string]string{
		"Verschoben": `status = 'CANCELLED', cancel_reason = 'MOVED', cancelled_at = updated_at`, "Entfernt": `status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = updated_at`,
		"Abgelehnt": `status = 'REJECTED', decision_comment = 'nein'`, "Wartet": `status = 'PENDING', warnings = '{CLASH}'`, "Warteliste": `status = 'WAITLISTED'`,
		"Verlost": `status = 'REQUESTED'`,
	} {
		s.exec(`UPDATE enrolments SET `+set+` WHERE enrolment_id = $1::uuid`, s.take(nora, 2, mod{title, "", "", 10}, open))
	}
	r := s.must(nora, 2)
	counted, listed := titles(r)
	if !slices.Equal(counted, []string{"Chor"}) || !slices.Equal(listed, []string{"Handarbeit", "Schulband"}) || figures(r.Figures) != "10/10/0/0 1/1/0/0 100% ws" {
		t.Fatalf("counted %v, listed %v, %s", counted, listed, figures(r.Figures))
	}
	if u := r.Uncounted[0]; u.Reason != epochsv1.UncountedReason_UNCOUNTED_REASON_TRIAL || u.WorkloadTenths != 0 || u.EndedOn != nil {
		t.Errorf("the trial: %v", u)
	}
	if u := r.Uncounted[1]; u.Reason != epochsv1.UncountedReason_UNCOUNTED_REASON_WITHDRAWN || u.WorkloadTenths != 10 || u.EndedOn.GetDay() != 10 ||
		u.EndedOn.GetMonth() != 11 || u.ApprovedByName != "Lukas Meier" {
		t.Errorf("the withdrawn module: %v", u)
	}
}

// Modules without weekly hours (REQ-CUST-ACAD-019, *Without weekly hours*): five of them, four completed, are 80 % of the modules and have no
// target; one with hours beside them makes the report count hours, and the others count as modules.
func TestWithoutWeeklyHours(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	for title, st := range map[string]string{"Kochen": done, "Tanzen": done, "Wald": done, "Malen": attended, "Werken": missing} {
		s.take(mael, 2, mod{title, "", "", 0}, st)
	}
	r := s.must(mael, 2)
	if f := figures(r.Figures); f != "0/0/0/0 5/4/0/1 80% modules" || r.Target != nil {
		t.Errorf("figures %s, target %v", f, r.Target)
	}
	s.take(mael, 2, mod{"Lesen", "Deutsch", "", 15}, notDone)
	r = s.must(mael, 2)
	if f := figures(r.Figures); f != "15/0/0/15 6/4/0/2 0% ws" || r.Target.GetStanding() != under || r.Target.GetMissingTenths() != 220 {
		t.Errorf("figures %s, target %v", f, r.Target)
	}
}

// The state follows the clock, and the target is judged only when the epoch is over; a planned epoch compares the plan, which counts what
// waits for the draw.
func TestStateAndTarget(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.take(nora, 2, mod{"A", "", "", 220}, open)
	s.exec(`UPDATE enrolments SET status = 'REQUESTED' WHERE enrolment_id = $1::uuid`, s.take(nora, 3, mod{"B", "", "", 219}, open))
	is := func(when string, epoch int, state epochsv1.ReportState, standing epochsv1.TargetStanding, lacks int32) {
		t.Helper()
		if r := s.must(nora, epoch); r.State != state || r.Target.GetStanding() != standing || r.Target.GetMissingTenths() != lacks {
			t.Errorf("%s: %v, %v", when, r.State, r.Target)
		}
	}
	const planned, running, ended = epochsv1.ReportState_REPORT_STATE_PLANNED, epochsv1.ReportState_REPORT_STATE_RUNNING, epochsv1.ReportState_REPORT_STATE_ENDED
	is("the day after", 2, ended, under, 220)
	is("epoch 3 is planned with 21.9 WS", 3, planned, under, 1)
	is("nothing for epoch 4", 4, epochsv1.ReportState_REPORT_STATE_EMPTY, 0, 0)
	s.at(2026, 12, 18)
	is("the last day", 2, running, judging, 0)
	s.at(2026, 10, 26)
	is("the first day", 2, running, judging, 0)
	s.at(2026, 10, 25)
	is("the day before", 2, planned, reached, 0)
	s.at(2027, 1, 4)
	if r := s.must(nora, 3); r.State != running || r.Figures.Modules != 0 {
		t.Errorf("what still waits for a draw is no module of a running epoch: %v %s", r.State, figures(r.Figures))
	}
}

// The target is that of the plan; an individual one says so, unless it is a band of the level; without a plan it is the lowest band.
func TestTargets(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	if r := s.must(nora, 2); r.Target.GetMinTenths() != 160 || r.Target.GetMaxTenths() != 180 || r.Target.GetStanding() != under {
		t.Errorf("without a plan: %v", r.Target)
	}
	s.plan(nora, 2)
	s.exec(`UPDATE epoch_plans SET target_individual = true WHERE student_id = $1::uuid`, nora)
	if r := s.must(nora, 2); r.Target.Individual || r.Target.MinTenths != 220 {
		t.Errorf("a band of her level: %v", r.Target)
	}
	s.exec(`UPDATE epoch_plans SET target_min_ws = 18, target_max_ws = 20 WHERE student_id = $1::uuid`, nora)
	if r := s.must(nora, 2); !r.Target.Individual || r.Target.MinTenths != 180 || r.Target.MissingTenths != 180 {
		t.Errorf("an individual target: %v", r.Target)
	}
}

// PROFILES §3, *Epoch and year reports* (UJ-02.E10, UJ-15.E6): the student her own, her guardians with custody or academic view, every
// teacher and the school admin; an information-only guardian, another student, a guardian of another child and the secretary are denied.
func TestWhoReads(t *testing.T) {
	s := newSite(t)
	nora, ida := s.student("Norah Keller"), s.student("Ida Kälin")
	s.norasEpoch2(nora)
	// Ida's father is only informed.
	s.exec(`UPDATE student_guardians SET info_only = true, custody = false, academic_view = false, consent_authority = false
		WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, ida, s.user("Matthias Kälin"))
	e := s.epoch(2)
	mother := s.guardian(nora, false)
	for _, c := range []struct {
		who     string
		ctx     context.Context
		student string
		want    string
	}{
		{"Nora", s.account(nora), "", ""}, {"Nora by her ID", s.account(nora), nora, ""}, {"her mother", mother, nora, ""},
		{"Simon Hunziker, not her coach", s.as(s.user("Simon Hunziker")), nora, ""}, {"the school admin", s.staff(authz.RoleSchoolAdmin), nora, ""},
		{"Jonas Flury", s.account(s.student("Jonas Flury")), nora, "PermissionDenied student"},
		{"Ida's father, informed only", s.guardian(ida, true), ida, "PermissionDenied student"},
		{"Ida's mother", s.guardian(ida, false), ida, ""}, {"Nora's mother for Ida", mother, ida, "PermissionDenied student"},
		{"the secretary", s.staff(authz.RoleSecretary), nora, "PermissionDenied permission denied"},
		{"nobody", context.Background(), nora, "Unauthenticated no session"}, {"a guardian without a child", mother, "", "PermissionDenied student"},
		{"a malformed ID", mother, "x", "InvalidArgument student_id"},
		{"a teacher for nobody", s.as(s.user("Simon Hunziker")), newKey(), "NotFound student"},
	} {
		if _, err := s.report(c.ctx, c.student, e); says(err) != c.want {
			t.Errorf("%s: %q", c.who, says(err))
		}
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	if _, err := s.report(admin, nora, "x"); says(err) != "InvalidArgument epoch_id" {
		t.Error(err)
	}
	if _, err := s.report(admin, nora, newKey()); says(err) != "NotFound epoch" {
		t.Error(err)
	}
	// A student who left before the school year is no student of a teacher any more; the school admin still reads her reports.
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2025-08-01', '2026-07-01') WHERE student_id = $1::uuid`, nora)
	if _, err := s.report(s.as(s.user("Simon Hunziker")), nora, e); says(err) != "PermissionDenied student" {
		t.Errorf("a teacher after she left: %v", err)
	}
	if _, err := s.report(admin, nora, e); err != nil {
		t.Errorf("the school admin after she left: %v", err)
	}
}

// UJ-15.S68: a student whose level gets a feedback has no report. When her level changes in the year, the epochs with completion sheets keep
// theirs, and the report opens with the last of them.
func TestFeedbackLevel(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	s.take(leo, 1, mod{"Chor", "Musik", "", 10}, done)
	s.take(leo, 2, mod{"Chor", "Musik", "", 10}, open)
	level := s.id(`SELECT l.name FROM school_levels l JOIN student_enrollments se ON se.grade BETWEEN l.grade_from AND l.grade_to
		WHERE se.student_id = $1::uuid AND se.active_period @> '2026-12-19'::date`, leo)
	mother := s.guardian(leo, false)
	s.evaluate(level, "FEEDBACK_YEAR_REPORT")
	for _, e := range []string{"", s.epoch(1), s.epoch(2)} {
		if _, err := s.report(mother, leo, e); says(err) != "FailedPrecondition feedback_level" {
			t.Errorf("epoch %q: %v", e, err)
		}
	}
	s.evaluate(level, "COMPLETION_SHEET")
	if _, err := s.report(mother, leo, ""); err != nil {
		t.Errorf("with completion sheets again: %v", err)
	}
	// She changed school class (and with it the level) in November: Epoch 1 was on the level of the Oberstufe, Epoch 2 ended on a feedback level.
	s.evaluate(level, "FEEDBACK")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-02'), grade = 10 WHERE student_id = $1::uuid`, leo)
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT student_id, class_id, 5, daterange('2026-11-02', '2027-07-03')
		FROM student_enrollments WHERE student_id = $1::uuid`, leo)
	r, err := s.report(mother, leo, "")
	if err != nil || r.Epoch.Number != 1 || figures(r.Figures) != "10/10/0/0 1/1/0/0 100% ws" {
		t.Errorf("it opens with the last epoch that has a report: %v %v", r, err)
	}
	if _, err := s.report(mother, leo, s.epoch(2)); says(err) != "FailedPrecondition feedback_level" {
		t.Errorf("the epoch on the feedback level: %v", err)
	}
}

// A database that fails answers INTERNAL, whichever query it is.
func TestFailingReads(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	ctx := s.account(nora)
	for _, table := range []string{"override_requests", "epoch_plans", "self_modules", "level_evaluations", "academic_years", "student_guardians", "students"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		if _, err := s.report(ctx, "", ""); says(err) != "Internal internal" && says(err) != "" {
			t.Errorf("%s: %v", table, err)
		} else if says(err) == "" && table != "student_guardians" {
			t.Errorf("%s: read nothing from it", table)
		}
		s.exec(`ALTER TABLE gone RENAME TO ` + table)
	}
}
