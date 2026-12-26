// Package absences is the feature of the absences (ADR-24, PLAN Phase 6, milestone 6C): the family reports a child absent, the teachers and the
// office read it (slices 6C.1, 6C.2). It imports only core and the shared libraries and works alone; what an absence changes in the lunch,
// the bus or the care is done by these features, which register a handler for core's fact presence.AbsenceChanged. Disabled, its service
// answers UNIMPLEMENTED and its data stays.
package absences

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// allDay tells core duty who is reported absent for every half-day on which she comes: she is not at school that day (REQ-CUST-GOV-004).
type allDay struct{ presence *presence.Hooks }

// AbsentAllDay implements duty.Absences.
func (a allDay) AbsentAllDay(ctx context.Context, db duty.Querier, day time.Time) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT student_id::text FROM absences WHERE cancelled_at IS NULL AND first_day <= $1::date AND last_day >= $1::date`, command.ISO(day))
	if err != nil {
		return nil, err
	}
	reported, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	known, err := a.presence.On(ctx, db, day, reported)
	return slices.DeleteFunc(reported, func(id string) bool { return !known[id].Absent() }), err
}

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "absences"

// Feature is the absences feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&absencesv1.AbsenceService_ServiceDesc},
		SchoolYear: feature.SchoolYear{Nothing: "an absence belongs to its days, and nobody reports one before she is enrolled"},
		Register: func(r *feature.Registrar) error {
			// Without them a report would be saved and nothing would follow from it: nobody is away and nobody in the office asks.
			if r.Presence == nil || r.Overrides == nil {
				return errors.New("absences: the presence hooks and the requests are missing")
			}
			s := NewService(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.Wake},
				Options{Publish: r.Publish, Presence: r.Presence, Requests: r.Overrides, Duty: r.Duty})
			r.Service(&absencesv1.AbsenceService_ServiceDesc, s)
			r.Presence.AddSource(Source())
			if r.Duty != nil {
				r.Duty.Absences = allDay{r.Presence}
			}
			s.RegisterRequests(r.Overrides)
			// What a guardian reported whom a pickup restriction names from now on waits for the office.
			if r.People != nil {
				r.People.AddFamilies(s)
			}
			if r.Usages != nil {
				r.Usages.AddCalendar(s)
			}
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeTopicStudentAbsence)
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
