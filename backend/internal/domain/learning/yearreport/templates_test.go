package yearreport_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

func ptr[T any](v T) *T { return &v }

func titles(t *learningv1.YearReportTemplate) []string {
	var out []string
	for _, s := range t.Sections {
		out = append(out, s.Title)
	}
	return out
}

// UJ-02.S80: the template comes from the starting template in its language; each part is saved on its own, with one audit row each and
// nobody told; the sections move.
func TestTemplate_putTogether(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	list := must(s.templates.ListYearReportTemplates(karin, &learningv1.ListYearReportTemplatesRequest{}))(t)
	if len(list.Templates) != 0 || list.YearName != "2026/27" || len(list.Levels) != 5 || len(list.Sites) != 2 || len(list.Languages) != 4 || len(list.Starts) != 3 {
		t.Fatalf("before the first template: %v", list)
	}
	id := s.create(s.level, s.lernwil, sentences, "de-CH")
	tpl := s.get(id)
	if want := []string{"", "Lernen und Arbeiten", "Rückmeldungen aus den Modulen", "Besondere Wochen und Anlässe", "Entwicklung im Schulalltag", "Angebote", "Zum Schluss"}; !slices.Equal(titles(tpl), want) {
		t.Fatalf("%q", titles(tpl))
	}
	if tpl.LevelName != "Mittelstufe" || tpl.SiteName != "Lernwil" || tpl.Title != "Jahresbericht" || tpl.Guide == "" || !slices.Contains(tpl.Placeholders, "{Vorname}") ||
		tpl.ThreeForms != "{ihre/seine/die}" || !tpl.TeamTeachers || tpl.TeamCare || tpl.Past {
		t.Errorf("%v", tpl)
	}
	// Without the epochs the reports open 60 days before the year ends, 2027-07-02.
	if o := tpl.OpensOn; o.Year != 2027 || o.Month != 5 || o.Day != 3 {
		t.Errorf("opens on %v", o)
	}
	goals := s.block(id, "Ziele")
	if len(goals.Sentences) != 3 || goals.Sentences[1].Example != "Sie setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran." {
		t.Errorf("%v", goals)
	}
	if b := s.block(id, "Einstiegssatz"); b.Example != "Mia Muster kam am 15. August 2023 an unsere Schule (Spiel-Schule)." {
		t.Errorf("%q", b.Example)
	}
	audits := s.number(`SELECT count(*) FROM admin_audit_log`)
	move := func(title string, up bool) {
		t.Helper()
		now := s.get(id)
		i := slices.Index(titles(now), title)
		must(s.templates.MoveYearReportPart(karin, &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: learningv1.YearReportPart_YEAR_REPORT_PART_SECTION,
			Id: now.Sections[i].SectionId, Up: up, OrderVersion: now.OrderVersion}))(t)
	}
	move("Angebote", true)
	move("", true) // the first one stays where it is
	now := s.get(id)
	if got := titles(now); !slices.Equal(got[4:6], []string{"Angebote", "Entwicklung im Schulalltag"}) || got[0] != "" {
		t.Errorf("%q", got)
	}
	last := now.Sections[6]
	sec := must(s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, SectionId: last.SectionId, Title: "Schlusswort", RowVersion: last.RowVersion}))(t)
	if sec.RowVersion != 2 || sec.SavedAt.AsTime().In(time.UTC).Format("15:04") != "07:00" {
		t.Errorf("%v", sec)
	}
	weeks := s.block(id, "Besondere Wochen und Anlässe")
	must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: weeks.BlockId, RowVersion: weeks.RowVersion,
		Text: ptr("Im Juni verbrachte {Vorname} mit der ganzen Schule eine Projektwoche zum Thema Wasser.")}))(t)
	daily := s.block(id, "Beobachtungen aus dem Schulalltag")
	must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: daily.BlockId, RowVersion: daily.RowVersion,
		People: &learningv1.YearReportPeopleList{UserIds: []string{s.user("Claudia Schmid")}}}))(t)
	people := must(s.templates.GetYearReportPeople(karin, &learningv1.GetYearReportPeopleRequest{TemplateId: id}))(t)
	proposed := []string{s.user("Daniel Ryser"), s.user("Petra Lang")}
	slices.Sort(proposed)
	if got := slices.Sorted(slices.Values(people.ProposedUserIds)); !slices.Equal(got, proposed) || len(people.People) != 7 {
		t.Errorf("the proposal %v of %v", got, people.People)
	}
	must(s.templates.SaveYearReportTeam(karin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Teachers: true,
		UserIds: append(proposed, s.user("Ruth Ammann"))}))(t)
	tpl = s.get(id)
	if len(tpl.Team) != 3 || s.block(id, "Beobachtungen aus dem Schulalltag").People[0].Name != "Claudia Schmid" || tpl.Sections[6].Title != "Schlusswort" ||
		s.block(id, "Besondere Wochen und Anlässe").Example != "Im Juni verbrachte Mia mit der ganzen Schule eine Projektwoche zum Thema Wasser." {
		t.Errorf("%v", tpl)
	}
	if n := s.number(`SELECT count(*) FROM admin_audit_log`) - audits; n != 5 {
		t.Errorf("%d audit rows for five changes", n)
	}
	if n := s.number(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices", n)
	}
	if n := count(s.events(), yearreport.EventTemplate); n != 6 {
		t.Errorf("%d live events", n)
	}
	list = must(s.templates.ListYearReportTemplates(karin, &learningv1.ListYearReportTemplatesRequest{}))(t)
	if len(list.Templates) != 1 || list.Templates[0].Students != 9 || list.Templates[0].Sections != 7 {
		t.Errorf("%v", list.Templates)
	}
}

// A new block, a second one of each kind, the title and the enclosure; what is wrong is refused with the name of the field.
func TestTemplate_partsAndRefusals(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.create(s.level, "", subjects, "fr-CH")
	if tpl := s.get(id); tpl.Sections[1].Title != "L'année en bref" || !tpl.EnclosesOverview || tpl.SiteName != "" {
		t.Errorf("%v", tpl)
	}
	_, err := s.templates.CreateYearReportTemplate(karin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), LevelId: s.level, Start: sentences, Language: "de-CH"})
	want(t, err, codes.AlreadyExists, "template")
	for message, req := range map[string]*learningv1.CreateYearReportTemplateRequest{
		"start":           {IdempotencyKey: key(), Language: "de-CH"},
		"level_id":        {IdempotencyKey: key(), LevelId: s.julia, Start: sentences, Language: "de-CH"},
		"site_id":         {IdempotencyKey: key(), SiteId: "x", Start: sentences, Language: "de-CH"},
		"language":        {IdempotencyKey: key(), Start: sentences, Language: "rm-CH"},
		"idempotency_key": {IdempotencyKey: "x", Start: sentences, Language: "de-CH"},
	} {
		_, err := s.templates.CreateYearReportTemplate(karin, req)
		want(t, err, codes.InvalidArgument, message)
	}
	s.exec(`UPDATE school_settings SET languages = '{de-CH}'`)
	_, err = s.templates.CreateYearReportTemplate(karin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), Start: sentences, Language: "fr-CH"})
	want(t, err, codes.InvalidArgument, "language")

	section := s.get(id).Sections[0].SectionId
	add := func(kind learningv1.YearReportBlockKind, set func(*learningv1.SaveYearReportBlockRequest)) (*learningv1.SaveYearReportBlockResponse, error) {
		req := &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: section, Kind: kind, Name: ptr("Neu")}
		set(req)
		return s.templates.SaveYearReportBlock(karin, req)
	}
	const (
		list  = learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_SENTENCE
		text  = learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT
		write = learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT
	)
	must(add(write, func(r *learningv1.SaveYearReportBlockRequest) {
		r.MaxLength, r.MayBeEmpty, r.Heading, r.Responsible = ptr(int32(200)), ptr(true), ptr("Titel"), ptr(learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_PEOPLE)
		r.People = &learningv1.YearReportPeopleList{UserIds: []string{s.user("Lukas Meier")}}
	}))(t)
	b := s.block(id, "Neu")
	if b.MaxLength != 200 || !b.Optional || b.Heading != "Titel" || len(b.People) != 1 || b.RowVersion != 1 {
		t.Errorf("%v", b)
	}
	for message, set := range map[string]func(*learningv1.SaveYearReportBlockRequest){
		"name":    func(r *learningv1.SaveYearReportBlockRequest) { r.Name = ptr(" ") },
		"heading": func(r *learningv1.SaveYearReportBlockRequest) { r.Heading = ptr(strings.Repeat("x", 121)) },
		"begins_with": func(r *learningv1.SaveYearReportBlockRequest) {
			r.BeginsWith = ptr(learningv1.YearReportBegin_YEAR_REPORT_BEGIN_NOTHING)
		},
		"max_length": func(r *learningv1.SaveYearReportBlockRequest) { r.MaxLength = ptr(int32(99)) },
		"responsible": func(r *learningv1.SaveYearReportBlockRequest) {
			r.Responsible = ptr(learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_UNSPECIFIED)
		},
		"people": func(r *learningv1.SaveYearReportBlockRequest) {
			r.People = &learningv1.YearReportPeopleList{UserIds: []string{s.user("Andrea Brunner")}}
		},
		"kind": func(r *learningv1.SaveYearReportBlockRequest) { r.Text = ptr("ein Text") },
	} {
		_, err := add(write, set)
		want(t, err, codes.InvalidArgument, message)
	}
	_, err = add(text, func(r *learningv1.SaveYearReportBlockRequest) { r.MayBeEmpty = ptr(true) })
	want(t, err, codes.InvalidArgument, "kind")
	_, err = add(text, func(r *learningv1.SaveYearReportBlockRequest) { r.Text = ptr("{Prenom}") })
	want(t, err, codes.InvalidArgument, "text:unknown:{Prenom}:{Prénom}")
	_, err = add(list, func(r *learningv1.SaveYearReportBlockRequest) { r.Name = nil })
	want(t, err, codes.InvalidArgument, "name")
	_, err = add(learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_UNSPECIFIED, func(*learningv1.SaveYearReportBlockRequest) {})
	want(t, err, codes.InvalidArgument, "kind")
	_, err = s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), SectionId: key(), Kind: list, Name: ptr("x")})
	want(t, err, codes.NotFound, "section")
	_, err = s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: key()})
	want(t, err, codes.NotFound, "block")

	// The title, the guide and the enclosure; a new section; the same request twice does nothing twice.
	req := &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Title: ptr("Rapport de formation"), Guide: ptr("Au passé."), EnclosesOverview: ptr(false)}
	first := must(s.templates.SaveYearReportTemplate(karin, req))(t)
	again := must(s.templates.SaveYearReportTemplate(karin, req))(t)
	if tpl := s.get(id); first.RowVersion != again.RowVersion || tpl.RowVersion != first.RowVersion || tpl.Title != "Rapport de formation" || tpl.EnclosesOverview || tpl.Guide != "Au passé." {
		t.Errorf("%v %v %v", first, again, tpl)
	}
	for message, r := range map[string]*learningv1.SaveYearReportTemplateRequest{"title": {Title: ptr("")}, "guide": {Guide: ptr(strings.Repeat("x", 4001))}, "template_id": {TemplateId: "x"}} {
		r.IdempotencyKey = key()
		_, err := s.templates.SaveYearReportTemplate(karin, r)
		want(t, err, codes.InvalidArgument, message)
	}
	created := must(s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, Title: "Annexe"}))(t)
	if tpl := s.get(id); tpl.Sections[len(tpl.Sections)-1].SectionId != created.SectionId {
		t.Errorf("%q", titles(tpl))
	}
	_, err = s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, Title: strings.Repeat("x", 121)})
	want(t, err, codes.InvalidArgument, "title")
	_, err = s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, SectionId: key()})
	want(t, err, codes.NotFound, "section")

	// A section goes only when it is empty; a level and a site a template is for stay.
	archive := func(part learningv1.YearReportPart, x string) error {
		_, err := s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x})
		return err
	}
	want(t, archive(learningv1.YearReportPart_YEAR_REPORT_PART_SECTION, section), codes.FailedPrecondition, "section_not_empty")
	if err := archive(learningv1.YearReportPart_YEAR_REPORT_PART_SECTION, created.SectionId); err != nil {
		t.Error(err)
	}
	want(t, archive(learningv1.YearReportPart_YEAR_REPORT_PART_SECTION, created.SectionId), codes.OK, "") // it is out already
	_, err = s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, SectionId: created.SectionId, Title: "x", RowVersion: created.RowVersion})
	want(t, err, codes.NotFound, "section")
	want(t, archive(learningv1.YearReportPart_YEAR_REPORT_PART_UNSPECIFIED, section), codes.InvalidArgument, "part")
	other := s.create("", "", subjects, "de-CH")
	_, err = s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: other, Part: learningv1.YearReportPart_YEAR_REPORT_PART_BLOCK, Id: b.BlockId})
	want(t, err, codes.NotFound, "block")
}

// UJ-02.S81: the preview says for each pasted line what happens; while one is wrong nothing is saved.
func TestSentences(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.create(s.level, s.lernwil, sentences, "de-CH")
	goals := s.block(id, "Ziele")
	pasted := func(last string) string {
		return "plante die eigenen Ziele jede Woche neu.\n- erreichte {ihre/seine/die} Ziele mit etwas Geduld.\r\n\n2) setzte sich gemeinsam mit uns Ziele und arbeitete  selbständig daran.\n" + last
	}
	check := func(last string) []*learningv1.YearReportLine {
		return must(s.templates.CheckYearReportSentences(karin, &learningv1.CheckYearReportSentencesRequest{BlockId: goals.BlockId, Lines: pasted(last)}))(t).Lines
	}
	lines := check("freute sich über {Vornahme}s Erfolge.")
	if len(lines) != 4 || lines[1].Text != "erreichte {ihre/seine/die} Ziele mit etwas Geduld." || lines[1].Example != "Sie erreichte ihre Ziele mit etwas Geduld." || !lines[2].Known ||
		lines[3].Problem != "unknown:{Vornahme}:{Vorname}" {
		t.Fatalf("%v", lines)
	}
	add := func(last string) (*learningv1.AddYearReportSentencesResponse, error) {
		return s.templates.AddYearReportSentences(karin, &learningv1.AddYearReportSentencesRequest{IdempotencyKey: key(), BlockId: goals.BlockId, Lines: pasted(last)})
	}
	_, err := add("freute sich über {ihre/seine} Erfolge.")
	want(t, err, codes.InvalidArgument, "lines")
	if n := len(s.block(id, "Ziele").Sentences); n != 3 {
		t.Errorf("%d sentences after a refused list", n)
	}
	if got := must(add("freute sich über {ihre/seine/die} Erfolge."))(t); got.Added != 3 {
		t.Errorf("%v", got)
	}
	after := s.block(id, "Ziele")
	if len(after.Sentences) != 6 || after.Sentences[5].Text != "freute sich über {ihre/seine/die} Erfolge." {
		t.Fatalf("%v", after.Sentences)
	}
	if got := must(add("freute sich über {ihre/seine/die} Erfolge."))(t); got.Added != 0 {
		t.Errorf("the same list again adds %v", got)
	}
	// How a sentence begins changes every example.
	must(s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: goals.BlockId, RowVersion: after.RowVersion,
		BeginsWith: ptr(learningv1.YearReportBegin_YEAR_REPORT_BEGIN_FIRST_NAME)}))(t)
	if got := s.block(id, "Ziele").Sentences[4].Example; got != "Mia erreichte ihre Ziele mit etwas Geduld." {
		t.Error(got)
	}
	long := strings.TrimSuffix(strings.Repeat("ein neuer Satz\n", 1), "\n")
	for i := range 58 {
		long += "\nein neuer Satz " + strings.Repeat("x", i+1)
	}
	if got := must(s.templates.CheckYearReportSentences(karin, &learningv1.CheckYearReportSentencesRequest{BlockId: goals.BlockId, Lines: long}))(t); !got.TooMany {
		t.Error("65 sentences fit into a list of 60")
	}
	_, err = s.templates.AddYearReportSentences(karin, &learningv1.AddYearReportSentencesRequest{IdempotencyKey: key(), BlockId: goals.BlockId, Lines: long})
	want(t, err, codes.InvalidArgument, "too_many")
	_, err = s.templates.CheckYearReportSentences(karin, &learningv1.CheckYearReportSentencesRequest{BlockId: s.block(id, "Einstiegssatz").BlockId})
	want(t, err, codes.NotFound, "block")
	_, err = s.templates.CheckYearReportSentences(karin, &learningv1.CheckYearReportSentencesRequest{BlockId: key()})
	want(t, err, codes.NotFound, "block")

	// One sentence: changed, taken out, brought back.
	x := after.Sentences[0]
	save := func(text string, version int64) error {
		_, err := s.templates.SaveYearReportSentence(karin, &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: key(), SentenceId: x.SentenceId, Text: text, RowVersion: version})
		return err
	}
	want(t, save("{Vorname", 1), codes.InvalidArgument, "text:brace")
	want(t, save(strings.Repeat("x", 601), 1), codes.InvalidArgument, "text:too_long")
	want(t, save(after.Sentences[1].Text, 1), codes.AlreadyExists, "sentence")
	if err := save("setzte sich Ziele.", 1); err != nil {
		t.Fatal(err)
	}
	want(t, save("setzte sich andere Ziele.", 1), codes.Aborted, "stale")
	part := learningv1.YearReportPart_YEAR_REPORT_PART_SENTENCE
	must(s.templates.ArchiveYearReportPart(karin, &learningv1.ArchiveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x.SentenceId}))(t)
	if all := s.block(id, "Ziele").Sentences; !all[5].Archived || all[5].SentenceId != x.SentenceId {
		t.Errorf("%v", all)
	}
	must(s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: part, Id: x.SentenceId}))(t)
	if all := s.block(id, "Ziele").Sentences; all[5].SentenceId != x.SentenceId || all[5].Archived {
		t.Errorf("%v", all)
	}
	_, err = s.templates.RestoreYearReportPart(karin, &learningv1.RestoreYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: learningv1.YearReportPart_YEAR_REPORT_PART_SECTION, Id: x.SentenceId})
	want(t, err, codes.NotFound, "section")
}

// Two school admins at once: of two changes of one part, and of two new orders, exactly one is saved; the other is refused and loses
// nothing (UJ-02.E90).
func TestTemplate_twoAdmins(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	id := s.create(s.level, s.lernwil, sentences, "de-CH")
	b, tpl := s.block(id, "Text der Schule"), s.get(id)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			if i%2 == 0 {
				_, errs[i] = s.templates.SaveYearReportBlock(karin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: key(), BlockId: b.BlockId, RowVersion: b.RowVersion, Text: ptr("Text " + key())})
				return
			}
			_, errs[i] = s.templates.MoveYearReportPart(karin, &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), TemplateId: id, Part: learningv1.YearReportPart_YEAR_REPORT_PART_SECTION,
				Id: tpl.Sections[2].SectionId, OrderVersion: tpl.OrderVersion})
		})
	}
	wg.Wait()
	for kind := range 2 {
		ok := 0
		for i := kind; i < len(errs); i += 2 {
			if errs[i] == nil {
				ok++
			} else {
				want(t, errs[i], codes.Aborted, "stale")
			}
		}
		if ok != 1 {
			t.Errorf("%d of four saves of the same part went through", ok)
		}
	}
	for _, stale := range []error{
		func() error {
			_, err := s.templates.SaveYearReportTeam(karin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: 99})
			return err
		}(),
		func() error {
			_, err := s.templates.SaveYearReportTemplate(karin, &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: 99, Title: ptr("x")})
			return err
		}(),
		func() error {
			_, err := s.templates.SaveYearReportSection(karin, &learningv1.SaveYearReportSectionRequest{IdempotencyKey: key(), TemplateId: id, SectionId: tpl.Sections[0].SectionId, RowVersion: 99, Title: "x"})
			return err
		}(),
	} {
		want(t, stale, codes.Aborted, "stale")
	}
	// In the next school year the template can be read, not changed.
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.clock.Set(at(2028, time.April, 10))
	if !s.get(id).Past {
		t.Error("a template of the last school year is not past")
	}
	_, err := s.templates.SaveYearReportTemplate(karin, &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, Title: ptr("x")})
	want(t, err, codes.FailedPrecondition, "past_year")
}

// What a request names twice or under another person's key, and a database that fails, answer without detail.
func TestTemplate_errors(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	k := key()
	must(s.templates.CreateYearReportTemplate(karin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: k, Start: sentences, Language: "de-CH"}))(t)
	_, err := s.templates.CreateYearReportTemplate(s.as("Lukas Meier"), &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: k, Start: sentences, Language: "de-CH"})
	want(t, err, codes.InvalidArgument, "idempotency_key")
	_, err = s.templates.CreateYearReportTemplate(bg, &learningv1.CreateYearReportTemplateRequest{})
	want(t, err, codes.Unauthenticated, "")
	_, err = s.templates.GetYearReportTemplate(karin, &learningv1.GetYearReportTemplateRequest{TemplateId: key()})
	want(t, err, codes.NotFound, "template")
	_, err = s.templates.GetYearReportPeople(karin, &learningv1.GetYearReportPeopleRequest{TemplateId: key()})
	want(t, err, codes.NotFound, "template")
	for _, e := range []error{
		second(s.templates.GetYearReportTemplate(karin, &learningv1.GetYearReportTemplateRequest{})),
		second(s.templates.GetYearReportPeople(karin, &learningv1.GetYearReportPeopleRequest{})),
		second(s.templates.CheckYearReportSentences(karin, &learningv1.CheckYearReportSentencesRequest{})),
		second(s.templates.MoveYearReportPart(karin, &learningv1.MoveYearReportPartRequest{IdempotencyKey: key(), Part: 1})),
	} {
		want(t, e, codes.InvalidArgument, "")
	}
	s.exec(`ALTER TABLE year_report_templates RENAME TO gone`)
	for _, e := range []error{
		second(s.templates.ListYearReportTemplates(karin, &learningv1.ListYearReportTemplatesRequest{})),
		second(s.templates.GetYearReportTemplate(karin, &learningv1.GetYearReportTemplateRequest{TemplateId: key()})),
		second(s.templates.CreateYearReportTemplate(karin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), Start: sentences, Language: "de-CH"})),
		second(s.reports.GetYearReport(karin, &learningv1.GetYearReportRequest{StudentId: s.julia})),
		second(s.reports.ListYearReports(karin, &learningv1.ListYearReportsRequest{})),
	} {
		if status.Code(e) != codes.Internal || strings.Contains(e.Error(), "year_report_templates") {
			t.Error(e)
		}
	}
}

func second[T any](_ T, err error) error { return err }

var _ people.ReportFollower = yearreport.FactsChanged
