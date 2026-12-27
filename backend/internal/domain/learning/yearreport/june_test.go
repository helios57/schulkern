package yearreport_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// children puts n more children into Julia's class: "Kind Nummer 001", …
func (s *site) children(n int) []string {
	s.t.Helper()
	s.exec(`INSERT INTO students (first_name, last_name, preferred_locale, sex, created_at, updated_at)
		SELECT 'Kind', 'Nummer ' || lpad(n::text, 3, '0'), 'de-CH', 'F', j.created_at, j.created_at FROM students j, generate_series(1, $2) n WHERE j.student_id = $1::uuid`, s.julia, n)
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT k.student_id, e.class_id, e.grade, e.active_period
		FROM students k, student_enrollments e WHERE k.first_name = 'Kind' AND e.student_id = $1::uuid`, s.julia)
	return strings.Split(s.text(`SELECT string_agg(student_id::text, ',' ORDER BY last_name) FROM students WHERE first_name = 'Kind'`), ",")
}

func (s *site) print(who string) []string {
	s.t.Helper()
	id := must(s.askPrint(who, &learningv1.RequestYearReportPrintRequest{SiteId: s.lernwil}))(s.t)
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}); err != nil {
		s.t.Fatal(err)
	}
	var first []string // the first page of each report
	for i, p := range pagesOf(must(s.printFile(who, id))(s.t)) {
		if strings.Contains(p, "Seite 1 von") {
			if i%2 != 0 {
				s.t.Errorf("a report begins on the back of page %d", i)
			}
			first = append(first, p)
		}
	}
	return first
}

// The day of the school admin in June: twenty reports written, previewed, finished and printed in one go. The families learn of them on the
// day of the timeline, each once. Afterwards one is corrected and handed over again: the family finds both versions, the print has the new one.
func TestDayInJune(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	all := append(s.children(18), s.julia, s.levin)
	s.clock.Set(at(2027, time.June, 25))
	for _, id := range all {
		s.writeAll(admin, id)
		want(t, s.finish(admin, id, ""), codes.OK, "")
	}
	done := 0
	for _, r := range must(s.reports.ListYearReports(s.as(admin), &learningv1.ListYearReportsRequest{}))(t).Reports {
		if r.Finished {
			done++
		}
	}
	first := s.print(admin)
	if done != 20 || len(first) != 20 {
		t.Fatalf("%d finished, %d printed", done, len(first))
	}
	if n := s.number(`SELECT count(*) FROM notifications WHERE kind LIKE 'learning.%'`); n != 0 {
		t.Errorf("%d notices before the day", n)
	}
	s.clock.Set(at(2027, time.June, 30))
	s.runVisible()
	s.runVisible()
	for _, who := range []string{"Katrin Widmer", "Nicole Kaufmann", "Peter Kaufmann"} { // Levin's parents live in two households
		equal(t, who, s.notices(who), "ready")
	}

	s.clock.Set(at(2027, time.July, 1))
	want(t, s.correct(admin, s.levin), codes.OK, "")
	if first := s.print(admin); len(first) != 19 {
		t.Errorf("%d reports printed while one is corrected", len(first))
	}
	s.saved(admin, s.levin, "Persönlicher Schlusssatz", always(write("Schöne Ferien, Levin!")))
	want(t, s.finish(admin, s.levin, ""), codes.OK, "")
	first = s.print(admin)
	if len(first) != 20 || !slices.ContainsFunc(first, func(p string) bool {
		return strings.Contains(p, "Levin Kaufmann") && strings.Contains(p, "Version 2 vom 01.07.2027")
	}) {
		t.Errorf("the second print: %d reports", len(first))
	}
	equal(t, "Levin's mother", s.notices("Nicole Kaufmann"), "ready", "corrected")
	equal(t, "Levin's father", s.mine("Peter Kaufmann"), "Levin 2026/27 v2 new", "Levin 2026/27 v1 earlier")
	equal(t, "another family", s.notices("Katrin Widmer"), "ready")
}

// Two finish the same report at the same moment, and somebody saves a field meanwhile: one version, and never one that nobody saw.
func TestFinish_together(t *testing.T) {
	s := newSite(t)
	s.template()
	s.writeAll(coach, s.julia)
	sum := s.preview(coach, s.julia).ContentSha256
	f := find(t, s.mustReport("Petra Lang", s.julia), "Gruppencoaching")
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i, do := range []func() error{
		func() error { return s.finishAs(coach, s.julia, sum, "") },
		func() error { return s.finishAs(admin, s.julia, sum, "") },
		func() error { return s.save("Petra Lang", s.julia, f, write("Zur gleichen Zeit.")) },
	} {
		wg.Go(func() { errs[i] = do() })
	}
	wg.Wait()
	versions, saved := s.number(`SELECT count(*) FROM year_report_versions`), errs[2] == nil
	if versions > 1 || (versions == 1) == saved {
		t.Fatalf("%d versions, the field saved: %v; %v", versions, saved, errs)
	}
	for _, err := range errs {
		if c := status.Code(err); c != codes.OK && c != codes.Aborted && c != codes.FailedPrecondition {
			t.Error(err)
		}
	}
	if versions == 1 && s.text(`SELECT content_checksum FROM year_report_versions`) != sum {
		t.Error("what was finished is not what was read")
	}
}

// A student with an own login is told and reads like her parents; a person of the family who also teaches reads in the view of the family what
// the family reads, nothing before its day, and as a teacher nothing of her own child (people.OwnChildren).
func TestFamily_ownLoginAndTwoRoles(t *testing.T) {
	s := newSite(t)
	s.template()
	s.exec(`UPDATE year_report_templates SET visible_from = '2027-06-30'`)
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	s.exec(`UPDATE students SET user_id = NULL WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	s.exec(`UPDATE students SET user_id = $1::uuid, first_name = 'Zoé', last_name = 'Müller' WHERE student_id = $2::uuid`, s.user("Nora Keller"), s.julia)
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	if got := string(must(s.file(coach, s.julia, 1))(t)); !strings.Contains(got, "/Lang (de-CH)") || !strings.Contains(got, "/Title <FEFF004A00610068") {
		t.Error("the PDF does not say its language and its title")
	}
	mother := s.user("Katrin Widmer")
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, mother, int(authz.RoleTeacher))
	get := func(view corev1.Role) error {
		_, err := s.reports.GetYearReportFile(s.as("Katrin Widmer"), &learningv1.GetYearReportFileRequest{StudentId: s.julia, AcademicYearId: s.year(), View: view})
		return err
	}
	want(t, get(corev1.Role_ROLE_GUARDIAN), codes.PermissionDenied, "year_report")
	want(t, get(corev1.Role_ROLE_TEACHER), codes.PermissionDenied, "year_report")
	s.clock.Set(at(2027, time.June, 30))
	s.runVisible()
	want(t, get(corev1.Role_ROLE_GUARDIAN), codes.OK, "")
	equal(t, "she herself", s.notices("Nora Keller"), "ready")
	equal(t, "she finds it", s.mine("Nora Keller"), "Zoé 2026/27 v1 new")
	want(t, func() error { _, err := s.readFinished("Nora Keller", s.levin, 0); return err }(), codes.PermissionDenied, "year_report")
	r := must(s.reports.GetYearReportFile(s.as("Nora Keller"), &learningv1.GetYearReportFileRequest{StudentId: s.julia, AcademicYearId: s.year()}))(t)
	if r.Part.FileName != "jahresbericht-zoe-muller-2026-27.pdf" {
		t.Errorf("the name of the file: %s", r.Part.FileName)
	}
	for field, req := range map[string]*learningv1.GetYearReportFileRequest{"student_id": {}, "offset": {StudentId: s.julia, AcademicYearId: s.year(), Offset: 1 << 30}} {
		_, err := s.reports.GetYearReportFile(s.as("Nora Keller"), req)
		want(t, err, codes.InvalidArgument, field)
	}
}

// The logo of the school is in the report, and stays when the school takes another one.
func TestFinish_logo(t *testing.T) {
	s := newSite(t)
	s.template()
	logo := func(c color.Color) {
		img := image.NewRGBA(image.Rect(0, 0, 40, 20))
		for i := range 800 {
			img.Set(i%40, i/40, c)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		s.exec(`UPDATE school_settings SET logo = $1`, b.Bytes())
	}
	logo(color.RGBA{R: 200, A: 255})
	for _, id := range []string{s.julia, s.levin} {
		s.writeAll(coach, id)
		want(t, s.finish(coach, id, ""), codes.OK, "")
	}
	before := must(s.file(coach, s.julia, 1))(t)
	if !bytes.Contains(before, []byte("/Subtype /Image")) {
		t.Error("the logo is not in the PDF")
	}
	logo(color.RGBA{B: 200, A: 255})
	id := must(s.askPrint(admin, &learningv1.RequestYearReportPrintRequest{}))(t)
	if err := s.reports.RunPrint(bg, jobs.Job{Payload: []byte(id), Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	image := []byte("/Subtype /Image")
	if n := bytes.Count(must(s.printFile(admin, id))(t), image); n != bytes.Count(before, image) {
		t.Errorf("the print holds the logo more than once: %d pictures", n)
	}
	if !bytes.Equal(must(s.file(coach, s.julia, 1))(t), before) {
		t.Error("the new logo reached the finished report")
	}
}

// The notices say which child, in the four languages, and lead to her report; for herself they say so.
func TestRenderers(t *testing.T) {
	for kind, r := range yearreport.Renderers() {
		if !r.AboutStudent {
			// About the reader's own work: no child, and the day when there is one.
			for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
				for _, n := range []string{"1", "4"} {
					with := r.Render(l, notify.View{Kind: kind, Params: notify.Params{Subject: "Daniel Ryser", Before: n, After: "2027-05-31"}})
					without := r.Render(l, notify.View{Kind: kind, Params: notify.Params{Subject: "Daniel Ryser", Before: n}})
					if (kind != yearreport.KindRead && kind != yearreport.KindReopened && !strings.Contains(with.What, "31.05.2027")) || strings.ContainsAny(without.What+with.What, "{}") || strings.Contains(without.What, "31.05") || !strings.HasPrefix(with.Link, "/year-reports") || with.Topic == "" {
						t.Errorf("%s %s: %v, %v", kind, l, with, without)
					}
				}
			}
			continue
		}
		for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			v := notify.View{Kind: kind, RelatedID: "y", Params: notify.Params{Subject: "2026/27"}, Student: &notify.Student{ID: "s", FirstName: "Julia", LastName: "Widmer"}}
			theirs := r.Render(l, v)
			v.Student.Sight = authz.StudentSight{Own: true}
			own := r.Render(l, v)
			if !r.AboutStudent || !strings.Contains(theirs.What, "Julia") || strings.Contains(own.What, "Julia") || own.What == "" || theirs.Topic == "" || theirs.Link != "/documents/year-reports/s/y" {
				t.Errorf("%s %s: %v, %v", kind, l, theirs, own)
			}
		}
		if gone := r.Render(i18n.DeCH, notify.View{Kind: kind}); gone.What != "" {
			t.Errorf("a notice without its child: %v", gone)
		}
	}
	if got := fmt.Sprint(yearreport.Renderers()[yearreport.KindReady].Render(i18n.DeCH, notify.View{Student: &notify.Student{FirstName: "Julia"}})); !strings.Contains(got, "Der Jahresbericht von Julia ist da.") {
		t.Error(got)
	}
}
