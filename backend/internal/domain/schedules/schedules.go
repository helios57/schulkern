// Package schedules is the feature of the half-day timetables (ADR-24; milestone 5B): the ten half-days a student attends, the requests of
// the guardians to change them and the rules of the school, which warn and never block. It imports only core and the shared
// libraries; disabled, its service answers UNIMPLEMENTED, everyone attends every half-day (halfdays.Presence) and its data stays.
package schedules

import (
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "schedules"

// Feature is the schedules feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:     Name,
		Services: []*grpc.ServiceDesc{&schedulesv1.ScheduleService_ServiceDesc},
		Register: func(r *feature.Registrar) error {
			r.Service(&schedulesv1.ScheduleService_ServiceDesc, NewService(r.Pool, r.Clock, r.Log, r.HalfDays))
			// The approved timetables are what the other features know of the half-days (slice 5B.3).
			if r.HalfDays != nil {
				r.HalfDays.SetPresence(presence{})
			}
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeCategorySchedules)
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
