package people_test

import (
	"testing"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// REQ-CUST-GOV-068: the official class of the canton goes to the school admin alone, beside the class the school gave the child, and follows the rule of the
// settings; a child without a birth date has none.
func TestGetPerson_officialGradeForTheSchoolAdmin(t *testing.T) {
	s := newSite(t)
	nora := s.nora()
	read := func(persona string) *corev1.Person {
		t.Helper()
		out, err := s.svc.GetPerson(s.as(persona), &corev1.GetPersonRequest{Id: nora})
		if err != nil {
			t.Fatalf("%s: %v", persona, err)
		}
		return out.GetPerson()
	}
	// Born on 14 March 2012: by HarmoS she entered 1H in August 2016 and is in 11H; the school has her in 10H.
	if p := read("UP-09"); p.GetOfficialGrade().GetGrade() != 11 || p.GetOfficialGrade().GetEntryYear() != 2016 || p.GetGrade() != 10 {
		t.Errorf("the school admin reads %v beside %d", p.GetOfficialGrade(), p.GetGrade())
	}
	for _, persona := range []string{"UP-12", "UP-04"} { // the secretary, her coach
		if p := read(persona); p.OfficialGrade != nil {
			t.Errorf("%s reads %v", persona, p.OfficialGrade)
		}
	}
	s.exec(`UPDATE school_settings SET start_cutoff_month = 2, start_cutoff_day = 28`)
	if p := read("UP-09"); p.GetOfficialGrade().GetGrade() != 10 {
		t.Errorf("by another cut-off day: %v", p.GetOfficialGrade())
	}
	s.exec(`UPDATE students SET birth_date = NULL WHERE student_id = $1::uuid`, nora)
	if p := read("UP-09"); p.OfficialGrade != nil {
		t.Errorf("without a birth date: %v", p.OfficialGrade)
	}
}
