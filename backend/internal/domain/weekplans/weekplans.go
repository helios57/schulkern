// Package weekplans is the feature of the week plans of the children, *Wochenplan* (ADR-24; issue #518; REQ-CUST-ACAD-095 to -100; UJ-16.S100 to S109,
// UJ-15.S90, S91): the personal tasks of a child from one coaching to the next, made by her coach, ticked off online, with a look back on the week. It is
// another thing than the plan of an epoch, and the reflection of an epoch stays with the epochs. The feature imports only core and the shared libraries;
// disabled, its services answer UNIMPLEMENTED and its data stays.
//
// Which level works with week plans, and with which areas a plan begins, are settings of the school. Who may read and do what with the plans of which child
// is one question with one answer: Service.sights. A draft and a hidden look back exist only for those who may know of them, and no answer says that there
// is something else. The look back is sealed with internal/crypto for its child and its plan. No event, stored answer of a command, log line or error holds a
// word of a plan, and nobody gets a notice about one: the families look for themselves (head of the partner school, 2026-12-25).
package weekplans

import (
	"errors"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "weekplans"

// Feature is the weekplans feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Maintain:   Maintain,
		Services:   []*grpc.ServiceDesc{&weekplansv1.WeekPlanService_ServiceDesc, &weekplansv1.WeekPlanSettingsService_ServiceDesc},
		Sealed:     []sealed.Column{{Table: "week_plan_reflections", ID: "student_id", Column: "value_sealed", FieldColumn: "place", Label: "week_plan_reflection"}},
		SchoolYear: feature.SchoolYear{Nothing: "a week plan belongs to a child, and who makes the next one follows from her coach of the day"},
		Register: func(r *feature.Registrar) error {
			// Without a key no look back could be sealed: the installation does not start.
			if r.FieldKeys == nil {
				return errors.New("SCHULKERN_FIELD_KEYS is missing: the look back of a week plan cannot be sealed")
			}
			if r.Blobs == nil {
				return errors.New("the file store is missing: a picture of a week plan has no place")
			}
			s := NewService(r.Pool, r.Clock, r.Log, r.FieldKeys, r.People, r.Blobs)
			r.Service(&weekplansv1.WeekPlanService_ServiceDesc, s)
			r.Service(&weekplansv1.WeekPlanSettingsService_ServiceDesc, s.Settings())
			if r.People != nil {
				r.People.SetWeekPlans(Menu{})
			}
			return nil
		},
	}
}
