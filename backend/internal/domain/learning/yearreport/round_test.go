package yearreport_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// What several hands and several days do to the fields of modules: corrections, versions, another subject of a block, a teacher who is none any more,
// and one whose own child it is (slices 6B.4 to 6B.6; AGENTS.md §5).

func inSubject(id, name string, teachers ...people.TextWriter) func(*people.AttendedModule) {
	return func(m *people.AttendedModule) {
		if m.SubjectID, m.Subject = id, name; len(teachers) > 0 {
			m.Teachers = teachers
		}
	}
}

func (s *site) writer(name string) people.TextWriter {
	return people.TextWriter{ID: s.user(name), Name: name, Active: true}
}

func headings(r *learningv1.YearReport) []string {
	var out []string
	for _, sec := range r.Text {
		for _, p := range sec.Paragraphs {
			if p.Heading != "" {
				out = append(out, p.Heading)
			}
		}
	}
	return out
}

func TestCorrection_keepsEverySubject(t *testing.T) {
	s := newSite(t)
	l, _ := s.bySubject()
	l.of[s.julia] = []people.AttendedModule{
		s.lesson(maths, "Algebra", []int{1}, inSubject(s.subjectNamed("Mathematik"), "Mathematik")),
		s.lesson(theater, "Rechtschreibung", []int{2}, inSubject(s.subjectNamed("Deutsch"), "Deutsch")),
	}
	for i := range 3 {
		want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
		equal(t, "the subjects of the report", headings(s.mustReport(coach, s.julia)), "Deutsch", "Mathematik")
		if i < 2 {
			want(t, s.correct(coach, s.julia), codes.OK, "")
		}
	}
}

// The answer of a save names the version that stands: the same text again keeps it, and the next save goes on from it.
func TestSummary_versionOfASave(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, nil)}
	f := part(t, s.mustReport(coach, s.julia), "Theater", personal)
	save := func(version int64, change any) int64 {
		t.Helper()
		r := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: s.julia, Key: f.Key, RowVersion: version}
		switch x := change.(type) {
		case string:
			r.Change = &learningv1.SaveYearReportFieldRequest_Text{Text: x}
		case bool:
			r.Change = &learningv1.SaveYearReportFieldRequest_Omit{Omit: x}
		}
		out := must(s.reports.SaveYearReportField(s.as(coach), r))(t)
		if now := part(t, s.mustReport(coach, s.julia), "Theater", personal).RowVersion; now != out.RowVersion {
			t.Errorf("%v: answered %d, it is %d", change, out.RowVersion, now)
		}
		return out.RowVersion
	}
	v := save(0, "Sie spielte.")
	if again := save(v, "Sie spielte. "); again != v {
		t.Errorf("the same text moved the version from %d to %d", v, again)
	}
	v = save(v, "Sie spielte mutig.")
	v = save(v, true)
	v = save(v, "Sie spielte sehr mutig.") // back in the report with another text: both change
	save(v, "Sie sang.")
}

// Another subject would put the texts of a block under it, before its teachers: refused while a report that is written holds one.
func TestBlock_otherModules(t *testing.T) {
	s := newSite(t)
	l, id := s.withModules()
	l.of[s.julia] = []people.AttendedModule{s.lesson(maths, "Algebra", []int{1}, inSubject(s.subject(), ""))}
	other := s.text(`SELECT subject_id::text FROM subjects WHERE subject_id <> $1::uuid ORDER BY name LIMIT 1`, s.subject())
	set := func(subject, sentence string) error {
		b := s.block(id, "Mathematik")
		_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion,
			ModuleSettings: &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, SubjectId: subject, OpeningOne: sentence}})
		return err
	}
	want(t, set(other, "Eins."), codes.OK, "")
	want(t, set(s.subject(), "Eins."), codes.OK, "")
	want(t, s.save("Lukas Meier", s.julia, part(t, s.mustReport("Lukas Meier", s.julia), "Mathematik", whole), write("Sie rechnete.")), codes.OK, "")
	want(t, set(other, "Eins."), codes.FailedPrecondition, "has_text:1")
	want(t, set(s.subject(), "Zwei."), codes.OK, "")
	if s.block(id, "Mathematik").ModuleSettings.SubjectId != s.subject() {
		t.Error("the subject changed")
	}
	// The way forward: the block goes, a new one takes the other subject, and the text stands in none of them.
	_, err := s.templates.ArchiveYearReportPart(s.as(admin), &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: partBlock, Id: s.block(id, "Mathematik").BlockId})
	want(t, err, codes.OK, "")
	s.addModules(s.get(id).Sections[2].SectionId, "Neu", &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, SubjectId: other})
	for _, sec := range s.mustReport(coach, s.julia).Sections {
		for _, f := range sec.Fields {
			if strings.Contains(words(f), "rechnete") {
				t.Errorf("%s holds the text of another subject", f.Name)
			}
		}
	}
}

// Whoever is no teacher any more neither reads nor writes her fields, and the coach writes them, also the description of the offering.
func TestFormerTeacher(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	was := s.writer("Lukas Meier")
	was.Active = false
	l.of[s.julia] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, inSubject("", "", was))}
	_, err := s.report("Lukas Meier", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	f := part(t, s.mustReport(coach, s.julia), "Theater", personal)
	if !slices.Equal(f.Responsible, []string{coach}) {
		t.Errorf("responsible: %v", f.Responsible)
	}
	open := must(s.reports.ListOpenFields(s.as(coach), &learningv1.ListOpenFieldsRequest{}))(t)
	if len(open.Groups) != 1 || open.Groups[0].General == nil {
		t.Fatalf("the coach is asked for %v", open.Groups)
	}
	describe := func(who string, version int64) error {
		_, err := s.reports.SaveGeneralDescription(s.as(who), &learningv1.SaveGeneralDescriptionRequest{IdempotencyKey: key(), ModuleId: theater, AcademicYearId: s.year(), Text: "Wir spielten.", RowVersion: version})
		return err
	}
	want(t, describe(coach, 0), codes.OK, "")
	want(t, describe("Lukas Meier", 1), codes.PermissionDenied, "offering")
	want(t, describe("Petra Lang", 1), codes.PermissionDenied, "offering")
	// With a teacher of the module the coach is not asked, and may not.
	l.of[s.julia][0].Teachers = []people.TextWriter{s.writer("Simon Hunziker")}
	want(t, describe(coach, 1), codes.PermissionDenied, "offering")

	// A named person and a coach whose role as a teacher is over, while she keeps the one of the secretary.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = ANY($1::uuid[])`, []string{s.user(coach), s.user("Petra Lang")}, int32(authz.RoleSecretary))
	s.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) SELECT x::uuid, $2, '2027-06-06', '2027-06-01' FROM unnest($1::text[]) x`,
		[]string{s.user(coach), s.user("Petra Lang")}, int32(authz.RoleTeacher))
	r := s.mustReport(admin, s.julia)
	if f := find(t, r, "Persönlicher Schlusssatz"); slices.Contains(f.Responsible, coach) {
		t.Errorf("the former teacher answers for the report: %v", f.Responsible)
	}
	for _, p := range s.get(s.text(`SELECT template_id::text FROM year_report_templates`)).Team {
		if p.Name == "Petra Lang" && p.Active {
			t.Error("a former teacher is active in the team")
		}
	}
}

// Staff read about their own child what they read as a guardian: no draft, no field, no finished report before its day, and no print.
func TestOwnChild(t *testing.T) {
	s := newSite(t)
	l, _ := s.withModules()
	for _, id := range []string{s.julia, s.levin} {
		l.of[id] = []people.AttendedModule{s.lesson(theater, "Theater", []int{2}, func(m *people.AttendedModule) { m.Personal.Draft = "Gut." })}
	}
	link := func(who, child string) {
		s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2027-01-01', '2027-01-01')`, s.user(who))
		s.exec(`INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM guardians WHERE user_id = $1::uuid`,
			s.user(who), child)
	}
	link("Lukas Meier", s.julia)
	open := must(s.reports.ListOpenFields(s.as("Lukas Meier"), &learningv1.ListOpenFieldsRequest{}))(t)
	if len(open.Groups) != 1 || len(open.Groups[0].Children) != 1 || open.Groups[0].Children[0].StudentId != s.levin {
		t.Fatalf("%v", open.Groups)
	}
	_, err := s.report("Lukas Meier", s.julia)
	want(t, err, codes.PermissionDenied, "year_report")
	f := part(t, s.mustReport(coach, s.julia), "Theater", personal)
	if !slices.Equal(f.Responsible, []string{coach}) {
		t.Errorf("responsible: %v", f.Responsible)
	}
	want(t, s.save("Lukas Meier", s.julia, f, write("x")), codes.PermissionDenied, "year_report")

	// Also as the deputy of the child's coach, and as the one who reads her reports as the second.
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-01,2027-07-01)', '2027-06-01')`, s.user(coach), s.user("Lukas Meier"))
	if own := s.open("Lukas Meier"); len(own.Coachees) == 0 || slices.ContainsFunc(own.Coachees, func(c *learningv1.YearReportCoachee) bool { return c.StudentId == s.julia }) {
		t.Errorf("the coachees of a deputy whose own child is one of them: %v", own.Coachees)
	}
	want(t, s.pair(s.text(`SELECT template_id::text FROM year_report_templates`), coach, "Lukas Meier", ""), codes.OK, "")
	want(t, s.handOn(coach, s.julia), codes.FailedPrecondition, "no_reader")
	s.exec(`DELETE FROM year_report_readers`)

	// The team, the school admin and the lists; and a person whom a pickup restriction names.
	link(admin, s.julia)
	s.exec(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at) VALUES ($1::uuid, 'P. Lang', $2::uuid, 'KESB 1', '[2027-01-01,)', '2027-01-01')`,
		s.julia, s.user("Petra Lang"))
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	for _, who := range []string{"Lukas Meier", "Petra Lang", admin} {
		_, err := s.report(who, s.julia)
		want(t, err, codes.PermissionDenied, "year_report")
		_, err = s.reports.GetYearReportFile(s.as(who), &learningv1.GetYearReportFileRequest{StudentId: s.julia})
		want(t, err, codes.PermissionDenied, "year_report")
		for _, r := range must(s.reports.ListYearReports(s.as(who), &learningv1.ListYearReportsRequest{}))(t).Reports {
			if r.StudentId == s.julia {
				t.Errorf("%s finds the report of an own child in the list", who)
			}
		}
	}
	_, err = s.reports.RequestYearReportPrint(s.as(admin), &learningv1.RequestYearReportPrintRequest{IdempotencyKey: key(), AcademicYearId: s.year()})
	want(t, err, codes.FailedPrecondition, "none_finished")
	if _, err := s.report("Simon Hunziker", s.julia); err != nil {
		t.Errorf("another teacher reads the finished report: %v", err)
	}
}
