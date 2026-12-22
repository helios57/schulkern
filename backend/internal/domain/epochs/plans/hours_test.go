package plans_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// REQ-CUST-ACAD-088 (UJ-02.S113): another Modulform of an offering is judged against the plans that count its hours: confirmed and asked
// for, by name, with the target and the least of each; a trial and a module that does not count are none.
func TestHours_ofAnotherModulform(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.off.Places = s.svc
	clay := s.offer("Töpfern", 2, 4, 4, 0, true)
	users := s.students(3)
	for i, u := range users {
		if i == 2 {
			if _, err := s.trial(s.as(u), clay, ""); err != nil {
				t.Fatal(err)
			}
		} else if _, err := s.enrol(s.as(u), clay, ""); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(`UPDATE epoch_plans SET target_min_ws = 1, target_max_ws = 2, target_individual = true WHERE student_id = $1::uuid`, s.studentOf(users[0]))
	teacher := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	preview := func() *epochsv1.UpdateOfferingResponse {
		t.Helper()
		got, err := s.off.GetOffering(teacher, &epochsv1.GetOfferingRequest{OfferingId: clay})
		if err != nil {
			t.Fatal(err)
		}
		f := proto.Clone(got.Offering.Fields).(*epochsv1.OfferingFields)
		f.Kind, f.WorkloadTenths = epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME, 0
		out, err := s.off.UpdateOffering(teacher, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: clay, Fields: f, Preview: true})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	e := preview().Effect
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE user_id = $1::uuid`, users[0])
	if e.HoursStudents != 2 || len(e.Short) != 1 || e.Short[0].Name != name || e.Short[0].TotalTenths != 0 || e.Short[0].TargetTenths != 10 {
		t.Errorf("the hours: %v", e)
	}
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE title = 'Töpfern'`)
	if e := preview().Effect; len(e.Short) != 0 {
		t.Errorf("a module in no total takes nothing: %v", e)
	}
}
