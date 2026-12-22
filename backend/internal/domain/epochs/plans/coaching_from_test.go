package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Changes from a day on, the rhythm of every second week, and the follow-up of a coach move (slice 2F.9e; REQ-CUST-ACAD-054;
// UJ-16.S58, E48): the weeks before a change stay as they were, and only the students a change concerns are told.

// at sets the clock to a day of the fixtures' school year, 09:00.
func (c *coachSite) at(y int, m time.Month, d int) {
	c.clock.Set(time.Date(y, m, d, 9, 0, 0, 0, c.clock.Now().Location()))
}

// period reads the first and last day of an appointment and its students.
func (c *coachSite) period(id string) (first, last string, students int) {
	c.t.Helper()
	if err := c.pool.QueryRow(context.Background(), `SELECT first_day::text, coalesce(last_day, (SELECT upper(y.period) - 1 FROM academic_years y WHERE y.period @> a.first_day))::text, (SELECT count(*) FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id)::integer
		FROM coaching_appointments a WHERE appointment_id = $1::uuid`, id).Scan(&first, &last, &students); err != nil {
		c.t.Fatal(err)
	}
	return
}

// UJ-16.S58 a student leaves a group appointment from a day on: the weeks before stay, only she is told, the others keep it untouched.
func TestCoaching_changeFromADay(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 2)
	group, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), "")
	if err != nil {
		t.Fatal(err)
	}
	id := group.Appointment.Id
	// The group appointment without Mael from Tuesday 03.11. on.
	moved := weekly("", "13:30", "14:00", c.nora)
	moved.Id = id
	saved, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: moved, FromDay: cday(2026, 11, 3)})
	if err != nil || saved.Appointment.Id != id || saved.Appointment.FirstDay.GetDay() != 27 || len(saved.Appointment.StudentIds) != 1 {
		t.Fatalf("saved: %v %v", saved, err)
	}
	// Nora's appointment is untouched; Mael has a copy of it that ends on 02.11.
	if first, last, n := c.period(id); first != "2026-10-27" || !strings.HasPrefix(last, "2027-") || n != 1 {
		t.Errorf("the stored one: %s %s %d", first, last, n)
	}
	var ended string
	if err := c.pool.QueryRow(context.Background(), `SELECT a.appointment_id::text FROM coaching_appointments a JOIN coaching_appointment_students s USING (appointment_id)
		WHERE s.student_id = $1::uuid AND a.appointment_id <> $2::uuid`, c.mael, id).Scan(&ended); err != nil {
		t.Fatal(err)
	}
	if first, last, n := c.period(ended); first != "2026-10-27" || last != "2026-11-02" || n != 1 {
		t.Errorf("Mael's copy: %s %s %d", first, last, n)
	}
	// Mael's family is told that it ends from 03.11. on, Nora is told nothing.
	guardian := c.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid ORDER BY g.user_id LIMIT 1`, c.mael)
	var payload []byte
	if err := c.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindCoachingRemoved, guardian).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if params, _ := notify.ParseParams(payload); params.After != "2|13:30|14:00|2026-11-03" || params.Subject != "Lukas Meier" {
		t.Errorf("removed: %+v", params)
	}
	if n := c.told(plans.KindCoachingRemoved, c.noraUser) + c.told(plans.KindCoachingChanged, c.noraUser); n != 0 {
		t.Errorf("Nora was told %d times", n)
	}
	// A change of the time from a day on is a new appointment from then on; Nora is told the change.
	later := weekly("", "14:00", "14:30", c.nora)
	later.Id = id
	changed, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: later, FromDay: cday(2026, 11, 10)})
	if err != nil || changed.Appointment.Id == id || changed.Appointment.FirstDay.GetDay() != 10 {
		t.Fatalf("changed: %v %v", changed, err)
	}
	if _, last, _ := c.period(id); last != "2026-11-09" {
		t.Errorf("the stored one ends on %s", last)
	}
	if c.told(plans.KindCoachingChanged, c.noraUser) != 1 {
		t.Errorf("Nora was told %d times", c.told(plans.KindCoachingChanged, c.noraUser))
	}

	// Removed from 17.11. on: the new one ends on 16.11. and Nora is told.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: changed.Appointment.Id, IdempotencyKey: key(), FromDay: cday(2026, 11, 17)}); err != nil {
		t.Fatal(err)
	}
	if first, last, _ := c.period(changed.Appointment.Id); first != "2026-11-10" || last != "2026-11-16" {
		t.Errorf("ended: %s %s", first, last)
	}
	if err := c.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindCoachingRemoved, c.noraUser).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if params, _ := notify.ParseParams(payload); params.After != "2|14:00|14:30|2026-11-17" {
		t.Errorf("removed from: %+v", params)
	}
	// It has no day left after 10.11., although it ends on 16.11.: a removal from 12.11. on would remove nothing and is refused.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: changed.Appointment.Id, IdempotencyKey: key(), FromDay: cday(2026, 11, 12)}); code(err) != codes.InvalidArgument ||
		c.told(plans.KindCoachingRemoved, c.noraUser) != 1 {
		t.Errorf("no day left: %v", err)
	}
	// One that ends in mid-week (Fri 13.11.) carried on from 12.11. at another time: it keeps its last day.
	short := weekly("", "15:00", "15:30", c.nora)
	short.FirstDay, short.LastDay = cday(2026, 11, 3), cday(2026, 11, 13)
	ending, err := c.save(c.lukas, short, "")
	if err != nil {
		t.Fatal(err)
	}
	on := weekly("", "16:00", "16:30", c.nora)
	on.Id = ending.Appointment.Id
	if got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: on, FromDay: cday(2026, 11, 12)}); err != nil || got.Appointment.FirstDay.GetDay() != 17 {
		t.Errorf("carried on: %v %v", got, err)
	}
	if _, last, _ := c.period(ending.Appointment.Id); last != "2026-11-13" {
		t.Errorf("the ended one now ends on %s", last)
	}
	// A day before the current week is refused (the past stays), and so is a removal of one that has no day left from today on.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: ended, IdempotencyKey: key(), FromDay: cday(2026, 10, 20)}); code(err) != codes.InvalidArgument {
		t.Errorf("before the week: %v", err)
	}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: moved, FromDay: cday(2026, 10, 20)}); code(err) != codes.InvalidArgument {
		t.Errorf("save before the week: %v", err)
	}
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: ended, IdempotencyKey: key()}); code(err) != codes.InvalidArgument ||
		c.count(`SELECT count(*)::integer FROM coaching_appointments WHERE appointment_id = $1::uuid`, ended) != 1 {
		t.Errorf("no day left from today on: %v", err)
	}
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: changed.Appointment.Id, IdempotencyKey: key(), FromDay: cday(2028, 1, 4)}); code(err) != codes.InvalidArgument {
		t.Errorf("after the last day: %v", err)
	}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: weekly("", "13:30", "14:00", c.nora), FromDay: cday(2026, 11, 3)}); code(err) != codes.InvalidArgument {
		t.Errorf("from_day without an appointment: %v", err)
	}
}

// UJ-16.S58 every second week keeps its rhythm over a change from a day on, and counts in the weeks it falls in.
func TestCoaching_biweeklyRhythmAndMaximum(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 2)
	a := weekly("", "13:30", "14:00", c.nora)
	a.Repeat = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY
	saved, err := c.save(c.lukas, a, "")
	if err != nil {
		t.Fatal(err)
	}
	// A new note from Wednesday 04.11.: the next day of the rhythm is 10.11. (27.10. + 14 days).
	a.Id, a.Note = saved.Appointment.Id, "Zimmer 6"
	again, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: a, FromDay: cday(2026, 11, 4)})
	if err != nil || again.Appointment.FirstDay.GetDay() != 10 || again.Appointment.FirstDay.GetMonth() != 11 {
		t.Fatalf("rhythm: %v %v", again, err)
	}
	if _, last, _ := c.period(saved.Appointment.Id); last != "2026-11-09" {
		t.Errorf("the stored one ends on %s", last)
	}
	// The maximum (1) counts per week: one every second week in the other weeks passes.
	c.settings(c.grid, true, 1, true)
	other := weekly("", "15:00", "15:30", c.nora)
	other.Repeat, other.FirstDay = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY, cday(2026, 11, 3)
	if w, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: other, CheckOnly: true}); err != nil || len(w.Warnings) != 0 {
		t.Fatalf("alternate weeks: %v %v", w, err)
	}
	clash := weekly("", "15:00", "15:30", c.nora)
	clash.Repeat, clash.FirstDay = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 11, 10)
	w, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: clash, CheckOnly: true})
	if err != nil || len(w.Warnings) != 1 || w.Warnings[0].Code != plans.WarnCoachingMax || w.Warnings[0].Count != 2 || w.Warnings[0].Max != 1 ||
		w.Warnings[0].Week.GetDay() != 9 {
		t.Fatalf("a week of the rhythm: %v %v", w, err)
	}
	// A school holiday on that day: the day does not count, the appointment has no day at all.
	c.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Ferientag', '2026-11-10', '2026-11-10' FROM academic_years LIMIT 1`)
	w, err = c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: clash, CheckOnly: true})
	if err != nil || len(w.Warnings) != 1 || w.Warnings[0].Code != plans.WarnCoachingNoDay {
		t.Fatalf("on a holiday: %v %v", w, err)
	}
}

// UJ-16.S58 a student whose coach changes leaves the old coach's appointments from the day of the change on.
func TestCoaching_coachMoveLeavesTheAppointments(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 10)
	group, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), "")
	if err != nil {
		t.Fatal(err)
	}
	// Begins later: it loses her row only; her own appointment that has not begun is gone with her.
	later := weekly("", "15:00", "15:30", c.nora)
	later.FirstDay = cday(2026, 12, 1)
	own, err := c.save(c.lukas, later, "")
	if err != nil {
		t.Fatal(err)
	}
	petra := c.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	c.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid AND active_period @> '2026-11-10'::date`, c.nora, petra)
	tx, err := c.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := (plans.Facts{}).CoachChanged(context.Background(), tx, c.clock.Now(), people.Actor{}, []string{c.nora}, []string{c.lukasID, petra}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Mael keeps the appointment untouched; Nora has a copy that ends the day before.
	if first, last, n := c.period(group.Appointment.Id); first != "2026-10-27" || !strings.HasPrefix(last, "2027-") || n != 1 {
		t.Errorf("the stored one: %s %s %d", first, last, n)
	}
	var left string
	if err := c.pool.QueryRow(context.Background(), `SELECT a.last_day::text FROM coaching_appointments a JOIN coaching_appointment_students s USING (appointment_id)
		WHERE s.student_id = $1::uuid AND a.appointment_id <> $2::uuid`, c.nora, group.Appointment.Id).Scan(&left); err != nil || left != "2026-11-09" {
		t.Errorf("Nora's copy ends on %q %v", left, err)
	}
	if c.count(`SELECT count(*)::integer FROM coaching_appointments WHERE appointment_id = $1::uuid`, own.Appointment.Id) != 0 {
		t.Error("her appointment that had not begun stays")
	}
	// Nobody is told beyond the notice of the move.
	if n := c.count(`SELECT count(*)::integer FROM notifications WHERE kind = ANY($1)`, []string{plans.KindCoachingRemoved, plans.KindCoachingChanged}); n != 0 {
		t.Errorf("%d notices", n)
	}
	// Mael stays with Lukas, from today on in the appointment without Nora.
	if list, err := c.list(c.lukas, c.mael); err != nil || len(list) != 1 || list[0].Id != group.Appointment.Id || len(list[0].StudentIds) != 1 {
		t.Errorf("Mael: %v %v", list, err)
	}
}

// A one-off is moved to another date with from_day; a from_day after its day is refused for a change and for a removal, and the
// day stays.
func TestCoaching_oneOff(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 2)
	one := weekly("", "15:00", "15:30", c.nora)
	one.Repeat, one.FirstDay = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 11, 10)
	saved, err := c.save(c.lukas, one, "")
	if err != nil {
		t.Fatal(err)
	}
	moved := weekly("", "15:00", "15:30", c.nora)
	moved.Id, moved.Repeat, moved.FirstDay = saved.Appointment.Id, epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 11, 17)
	got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: moved, FromDay: cday(2026, 11, 3)})
	if err != nil || got.Appointment.Id != saved.Appointment.Id || got.Appointment.FirstDay.GetDay() != 17 {
		t.Fatalf("moved: %v %v", got, err)
	}
	if first, last, _ := c.period(saved.Appointment.Id); first != "2026-11-17" || last != "2026-11-17" {
		t.Errorf("the day: %s %s", first, last)
	}
	// Its own date before the day the change begins, or on another weekday: refused, and the day stays.
	for _, day := range []int{10, 18} {
		moved.FirstDay = cday(2026, 11, day)
		_, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: moved, FromDay: cday(2026, 11, 12)})
		if code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "first_day") {
			t.Errorf("moved to %d.11.: %v", day, err)
		}
	}
	if first, _, _ := c.period(saved.Appointment.Id); first != "2026-11-17" {
		t.Errorf("the day after the refusals: %s", first)
	}
	// After its day: refused, and the day stays.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: saved.Appointment.Id, IdempotencyKey: key(), FromDay: cday(2026, 11, 24)}); code(err) != codes.InvalidArgument ||
		c.count(`SELECT count(*)::integer FROM coaching_appointments WHERE appointment_id = $1::uuid`, saved.Appointment.Id) != 1 {
		t.Errorf("after the day: %v", err)
	}
	moved.FirstDay = cday(2026, 11, 24)
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: moved, FromDay: cday(2026, 11, 24)}); code(err) != codes.InvalidArgument {
		t.Errorf("change after the day: %v", err)
	}
}

// A student whose coach moves leaves only the appointments of the coaches she leaves, never those of a third coach.
func TestCoaching_coachMoveKeepsAThirdCoach(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 10)
	petra := c.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	third := c.id(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	a, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
	if err != nil {
		t.Fatal(err)
	}
	c.exec(`UPDATE coaching_appointments SET coach_user_id = $2::uuid WHERE appointment_id = $1::uuid`, a.Appointment.Id, third)
	c.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid AND active_period @> '2026-11-10'::date`, c.nora, petra)
	tx, err := c.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := (plans.Facts{}).CoachChanged(context.Background(), tx, c.clock.Now(), people.Actor{}, []string{c.nora}, []string{c.lukasID, petra}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if first, last, n := c.period(a.Appointment.Id); first != "2026-10-27" || !strings.HasPrefix(last, "2027-") || n != 1 || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
		t.Errorf("the third coach's appointment: %s %s %d", first, last, n)
	}
}
