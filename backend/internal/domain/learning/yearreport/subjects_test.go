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

// The report by subject, the self modules, the field of one child and the enclosure (slice 6B.6; UJ-02.S17, S97, S98, E96).

// bySubject is the template *Mittelstufe · Lernwil* by subjects.
func (s *site) bySubject() (*lessons, string) {
	s.t.Helper()
	l := &lessons{s: s, of: map[string][]people.AttendedModule{}}
	s.hooks.SetOfferingTexts(l)
	id := s.create(s.level, s.lernwil, subjects, "de-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03' WHERE template_id = $1::uuid`, id)
	return l, id
}

func (s *site) subjectNamed(name string) string {
	s.t.Helper()
	return s.text(`SELECT subject_id::text FROM subjects WHERE name = $1`, name)
}

// names are the names of the fields of a report, each once.
func fieldNames(r *learningv1.YearReport) []string {
	var out []string
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if !slices.Contains(out, f.Name) {
				out = append(out, f.Name)
			}
		}
	}
	return out
}

func TestSubjects_aFieldForEach(t *testing.T) {
	s := newSite(t)
	l, id := s.bySubject()
	math, german := s.subjectNamed("Mathematik"), s.subjectNamed("Deutsch")
	of := func(subject, name string, counts bool) func(*people.AttendedModule) {
		return func(m *people.AttendedModule) {
			m.SubjectID, m.Subject, m.Counts, m.Summary, m.Personal.Draft = subject, name, counts, false, "Gut."
		}
	}
	petra := []people.TextWriter{{ID: s.user("Petra Lang"), Name: "Petra Lang", Active: true}}
	l.of[s.julia] = []people.AttendedModule{
		s.lesson(maths, "Algebra", []int{1}, of(math, "Mathematik", true)),
		s.lesson(theater, "Deutsch: Rechtschreibung", []int{2, 3}, func(m *people.AttendedModule) { of(german, "Deutsch", true)(m); m.Teachers = petra }),
		s.lesson(photo, "Fotografie", []int{4}, of("", "", true)),
		s.lesson("44444444-4444-4444-8444-444444444444", "Klassenrat", []int{1}, of("", "", false)),
	}
	r := s.mustReport(coach, s.julia)
	equal(t, "the fields", fieldNames(r), "Einleitung", "Das Schuljahr im Überblick", "Deutsch", "Mathematik", "Weitere Module", "Selbstmodule und Projekte")
	is(t, part(t, r, "Deutsch", opening), stateAutomatic, "Julia war während zwei Epochen im Modul «Deutsch: Rechtschreibung».")
	is(t, part(t, r, "Deutsch", whole), stateDraft, "Gut.")
	is(t, part(t, r, "Weitere Module", opening), stateAutomatic, "Julia war in der 4. Epoche im Modul «Fotografie».")

	// Each teacher reads and writes the fields of the subjects she taught, nothing else.
	his, hers := s.mustReport("Lukas Meier", s.julia), s.mustReport("Petra Lang", s.julia)
	equal(t, "Lukas Meier reads", fieldNames(his), "Mathematik", "Weitere Module")
	equal(t, "Petra Lang reads", fieldNames(hers), "Deutsch")
	want(t, s.save("Petra Lang", s.julia, part(t, r, "Mathematik", whole), write("x")), codes.PermissionDenied, "year_report")
	want(t, s.save("Lukas Meier", s.julia, part(t, r, "Weitere Module", whole), write("Julia fotografierte.")), codes.OK, "")
	want(t, s.save("Petra Lang", s.julia, part(t, hers, "Deutsch", whole), write("Julia schrieb viel.")), codes.OK, "")
	open := must(s.reports.ListOpenFields(s.as("Lukas Meier"), &learningv1.ListOpenFieldsRequest{}))(t)
	if len(open.Groups) != 2 || open.Groups[0].Title != "Mathematik" || open.Groups[0].ModuleId != "" || open.Groups[1].Title != "Weitere Module" || open.Groups[0].Children[0].Lead != "Julia war in der 1. Epoche im Modul «Algebra»." {
		t.Errorf("his open fields: %v", open.Groups)
	}

	// A subject with a block of its own stands there and nowhere else; two blocks for every subject are refused.
	section := s.get(id).Sections[2].SectionId
	s.addModules(section, "Mathe allein", &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, SubjectId: math, OpeningOne: "Mathe."})
	r = s.mustReport(coach, s.julia)
	equal(t, "with a block of its own", fieldNames(r), "Einleitung", "Das Schuljahr im Überblick", "Deutsch", "Weitere Module", "Mathe allein", "Selbstmodule und Projekte")
	name := "Nochmals"
	_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: section, Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_MODULES,
		Name: &name, ModuleSettings: &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_EVERY_SUBJECT}})
	want(t, err, codes.FailedPrecondition, "twice")

	// A field with text stays when her last module of the subject goes, and says so; one without a text goes.
	l.of[s.julia] = l.of[s.julia][:1]
	r = s.mustReport(coach, s.julia)
	equal(t, "after she left them", fieldNames(r), "Einleitung", "Das Schuljahr im Überblick", "Deutsch", "Weitere Module", "Mathe allein", "Selbstmodule und Projekte")
	if f := part(t, r, "Deutsch", whole); !f.NoModule || words(f) != "Julia schrieb viel." || !slices.Equal(f.Responsible, []string{coach}) {
		t.Errorf("%v", f)
	}
	if part(t, r, "Mathe allein", whole).NoModule {
		t.Error("a field with a module says that it has none")
	}

	// In the finished report each subject has its name above it.
	want(t, s.save(coach, s.julia, find(t, r, "Einleitung"), write("Julia ist da.")), codes.OK, "")
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	var heads []string
	for _, sec := range s.mustReport(coach, s.julia).Text {
		for _, p := range sec.Paragraphs {
			heads = append(heads, p.Heading+": "+p.Text)
		}
	}
	equal(t, "the finished report", heads, ": Julia ist da.", "Deutsch: Julia schrieb viel.", "Weitere Module: Julia fotografierte.", ": Mathe. Gut.")
}

func TestSelfModules(t *testing.T) {
	s := newSite(t)
	l, id := s.bySubject()
	l.of[s.julia] = []people.AttendedModule{{ID: photo, Title: "Solar-Wetterstation", Epochs: []int{2}, Self: true, Counts: true}}
	r := s.mustReport(coach, s.julia)
	f := part(t, r, "Selbstmodule und Projekte", opening)
	if is(t, f, stateEmpty, ""); f.Suggestion.GetText() != "Julia arbeitete an eigenen Modulen: «Solar-Wetterstation» in der 2. Epoche." || !f.Optional {
		t.Errorf("%v", f)
	}
	is(t, part(t, r, "Selbstmodule und Projekte", whole), stateEmpty, "")
	want(t, s.save(coach, s.julia, f, write(f.Suggestion.Text)), codes.OK, "")
	f = part(t, s.mustReport(coach, s.julia), "Selbstmodule und Projekte", opening)
	if is(t, f, stateWritten, "Julia arbeitete an eigenen Modulen: «Solar-Wetterstation» in der 2. Epoche."); f.Suggestion != nil {
		t.Errorf("%v", f.Suggestion)
	}
	l.of[s.julia] = append(l.of[s.julia], people.AttendedModule{ID: maths, Title: "Roman", Epochs: []int{3, 4}, Self: true})
	if f = part(t, s.mustReport(coach, s.julia), "Selbstmodule und Projekte", opening); !strings.HasSuffix(f.Suggestion.GetText(), "«Solar-Wetterstation» in der 2. Epoche und «Roman» in der 3. und 4. Epoche.") {
		t.Errorf("%v", f.Suggestion)
	}
	// Without a self module there is the text alone, and without the modules nothing of the block.
	if r := s.mustReport(coach, s.levin); len(r.Sections[len(r.Sections)-1].Fields) != 1 {
		t.Errorf("%v", r.Sections)
	}
	b := s.block(id, "Selbstmodule und Projekte")
	if b.MaxLength != 1500 || b.Example != "Mia arbeitete an eigenen Modulen: «Bruchrechnen» in der 1. und 2. Epoche und «Geometrie» in der 3. Epoche." {
		t.Errorf("%v", b)
	}
	length := int32(300)
	_, err := s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, MaxLength: &length,
		ModuleSettings: &learningv1.YearReportModuleSettings{OpeningOne: "{Vorname}: {Module}"}})
	want(t, err, codes.OK, "")
	want(t, s.save(coach, s.levin, find(t, s.mustReport(coach, s.levin), "Selbstmodule und Projekte"), write(strings.Repeat("a", 301))), codes.InvalidArgument, "too_long:301:300")
	name := "Nochmals"
	_, err = s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: s.get(id).Sections[0].SectionId,
		Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_SELF_MODULES, Name: &name})
	want(t, err, codes.FailedPrecondition, "twice")
	s.hooks.SetOfferingTexts(nil)
	if has(s.mustReport(coach, s.levin), "Selbstmodule und Projekte") {
		t.Error("the block does not rest")
	}
	_, err = s.templates.SaveYearReportBlock(s.as(admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: s.get(id).Sections[0].SectionId,
		Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_SELF_MODULES, Name: &name})
	want(t, err, codes.FailedPrecondition, "no_modules")
}

func TestExtraFields(t *testing.T) {
	s := newSite(t)
	_, id := s.bySubject()
	type req = learningv1.SaveYearReportExtraFieldRequest
	section := s.get(id).Sections[2].SectionId
	save := func(who string, x *req) (string, error) {
		x.IdempotencyKey, x.StudentId = key(), s.julia
		out, err := s.reports.SaveYearReportExtraField(s.as(who), x)
		return out.GetExtraId(), err
	}
	remove := func(who, x string, withText bool) error {
		_, err := s.reports.RemoveYearReportExtraField(s.as(who), &learningv1.RemoveYearReportExtraFieldRequest{IdempotencyKey: key(), StudentId: s.julia, ExtraId: x, WithText: withText})
		return err
	}
	petra := s.user("Petra Lang")
	for _, x := range []struct {
		who  string
		r    *req
		code codes.Code
		text string
	}{
		{"Lukas Meier", &req{Title: "x", SectionId: section}, codes.PermissionDenied, "year_report"},
		{coach, &req{SectionId: section}, codes.InvalidArgument, "title"},
		{coach, &req{Title: "x"}, codes.InvalidArgument, "section_id"},
		{coach, &req{Title: "x", ExtraId: "?"}, codes.InvalidArgument, "extra_id"},
		{coach, &req{Title: "x", ExtraId: key()}, codes.NotFound, "extra"},
		{coach, &req{Title: "x", SectionId: section, ResponsibleUserId: "?"}, codes.InvalidArgument, "responsible_user_id"},
		{coach, &req{Title: "x", SectionId: section, ResponsibleUserId: s.user("Karin Tobler")}, codes.InvalidArgument, "responsible_user_id"},
	} {
		_, err := save(x.who, x.r)
		want(t, err, x.code, x.text)
	}
	bike, err := save(coach, &req{Title: "Werkstatt  Velo", SectionId: section, ResponsibleUserId: petra})
	want(t, err, codes.OK, "")
	r := s.mustReport(coach, s.julia)
	f := find(t, r, "Werkstatt Velo")
	if !f.Extra || f.State != stateOpen || f.Heading != "Werkstatt Velo" || f.ResponsibleUserId != petra || !slices.Equal(f.Responsible, []string{"Petra Lang"}) || len(r.Teachers) == 0 {
		t.Errorf("%v", f)
	}
	if has(s.mustReport(coach, s.levin), "Werkstatt Velo") {
		t.Error("it stands in another report too")
	}

	// Petra Lang finds it under *Noch offen*, reads only this field, and writes it.
	open := must(s.reports.ListOpenFields(s.as("Petra Lang"), &learningv1.ListOpenFieldsRequest{}))(t)
	if len(open.Groups) != 1 || open.Groups[0].Title != "Werkstatt Velo" || len(open.Groups[0].Children) != 1 || open.Groups[0].Children[0].Lead != "" {
		t.Fatalf("%v", open.Groups)
	}
	equal(t, "Petra Lang reads", fieldNames(s.mustReport("Petra Lang", s.julia)), "Werkstatt Velo")
	want(t, s.save("Petra Lang", s.julia, f, write("Julia flickte Schläuche.")), codes.OK, "")
	want(t, remove("Petra Lang", bike, true), codes.PermissionDenied, "year_report")

	// From the day after her role ended on she has no field any more; the coach writes it.
	s.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, $2, '2027-06-06', '2027-06-01')`, petra, int32(authz.RoleTeacher))
	if f = find(t, s.mustReport(coach, s.julia), "Werkstatt Velo"); !slices.Equal(f.Responsible, []string{coach}) {
		t.Errorf("responsible: %v", f.Responsible)
	}
	_, err = save(coach, &req{Title: "x", SectionId: section, ResponsibleUserId: petra})
	want(t, err, codes.InvalidArgument, "responsible_user_id")
	s.exec(`DELETE FROM role_terms`)

	// Renamed and given back to the coach; removing asks because of the text.
	_, err = save(coach, &req{ExtraId: bike, Title: "Velowerkstatt"})
	want(t, err, codes.OK, "")
	if f = find(t, s.mustReport(coach, s.julia), "Velowerkstatt"); words(f) != "Julia flickte Schläuche." || f.ResponsibleUserId != "" {
		t.Errorf("%v", f)
	}
	want(t, remove(coach, bike, false), codes.FailedPrecondition, "has_text")
	want(t, remove(coach, "?", false), codes.InvalidArgument, "extra_id")
	want(t, remove(coach, key(), false), codes.NotFound, "extra")
	second, err := save(coach, &req{Title: "Zweites", SectionId: section})
	want(t, err, codes.OK, "")
	want(t, remove(coach, second, false), codes.OK, "")
	s.exec(`UPDATE year_report_sections SET archived_at = now() WHERE section_id = $1::uuid`, section)
	if find(t, s.mustReport(coach, s.julia), "Velowerkstatt") == nil {
		t.Error("the text went with its section")
	}

	// It is printed with its title, and a correction has it as a text.
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	text := s.mustReport(coach, s.julia).Text
	if last := text[len(text)-1].Paragraphs; last[len(last)-1].Heading != "Velowerkstatt" {
		t.Errorf("%v", text)
	}
	_, err = save(coach, &req{Title: "x", SectionId: section})
	want(t, err, codes.FailedPrecondition, "finished")
	want(t, s.correct(coach, s.julia), codes.OK, "")
	_, err = save(coach, &req{Title: "x", SectionId: section})
	want(t, err, codes.FailedPrecondition, "correcting")
	f = find(t, s.mustReport(coach, s.julia), "Velowerkstatt")
	want(t, s.save(coach, s.julia, f, write("Julia flickte viele Schläuche.")), codes.OK, "")
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	if n := s.number(`SELECT count(*) FROM year_report_fields WHERE extra_id = $1::uuid AND text = 'Julia flickte viele Schläuche.'`, bike); n != 1 {
		t.Errorf("%d texts of the field", n)
	}
}

func TestOverview(t *testing.T) {
	s := newSite(t)
	l, id := s.bySubject()
	l.table = &people.YearOverview{Columns: []string{"Modul", "Fach", "abgeschl.", "Upgrade", "besucht", "nicht abgeschl."}, Total: "Ganzes Jahr: 80 %",
		Epochs: []people.OverviewEpoch{{Name: "Epoche 1", Share: "80 % der WS abgeschlossen", Sums: [4]string{"4,0", "0,0", "0,0", "1,0"},
			Rows: []people.OverviewRow{{Module: "Algebra", Subject: "Mathematik", Cells: [4]string{"4,0"}}, {Module: "Solar", Cells: [4]string{3: "1,0"}}}}}}
	r := s.mustReport(coach, s.julia)
	if o := r.Overview; o.GetTitle() != "Modulübersicht 2026/27" || len(o.Epochs) != 1 || o.Epochs[0].Rows[0].Cells[0] != "4,0" || len(o.Columns) != 6 {
		t.Fatalf("%v", o)
	}
	preview := s.preview(coach, s.julia)
	pages := pagesOf(preview.Pdf)
	if last := pages[len(pages)-1]; !strings.Contains(last, "Modulübersicht 2026/27") || !strings.Contains(last, "Algebra · Mathematik") || strings.Contains(last, "Einleitung") {
		t.Errorf("the last page: %q", last)
	}

	// A completion that changed after the preview is another report; what is finished keeps its table, also when it is corrected.
	l.table.Epochs[0].Share = "90 % der WS abgeschlossen"
	_, err := s.reports.FinishYearReport(s.as(coach), &learningv1.FinishYearReportRequest{IdempotencyKey: key(), StudentId: s.julia, ContentSha256: preview.ContentSha256, VisibleFrom: preview.VisibleFrom, OverrideReason: "x"})
	want(t, err, codes.Aborted, "stale")
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	l.table.Epochs[0].Share = "95 % der WS abgeschlossen"
	share := func(r *learningv1.YearReport) string { return r.Overview.GetEpochs()[0].GetShare() }
	if got := share(s.mustReport(coach, s.julia)); got != "90 % der WS abgeschlossen" {
		t.Errorf("the finished report: %s", got)
	}
	want(t, s.correct(coach, s.julia), codes.OK, "")
	want(t, s.finish(coach, s.julia, "Fertig."), codes.OK, "")
	if got := share(s.mustReport(coach, s.julia)); got != "90 % der WS abgeschlossen" {
		t.Errorf("the corrected report: %s", got)
	}

	// Without the setting, on a level without completion sheets and while the modules are off there is none.
	off := false
	tp := s.get(id)
	must(s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: tp.RowVersion, EnclosesOverview: &off}))(t)
	if s.mustReport(coach, s.levin).Overview != nil {
		t.Error("it is enclosed though the template says no")
	}
	s.exec(`UPDATE year_report_templates SET encloses_overview = true`)
	l.table = nil
	if s.mustReport(coach, s.levin).Overview != nil {
		t.Error("a table without data")
	}
	s.hooks.SetOfferingTexts(nil)
	if s.mustReport(coach, s.levin).Overview != nil {
		t.Error("a table without the modules")
	}
}
