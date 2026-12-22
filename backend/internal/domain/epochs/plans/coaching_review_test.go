package plans_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// A family reads its own child only: of a group appointment the list names no other student (REQ-CUST-ACAD-054).
func TestCoaching_familyReadsOnlyItsChild(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), "")
	if err != nil || len(saved.Appointment.StudentIds) != 2 {
		t.Fatalf("a group: %v %v", saved, err)
	}
	for name, ctx := range map[string]context.Context{"guardian": c.mirjam, "student": c.noraCtx} {
		got, err := c.list(ctx, c.nora)
		if err != nil || len(got) != 1 || len(got[0].StudentIds) != 1 || got[0].StudentIds[0] != c.nora || len(got[0].StudentNames) != 1 ||
			strings.Contains(strings.Join(got[0].StudentNames, ","), "Mael") {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
	}
	for name, ctx := range map[string]context.Context{"coach": c.lukas, "teacher": c.simon, "admin": c.admin} {
		if got, err := c.list(ctx, c.nora); err != nil || len(got) != 1 || len(got[0].StudentIds) != 2 {
			t.Errorf("%s reads the group: %v %v", name, got, err)
		}
	}
}

// A deputy acts for the coach: a new appointment belongs to the real coach, and she reads the coach's list with the reasons.
func TestCoaching_deputy(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	petraID := c.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	c.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-10-05', '2026-10-20', '[]'), $3)`,
		c.lukasID, petraID, c.clock.Now())
	// A window is marked, so an own time warns and is saved with a reason.
	c.settings(c.grid, true, 0, true, c.tue3)
	saved, err := c.save(c.petra, weekly("", "13:30", "14:00", c.nora), "Abgesprochen")
	if err != nil || saved.Appointment.CoachUserId != c.lukasID || saved.Appointment.CoachName != "Lukas Meier" {
		t.Fatalf("the deputy enters: %v %v", saved, err)
	}
	if got := c.id(`SELECT coach_user_id::text FROM coaching_appointments`); got != c.lukasID {
		t.Errorf("stored coach %s", got)
	}
	// She changes it in place: it stays Lukas Meier's.
	edit := saved.Appointment
	edit.Note = "Raum 2"
	if again, err := c.save(c.petra, edit, "Abgesprochen"); err != nil || again.Appointment.CoachUserId != c.lukasID {
		t.Fatalf("the deputy changes: %v %v", again, err)
	}
	list, err := c.svc.ListCoachingAppointments(c.petra, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})
	if err != nil || len(list.Appointments) != 1 || list.Appointments[0].OverrideReason != "Abgesprochen" {
		t.Fatalf("the deputy reads her coach's list: %v %v", list, err)
	}
	// Anyone else, also after the period, is refused.
	if _, err := c.svc.ListCoachingAppointments(c.simon, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID}); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	c.clock.Set(c.clock.Now().AddDate(0, 0, 30))
	if _, err := c.svc.ListCoachingAppointments(c.petra, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID}); code(err) != codes.PermissionDenied {
		t.Errorf("after her period: %v", err)
	}
}

// check_only needs no idempotency key and stores nothing; a real save still needs one.
func TestCoaching_checkOnlyNeedsNoKey(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: weekly("", "13:30", "14:00", c.nora), CheckOnly: true})
	if err != nil || got.Appointment != nil || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 0 {
		t.Fatalf("a check: %v %v", got, err)
	}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: weekly("", "13:30", "14:00", c.nora)}); code(err) != codes.InvalidArgument {
		t.Errorf("a save without a key: %v", err)
	}
}

// An appointment goes with its last student row; replacing the students of one in a change keeps it.
func TestCoaching_noAppointmentWithoutStudents(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
	if err != nil {
		t.Fatal(err)
	}
	// The student is replaced by another in one change: the appointment stays.
	edit := saved.Appointment
	edit.StudentIds = []string{c.mael}
	if got, err := c.save(c.lukas, edit, ""); err != nil || got.Appointment.Id != saved.Appointment.Id || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
		t.Fatalf("replaced: %v %v", got, err)
	}
	// Her last row goes (a student deleted): so does the appointment.
	c.exec(`DELETE FROM coaching_appointment_students WHERE student_id = $1::uuid`, c.mael)
	if n := c.count(`SELECT count(*)::integer FROM coaching_appointments`); n != 0 {
		t.Errorf("%d appointments without a student", n)
	}
	// A group keeps its appointment while a student is left.
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), ""); err != nil {
		t.Fatal(err)
	}
	c.exec(`DELETE FROM coaching_appointment_students WHERE student_id = $1::uuid`, c.mael)
	if n := c.count(`SELECT count(*)::integer FROM coaching_appointments`); n != 1 {
		t.Errorf("the group went: %d", n)
	}
}

// settingsService is the settings service with the coaching appointments registered as a use of windows and grids.
func (c *coachSite) settingsService() *settingsrpc.Service {
	usages := &settings.Usages{}
	usages.Add(offerings.Usage{})
	usages.Add(plans.CoachingUsage{})
	usages.AddEffects(plans.WindowEffects{})
	return settingsrpc.NewService(c.pool, c.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.MailDomain("")).WithUsages(usages)
}

// A window or grid with appointments is in use: it cannot be removed, moved to another weekday or made a fixed block, the grid
// is counted, and a changed time tells the students (and the guardians where the grid says so), who keep their appointment.
func TestCoaching_windowsInUse(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	noraTold, mirjam := c.noraUser, c.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	uses, err := plans.CoachingUsage{}.ListUses(context.Background(), c.pool, c.clock.Now())
	if err != nil || uses.Grids[c.grid] != 1 || uses.Windows[c.tue3] != 1 || uses.WindowOpen[c.tue3] != 1 || uses.WindowEnrolments[c.tue3] != 1 {
		t.Fatalf("uses: %+v %v", uses, err)
	}
	karin := c.admin
	svc := c.settingsService()
	cur, err := svc.GetSchoolSettings(karin, &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	grid := func(change func(w *corev1.TimeWindow) bool) []*corev1.TimeWindow {
		var out []*corev1.TimeWindow
		for _, w := range cur.Settings.TimeWindows {
			w = &corev1.TimeWindow{Id: w.Id, Weekday: w.Weekday, Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Kind: w.Kind, Label: w.Label, GridId: w.GridId}
			if w.Weekday == 2 && w.Position == 3 && !change(w) {
				continue
			}
			out = append(out, w)
		}
		return out
	}
	save := func(list []*corev1.TimeWindow, reason string) (*corev1.SaveTimeWindowsResponse, error) {
		return svc.SaveTimeWindows(karin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: list, OverrideReason: reason})
	}
	// Removed, or on another weekday, or a fixed block: refused with the window named.
	if _, err := save(grid(func(*corev1.TimeWindow) bool { return false }), "x"); err == nil || !strings.Contains(err.Error(), "time_window_in_use:2.3") {
		t.Errorf("removed: %v", err)
	}
	if _, err := save(grid(func(w *corev1.TimeWindow) bool {
		w.Weekday, w.Position, w.StartsAt, w.EndsAt = 1, 7, "17:00", "18:00"
		return true
	}), "x"); err == nil || !strings.Contains(err.Error(), "time_window_in_use") {
		t.Errorf("moved: %v", err)
	}
	if _, err := save(grid(func(w *corev1.TimeWindow) bool {
		w.Kind, w.Label = corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, "Zu"
		return true
	}), "x"); err == nil || !strings.Contains(err.Error(), "time_window_in_use") {
		t.Errorf("a fixed block: %v", err)
	}
	// A moved time warns first (one student), then saves with a reason, tells Nora and her mother, and keeps the appointment.
	later := grid(func(w *corev1.TimeWindow) bool { w.StartsAt, w.EndsAt = "11:15", "12:15"; return true })
	warned, err := save(later, " ")
	if err != nil || len(warned.InUse) != 1 || warned.InUse[0].Enrolments != 1 {
		t.Fatalf("the warning: %v %v", warned, err)
	}
	if c.told(offerings.KindWindowChanged, noraTold) != 0 {
		t.Fatal("the warning told someone")
	}
	if _, err := save(later, "Längere Pause"); err != nil {
		t.Fatal(err)
	}
	if c.told(offerings.KindWindowChanged, noraTold) != 1 || c.told(offerings.KindWindowChanged, mirjam) != 1 || c.told(offerings.KindWindowChanged, c.lukasID) != 1 {
		t.Errorf("notices: Nora %d, Mirjam %d, her coach %d", c.told(offerings.KindWindowChanged, noraTold), c.told(offerings.KindWindowChanged, mirjam), c.told(offerings.KindWindowChanged, c.lukasID))
	}
	got, err := c.list(c.noraCtx, c.nora)
	if err != nil || len(got) != 1 || got[0].StartsAt != "11:15" {
		t.Errorf("the appointment follows the window: %v %v", got, err)
	}
}

// Where the grid's switch Eltern benachrichtigen is off, a changed window tells only the student.
func TestCoaching_windowChangeTellsOnlyTheChildWithoutTheSwitch(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.settings(c.grid, true, 0, false)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	svc := c.settingsService()
	cur, err := svc.GetSchoolSettings(c.admin, &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var list []*corev1.TimeWindow
	for _, w := range cur.Settings.TimeWindows {
		w = &corev1.TimeWindow{Id: w.Id, Weekday: w.Weekday, Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Kind: w.Kind, Label: w.Label, GridId: w.GridId}
		if w.Weekday == 2 && w.Position == 3 {
			w.StartsAt = "11:10"
		}
		list = append(list, w)
	}
	if _, err := svc.SaveTimeWindows(c.admin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: list, OverrideReason: "Verschoben"}); err != nil {
		t.Fatal(err)
	}
	// Only the child and her coach are told; her guardians are not (the switch is off).
	if c.told(offerings.KindWindowChanged, c.noraUser) != 1 || c.told(offerings.KindWindowChanged, c.lukasID) != 1 || c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, offerings.KindWindowChanged) != 2 {
		t.Errorf("notices: %d", c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, offerings.KindWindowChanged))
	}
	_ = authz.RoleSchoolAdmin
}

// An appointment whose only day is a school holiday is not listed and not drawn on the cards of the week plan (REQ-CUST-ACAD-054).
func TestCoaching_holidayOnlyStaysForTheCoach(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Herbstferien', '2026-10-27', '2026-10-27' FROM academic_years LIMIT 1`)
	one := weekly("", "15:00", "15:30", c.nora)
	one.Repeat = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE
	// No day outside the holidays: a soft warning, saved with a reason.
	checked, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: one, CheckOnly: true})
	if err != nil || len(checked.Warnings) != 1 || checked.Warnings[0].Code != plans.WarnCoachingNoDay {
		t.Fatalf("check: %v %v", checked, err)
	}
	if _, err := c.save(c.lukas, one, ""); err == nil || !strings.Contains(err.Error(), "coaching_warnings") {
		t.Fatalf("without a reason: %v", err)
	}
	saved, err := c.save(c.lukas, one, "Ferienkurs, wird verschoben")
	if err != nil {
		t.Fatal(err)
	}
	id := saved.Appointment.Id
	// The family and the cards never see it.
	if list, err := c.list(c.noraCtx, c.nora); err != nil || len(list) != 0 {
		t.Fatalf("the family: %v %v", list, err)
	}
	// The coach and the school admin list it, marked, and the window and the grid count it.
	mine, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})
	if err != nil || len(mine.Appointments) != 1 || !mine.Appointments[0].InHolidays {
		t.Fatalf("the coach: %v %v", mine, err)
	}
	if list, err := c.svc.ListCoachingAppointments(c.admin, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.nora}); err != nil || len(list.Appointments) != 1 || !list.Appointments[0].InHolidays {
		t.Fatalf("the admin: %v %v", list, err)
	}
	uses, err := plans.CoachingUsage{}.ListUses(context.Background(), c.pool, c.clock.Now())
	if err != nil || uses.Grids[c.grid] != 1 {
		t.Fatalf("uses: %+v %v", uses, err)
	}
	// Removed, nothing holds the grid any more.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: id, IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	uses, err = plans.CoachingUsage{}.ListUses(context.Background(), c.pool, c.clock.Now())
	if err != nil || uses.Grids[c.grid] != 0 {
		t.Fatalf("uses after the removal: %+v %v", uses, err)
	}
}
