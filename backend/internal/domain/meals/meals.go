// Package meals is the feature of the school lunch (*Mittagstisch*; ADR-24, PLAN Phase 3, milestone 3A): the subscriptions of the
// pupils with their single days, what is billed for them (core's billable_lines) and the kitchen list. It imports only core and the
// shared libraries and works without finance and without absences; disabled, its service answers UNIMPLEMENTED and its data stays.
package meals

import (
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "meals"

// Feature is the meals feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name: Name,
		Services: []*grpc.ServiceDesc{&mealsv1.MealService_ServiceDesc, &mealsv1.MenuService_ServiceDesc, &mealsv1.StaffMealService_ServiceDesc, &mealsv1.LunchListService_ServiceDesc,
			&mealsv1.MealBillingService_ServiceDesc, &mealsv1.MealImportService_ServiceDesc},
		YearMoved:  followYear,
		SchoolYear: feature.SchoolYear{Owed: "11A.2g: subscriptions end with the last school day"},
		Register: func(r *feature.Registrar) error {
			s := NewService(r.Pool, r.Clock, r.Log).WithPresence(r.Presence)
			r.Service(&mealsv1.MealService_ServiceDesc, s)
			// The weekly menu, and the meals of the staff and their guests (slice 3A.4).
			r.Service(&mealsv1.MenuService_ServiceDesc, MenuService{Service: s})
			r.Service(&mealsv1.StaffMealService_ServiceDesc, StaffMealService{Service: s})
			// The lunch list of a week or a day (slice 7B.7).
			r.Service(&mealsv1.LunchListService_ServiceDesc, LunchListService{Service: s, Onsite: r.Onsite, Duty: r.Duty})
			// The lines for the school's own accounting (slice 3A.6).
			r.Service(&mealsv1.MealBillingService_ServiceDesc, MealBillingService{Service: s, Sink: r.Billing})
			// The one-time import of the subscriptions (slice 3A.7).
			r.Service(&mealsv1.MealImportService_ServiceDesc, MealImportService{Service: s})
			r.Job(JobSettle, s.settleJob)
			// A change of the half-days names the weekdays with lunch it touches, and an approved one tells who decides (REQ-CUST-ACAD-005).
			if r.HalfDays != nil {
				r.HalfDays.AddEffects(HalfDays{})
				r.HalfDays.AddFollower(HalfDays{})
			}
			if r.Calendar != nil {
				r.Calendar.Add(CalendarSource{})
			}
			// The lunch of a child who is reported absent (REQ-CUST-OPS-002).
			if r.Presence != nil {
				r.Presence.AddEffects(s.absences)
				r.Presence.SetLunch(Lunching)
			}
			// The lunch of the staff who are away, and the visitors who eat along (REQ-CUST-OPS-014, REQ-CUST-OPS-005).
			if r.Onsite != nil {
				r.Onsite.AddFollower(s.StaffAway)
			}
			r.OnFact(presence.FactAbsencesFollow, s.AbsencesFollow)
			r.OnFact(presence.FactAbsenceChanged, s.AbsenceChanged)
			if r.ChildData != nil {
				r.ChildData.Add(s.ChildData())
			}
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeTopicMeals)
			}
			if r.Notices != nil {
				for kind, renderer := range Renderers() {
					r.Notices.Register(kind, renderer)
				}
			}
			return nil
		},
	}
}
