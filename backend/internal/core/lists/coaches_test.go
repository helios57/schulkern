package lists_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

func (s *school) coaches(ctx context.Context, year string) (*corev1.GetCoachListResponse, []*corev1.CoachListChild) {
	s.t.Helper()
	out := &sent[corev1.GetCoachListResponse]{ctx: ctx}
	if err := s.svc.GetCoachList(&corev1.GetCoachListRequest{YearId: year}, out); err != nil {
		s.t.Fatal(err)
	}
	var children []*corev1.CoachListChild
	for _, m := range out.got {
		children = append(children, m.Children...)
	}
	return out.got[0], children
}

func (s *school) coachesPdf(ctx context.Context, req *corev1.ExportCoachListPdfRequest) string {
	s.t.Helper()
	out := &sent[corev1.ExportCoachListPdfResponse]{ctx: ctx}
	if err := s.svc.ExportCoachListPdf(req, out); err != nil {
		s.t.Fatal(err)
	}
	name := "mein-coach-ist-2026-27.pdf"
	if req.GetYearId() != "" {
		name = "mein-coach-ist-" + s.text(`SELECT replace(name, '/', '-') FROM academic_years WHERE academic_year_id = $1::uuid`, req.GetYearId()) + ".pdf"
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

func coachOf(first *corev1.GetCoachListResponse, name string) *corev1.ListCoach {
	i := slices.IndexFunc(first.Coaches, func(c *corev1.ListCoach) bool { return c.Name == name })
	if i < 0 {
		return nil
	}
	return first.Coaches[i]
}

// UJ-17.S128 (Go): every child once with first name and initial, by class and first name; the coaches by first name with their sites.
func TestCoachList(t *testing.T) {
	s := newSchool(t)
	// Two Mias of a class with the same initial, two coaches with the same first name, and a child without a coach.
	class := s.text(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse'`)
	for _, last := range []string{"Zbinden", "Zurbrügg"} {
		s.exec(`WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Mia', $1, 'de-CH', '2027-01-01', '2027-01-01') RETURNING student_id)
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-08-17,2027-07-03)', 5, $2::uuid FROM n`, last, class)
	}
	s.exec(`UPDATE users SET first_name = 'Lukas' WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	s.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, '9. Klasse' FROM academic_years RETURNING class_id)
		UPDATE student_enrollments SET coach_user_id = NULL, class_id = (SELECT class_id FROM c) WHERE student_id = $1::uuid`, s.student("Tim Aebi"))

	office, _ := s.coaches(s.as("Andrea Brunner"), "")
	first, list := s.coaches(s.as("Petra Lang"), "")
	if first.CanChange || !office.CanChange || first.YearId == "" || len(first.Years) != 1 || len(list) != 57 {
		t.Errorf("the head: %v, %d children", first, len(list))
	}
	var headings, mias []string
	for _, c := range first.Coaches {
		headings = append(headings, c.Heading)
	}
	if !slices.IsSorted(headings) || !slices.Contains(headings, "Lukas M.") || !slices.Contains(headings, "Lukas H.") || !slices.Contains(headings, "Petra") {
		t.Errorf("the headings: %v", headings)
	}
	seen := map[string]bool{}
	for i, c := range list {
		if seen[c.StudentId] {
			t.Errorf("%s stands twice", c.Name)
		}
		seen[c.StudentId] = true
		if strings.HasPrefix(c.Name, "Mia Z") {
			mias = append(mias, c.Name)
		}
		if i > 0 && list[i-1].ClassName == c.ClassName && strings.ToLower(strings.Fields(list[i-1].Name)[0]) > strings.ToLower(strings.Fields(c.Name)[0]) {
			t.Errorf("%s after %s", c.Name, list[i-1].Name)
		}
		if c.StudentId == s.student("Tim Aebi") && (c.CoachUserId != "" || c.Name != "Tim A.") {
			t.Errorf("without a coach: %v", c)
		}
	}
	equal(t, "two of the same name", mias, []string{"Mia Zbinden", "Mia Zurbrügg"})
	// Lukas has his class in Spielhausen, Petra hers in Lernwil.
	if c := coachOf(office, "Lukas Meier"); !slices.Contains(c.SiteIds, s.spielhausen) || !c.MayCoach {
		t.Errorf("Lukas: %v", c)
	}
	if c := coachOf(office, "Petra Lang"); slices.Contains(c.SiteIds, s.spielhausen) || !slices.Contains(c.SiteIds, s.lernwil) {
		t.Errorf("Petra: %v", c)
	}
	// A teacher without a class and coachees can be chosen anywhere, and only the office hears of her.
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE coach_user_id = $1::uuid`, s.user("Ruth Ammann"))
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.user("Ruth Ammann"))
	office, _ = s.coaches(s.as("Andrea Brunner"), "")
	first, _ = s.coaches(s.as("Petra Lang"), "")
	if c := coachOf(office, "Ruth Ammann"); c == nil || len(c.SiteIds) != 0 || !c.MayCoach || coachOf(first, "Ruth Ammann") != nil {
		t.Errorf("Ruth: %v", c)
	}
	// With the role asked for, she cannot be chosen; the present coaches stay on the list.
	s.exec(`UPDATE coach_settings SET role_required = true`)
	office, _ = s.coaches(s.as("Andrea Brunner"), "")
	if coachOf(office, "Ruth Ammann") != nil || coachOf(office, "Lukas Meier").GetMayCoach() {
		t.Error("the role does not count")
	}
}

// UJ-17.S128, E129 (Go): a former year has its own coaches and nothing to change; the care staff read every child, a teacher whom the school keeps to her sites
// only theirs, and nobody else anything.
func TestCoachList_yearsAndReaders(t *testing.T) {
	s := newSchool(t)
	before, _ := s.years()
	first, list := s.coaches(s.as("Andrea Brunner"), before)
	if first.CanChange || len(list) != 2 || len(first.Coaches) != 2 || coachOf(first, "Ruth Ammann") == nil {
		t.Errorf("2025/26: %v, %v", first, list)
	}
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	claudia := s.as("Claudia Schmid")
	named := func(list []*corev1.CoachListChild) (n int) {
		for _, c := range list {
			if c.LastName != "" {
				n++
			}
		}
		return n
	}
	// The care staff have no list with the last names: they get the initial alone (PROFILES §3).
	if first, list := s.coaches(claudia, ""); len(list) != 55 || named(list) != 0 || first.CanChange || len(first.Years) != 3 {
		t.Errorf("the care staff: %d children, %d last names, %v", len(list), named(list), first.Years)
	}
	if first, list := s.coaches(s.as("Simon Hunziker"), ""); !first.Head.OwnSiteOnly || len(list) != 36 || named(list) != 36 {
		t.Errorf("own sites: %d children, %d last names", len(list), named(list))
	}
	if _, list := s.coaches(s.as("Andrea Brunner"), ""); named(list) != 55 {
		t.Errorf("the office: %d last names", named(list))
	}
	if _, err := s.svc.SetListScope(claudia, &corev1.SetListScopeRequest{IdempotencyKey: idem(), List: corev1.ListKind_LIST_KIND_COACHES, SiteId: s.lernwil}); err != nil {
		t.Errorf("the choice of the care staff: %v", err)
	}
	if first, _ := s.coaches(claudia, ""); first.Head.Scope.GetSiteId() != s.lernwil {
		t.Errorf("the kept choice: %v", first.Head.Scope)
	}
	for _, name := range []string{"Mirjam Keller", "Marc Bühler"} {
		who := s.as(name)
		want(t, name, s.svc.GetCoachList(&corev1.GetCoachListRequest{}, &sent[corev1.GetCoachListResponse]{ctx: who}), codes.PermissionDenied, "lists")
		want(t, name, s.svc.ExportCoachListPdf(&corev1.ExportCoachListPdfRequest{}, &sent[corev1.ExportCoachListPdfResponse]{ctx: who}), codes.PermissionDenied, "lists")
	}
	want(t, "no UUID", s.svc.GetCoachList(&corev1.GetCoachListRequest{YearId: "x"}, &sent[corev1.GetCoachListResponse]{ctx: claudia}), codes.InvalidArgument, "year_id")
	want(t, "the reader left", s.svc.GetCoachList(&corev1.GetCoachListRequest{}, &sent[corev1.GetCoachListResponse]{ctx: claudia, broken: 1}), codes.Canceled, "gone")
	s.exec(`ALTER TABLE year_report_versions DISABLE TRIGGER year_report_versions_no_truncate`)
	s.exec(`TRUNCATE academic_years CASCADE`)
	if first, list := s.coaches(claudia, ""); first.YearId != "" || first.Head == nil || list != nil {
		t.Errorf("before the first year: %v %v", first, list)
	}
}

// UJ-17.S129 (Go): the page for the wall has the coach, first name, initial and class, and nothing else.
func TestExportCoachListPdf(t *testing.T) {
	s := newSchool(t)
	s.exec(`UPDATE users SET first_name = 'Zoë' WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	s.exec(`UPDATE students SET last_name = 'Šarić' WHERE student_id = $1::uuid`, s.mael)
	s.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name, site_id) SELECT academic_year_id, '9. Klasse', $2::uuid FROM academic_years RETURNING class_id)
		UPDATE student_enrollments SET coach_user_id = NULL, class_id = (SELECT class_id FROM c) WHERE student_id = $1::uuid`, s.student("Tim Aebi"), s.spielhausen)
	claudia := s.as("Claudia Schmid")
	var file string
	in := func(text string, there bool) {
		t.Helper()
		if strings.Contains(file, string(pdf.Literal(text))) != there {
			t.Errorf("%q in the file: %v", text, !there)
		}
	}
	file = s.coachesPdf(claudia, &corev1.ExportCoachListPdfRequest{SiteId: s.spielhausen})
	for _, text := range []string{"Mein Coach ist:", "Lukas", "Miriam", "Leo K.", "Mael Š.", "3./4. Klasse", "Stand: 11.01.2027"} {
		if text == "Stand: 11.01.2027" {
			if !strings.Contains(file, text) {
				t.Errorf("no %q", text)
			}
			continue
		}
		in(text, true)
	}
	for _, text := range []string{"Meier", "Lukas Meier", "Leo Keller", "Tim A.", "Noch ohne Coach", "Zoë"} {
		in(text, false)
	}
	paged := s.coachesPdf(claudia, &corev1.ExportCoachListPdfRequest{PagePerCoach: true})
	first, _ := s.coaches(claudia, "")
	if n := strings.Count(paged, "/Type /Page /Parent"); n != len(first.Coaches) {
		t.Errorf("%d pages for %d coaches", n, len(first.Coaches))
	}
	file = s.coachesPdf(claudia, &corev1.ExportCoachListPdfRequest{CoachUserId: s.user("Lukas Meier")})
	in("Lukas", true)
	in("Miriam", false)
	// What the page was searched for stands in the head, and the file holds whom the search left (UJ-17.S171); of a child of another site nothing.
	leo := &commonv1.ListSearch{Text: " leo ", Ids: []string{strings.ToUpper(s.student("Leo Keller")), s.student("Lara Wenger"), "x"}}
	file = s.coachesPdf(claudia, &corev1.ExportCoachListPdfRequest{SiteId: s.spielhausen, Search: leo})
	in("Leo K.", true)
	in("Mael Š.", false)
	in("Lara W.", false)
	if !strings.Contains(file, "Suche: \xab"+"leo\xbb") {
		t.Error("the search is not named")
	}
	if got := s.text(`SELECT string_agg(action || ' ' || field || ' ' || (after_value::jsonb - 'of')::text, '; ' ORDER BY entry_id) FROM admin_audit_log`); strings.Contains(got, "Lukas") ||
		strings.Count(got, "COACH_LIST_PRINTED coach_list_pdf") != 4 || strings.Contains(got, "leo") || !strings.Contains(got, `"site": "Spielhausen"`) || !strings.Contains(got, `"year": "2026/27"`) {
		t.Errorf("the trail: %s", got)
	}
	send := func(req *corev1.ExportCoachListPdfRequest) error {
		return s.svc.ExportCoachListPdf(req, &sent[corev1.ExportCoachListPdfResponse]{ctx: claudia})
	}
	long := &commonv1.ListSearch{Text: strings.Repeat("a", 101)}
	want(t, "a long search", send(&corev1.ExportCoachListPdfRequest{Search: long}), codes.InvalidArgument, "search")
	want(t, "a line in a search", send(&corev1.ExportCoachListPdfRequest{Search: &commonv1.ListSearch{Text: "a\nb"}}), codes.InvalidArgument, "search")
	want(t, "nobody found", send(&corev1.ExportCoachListPdfRequest{Search: &commonv1.ListSearch{Text: "a"}}), codes.InvalidArgument, "coach_user_id")
	want(t, "the telephone list", s.svc.ExportPhoneList(&corev1.ExportPhoneListRequest{StudentIds: []string{s.mael}, Search: long}, &sent[corev1.ExportPhoneListResponse]{ctx: s.as("Zoë Lang")}), codes.InvalidArgument, "search")
	want(t, "the class list", s.svc.ExportClassListPdf(&corev1.ExportClassListPdfRequest{StudentIds: []string{s.mael}, Search: long}, &sent[corev1.ExportClassListPdfResponse]{ctx: s.as("Zoë Lang")}), codes.InvalidArgument, "search")
	want(t, "no coach", send(&corev1.ExportCoachListPdfRequest{CoachUserId: "x"}), codes.InvalidArgument, "coach_user_id")
	want(t, "nobody", send(&corev1.ExportCoachListPdfRequest{CoachUserId: idem()}), codes.InvalidArgument, "coach_user_id")
	want(t, "no site", send(&corev1.ExportCoachListPdfRequest{SiteId: idem()}), codes.NotFound, "site")
	want(t, "no level", send(&corev1.ExportCoachListPdfRequest{LevelId: "x"}), codes.InvalidArgument, "level_id")
	want(t, "no year", send(&corev1.ExportCoachListPdfRequest{YearId: idem()}), codes.NotFound, "year")
}

// However many children stand before it, a coach's heading never ends a page, and every child is printed once.
func TestExportCoachListPdf_large(t *testing.T) {
	s := newSchool(t)
	petra := s.as("Petra Lang")
	add := func(from, to int) {
		s.exec(`WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at)
				SELECT 'Kind' || i, 'Muster', 'de-CH', '2027-01-01', '2027-01-01' FROM generate_series($1::integer, $2::integer) i RETURNING student_id)
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-08-17,2027-07-03)', 5, (SELECT class_id FROM classes WHERE name = '3./4. Klasse') FROM n`, from, to)
	}
	last := 0
	for _, n := range []int{0, 2, 4, 8, 20, 180} {
		if n > last {
			add(last+1, n)
			last = n
		}
		file := s.coachesPdf(petra, &corev1.ExportCoachListPdfRequest{})
		for i := 1; i <= n; i++ {
			if c := strings.Count(file, fmt.Sprintf("(Kind%d M.)", i)); c != 1 {
				t.Fatalf("with %d: child %d stands %d times", n, i, c)
			}
		}
		for i, page := range strings.Split(file, "/Type /Page /Parent")[1:] {
			for _, heading := range []string{"(Daniel)", "(Lukas)", "(Miriam)", "(Petra)", "(Ruth)", "(Simon)"} {
				if at := strings.LastIndex(page, heading+" Tj"); at >= 0 && strings.Count(page[at:], ".) Tj") < 1 {
					t.Errorf("with %d: %s ends page %d", n, heading, i+1)
				}
			}
		}
	}
}
