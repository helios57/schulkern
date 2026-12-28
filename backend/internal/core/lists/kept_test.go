package lists_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// UJ-10.E50: in a command, which runs on the real tables, a child whom a pickup restriction keeps from the teacher gives her no place, whether she coaches the
// child, stands in for her or a feature knows the child to be hers.
func TestOwnPlaces_keptChild(t *testing.T) {
	s := newSchool(t)
	ruth, leo := s.as("Ruth Ammann"), s.student("Leo Keller")
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE coach_user_id = $1::uuid`, s.user("Ruth Ammann"))
	here, _, err := people.WhoIsHere(ruth, s.pool, duty.DayOf(s.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	_, guard := namedfx.Named(t, ruth, s.pool, s.clock, leo)
	command := guard(ruth, "/schulkern.core.v1.ContactListService/SetListScope", &corev1.SetListScopeRequest{})
	r := lists.Reader{Now: s.clock.Now(), Duty: s.hooks}
	check := func(why string, also map[string]bool) {
		t.Helper()
		if got, err := r.OwnPlaces(command, s.pool, here, s.user("Ruth Ammann"), also); err != nil || len(got) != 0 {
			t.Errorf("%s: %v, %v", why, got, err)
		}
	}
	check("an offering", map[string]bool{leo: true})
	s.hooks.Substitutions = standsIn{s.user("Ruth Ammann"), leo}
	check("a substitution", nil)
	s.hooks.Substitutions = nil
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, s.user("Ruth Ammann"), leo)
	check("a coachee", nil)
	if at, err := r.OwnPlace(command, s.pool, s.user("Ruth Ammann")); err != nil || at != (lists.Scope{}) {
		t.Errorf("the place a list opens with: %v, %v", at, err)
	}
}
