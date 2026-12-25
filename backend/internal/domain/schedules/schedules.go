// Package schedules is the feature of the half-day timetables (ADR-24; milestone 5B): the ten half-days a student attends, the requests of
// the guardians to change them and the rules of the school, which warn and never block. It imports only core and the shared
// libraries; disabled, its service answers UNIMPLEMENTED, everyone attends every half-day (halfdays.Presence) and its data stays.
package schedules

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/people"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "schedules"

// Feature is the schedules feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&schedulesv1.ScheduleService_ServiceDesc},
		YearMoved:  followYear,
		SchoolYear: feature.SchoolYear{Owed: "11A.2f: the timetable of a child ends with her enrolment"},
		Register: func(r *feature.Registrar) error {
			s := NewService(r.Pool, r.Clock, r.Log, r.HalfDays)
			r.Service(&schedulesv1.ScheduleService_ServiceDesc, s)
			if r.ChildData != nil {
				r.ChildData.Add(s.ChildData(r.People))
			}
			// The approved timetables are what the other features know of the half-days (slice 5B.3).
			if r.HalfDays != nil {
				r.HalfDays.SetPresence(presence{})
			}
			if r.Calendar != nil {
				r.Calendar.Add(CalendarSource{})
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

// followYear lets the timetables follow the changed days of a school year, as the enrolments they stand in did (people.MoveYear): the week that ran from
// the old first day or to the old last day goes on with the new one, and every other one keeps to the enrolment. A week planned for days the
// year does not have any more is gone, one that ended before its new first day too, and one that reaches over either end is cut there.
func followYear(ctx context.Context, tx pgx.Tx, m people.YearMove, _ bool) error {
	// The weeks of the children of the year that touch its old days, with the span of their enrolments in it now.
	const weeks = `student_weekly_schedules s JOIN (SELECT e.student_id, min(lower(e.active_period)) AS first, max(upper(e.active_period)) AS last
		FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id WHERE c.academic_year_id = $1::uuid GROUP BY e.student_id) e
		ON e.student_id = s.student_id AND s.valid_period && daterange($2::date, $3::date)`
	first := `greatest(lower(` + people.FollowYear("s.valid_period") + `), e.first)`
	last := `least(upper(` + people.FollowYear("s.valid_period") + `), e.last)`
	if _, err := tx.Exec(ctx, `DELETE FROM student_weekly_schedules x USING `+weeks+`
		WHERE x.student_id = s.student_id AND x.valid_period = s.valid_period AND (lower(s.valid_period) >= e.last OR upper(s.valid_period) <= e.first)`, m.Args()[:3]...); err != nil {
		return fmt.Errorf("schedules: following the school year: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE student_weekly_schedules x SET valid_period = daterange(`+first+`, `+last+`), row_version = x.row_version + 1 FROM `+weeks+`
		WHERE x.student_id = s.student_id AND x.valid_period = s.valid_period AND (lower(s.valid_period) <> `+first+` OR upper(s.valid_period) <> `+last+`)`, m.Args()...); err != nil {
		return fmt.Errorf("schedules: following the school year: %w", err)
	}
	return nil
}
