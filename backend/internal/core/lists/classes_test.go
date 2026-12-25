package lists_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

func (s *school) classes(ctx context.Context, year string) (*corev1.GetClassListResponse, []*corev1.ClassListChild) {
	s.t.Helper()
	out := &sent[corev1.GetClassListResponse]{ctx: ctx}
	if err := s.svc.GetClassList(&corev1.GetClassListRequest{YearId: year}, out); err != nil {
		s.t.Fatal(err)
	}
	var children []*corev1.ClassListChild
	for _, m := range out.got {
		children = append(children, m.Children...)
	}
	return out.got[0], children
}

func (s *school) classesPdf(ctx context.Context, name string, req *corev1.ExportClassListPdfRequest) string {
	s.t.Helper()
	out := &sent[corev1.ExportClassListPdfResponse]{ctx: ctx}
	if err := s.svc.ExportClassListPdf(req, out); err != nil {
		s.t.Fatal(err)
	}
	var data []byte
	for _, m := range out.got {
		if m.File.FileName != name {
			s.t.Errorf("the file is %q", m.File.FileName)
		}
		data = append(data, m.File.Data...)
	}
	return string(pdftest.Plain(data))
}

// runs is the list as "level/class count" in its order.
func (s *school) runs(first *corev1.GetClassListResponse, list []*corev1.ClassListChild) []string {
	level := map[string]string{}
	for _, l := range first.Head.Levels {
		level[l.Id] = l.Name
	}
	var out []string
	n, last := 0, ""
	for _, c := range list {
		if name := level[c.LevelId] + "/" + c.ClassName; name != last {
			n, last = 0, name
			out = append(out, "")
		}
		n++
		out[len(out)-1] = fmt.Sprintf("%s %d", last, n)
	}
	return out
}

func line(c *corev1.ClassListChild) string {
	return strings.Join([]string{c.LastName, c.FirstName, c.ClassName, c.CoachName}, " | ")
}

// years adds the school years of UJ-17.S127: 2025/26, in which Leo changed class and Lara left, and 2027/28 with Leo only.
func (s *school) years() (before, after string) {
	s.t.Helper()
	add := func(name, period string) string {
		return s.text(`INSERT INTO academic_years (name, period, released_at) VALUES ($1, $2::daterange, '2026-08-17') RETURNING academic_year_id::text`, name, period)
	}
	before, after = add("2025/26", "[2025-08-18,2026-07-04)"), add("2027/28", "[2027-08-16,2028-07-08)")
	class := func(year, name, teacher string) string {
		return s.text(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id) VALUES ($1::uuid, $2, $3::uuid, $4::uuid) RETURNING class_id::text`,
			year, name, s.user(teacher), s.spielhausen)
	}
	second, third, fourth := class(before, "2. Klasse", "Simon Hunziker"), class(before, "3. Klasse", "Ruth Ammann"), class(after, "4. Klasse", "Daniel Ryser")
	enrol := func(name, period, class string, grade int) {
		s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, $2::daterange, $3, $4::uuid)`, s.student(name), period, grade, class)
	}
	enrol("Leo Keller", "[2025-08-18,2026-02-02)", second, 4)
	enrol("Leo Keller", "[2026-02-02,2026-07-04)", third, 5)
	enrol("Lara Wenger", "[2025-08-18,2026-04-01)", second, 4)
	enrol("Mael Wyss", "[2025-08-18,2026-07-04)", second, 4)
	enrol("Leo Keller", "[2027-08-16,2028-07-08)", fourth, 6)
	return before, after
}

// UJ-17.S125 (Go): the levels from the youngest, a class of two levels in both, every child once with her coach.
func TestClassList(t *testing.T) {
	s := newSchool(t)
	first, list := s.classes(s.as("Petra Lang"), "")
	if len(first.Years) != 1 || first.Years[0].Id != first.YearId || first.Years[0].Name != "2026/27" || first.Head.OwnSiteOnly || len(first.Head.Sites) != 2 {
		t.Errorf("the head: %v", first)
	}
	equal(t, "the groups", s.runs(first, list), []string{"Kindergarten/Basisstufe 4", "Unterstufe/Basisstufe 6", "Mittelstufe/3./4. Klasse 9", "Mittelstufe/5./6. Klasse 9",
		"Oberstufe/OS 7/8 14", "Oberstufe/OS 8/9 13"})
	seen := map[string]bool{}
	coachees := 0
	for _, c := range list {
		if seen[c.StudentId] {
			t.Errorf("%s stands twice", line(c))
		}
		seen[c.StudentId] = true
		if c.CoachName == "Lukas Meier" {
			coachees++
		}
	}
	if len(list) != 55 || coachees != 10 {
		t.Errorf("%d children, %d coachees of Lukas", len(list), coachees)
	}
	// A teacher reads the same; a child of a grade no level has stands last.
	s.exec(`UPDATE school_levels SET grade_from = 4 WHERE name = 'Unterstufe'`)
	first, list = s.classes(s.as("Lukas Meier"), "")
	if got := s.runs(first, list); len(list) != 55 || !strings.HasPrefix(got[len(got)-1], "/Basisstufe ") {
		t.Errorf("without a level: %v", got)
	}
}

// UJ-17.S127, E127 (Go): a former year is as on its last day, a coming one as on its first; in the summer the year that ended last is the running one.
func TestClassList_years(t *testing.T) {
	s := newSchool(t)
	before, after := s.years()
	petra := s.as("Petra Lang")
	lines := func(year string) []string {
		_, list := s.classes(petra, year)
		var out []string
		for _, c := range list {
			out = append(out, line(c))
		}
		return out
	}
	equal(t, "2025/26", lines(before), []string{"Wyss | Mael | 2. Klasse | Simon Hunziker", "Keller | Leo | 3. Klasse | Ruth Ammann"})
	equal(t, "2027/28", lines(after), []string{"Keller | Leo | 4. Klasse | Daniel Ryser"})
	first, _ := s.classes(petra, "")
	running := first.YearId
	if len(first.Years) != 3 || first.Years[0].Name != "2027/28" || first.Years[1].Id != running || first.Years[2].Id != before {
		t.Errorf("the years: %v", first.Years)
	}
	for _, c := range []struct {
		day   time.Time
		year  string
		count int
	}{
		{time.Date(2027, 7, 20, 8, 0, 0, 0, time.UTC), running, 55},
		{time.Date(2027, 8, 16, 8, 0, 0, 0, time.UTC), after, 1},
		{time.Date(2025, 1, 6, 8, 0, 0, 0, time.UTC), before, 2},
	} {
		s.clock.Set(c.day)
		if first, list := s.classes(petra, ""); first.YearId != c.year || (c.year != before && len(list) != c.count) {
			t.Errorf("%s: %s with %d children", c.day.Format(time.DateOnly), first.YearId, len(list))
		}
	}
	err := s.svc.GetClassList(&corev1.GetClassListRequest{YearId: "x"}, &sent[corev1.GetClassListResponse]{ctx: petra})
	want(t, "no UUID", err, codes.InvalidArgument, "year_id")
	err = s.svc.GetClassList(&corev1.GetClassListRequest{YearId: idem()}, &sent[corev1.GetClassListResponse]{ctx: petra})
	want(t, "no such year", err, codes.NotFound, "year")
	err = s.svc.GetClassList(&corev1.GetClassListRequest{}, &sent[corev1.GetClassListResponse]{ctx: petra, broken: 1})
	want(t, "the reader left", err, codes.Canceled, "gone")
}

// A school before its first school year has an empty list and no file.
func TestClassList_noYear(t *testing.T) {
	s := newSchool(t)
	// The year reports refuse to be emptied with the years (0278); there are none here.
	s.exec(`ALTER TABLE year_report_versions DISABLE TRIGGER year_report_versions_no_truncate`)
	s.exec(`TRUNCATE academic_years CASCADE`)
	petra := s.as("Petra Lang")
	if first, list := s.classes(petra, ""); first.YearId != "" || first.Head == nil || list != nil {
		t.Errorf("%v %v", first, list)
	}
}

// UJ-17.S125 (Go): a level set by hand moves a child to it, her class stands there with her alone; whoever left during the running year is not on the list.
func TestClassList_levelByHandAndLeft(t *testing.T) {
	s := newSchool(t)
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at) SELECT $1::uuid, academic_year_id, $2::uuid, '2027-01-01' FROM academic_years`, s.mael, s.oberstufe)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-11') WHERE student_id = $1::uuid`, s.student("Leo Keller"))
	first, list := s.classes(s.as("Petra Lang"), "")
	equal(t, "the groups", s.runs(first, list), []string{"Kindergarten/Basisstufe 4", "Unterstufe/Basisstufe 6", "Mittelstufe/3./4. Klasse 7", "Mittelstufe/5./6. Klasse 9",
		"Oberstufe/3./4. Klasse 1", "Oberstufe/OS 7/8 14", "Oberstufe/OS 8/9 13"})
	if len(list) != 54 {
		t.Errorf("%d children", len(list))
	}
}

// UJ-17.E127 (Go): a teacher whom the school keeps to her sites gets only their children, in every school year and in the file.
func TestClassList_ownSites(t *testing.T) {
	s := newSchool(t)
	before, _ := s.years()
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	simon := s.as("Simon Hunziker")
	first, list := s.classes(simon, "")
	if !first.Head.OwnSiteOnly || len(list) != 36 {
		t.Errorf("own: %v, %d children", first.Head.OwnSiteOnly, len(list))
	}
	// Why nobody stands there: children at other sites, a year without any, no class of her own.
	why := func(who, year string) string {
		first, list := s.classes(s.as(who), year)
		return fmt.Sprintf("%d %v %v", len(list), first.Head.NoOwnSite, first.Head.OthersOnly)
	}
	empty := s.text(`INSERT INTO academic_years (name, period, released_at) VALUES ('2028/29', '[2028-08-14,2029-07-07)', '2026-08-17') RETURNING academic_year_id::text`)
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE coach_user_id = $1::uuid`, s.user("Ruth Ammann"))
	for _, c := range [][3]string{{"Simon Hunziker", before, "0 false true"}, {"Simon Hunziker", empty, "0 false false"}, {"Ruth Ammann", "", "0 true true"}} {
		if got := why(c[0], c[1]); got != c[2] {
			t.Errorf("%s: %s, want %s", c[0], got, c[2])
		}
	}
	file := s.classesPdf(simon, "klassenliste-2026-27.pdf", &corev1.ExportClassListPdfRequest{StudentIds: []string{s.mael, s.student("Lara Wenger")}})
	if strings.Contains(file, "Mael") || !strings.Contains(file, "(Wenger Lara)") {
		t.Error("a child of another site is in the file")
	}
	mirjam := s.as("Mirjam Keller")
	want(t, "a guardian", s.svc.GetClassList(&corev1.GetClassListRequest{}, &sent[corev1.GetClassListResponse]{ctx: mirjam}), codes.PermissionDenied, "lists")
	want(t, "a guardian", s.svc.ExportClassListPdf(&corev1.ExportClassListPdfRequest{StudentIds: []string{s.mael}}, &sent[corev1.ExportClassListPdfResponse]{ctx: mirjam}), codes.PermissionDenied, "lists")
}

// UJ-17.S126 (Go): the file has the children of the page by level and class in the page's order, the numbers of what it holds, and the coach only when
// asked for; the audit row says the same without a name.
func TestExportClassListPdf(t *testing.T) {
	s := newSchool(t)
	petra := s.as("Petra Lang")
	_, list := s.classes(petra, "")
	var all, os []string
	for _, c := range list {
		all = append(all, c.StudentId)
		if c.LevelId == s.oberstufe {
			os = append([]string{c.StudentId}, os...)
		}
	}
	var file string
	in := func(text string, there bool) {
		t.Helper()
		if strings.Contains(file, string(pdf.Literal(text))) != there {
			t.Errorf("%q in the file: %v", text, !there)
		}
	}
	const name = "klassenliste-2026-27.pdf"
	file = s.classesPdf(petra, name, &corev1.ExportClassListPdfRequest{SiteId: s.lernwil, LevelId: s.oberstufe, StudentIds: append(os, s.mael, os[0], idem())})
	for _, text := range []string{"Spiel-Schule – Klassenliste 2026/27", "Stand: 11.01.2027 · Lernwil · Oberstufe · 27 Kinder", "Oberstufe", "OS 7/8", "14 Kinder", "OS 8/9", "13 Kinder",
		"Oberstufe: 27 Kinder", "Total: 27 Kinder", "Name", "Wenger Lara", "Seite 1 von 1"} {
		in(text, true)
	}
	for _, text := range []string{"Vorname", "Coach", "Lukas Meier", "Wyss Mael", "Mittelstufe"} {
		in(text, false)
	}
	// The classes keep their order whatever the page sends, the children the order of the page.
	if strings.Index(file, "(OS 7/8)") > strings.Index(file, "(OS 8/9)") {
		t.Error("the classes changed places")
	}
	file = s.classesPdf(petra, name, &corev1.ExportClassListPdfRequest{StudentIds: all, WithCoach: true})
	for _, text := range []string{"Stand: 11.01.2027 · Alle Standorte · Alle Stufen · 55 Kinder", "Basisstufe · Spielhausen", "OS 7/8 · Lernwil", "Kindergarten: 4 Kinder", "Unterstufe: 6 Kinder",
		"Coach", "Lukas Meier", "Total: 55 Kinder"} {
		in(text, true)
	}
	// One column for the name and the coach right beside it, in the left half of the page (#503).
	name0, coach := leftOf(t, file, "Name"), leftOf(t, file, "Coach")
	if leftOf(t, file, "Wyss Mael") != name0 || leftOf(t, file, "Lukas Meier") != coach || coach-name0 < 100 || coach-name0 > 200 {
		t.Errorf("the name stands at %v, the coach at %v", name0, coach)
	}
	if got := s.text(`SELECT string_agg(action || ' ' || field || ' ' || after_value, '; ' ORDER BY entry_id) FROM admin_audit_log`); got !=
		`CLASS_LIST_PRINTED class_list_pdf {"site":"Lernwil","level":"Oberstufe","year":"2026/27","children":27,"of":27}; `+
			`CLASS_LIST_PRINTED class_list_pdf {"year":"2026/27","children":55,"of":55,"coach":true}` {
		t.Errorf("the trail: %s", got)
	}
	// A child without a level stands under words, and a searched page says so.
	s.exec(`UPDATE school_levels SET grade_from = 7 WHERE name = 'Mittelstufe'`)
	file = s.classesPdf(petra, name, &corev1.ExportClassListPdfRequest{StudentIds: []string{s.mael}})
	for _, text := range []string{"ohne Stufe", "ohne Stufe: 1 Kind", "Stand: 11.01.2027 · Alle Standorte · Alle Stufen · Auswahl: 1 von 55"} {
		in(text, true)
	}
	// One level only: no heading for it.
	s.exec(`DELETE FROM school_levels WHERE name <> 'Oberstufe'`)
	s.exec(`UPDATE school_levels SET grade_from = 0, grade_to = 12`)
	file = s.classesPdf(petra, name, &corev1.ExportClassListPdfRequest{StudentIds: all})
	in("Oberstufe: 55 Kinder", false)
	in("Total: 55 Kinder", true)
	in("Stand: 11.01.2027 · Alle Standorte · 55 Kinder", true)
	// One class at one site: neither a heading nor a word for the site. A long name of the school takes two lines, and the year is never cut.
	s.exec(`UPDATE student_enrollments SET class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, s.mael)
	s.exec(`UPDATE school_settings SET name = 'Vereinigte Tagesschule und Internat Lernwil-Spielhausen und Umgebung am Beispielberg'`)
	file = s.classesPdf(petra, name, &corev1.ExportClassListPdfRequest{StudentIds: all})
	in("Stand: 11.01.2027 · 55 Kinder", true)
	in("3./4. Klasse · Spielhausen", false)
	in("3./4. Klasse", false)
	if !strings.Contains(file, "2026/27)") || strings.Contains(file, "\x85") {
		t.Error("the title is cut")
	}

	send := func(req *corev1.ExportClassListPdfRequest) error {
		return s.svc.ExportClassListPdf(req, &sent[corev1.ExportClassListPdfResponse]{ctx: petra})
	}
	want(t, "nobody", send(&corev1.ExportClassListPdfRequest{}), codes.InvalidArgument, "student_ids")
	want(t, "no site", send(&corev1.ExportClassListPdfRequest{StudentIds: all, SiteId: idem()}), codes.NotFound, "site")
	want(t, "no level", send(&corev1.ExportClassListPdfRequest{StudentIds: all, LevelId: "x"}), codes.InvalidArgument, "level_id")
	want(t, "no year", send(&corev1.ExportClassListPdfRequest{StudentIds: all, YearId: idem()}), codes.NotFound, "year")
}

// leftOf is where a text begins on its line, in points from the left edge.
func leftOf(t *testing.T, file, text string) float64 {
	t.Helper()
	before, _, found := strings.Cut(file, " Td "+string(pdf.Literal(text))+" Tj")
	at := strings.Fields(before)
	if !found || len(at) < 2 {
		t.Fatalf("%q is not in the file", text)
	}
	x, err := strconv.ParseFloat(at[len(at)-2], 64)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// A big school fills several pages; no heading stands alone at the foot, and every child is printed once.
func TestExportClassListPdf_large(t *testing.T) {
	s := newSchool(t)
	s.exec(`WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at)
			SELECT 'Kind' || i, 'Muster', 'de-CH', '2027-01-01', '2027-01-01' FROM generate_series(1, 245) i RETURNING student_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-08-17,2027-07-03)', 5, (SELECT class_id FROM classes WHERE name = '3./4. Klasse') FROM n`)
	petra := s.as("Petra Lang")
	out := &sent[corev1.GetClassListResponse]{ctx: petra}
	if err := s.svc.GetClassList(&corev1.GetClassListRequest{}, out); err != nil || len(out.got) != 3 {
		t.Fatalf("%d pieces, %v", len(out.got), err)
	}
	_, list := s.classes(petra, "")
	var ids []string
	for _, c := range list {
		ids = append(ids, c.StudentId)
	}
	file := s.classesPdf(petra, "klassenliste-2026-27.pdf", &corev1.ExportClassListPdfRequest{StudentIds: ids})
	for i := 1; i <= 245; i++ {
		if n := strings.Count(file, fmt.Sprintf("(Muster Kind%d)", i)); n != 1 {
			t.Errorf("child %d stands %d times", i, n)
		}
	}
	if !strings.Contains(file, string(pdf.Literal("Seite 6 von 6"))) {
		t.Error("not six pages")
	}
	if n := strings.Count(file, string(pdf.Literal("3./4. Klasse · Spielhausen"))); n != 5 {
		t.Errorf("the class of 254 children is named on %d pages", n)
	}
	// Whatever stands before it, a level never ends a page: the name of a child follows its heading on the same page.
	for n := 1; n <= 60; n++ {
		file := s.classesPdf(petra, "klassenliste-2026-27.pdf", &corev1.ExportClassListPdfRequest{StudentIds: append(ids[10:10+n:10+n], ids[len(ids)-27:]...)})
		for _, page := range strings.Split(file, "/Type /Page /Parent")[1:] {
			for _, heading := range []string{"(Oberstufe)", "(OS 7/8", "(OS 8/9", "(Mittelstufe)"} {
				at := strings.LastIndex(page, heading)
				if at < 0 {
					continue
				}
				if rest := page[at:]; strings.Count(rest, " Tj") < 6 {
					t.Fatalf("after %d children %s stands alone at the foot of a page", n, heading)
				}
			}
		}
	}
}
