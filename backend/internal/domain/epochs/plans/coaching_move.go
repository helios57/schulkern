package plans

// A student whose coach changes leaves the old coach's coaching appointments from the day of the change on (slice 2F.9e;
// REQ-CUST-ACAD-054): the part of an appointment from that day on goes on without her, an appointment left without a student ends,
// and nobody is told beyond the notice of the coach move itself (PROFILES §3, *A student's coach changed*).

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// leaveOldCoaches takes each student out of the appointments of a coach who is no longer hers, from today on.
func leaveOldCoaches(ctx context.Context, tx people.Querier, now time.Time, actor people.Actor, students, coaches []string) error {
	db, ok := tx.(execQuerier)
	if !ok {
		return errors.New("plans: a coach move runs in a transaction")
	}
	today := catalog.Day(now)
	// The students' rows, then the appointments, each in one order: the lock order of a save (lockAppointment). A save that checked
	// the old coach commits before the appointments are read here, a later one waits and then finds the new coach.
	if err := people.LockStudents(ctx, db, students); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `
		SELECT 1 FROM coaching_appointments a WHERE a.coach_user_id = ANY($2::uuid[]) AND EXISTS (SELECT 1 FROM coaching_appointment_students x
		       WHERE x.appointment_id = a.appointment_id AND x.student_id = ANY($1::uuid[])
		         AND a.coach_user_id IS DISTINCT FROM `+catalog.CoachSQL("x.student_id", "$3::date")+`)
		ORDER BY a.appointment_id FOR UPDATE`, students, coaches, today.Format(time.DateOnly)); err != nil {
		return err
	}
	for _, s := range students {
		list, err := loadAppts(ctx, db, `EXISTS (SELECT 1 FROM coaching_appointment_students x WHERE x.appointment_id = a.appointment_id AND x.student_id = $1::uuid)
			AND a.coach_user_id = ANY($3::uuid[]) AND a.coach_user_id IS DISTINCT FROM `+catalog.CoachSQL("$1::uuid", "$2::date")+`
			AND coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM academic_years y WHERE y.period @> a.first_day), a.first_day) >= $2::date`,
			true, s, today.Format(time.DateOnly), coaches)
		if err != nil {
			return err
		}
		for _, a := range list {
			if err := leave(ctx, db, now, actor, a, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// leave takes one student out of an appointment from today on: one that has not begun loses the student's row (the last row takes
// the appointment with it), one that has begun ends the day before and goes on from today with the other students. Her audit row says what
// she leaves from her first day without it on, as a removal does.
func leave(ctx context.Context, tx execQuerier, now time.Time, actor people.Actor, a *appt, student string) error {
	today := catalog.Day(now)
	rest := slices.DeleteFunc(slices.Clone(a.students), func(x string) bool { return x == student })
	if !a.first.Before(today) {
		if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND student_id = $2::uuid`, a.id, student); err != nil {
			return err
		}
		return left(ctx, tx, now, actor, a, a, student)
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
		return left(ctx, tx, now, actor, a, view, student)
	}
	// The others keep the appointment as it is; she gets a copy that ends the day before.
	if err := splitOff(ctx, tx, now, a, []string{student}, view.first); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND student_id = $2::uuid`, a.id, student); err != nil {
		return err
	}
	return left(ctx, tx, now, actor, a, view, student)
}

// left audits that the student left the appointment (view: as it would have gone on for her) and sends the live event.
func left(ctx context.Context, tx execQuerier, now time.Time, actor people.Actor, a, view *appt, student string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachingChanged,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: a.id, Field: CoachingAuditField, Before: view.text()}); err != nil {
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

// errRegrouped aborts a save whose appointment got another student while it waited: its transaction runs again from the start
// (catalog.Retried), because locking that student now would break the lock order.
var errRegrouped = &pgconn.PgError{Code: "40001", Message: "the students of the appointment changed"}

// lockAppointment locks the students of a stored appointment and the students of the request, then the appointment, and reads it.
// A coach move takes the same locks in the same order, so neither waits for the other in a circle.
func lockAppointment(ctx context.Context, tx querier, id string, students []string) (*appt, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text FROM coaching_appointment_students WHERE appointment_id = $1::uuid`, id)
	if err != nil {
		return nil, err
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	held = append(held, students...)
	if err := people.LockStudents(ctx, tx, held); err != nil {
		return nil, err
	}
	found, err := loadAppts(ctx, tx, `a.appointment_id = $1::uuid`, true, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, status.Error(codes.NotFound, "appointment")
	}
	if slices.ContainsFunc(found[0].students, func(s string) bool { return !slices.Contains(held, s) }) {
		return nil, errRegrouped
	}
	return found[0], nil
}
