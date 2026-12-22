package plans

// A student whose coach changes leaves the old coach's coaching appointments from the day of the change on (slice 2F.9e;
// REQ-CUST-ACAD-054): the part of an appointment from that day on goes on without her, an appointment left without a student ends,
// and nobody is told beyond the notice of the coach move itself (PROFILES §3, *A student's coach changed*).

import (
	"context"
	"errors"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// leaveOldCoaches takes each student out of the appointments of a coach who is no longer hers, from today on.
func leaveOldCoaches(ctx context.Context, tx people.Querier, now time.Time, students, coaches []string) error {
	db, ok := tx.(execQuerier)
	if !ok {
		return errors.New("plans: a coach move runs in a transaction")
	}
	today := catalog.Day(now)
	for _, s := range students {
		list, err := loadAppts(ctx, db, `EXISTS (SELECT 1 FROM coaching_appointment_students x WHERE x.appointment_id = a.appointment_id AND x.student_id = $1::uuid)
			AND a.coach_user_id = ANY($3::uuid[]) AND a.coach_user_id IS DISTINCT FROM `+catalog.CoachSQL("$1::uuid", "$2::date")+`
			AND coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM academic_years y WHERE y.period @> a.first_day), a.first_day) >= $2::date`,
			true, s, today.Format(time.DateOnly), coaches)
		if err != nil {
			return err
		}
		for _, a := range list {
			if err := leave(ctx, db, now, a, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// leave takes one student out of an appointment from today on: one that has not begun loses the student's row (the last row takes
// the appointment with it), one that has begun ends the day before and goes on from today with the other students.
func leave(ctx context.Context, tx execQuerier, now time.Time, a *appt, student string) error {
	today := catalog.Day(now)
	rest := slices.DeleteFunc(slices.Clone(a.students), func(x string) bool { return x == student })
	if !a.first.Before(today) {
		if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND student_id = $2::uuid`, a.id, student); err != nil {
			return err
		}
		return appointmentMoved(ctx, tx, now, a, student)
	}
	view := a.from(today)
	if view.first.After(a.last) {
		return nil // no day of it is left
	}
	if len(rest) == 0 {
		// She was the only one: it ends the day before.
		if err := endAppointment(ctx, tx, now, a, view.first); err != nil {
			return err
		}
		return appointmentMoved(ctx, tx, now, a, student)
	}
	// The others keep the appointment as it is; she gets a copy that ends the day before.
	if err := splitOff(ctx, tx, now, a, []string{student}, view.first); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND student_id = $2::uuid`, a.id, student); err != nil {
		return err
	}
	return appointmentMoved(ctx, tx, now, a, student)
}

// appointmentMoved sends the live event of a changed appointment to its coach, the student's circle, the office and the teachers.
func appointmentMoved(ctx context.Context, tx execQuerier, now time.Time, a *appt, student string) error {
	scopes := []string{events.ScopeOffice, events.ScopeTeachers, events.UserScope(a.coach)}
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	payload, _ := proto.Marshal(&epochsv1.CoachingAppointmentChanged{AppointmentId: a.id})
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: CoachingEventType, EntityID: a.id, RowVersion: now.UnixMicro(), Payload: payload})
}
