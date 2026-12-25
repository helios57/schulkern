package dates_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/dates"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// One draft is released alone, the others come with the copy: the common release that follows is silent, in the year that runs too, and only then a date
// added by hand tells whom it is for. In a year in preparation nothing is released yet.
func TestCommonRelease_afterASingleOne(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	save := func(year, title, on string, draft bool) (string, int32) {
		t.Helper()
		out, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: year, Date: &corev1.SchoolDate{Title: title, KindId: s.evening, FirstDay: day(on), Draft: draft}})
		if err != nil {
			t.Fatal(err)
		}
		return out.Id, out.Told
	}
	release := func(year string, ids ...string) int32 {
		t.Helper()
		out, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: year, DateIds: ids})
		if err != nil || out.Released == 0 {
			t.Fatal(out, err)
		}
		return out.Told
	}
	drafts := func(year string) (ids []string) {
		for _, d := range s.list(karin, year).GetDates() {
			if d.Draft {
				ids = append(ids, d.Id)
			}
		}
		return ids
	}
	for _, d := range []string{"2027-02-02", "2027-02-03", "2027-02-04"} {
		save(s.year, "Abend "+d, d, false)
	}
	one, _ := save(next, "Startfest", "2027-08-20", true)
	if told := release(next, one); told != 0 {
		t.Errorf("one draft alone tells %d", told)
	}
	if _, err := s.svc.CopySchoolDates(s.as(karin), &corev1.CopySchoolDatesRequest{IdempotencyKey: key(), YearId: s.year}); err != nil {
		t.Fatal(err)
	}
	// One of them is held back: it comes later, and then it is a date of its own.
	ids := drafts(next)
	if told := release(next, ids[:2]...); told != 0 {
		t.Errorf("the common release after the copy tells %d", told)
	}
	if _, told := save(next, "Neu", "2027-09-10", false); told == 0 {
		t.Error("a date added after the common release tells nobody")
	}
	if told := release(next, ids[2]); told == 0 {
		t.Error("a draft that was held back tells nobody")
	}

	// After the common release nothing is quiet because it was copied or stands beside a holiday from a file: every date tells whom it is for.
	s.forget()
	save(s.year, "Später dazu", "2027-02-05", false)
	s.forget()
	if out, err := s.svc.CopySchoolDates(s.as(karin), &corev1.CopySchoolDatesRequest{IdempotencyKey: key(), YearId: s.year}); err != nil || out.Copied != 1 {
		t.Fatal(out, err)
	}
	for _, d := range s.list(karin, next).GetDates() {
		if d.Together {
			t.Errorf("%s waits for a common release that has been", d.Title)
		}
	}
	if told := release(next, drafts(next)...); told == 0 {
		t.Errorf("a copy after the common release tells %d", told)
	}
	s.forget()
	save(next, "Vortrag im Herbst", "2027-10-05", true)
	if _, err := s.take(next, icsFile("n Brückentag 2027-11-12 2027-11-12"), "Brückentag"); err != nil {
		t.Fatal(err)
	}
	if told := release(next, drafts(next)...); told == 0 {
		t.Errorf("a draft beside a holiday from a file tells %d", told)
	}

	// The running year, whose holidays come from a file while an evening waits as a draft: the holiday has no notice of its own and makes no other date quiet.
	s.forget()
	save(s.year, "Vortrag", "2027-04-01", true)
	if _, err := s.take(s.year, icsFile("k Klausurtag 2027-06-15 2027-06-15"), "Klausurtag"); err != nil {
		t.Fatal(err)
	}
	if told := release(s.year, drafts(s.year)...); told == 0 || s.text(`SELECT count(DISTINCT payload)::text FROM notifications`) != "1" || s.told(dates.KindNew) == "" {
		t.Errorf("an evening released with a holiday from a file tells %d", told)
	}

	// In preparation: the release of two drafts is no release for anybody, so what comes after it waits for the release of the year too.
	s.exec(`DELETE FROM school_date_years`)
	s.exec(`UPDATE academic_years SET released_at = NULL WHERE academic_year_id = $1::uuid`, next)
	a, _ := save(next, "A", "2027-09-11", true)
	b, _ := save(next, "B", "2027-09-12", true)
	release(next, a, b)
	if n := s.text(`SELECT count(*)::text FROM school_date_years WHERE dates_released`); n != "0" {
		t.Error("a year in preparation counts as released")
	}
}

// A letter names a child only to people who may read about her: a sister who connects the families does not carry her name to them.
func TestDateLetter_nobodyReadsAboutAnother(t *testing.T) {
	s := newSite(t)
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT x.id::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-17,)' FROM guardians, unnest(ARRAY[$1, $2]) AS x (id) WHERE user_id = $3::uuid`,
		s.student("Leo Keller"), s.student("Norah Keller"), s.user(sandra))
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 1', '[2027-03-01,)', $3 FROM guardians WHERE user_id = $2::uuid`, s.student("Leo Keller"), s.user(sandra), s.clock.Now())
	out, err := s.svc.ListDateLetters(s.as(office), &corev1.ListDateLettersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range out.Families {
		var names []string
		for _, c := range f.Children {
			names = append(names, c.Name)
		}
		if slices.Contains(f.Guardians, "Sandra Wyss") && slices.Contains(names, "Leo Keller") {
			t.Errorf("the letter of %s names %s", strings.Join(f.Guardians, ", "), strings.Join(names, ", "))
		}
	}
}

// The holiday changes while a draft of it from a file waits: the release does not overwrite what the school wrote since, until somebody chooses the draft.
func TestHolidayFile_theHolidayChangedSince(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	if _, err := s.take(next, icsFile("h Herbstferien 2027-10-11 2027-10-22"), "Herbstferien"); err != nil {
		t.Fatal(err)
	}
	s.releaseAll(next)
	if _, err := s.take(next, icsFile("h Herbstferien 2027-10-18 2027-10-29"), "Herbstferien"); err != nil {
		t.Fatal(err)
	}
	of := func(draft bool) *corev1.SchoolDate {
		t.Helper()
		for _, d := range s.list(karin, next).GetDates() {
			if d.Draft == draft {
				return d
			}
		}
		t.Fatalf("nothing with draft %v", draft)
		return nil
	}
	held, draft := of(false), of(true)
	if draft.Outdated || draft.Replaces != held.Id {
		t.Fatalf("the draft: %v", draft)
	}
	held.Note, held.FirstDay = "Der Hort ist offen.", day("2027-10-13")
	if _, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: next, Date: held}); err != nil {
		t.Fatal(err)
	}
	if !of(true).Outdated {
		t.Error("the page does not say that the holiday was changed")
	}
	release := func(over ...string) error {
		_, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: next, DateIds: []string{draft.Id}, OverwriteIds: over})
		return err
	}
	s.refused("nobody chose", release(), codes.Aborted, "stale")
	if d := of(false); d.Note != "Der Hort ist offen." || iso(d.FirstDay) != "2027-10-13" {
		t.Errorf("overwritten: %v", d)
	}
	if err := release(draft.Id); err != nil || iso(of(false).FirstDay) != "2027-10-18" {
		t.Errorf("chosen: %v", err)
	}
}

// The ticks of before are taken over for every guardian of the child who may read about her (migration 0514).
func TestReceipts_ofTheYearsBefore(t *testing.T) {
	s := newSite(t)
	file, err := os.ReadFile("../../../migrations/0514_core_dates_moved_imported.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, copies, ok := strings.Cut(string(file), "INSERT INTO date_letter_receipts")
	if !ok {
		t.Fatal("the migration takes nothing over")
	}
	s.exec(`INSERT INTO date_letters (student_id, academic_year_id, received_on) VALUES ($1::uuid, $2::uuid, '2026-08-21')`, s.student("Mael Wyss"), s.year)
	s.exec("INSERT INTO date_letter_receipts" + copies)
	out, err := s.svc.ListDateLetters(s.as(office), &corev1.ListDateLettersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, f := range out.Families {
		if f.ReceivedOn != nil {
			got += strings.Join(f.Guardians, "+") + " " + iso(f.ReceivedOn) + ";"
		}
	}
	if got != "Reto Wyss 2026-08-21;Sandra Wyss 2026-08-21;" {
		t.Errorf("received: %s", got)
	}
}
