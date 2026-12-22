package plans_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// An appointment whose warnings were answered when it was entered (slice 2F.9e; REQ-CUST-ACAD-054): every way to change or remove it,
// by the coach, her deputy and the school admin.

// answered is a running group of Nora and Mael on Tuesday W3 from 27.10., outside the marked window and over Nora's enrolment, entered
// with the reason "Abgesprochen"; it is Tuesday 03.11.
type answered struct {
	*coachSite
	id string
}

func newAnswered(t *testing.T, a *epochsv1.CoachingAppointment) *answered {
	t.Helper()
	c := newCoachSite(t)
	if _, err := c.enrol(c.noraCtx, c.offer("Töpfern", 2, 3, 3, 0, true), ""); err != nil {
		t.Fatal(err)
	}
	c.settings(c.grid, true, 0, true, c.id(`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = 4 AND position = 3`, c.grid))
	c.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at)
		SELECT $1::uuid, user_id, daterange('2026-10-05', '2027-01-29', '[]'), $2 FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`, c.lukasID, c.clock.Now())
	if a == nil {
		a = weekly(c.tue3, "", "", c.nora, c.mael)
	} else {
		a.WindowId, a.StudentIds = c.tue3, []string{c.nora, c.mael}
	}
	saved, err := c.save(c.lukas, a, "Abgesprochen")
	if err != nil || len(saved.Warnings) != 2 {
		t.Fatalf("entered: %v %v", saved, err)
	}
	c.at(2026, 11, 3)
	c.exec(`DELETE FROM notifications`)
	return &answered{coachSite: c, id: saved.Appointment.Id}
}

// change saves the stored appointment changed by edit from a day on, without a reason unless one is given.
func (c *answered) change(ctx context.Context, from *commonv1.LocalDate, reason string, edit func(*epochsv1.CoachingAppointment)) (*epochsv1.SaveCoachingAppointmentResponse, error) {
	a := weekly(c.tue3, "", "", c.nora, c.mael)
	a.Id = c.id
	edit(a)
	return c.svc.SaveCoachingAppointment(ctx, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: a, FromDay: from, OverrideReason: reason})
}

// rows counts the audit rows of a student since the entry (from 03.11. on), overrides or not.
func (c *answered) rows(student string, override bool) int {
	return c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND override = $2 AND at >= '2026-11-03'`, student, override)
}

// reason is the stored reason of an appointment.
func (c *answered) reason(id string) string {
	return c.coachSite.id(`SELECT coalesce(override_reason, '') FROM coaching_appointments WHERE appointment_id = $1::uuid`, id)
}

// eachActor runs a case for the coach, her deputy and the school admin.
func eachActor(t *testing.T, do func(t *testing.T, c *answered, ctx context.Context)) {
	t.Helper()
	for _, who := range []string{"coach", "deputy", "admin"} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			c := newAnswered(t, nil)
			do(t, c, map[string]context.Context{"coach": c.lukas, "deputy": c.petra, "admin": c.admin}[who])
		})
	}
}

// *Nur Mael entfernen* of the running group from a day on: no question, the reason stays, Nora has no audit row and no notice.
func TestCoachingAnswered_takeOneOut(t *testing.T) {
	t.Parallel()
	eachActor(t, func(t *testing.T, c *answered, ctx context.Context) {
		got, err := c.change(ctx, cday(2026, 11, 10), "", func(a *epochsv1.CoachingAppointment) { a.StudentIds = []string{c.nora} })
		if err != nil || len(got.Warnings) != 0 || got.Appointment.Id != c.id || got.Appointment.OverrideReason != "Abgesprochen" || c.reason(c.id) != "Abgesprochen" {
			t.Fatalf("Mael leaves: %v %v", got, err)
		}
		if c.rows(c.nora, true)+c.rows(c.nora, false) != 0 || c.count(`SELECT count(*)::integer FROM notifications WHERE subject_id = $1::uuid`, c.nora) != 0 {
			t.Error("Nora has a trace of it")
		}
		// Mael's row names the appointment from the day he leaves on, like a removal.
		if got := c.coachSite.id(`SELECT before_value || '|' || coalesce(after_value, '') FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND at >= '2026-11-03'`, c.mael); got != "2 11:00-12:00 WEEKLY 2026-11-10.. Zimmer 4|" {
			t.Errorf("Mael's row: %s", got)
		}
		if c.rows(c.mael, false) != 1 || c.rows(c.mael, true) != 0 || c.count(`SELECT count(*)::integer FROM notifications WHERE subject_id = $1::uuid AND kind = $2`, c.mael, plans.KindCoachingRemoved) == 0 {
			t.Error("Mael's row and notice")
		}
	})
}

// The same where the warnings do not apply any more (the reason stays all the same), before the appointment has begun, and for a one-off.
func TestCoachingAnswered_takeOneOutOfTheRest(t *testing.T) {
	t.Parallel()
	without := func(c *answered) func(*epochsv1.CoachingAppointment) {
		return func(a *epochsv1.CoachingAppointment) { a.StudentIds = []string{c.nora} }
	}
	t.Run("the warnings are gone", func(t *testing.T) {
		t.Parallel()
		c := newAnswered(t, nil)
		c.settings(c.grid, true, 0, true)
		c.exec(`DELETE FROM enrolments`)
		if got, err := c.change(c.lukas, cday(2026, 11, 10), "", without(c)); err != nil || got.Appointment.OverrideReason != "Abgesprochen" || c.reason(c.id) != "Abgesprochen" {
			t.Fatalf("%v %v", got, err)
		}
	})
	t.Run("not begun", func(t *testing.T) {
		t.Parallel()
		c := newAnswered(t, nil)
		c.at(2026, 10, 20)
		if got, err := c.change(c.lukas, nil, "", without(c)); err != nil || got.Appointment.Id != c.id || c.reason(c.id) != "Abgesprochen" ||
			c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
			t.Fatalf("%v %v", got, err)
		}
	})
	t.Run("a one-off", func(t *testing.T) {
		t.Parallel()
		one := weekly("", "", "")
		one.Repeat, one.FirstDay = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 11, 10)
		c := newAnswered(t, one)
		got, err := c.change(c.lukas, nil, "", func(a *epochsv1.CoachingAppointment) {
			a.Repeat, a.FirstDay, a.LastDay, a.StudentIds = one.Repeat, one.FirstDay, one.FirstDay, []string{c.nora}
		})
		if err != nil || got.Appointment.Id != c.id || got.Appointment.OverrideReason != "Abgesprochen" || c.rows(c.nora, true)+c.rows(c.nora, false) != 0 {
			t.Fatalf("%v %v", got, err)
		}
		// It moves to another day of its weekday: that is a new question.
		move := func(a *epochsv1.CoachingAppointment) {
			a.Repeat, a.FirstDay, a.StudentIds = one.Repeat, cday(2026, 11, 17), []string{c.nora}
		}
		if _, err := c.change(c.lukas, nil, "", move); code(err) != codes.FailedPrecondition {
			t.Errorf("moved without a reason: %v", err)
		}
		if got, err := c.change(c.lukas, nil, "Neu", move); err != nil || got.Appointment.OverrideReason != "Neu" {
			t.Errorf("moved: %v %v", got, err)
		}
	})
}

// Another note, in place and from a day on, asks nothing and keeps the reason; another time asks again and takes the new reason;
// removing all of it needs none.
func TestCoachingAnswered_editAndRemove(t *testing.T) {
	t.Parallel()
	eachActor(t, func(t *testing.T, c *answered, ctx context.Context) {
		got, err := c.change(ctx, cday(2026, 11, 10), "", func(a *epochsv1.CoachingAppointment) { a.Note = "Zimmer 9" })
		if err != nil || got.Appointment.Id == c.id || got.Appointment.OverrideReason != "Abgesprochen" || c.rows(c.nora, true) != 0 || c.rows(c.nora, false) != 1 {
			t.Fatalf("a note from a day on: %v %v", got, err)
		}
		c.id = got.Appointment.Id
		if got, err = c.change(ctx, cday(2026, 11, 10), "", func(a *epochsv1.CoachingAppointment) { a.Note = "Zimmer 10" }); err != nil || got.Appointment.Id != c.id ||
			got.Appointment.OverrideReason != "Abgesprochen" {
			t.Fatalf("a note in place: %v %v", got, err)
		}
		time := func(a *epochsv1.CoachingAppointment) { a.WindowId, a.StartsAt, a.EndsAt = "", "11:15", "11:45" }
		if _, err := c.change(ctx, cday(2026, 11, 17), "", time); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_warnings") {
			t.Fatalf("another time without a reason: %v", err)
		}
		if got, err = c.change(ctx, cday(2026, 11, 17), "Neu", time); err != nil || got.Appointment.OverrideReason != "Neu" || c.reason(c.id) != "Abgesprochen" ||
			c.rows(c.nora, true) != 1 {
			t.Fatalf("another time: %v %v", got, err)
		}
		if _, err := c.svc.DeleteCoachingAppointment(ctx, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: got.Appointment.Id, IdempotencyKey: key(), FromDay: cday(2026, 11, 24)}); err != nil {
			t.Fatalf("removed for all: %v", err)
		}
		if _, last, _ := c.period(got.Appointment.Id); last != "2026-11-23" {
			t.Errorf("it ends on %s", last)
		}
	})
}

// A child that joins is checked for herself: the window of the group is no new question; her own warning is one about her, whose
// reason stands in her audit row while the appointment keeps its own.
func TestCoachingAnswered_join(t *testing.T) {
	t.Parallel()
	eachActor(t, func(t *testing.T, c *answered, ctx context.Context) {
		tim := c.studentNamed("Tim Aebi")
		join := func(a *epochsv1.CoachingAppointment) { a.StudentIds = append(a.StudentIds, tim) }
		check, err := c.svc.SaveCoachingAppointment(ctx, &epochsv1.SaveCoachingAppointmentRequest{CheckOnly: true, FromDay: cday(2026, 11, 10),
			Appointment: func() *epochsv1.CoachingAppointment {
				a := weekly(c.tue3, "", "", c.nora, c.mael, tim)
				a.Id = c.id
				return a
			}()})
		if err != nil || len(check.Warnings) != 0 {
			t.Fatalf("nothing about Tim: %v %v", check, err)
		}
		if _, err := c.save(c.lukas, weekly("", "11:30", "12:00", tim), "Seine Zeit"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.change(ctx, cday(2026, 11, 10), "", join); code(err) != codes.FailedPrecondition {
			t.Fatalf("over his other appointment without a reason: %v", err)
		}
		got, err := c.change(ctx, cday(2026, 11, 10), "Tim weiss es", join)
		if err != nil || len(got.Warnings) != 1 || got.Warnings[0].StudentId != tim || got.Appointment.OverrideReason != "Abgesprochen" {
			t.Fatalf("Tim joins: %v %v", got, err)
		}
		if n := c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND override AND reason = 'Tim weiss es'`, tim); n != 1 {
			t.Errorf("Tim's row: %d", n)
		}
		if c.rows(c.nora, true)+c.rows(c.nora, false)+c.rows(c.mael, true)+c.rows(c.mael, false) != 0 {
			t.Error("the others have rows")
		}
	})
}

// A student who uses another grid since, or a grid that takes no appointments any more, does not keep the others in the group.
func TestCoachingAnswered_anotherGridSince(t *testing.T) {
	t.Parallel()
	c := newAnswered(t, nil)
	c.exec(`INSERT INTO sites (name) VALUES ('Lernwil')`)
	site := c.coachSite.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	grid := c.coachSite.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, site)
	c.exec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, c.mael, site)
	if got := c.coachSite.id(`SELECT student_grid_id($1::uuid, '2026-11-10')::text`, c.mael); got != grid {
		t.Fatalf("Mael's grid: %s", got)
	}
	tim := c.studentNamed("Tim Aebi")
	if _, err := c.change(c.lukas, cday(2026, 11, 10), "x", func(a *epochsv1.CoachingAppointment) { a.StudentIds = append(a.StudentIds, tim) }); code(err) != codes.InvalidArgument ||
		!strings.Contains(err.Error(), "coaching_mixed_grids") {
		t.Fatalf("Tim joins two grids: %v", err)
	}
	c.settings(c.grid, false, 0, true)
	got, err := c.change(c.lukas, cday(2026, 11, 10), "", func(a *epochsv1.CoachingAppointment) { a.StudentIds = []string{c.mael} })
	if err != nil || got.Appointment.GridId != c.grid || got.Appointment.StartsAt != "11:00" || len(got.Appointment.StudentIds) != 1 {
		t.Fatalf("Nora leaves: %v %v", got, err)
	}
}

// A deputy has coachees of her own and of the coach she stands in for: not in one appointment, neither entered nor joined. The school
// admin may.
func TestCoachingAnswered_oneCoach(t *testing.T) {
	t.Parallel()
	c := newAnswered(t, nil)
	noah := c.studentNamed("Noah Stucki")
	mixed := weekly("", "15:00", "15:30", noah, c.nora)
	if _, err := c.save(c.petra, mixed, "x"); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "coaching_mixed_coaches") {
		t.Errorf("entered: %v", err)
	}
	join := func(a *epochsv1.CoachingAppointment) { a.StudentIds = append(a.StudentIds, noah) }
	if _, err := c.change(c.petra, nil, "x", join); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "coaching_mixed_coaches") {
		t.Errorf("joined: %v", err)
	}
	if _, err := c.save(c.admin, mixed, "x"); err != nil {
		t.Errorf("the school admin: %v", err)
	}
}
