package yearreport_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// *Noch offen* for everybody, *Erinnern*, the timeline, and a child who changes her level (slice 6B.7; UJ-02.S87-S89, E82, E83).

func on(d time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

// timeline is that of UJ-02.S90; change may differ from it.
func (s *site) timeline(id string, change func(*learningv1.SaveYearReportTimelineRequest)) error {
	s.t.Helper()
	req := &learningv1.SaveYearReportTimelineRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, OpensOn: on(at(2027, time.May, 3)), RemindDays: 7}
	for i, d := range []time.Time{at(2027, time.May, 31), at(2027, time.June, 14), at(2027, time.June, 21), at(2027, time.June, 28)} {
		req.Stages = append(req.Stages, &learningv1.YearReportTimelineStage{Stage: learningv1.YearReportStage(i + 1), Used: true, DueOn: on(d)})
	}
	if change != nil {
		change(req)
	}
	_, err := s.templates.SaveYearReportTimeline(s.as(admin), req)
	return err
}

func (s *site) open(who string) *learningv1.ListOpenFieldsResponse {
	s.t.Helper()
	return must(s.reports.ListOpenFields(s.as(who), &learningv1.ListOpenFieldsRequest{}))(s.t)
}

func coacheeOf(t *testing.T, r *learningv1.ListOpenFieldsResponse, name string) *learningv1.YearReportCoachee {
	t.Helper()
	for _, c := range r.Coachees {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("%s is not among %v", name, r.Coachees)
	return nil
}

func missingPart(t *testing.T, c *learningv1.YearReportCoachee, name string) *learningv1.YearReportMissingPart {
	t.Helper()
	for _, m := range c.Missing {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("%s is not missing: %v", name, c.Missing)
	return nil
}

func (s *site) remind(who, student string, k *learningv1.YearReportFieldKey) error {
	_, err := s.reports.RemindYearReportField(s.as(who), &learningv1.RemindYearReportFieldRequest{IdempotencyKey: key(), StudentId: student, Key: k})
	return err
}

// The template names Claudia Schmid for the observations.
func (s *site) nameClaudia(id string) {
	s.t.Helper()
	b := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid")}}}))(s.t)
}

func TestOpen_everybody(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", s.writer("Simon Hunziker")))}
	s.nameClaudia(id)
	want(t, s.timeline(id, nil), codes.OK, "")
	s.clock.Set(at(2027, time.May, 24))

	care := s.open("Claudia Schmid")
	if len(care.Groups) != 1 || care.Groups[0].Title != "Beobachtungen aus dem Schulalltag" || len(care.Coachees) != 0 || iso(care.Groups[0].Due) != "2027-05-31" || int(care.Open) != len(care.Groups[0].Children) {
		t.Fatalf("care staff: %v", care)
	}
	for _, c := range care.Groups[0].Children {
		if c.Lead != "" || c.Field.Name != "Beobachtungen aus dem Schulalltag" {
			t.Errorf("she reads more than her field: %v", c)
		}
	}
	i := slices.IndexFunc(care.Groups[0].Children, func(c *learningv1.YearReportFieldChild) bool { return c.Name == "Julia Widmer" })
	want(t, s.save("Claudia Schmid", s.julia, care.Groups[0].Children[i].Field, write("Baute eine Hütte.")), codes.OK, "")
	if now := s.open("Claudia Schmid"); now.Open != care.Open-1 {
		t.Errorf("open: %d, before %d", now.Open, care.Open)
	}

	// The coach: what is missing, from whom, by when; optional parts do not count.
	mine := s.open(coach)
	julia := coacheeOf(t, mine, "Julia Widmer")
	if len(mine.Coachees) != 8 || int(julia.Total-julia.Done) != len(julia.Missing) || julia.Overdue {
		t.Errorf("%d coachees, Julia %v", len(mine.Coachees), julia)
	}
	if m := missingPart(t, julia, "Theater"); m.Mine || !slices.Equal(m.Responsible, []string{"Simon Hunziker"}) || iso(m.Due) != "2027-05-31" {
		t.Errorf("the offering: %v", m)
	}
	if m := missingPart(t, julia, "Ziele"); !m.Mine || iso(m.Due) != "2027-06-14" {
		t.Errorf("the coach's own: %v", m)
	}
	if slices.ContainsFunc(julia.Missing, func(m *learningv1.YearReportMissingPart) bool { return m.Name == "Persönlicher Schlusssatz" }) {
		t.Error("an optional part is missing")
	}
	s.clock.Set(at(2027, time.June, 2))
	if m := coacheeOf(t, s.open(coach), "Julia Widmer"); !m.Overdue || !missingPart(t, m, "Theater").Overdue || missingPart(t, m, "Ziele").Overdue {
		t.Errorf("after the 31.05.: %v", m)
	}

	// Once a day, only whoever is responsible, without a child.
	k := missingPart(t, julia, "Theater").Key
	want(t, s.remind("Petra Lang", s.julia, k), codes.PermissionDenied, "year_report")
	want(t, s.remind(coach, s.julia, missingPart(t, julia, "Ziele").Key), codes.InvalidArgument, "field")
	want(t, s.remind(coach, s.julia, k), codes.OK, "")
	want(t, s.remind(coach, s.julia, k), codes.FailedPrecondition, "already_reminded")
	if !missingPart(t, coacheeOf(t, s.open(coach), "Julia Widmer"), "Theater").Reminded {
		t.Error("the page does not say so")
	}
	equal(t, "Simon Hunziker", s.notices("Simon Hunziker"), "reminded")
	if n := s.number(`SELECT count(*) FROM notifications WHERE kind = $1 AND (user_id <> $2::uuid OR subject_id <> $2::uuid OR encode(payload, 'escape') LIKE '%Julia%')`, yearreport.KindReminded, s.user("Simon Hunziker")); n != 0 {
		t.Errorf("%d notices too many, or with the child", n)
	}
	s.clock.Advance(24 * time.Hour)
	want(t, s.remind(coach, s.julia, k), codes.OK, "")
}

func iso(d *commonv1.LocalDate) string {
	if d == nil {
		return ""
	}
	return time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

// Without a coach who may write, the parts of the coach are the school admins'; before the day the reports open nobody has anything, and the coach's
// deputy has her coachees.
func TestOpen_whoAnswers(t *testing.T) {
	s := newSite(t)
	id := s.template()
	if n := len(s.open(admin).Coachees); n != 0 {
		t.Errorf("the school admin answers for %d children who have a coach", n)
	}
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(coach), int32(authz.RoleSecretary))
	s.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, $2, '2027-06-06', '2027-06-01')`, s.user(coach), int32(authz.RoleTeacher))
	now := s.open(admin)
	if m := missingPart(t, coacheeOf(t, now, "Julia Widmer"), "Ziele"); !m.Mine || now.Open == 0 {
		t.Errorf("the parts of a coach whose role ended: %v, %d open", m, now.Open)
	}
	s.exec(`DELETE FROM role_terms`)
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-01,2027-07-01)', '2027-06-01')`, s.user(coach), s.user("Simon Hunziker"))
	r, his := s.open("Simon Hunziker"), 0
	for _, c := range r.Coachees {
		for _, m := range c.Missing {
			if m.Mine {
				his++
			}
		}
	}
	if !missingPart(t, coacheeOf(t, r, "Julia Widmer"), "Ziele").Mine || int(r.Open) != his {
		t.Errorf("the deputy writes %d parts, and %d are open", his, r.Open)
	}
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-06-20' WHERE template_id = $1::uuid`, id)
	if r := s.open(coach); len(r.Coachees) != 0 || r.Open != 0 || iso(r.OpensOn) != "2027-06-20" {
		t.Errorf("before the day: %v", r)
	}
	// In the next school year Petra Lang still finds the report of last year that she did not finish.
	s.clock.Set(at(2027, time.August, 20))
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03' WHERE template_id = $1::uuid`, id)
	if s.number(`SELECT count(*) FROM academic_years WHERE lower(period) > '2027-07-01'`) == 0 {
		s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-01,2028-08-01)', '2026-08-17')`)
	}
	late := s.open("Petra Lang")
	if len(late.Earlier) != 1 || late.Earlier[0].Name != "Emma Vogel" || late.Earlier[0].YearName != "2026/27" || slices.ContainsFunc(late.Earlier[0].Missing, func(m *learningv1.YearReportMissingPart) bool { return !m.Mine }) {
		t.Errorf("last year: %v", late.Earlier)
	}
}

// The menu of care staff has the reports only while a template of the school year names her.
func TestWrites(t *testing.T) {
	s := newSite(t)
	id := s.template()
	fields := yearreport.YearReportFields{Reports: s.reports}
	has := func(name string, teacher bool) bool {
		return must(fields.Writes(bg, s.pool, s.clock.Now(), s.user(name), teacher))(t)
	}
	if has("Claudia Schmid", false) || !has("Simon Hunziker", true) {
		t.Error("before she is named")
	}
	s.nameClaudia(id)
	if !has("Claudia Schmid", false) {
		t.Error("she is named for a field")
	}
	b := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, People: &learningv1.YearReportPeopleList{}}))(t)
	if has("Claudia Schmid", false) {
		t.Error("nobody names her any more")
	}
	must(s.templates.SaveYearReportTeam(s.as(admin), &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Care: true, UserIds: []string{s.user("Claudia Schmid")}}))(t)
	if !has("Claudia Schmid", false) {
		t.Error("she is in the team")
	}
}

func TestTimeline(t *testing.T) {
	s := newSite(t)
	id := s.template()
	refused := func(message string, change func(*learningv1.SaveYearReportTimelineRequest)) {
		t.Helper()
		want(t, s.timeline(id, change), codes.InvalidArgument, message)
	}
	type req = learningv1.SaveYearReportTimelineRequest
	refused("order:2:1", func(r *req) { r.Stages[1].DueOn = on(at(2027, time.May, 20)) })
	refused("order:1:0", func(r *req) { r.OpensOn = on(at(2027, time.June, 1)) })
	refused("opens_on", func(r *req) { r.OpensOn = nil })
	refused("due_on:3", func(r *req) { r.Stages[2].DueOn = &commonv1.LocalDate{Year: 2027, Month: 2, Day: 31} })
	refused("used:4", func(r *req) { r.Stages[3].Used = false })
	refused("name:1", func(r *req) { r.Stages[0].Name = strings.Repeat("a", 41) })
	refused("remind_days", func(r *req) { r.RemindDays = 31 })
	refused("stages", func(r *req) { r.Stages = r.Stages[:3] })
	refused("stages", func(r *req) { r.Stages[0].Stage = learningv1.YearReportStage_YEAR_REPORT_STAGE_READING })
	want(t, s.timeline(id, func(r *req) { r.RowVersion-- }), codes.Aborted, "stale")
	// A stage that is switched off is in nobody's way, and its day goes: used again it asks for one of its own.
	want(t, s.timeline(id, func(r *req) {
		r.Stages[0].Used, r.Stages[1].DueOn, r.Stages[1].Name = false, on(at(2027, time.May, 20)), "  Texte   schreiben "
	}), codes.OK, "")
	got := s.get(id)
	if got.Stages[0].DueOn != nil {
		t.Errorf("the day of a stage nobody uses: %v", got.Stages[0].DueOn)
	}
	if got.Stages[0].Used || got.Stages[1].Name != "Texte schreiben" || iso(got.Stages[1].DueOn) != "2027-05-20" || iso(got.OpensOn) != "2027-05-03" || got.RemindDays != 7 {
		t.Errorf("the timeline: %v", got.Stages)
	}
	audits := func() int {
		return s.number(`SELECT count(*) FROM admin_audit_log WHERE field LIKE 'year_report:timeline:%'`)
	}
	n := audits()
	want(t, s.timeline(id, func(r *req) {
		r.Stages[0].Used, r.Stages[1].DueOn, r.Stages[1].Name = false, on(at(2027, time.May, 20)), "Texte schreiben"
	}), codes.OK, "")
	if n != 1 || audits() != n {
		t.Errorf("%d rows, then %d", n, audits())
	}
}

// She changes her level after Daniel Ryser wrote her goals: the report keeps its template until he chooses the other one, and no text goes.
func TestSwitchTemplate(t *testing.T) {
	s := newSite(t)
	middle := s.template()
	upper := s.create(s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Oberstufe'`), "", subjects, "de-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03'`)
	move := func(student string) {
		s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_at) SELECT $1::uuid, $2::uuid, level_id, '2027-05-10', now() FROM school_levels WHERE name = 'Oberstufe'`, student, s.year())
	}
	s.saved(coach, s.julia, "Ziele", func(f *learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return pick(f, 0) })
	s.saved(coach, s.julia, "Verstehen", always(write("Sie fragte nach.")))
	want(t, s.switchTo(coach, s.julia, upper), codes.InvalidArgument, "template_id")
	move(s.julia)
	move(s.levin)
	if r := s.mustReport(coach, s.levin); r.LevelName != "Oberstufe" || r.OtherTemplate != nil {
		t.Errorf("a report nobody began follows the level: %s, %v", r.LevelName, r.OtherTemplate)
	}
	r := s.mustReport(coach, s.julia)
	if o := r.OtherTemplate; r.LevelName != "Mittelstufe" || o.GetTemplateId() != upper || o.Back || o.NewLevel != "Oberstufe" || iso(o.Since) != "2027-05-10" || len(r.Outside) != 0 {
		t.Fatalf("after the change: %s, %v", r.LevelName, o)
	}
	if other := s.mustReport("Petra Lang", s.julia); other.OtherTemplate != nil {
		t.Error("the team is offered the other template")
	}
	want(t, s.switchTo("Petra Lang", s.julia, upper), codes.PermissionDenied, "year_report")
	want(t, s.switchTo(coach, s.julia, s.year()), codes.InvalidArgument, "template_id")
	want(t, s.switchTo(coach, s.julia, upper), codes.OK, "")
	r = s.mustReport(coach, s.julia)
	texts := []string{}
	for _, x := range r.Outside {
		texts = append(texts, x.Name+": "+x.Text)
	}
	equal(t, "outside", texts, "Verstehen: Sie fragte nach.", "Ziele: Sie setzte sich eigene Ziele und erreichte sie meistens ohne Hilfe.")
	if o := r.OtherTemplate; r.LevelName != "Oberstufe" || o.GetTemplateId() != middle || !o.Back {
		t.Fatalf("on the other template: %s, %v", r.LevelName, o)
	}
	s.saved(coach, s.julia, "Das Schuljahr im Überblick", always(write("Ein gutes Jahr.")))
	// The template she had cannot go: it holds texts of hers.
	_, err := s.templates.DeleteYearReportTemplate(s.as(admin), &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: middle})
	want(t, err, codes.FailedPrecondition, "reports:1")
	want(t, s.switchTo(coach, s.julia, middle), codes.OK, "")
	r = s.mustReport(coach, s.julia)
	if f := find(t, r, "Verstehen"); words(f) != "Sie fragte nach." || len(r.Outside) != 1 || r.Outside[0].Text != "Ein gutes Jahr." || r.OtherTemplate.GetTemplateId() != upper {
		t.Errorf("back again: %q, %v, %v", words(f), r.Outside, r.OtherTemplate)
	}
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	want(t, s.switchTo(coach, s.julia, upper), codes.FailedPrecondition, "finished")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	want(t, s.switchTo(coach, s.julia, upper), codes.FailedPrecondition, "correcting")
}

func (s *site) switchTo(who, student, template string) error {
	_, err := s.reports.SwitchYearReportTemplate(s.as(who), &learningv1.SwitchYearReportTemplateRequest{IdempotencyKey: key(), StudentId: student, TemplateId: template})
	return err
}

// Words typed before the report was finished never match the version of the correction, also when the text was the year summary.
func TestCorrect_afterASummary(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, nil)}
	for _, text := range []string{"Eins.", "Zwei."} {
		want(t, s.save(coach, s.julia, part(t, s.mustReport(coach, s.julia), "Theater", personal), write(text)), codes.OK, "")
	}
	was := part(t, s.mustReport(coach, s.julia), "Theater", personal)
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	if now := part(t, s.mustReport(coach, s.julia), "Theater", personal); now.RowVersion <= was.RowVersion {
		t.Errorf("version %d after %d", now.RowVersion, was.RowVersion)
	}
	want(t, s.save(coach, s.julia, was, write("Spät.")), codes.Aborted, "stale")
}
