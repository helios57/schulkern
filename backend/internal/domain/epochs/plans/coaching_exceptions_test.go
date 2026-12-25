package plans_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// about are the exceptions of an appointment: "Mael Wyss COACHING_OVERLAP: reason".
func about(a *epochsv1.CoachingAppointment) string {
	var out []string
	for _, x := range a.GetExceptions() {
		out = append(out, x.StudentName+" "+strings.Join(x.Codes, "+")+": "+x.Reason)
	}
	return strings.Join(out, ", ")
}

// UJ-16.S87 (#469): the reason and the mark belong to the children the warnings are about. What the coach teaches at that time is a hint to her:
// it needs no reason and marks nobody.
func TestCoaching_exceptionOfTheStudentConcerned(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	offer := c.offer("Töpfern", 2, 3, 3, 0, true)
	c.exec(`DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid`, offer)
	c.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offer, c.lukasID)
	alone, err := c.save(c.lukas, weekly(c.tue3, "", "", c.mael), "")
	if err != nil || len(alone.Warnings) != 1 || !alone.Warnings[0].Hint || alone.Warnings[0].StudentId != "" || about(alone.Appointment) != "" {
		t.Fatalf("only the coach's own offering: %v %v", alone, err)
	}
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{IdempotencyKey: key(), AppointmentId: alone.Appointment.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.enrol(c.noraCtx, offer, ""); err != nil {
		t.Fatal(err)
	}
	group := weekly(c.tue3, "", "", c.nora, c.mael)
	if _, err := c.save(c.lukas, group, ""); code(err) != codes.FailedPrecondition {
		t.Errorf("without a reason: %v", err)
	}
	saved, err := c.save(c.lukas, group, "Abgesprochen")
	if err != nil || about(saved.Appointment) != "Norah Keller COACHING_OVERLAP: Abgesprochen" {
		t.Fatalf("saved: %s %v", about(saved.Appointment), err)
	}
	for student, want := range map[string]string{c.nora: "Norah Keller COACHING_OVERLAP: Abgesprochen", c.mael: ""} {
		if got, err := c.list(c.lukas, student); err != nil || about(got[0]) != want || (got[0].OverrideReason != "") != (want != "") {
			t.Errorf("the list: %s %v", about(got[0]), err)
		}
	}
	if got, _ := c.list(c.noraCtx, c.nora); about(got[0]) != "" || got[0].OverrideReason != "" || !got[0].Overlap {
		t.Errorf("her own list: %v", got)
	}
	if n := c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND override AND subject_id = $1`, c.mael); n != 0 {
		t.Error("Mael has a row of an override")
	}
	own, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})
	if err != nil || about(own.Appointments[0]) != "Norah Keller COACHING_OVERLAP: Abgesprochen" {
		t.Errorf("the coach's own: %v %v", own, err)
	}
	// A deputy for Mael alone reads nothing of what is about Nora.
	c.exec(`WITH d AS (INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at, selected)
		SELECT $1::uuid, user_id, daterange('2026-10-01', '2026-10-31'), $2, true FROM users WHERE first_name = 'Petra' AND last_name = 'Lang' RETURNING deputy_id)
		INSERT INTO coach_deputy_students (deputy_id, student_id) SELECT deputy_id, $3::uuid FROM d`, c.lukasID, c.clock.Now(), c.mael)
	stood, err := c.svc.ListCoachingAppointments(c.petra, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})
	if err != nil || len(stood.Appointments) != 1 || about(stood.Appointments[0]) != "" || stood.Appointments[0].OverrideReason != "" {
		t.Errorf("the deputy for Mael: %v %v", stood, err)
	}
	// Mael goes alone from a day on; the mark stays with Nora, in the part that ended too.
	c.at(2026, 11, 3)
	change := &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: weekly(c.tue3, "", "", c.mael), FromDay: cday(2026, 11, 10)}
	change.Appointment.Id = saved.Appointment.Id
	if got, err := c.svc.SaveCoachingAppointment(c.lukas, change); err != nil || about(got.Appointment) != "" {
		t.Errorf("Nora leaves: %v %v", got, err)
	}
	if got := c.id(`SELECT override_reason || ' ' || override_codes[1] FROM coaching_appointment_students WHERE student_id = $1::uuid`, c.nora); got != "Abgesprochen COACHING_OVERLAP" {
		t.Errorf("what Nora had: %s", got)
	}
	// She joins again: asked about her alone.
	change.IdempotencyKey, change.Appointment.StudentIds = key(), []string{c.nora, c.mael}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, change); code(err) != codes.FailedPrecondition {
		t.Errorf("she joins without a reason: %v", err)
	}
	change.IdempotencyKey, change.OverrideReason = key(), "Wieder"
	if got, err := c.svc.SaveCoachingAppointment(c.lukas, change); err != nil || about(got.Appointment) != "Norah Keller COACHING_OVERLAP: Wieder" {
		t.Errorf("she joins: %v %v", got, err)
	}
}

// UJ-16.S86 (#466): the mark is about the epoch of the week on the page, where the other card stands too; an overlap in another epoch is
// named with it, also in the warning.
func TestCoaching_overlapInAnotherEpoch(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	offer := c.offer("Töpfern", 2, 3, 3, 0, true)
	c.exec(`DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid`, offer)
	c.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offer, c.lukasID)
	in := func(number int) string {
		return c.id(`SELECT e.epoch_id::text FROM epochs e WHERE number = $1 AND academic_year_id = (SELECT academic_year_id FROM epochs WHERE epoch_id = (SELECT epoch_id FROM module_offerings WHERE offering_id = $2::uuid))`, number, offer)
	}
	read := func(epoch string) *epochsv1.CoachingAppointment {
		t.Helper()
		got, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID, EpochId: epoch})
		if err != nil || len(got.Appointments) != 1 {
			t.Fatalf("%v %v", got, err)
		}
		return got.Appointments[0]
	}
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.mael), ""); err != nil {
		t.Fatal(err)
	}
	if a := read(in(2)); !a.Overlap || len(a.Elsewhere) != 0 {
		t.Errorf("in its epoch: %v", a)
	}
	c.exec(`UPDATE module_offerings SET epoch_id = $2::uuid WHERE offering_id = $1::uuid`, offer, in(3))
	if a := read(in(2)); a.Overlap || len(a.Elsewhere) != 1 || a.Elsewhere[0].EpochNumber != 3 || a.Elsewhere[0].Title != "Töpfern" {
		t.Errorf("in another one: %v", a)
	}
	checked, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: weekly(c.tue3, "", "", c.nora), CheckOnly: true})
	if err != nil || len(checked.Warnings) != 1 || checked.Warnings[0].EpochNumber != 3 {
		t.Errorf("the warning: %v %v", checked, err)
	}
}

// UJ-17.S150 UJ-16.S85 (#465): coaching in a window of its own needs no reason, another time still does; it counts in the maximum.
func TestCoaching_ownWindow(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.settings(c.grid, true, 1, true)
	c.exec(`INSERT INTO coaching_own_windows (grid_id, weekday, starts_at, ends_at) VALUES ($1::uuid, 2, '12:15', '12:45')`, c.grid)
	c.exec(`UPDATE coaching_grid_settings SET colour = 5`)
	first := func(got *epochsv1.SaveCoachingAppointmentResponse) string {
		if len(got.GetWarnings()) == 0 {
			return ""
		}
		return got.Warnings[0].Code
	}
	saved, err := c.save(c.lukas, weekly("", "12:15", "12:45", c.mael), "")
	if err != nil || first(saved) != "" || saved.Appointment.Colour != 5 {
		t.Fatalf("in the window: %v %v", saved, err)
	}
	check := func(a *epochsv1.CoachingAppointment) string {
		t.Helper()
		got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: a, CheckOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		return first(got)
	}
	if got := check(weekly("", "12:15", "13:00", c.nora)); got != plans.WarnCoachingWindow {
		t.Errorf("longer than it: %q", got)
	}
	if got := check(weekly(c.tue3, "", "", c.nora)); got != plans.WarnCoachingWindow {
		t.Errorf("a window that is not marked: %q", got)
	}
	thursday := weekly("", "12:15", "12:45", c.mael)
	thursday.Weekday, thursday.FirstDay = 4, cday(2026, 10, 29)
	c.exec(`INSERT INTO coaching_own_windows (grid_id, weekday, starts_at, ends_at) VALUES ($1::uuid, 4, '12:00', '13:00')`, c.grid)
	if got := check(thursday); got != plans.WarnCoachingMax {
		t.Errorf("over the maximum: %q", got)
	}
	got, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.mael})
	if err != nil || len(got.OwnWindows) != 2 || got.OwnWindows[0].StartsAt != "12:15" || got.Appointments[0].Colour != 5 {
		t.Errorf("the list: %v %v", got, err)
	}
	// The window goes, the appointment keeps its time.
	c.exec(`DELETE FROM coaching_own_windows`)
	if list, _ := c.list(c.lukas, c.mael); len(list) != 1 || list[0].StartsAt != "12:15" {
		t.Errorf("without the window: %v", list)
	}
}

// presentIn tells that a student attends some half-days alone.
type presentIn struct {
	student string
	mask    halfdays.Mask
	midday  bool // added to the Tuesday
}

func (a presentIn) Attended(_ context.Context, _ halfdays.Querier, _ []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	p := halfdays.Period{From: from, To: to, Attends: a.mask}
	if a.midday {
		p.Added, _ = halfdays.ParseMiddays("01000")
	}
	return map[string][]halfdays.Period{a.student: {p}}, nil
}

// UJ-16.S85: who is not at the school at the time, by the half-days, is a hint that needs no reason. The border
// between the two is the *Mittag* of the school; over it somebody is there who attends both, or whose week holds the midday.
func TestCoaching_notPresent(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	tuesday := halfdays.HalfDay{Weekday: 2}.Mask()
	afternoon := halfdays.HalfDay{Weekday: 2, Afternoon: true}.Mask()
	for name, x := range map[string]struct {
		mask       halfdays.Mask
		noon       string
		start, end string
		hint       bool
		midday     bool
	}{
		"noon, only the morning": {tuesday, "12:00", "12:15", "12:45", true, false}, "after noon, only the afternoon": {afternoon, "12:00", "12:15", "12:45", false, false},
		"over noon, only the afternoon": {afternoon, "12:30", "12:15", "12:45", true, false}, "over noon, both": {tuesday | afternoon, "12:30", "12:15", "12:45", false, false},
		"the morning": {tuesday, "12:00", "09:00", "09:30", false, false}, "the afternoon": {tuesday, "12:00", "14:00", "14:30", true, false},
		"noon, the morning with the midday": {tuesday, "12:00", "12:15", "12:45", false, true}, "after the midday": {tuesday, "12:00", "13:15", "13:45", true, true},
	} {
		hooks := &halfdays.Hooks{}
		hooks.SetPresence(presentIn{c.mael, x.mask, x.midday})
		c.site.svc.UseHalfDays(hooks)
		c.exec(`UPDATE school_settings SET noon = $1::time`, x.noon)
		got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: weekly("", x.start, x.end, c.mael, c.nora), CheckOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(got.Warnings, func(w *epochsv1.CoachingWarning) bool { return w.Code == plans.WarnCoachingNotPresent })
		if (at >= 0) != x.hint || x.hint && (!got.Warnings[at].Hint || got.Warnings[at].StudentName != "Mael Wyss" || len(got.Warnings) != 1) {
			t.Errorf("%s: %v", name, got.Warnings)
		}
	}
	hooks := &halfdays.Hooks{}
	hooks.SetPresence(presentIn{c.mael, 0, false})
	c.site.svc.UseHalfDays(hooks)
	if saved, err := c.save(c.lukas, weekly("", "12:15", "12:45", c.mael), ""); err != nil || about(saved.Appointment) != "" {
		t.Errorf("saved all the same: %v %v", saved, err)
	}
}

// 0451 gives every student of an appointment with a reason the mark she had, except where what is stored proves that nothing concerned her.
func TestMigration0451_exceptions(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	offer := c.offer("Töpfern", 2, 3, 3, 0, true)
	if _, err := c.enrol(c.noraCtx, offer, ""); err != nil {
		t.Fatal(err)
	}
	c.clock.Advance(time.Minute)
	saved, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora, c.mael), "Abgesprochen")
	if err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../../../../migrations/0451_epochs_coaching_exceptions.sql")
	if err != nil {
		t.Fatal(err)
	}
	again := func() string {
		t.Helper()
		c.exec(`UPDATE coaching_appointments SET override_reason = 'Abgesprochen'`)
		if _, err := c.pool.Exec(context.Background(), `ALTER TABLE coaching_appointment_students DROP COLUMN override_reason, DROP COLUMN override_codes; `+string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatal(err)
		}
		return c.id(`SELECT coalesce(string_agg(st.first_name || ' ' || s.override_reason || ' ' || cardinality(s.override_codes), ', ' ORDER BY st.first_name), '')
			FROM coaching_appointment_students s JOIN students st USING (student_id) WHERE s.appointment_id = $1::uuid AND s.override_reason IS NOT NULL`, saved.Appointment.Id)
	}
	if got := again(); got != "Norah Abgesprochen 0" {
		t.Errorf("proved: %q", got)
	}
	// The settings changed since: what the warning was about cannot be told, so both keep the mark.
	c.exec(`UPDATE coaching_grid_settings SET updated_at = updated_at + interval '1 day'`)
	if got := again(); got != "Mael Abgesprochen 0, Norah Abgesprochen 0" {
		t.Errorf("not proved: %q", got)
	}
}
