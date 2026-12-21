package plans_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The coaching appointments (slice 2F.9d; REQ-CUST-ACAD-054; UJ-16.S56, E46, E47, UJ-15.S49, E36) against a clone of the fixtures:
// Lukas Meier coaches Norah Keller (with a login, her guardian is Mirjam) and Mael Wyss (no login).

type coachSite struct {
	*site
	svc                                         *plans.CoachingService
	lukas, petra, simon, admin, mirjam, noraCtx context.Context
	nora, noraUser, mael, lukasID, grid         string
	tue3                                        string
}

// newCoachSite turns *Coaching-Termine* on for the default grid.
func newCoachSite(t *testing.T) *coachSite {
	t.Helper()
	s := newSite(t)
	c := &coachSite{site: s, svc: plans.NewCoachingService(s.svc)}
	c.lukasID = s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	c.lukas = s.as(c.lukasID)
	c.petra = s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`))
	c.simon = s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`))
	c.admin = s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	c.mirjam = s.as(s.user("mirjam@example.ch"))
	c.nora = s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	c.noraUser = s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, c.nora)
	c.noraCtx = s.as(c.noraUser)
	c.mael = s.id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	c.grid = s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	c.tue3 = s.id(`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = 2 AND position = 3`, c.grid)
	c.settings(c.grid, true, 0, true)
	return c
}

// settings writes the coaching settings of a grid.
func (c *coachSite) settings(grid string, enabled bool, max int, notify bool, windows ...string) {
	c.t.Helper()
	c.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, max_per_week, notify_guardians, updated_at) VALUES ($1::uuid, $2, nullif($3, 0), $4, $5)
		ON CONFLICT (grid_id) DO UPDATE SET enabled = $2, max_per_week = nullif($3, 0), notify_guardians = $4`, grid, enabled, max, notify, c.clock.Now())
	c.exec(`DELETE FROM coaching_windows`)
	for _, w := range windows {
		c.exec(`INSERT INTO coaching_windows (window_id) VALUES ($1::uuid)`, w)
	}
}

func cday(y int, m time.Month, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// weekly is the appointment of the students on Tuesday in the window (or at the own time when window is empty), from Tuesday 2026-10-27.
func weekly(window, start, end string, students ...string) *epochsv1.CoachingAppointment {
	return &epochsv1.CoachingAppointment{StudentIds: students, Weekday: 2, WindowId: window, StartsAt: start, EndsAt: end,
		Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY, FirstDay: cday(2026, 10, 27), Note: "Zimmer 4"}
}

func (c *coachSite) save(ctx context.Context, a *epochsv1.CoachingAppointment, reason string) (*epochsv1.SaveCoachingAppointmentResponse, error) {
	return c.svc.SaveCoachingAppointment(ctx, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: a, OverrideReason: reason})
}

func (c *coachSite) list(ctx context.Context, student string) ([]*epochsv1.CoachingAppointment, error) {
	got, err := c.svc.ListCoachingAppointments(ctx, &epochsv1.ListCoachingAppointmentsRequest{StudentId: student})
	return got.GetAppointments(), err
}

// told counts the notices of a kind a user got.
func (c *coachSite) told(kind, user string) int {
	return c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
}

// UJ-16.S56 UJ-15.S49
func TestCoaching_enterAndRead(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.mael), "")
	if err != nil || saved.Appointment.Id == "" || saved.Appointment.CoachName != "Lukas Meier" || saved.Appointment.EndsAt != "14:00" ||
		saved.Appointment.LastDay.GetYear() != 2027 || len(saved.Warnings) != 0 {
		t.Fatalf("saved: %v %v", saved, err)
	}
	// One audit row; Mael has no login and the grid's switch is on, her guardians with academic view are told.
	if c.auditRows("COACHING_CHANGED") != 1 || c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindCoachingNew) != 2 {
		t.Fatalf("audit %d, notices %d", c.auditRows("COACHING_CHANGED"), c.count(`SELECT count(*)::integer FROM notifications`))
	}
	var payload []byte
	if err := c.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 LIMIT 1`, plans.KindCoachingNew).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, _ := notify.ParseParams(payload)
	r := plans.CoachingRenderers()
	for locale, want := range map[i18n.Locale]string{
		i18n.DeCH: "Neue Coaching-Zeit: Dienstag 13:30–14:00, ab 27.10.2026 (Lukas Meier).",
		i18n.En:   "New coaching time: Tuesday 13:30–14:00, from 27.10.2026 (Lukas Meier).",
		i18n.FrCH: "Nouveau moment de coaching : mardi 13:30–14:00, dès le 27.10.2026 (Lukas Meier).",
		i18n.ItCH: "Nuovo orario di coaching: martedì 13:30–14:00, dal 27.10.2026 (Lukas Meier).",
	} {
		if got := r[plans.KindCoachingNew].Render(locale, notify.View{Kind: plans.KindCoachingNew, Params: params}).What; got != want {
			t.Errorf("%s: %q", locale, got)
		}
	}
	// The same call again changes nothing.
	again := &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: weekly("", "14:00", "14:30", c.mael)}
	first, err := c.svc.SaveCoachingAppointment(c.lukas, again)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := c.svc.SaveCoachingAppointment(c.lukas, again); err != nil || second.Appointment.Id != first.Appointment.Id ||
		c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 2 {
		t.Fatalf("a repeat: %v %v", second, err)
	}

	// Mael's family reads it (the reason for a warning stays with the coach), the coach lists her own, a teacher reads it, a stranger not.
	guardian := c.as(c.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid ORDER BY g.user_id LIMIT 1`, c.mael))
	for name, ctx := range map[string]context.Context{"guardian": guardian, "teacher": c.simon, "coach": c.lukas, "admin": c.admin} {
		got, err := c.list(ctx, c.mael)
		if err != nil || len(got) != 2 || got[0].StartsAt != "13:30" || got[0].StudentNames[0] != "Mael Wyss" || got[0].Note != "Zimmer 4" {
			t.Errorf("%s reads: %v %v", name, got, err)
		}
	}
	own, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})
	if err != nil || len(own.Appointments) != 2 || own.Enabled {
		t.Fatalf("her own: %v %v", own, err)
	}
	if _, err := c.svc.ListCoachingAppointments(c.petra, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID}); code(err) != codes.PermissionDenied {
		t.Errorf("another coach's list: %v", err)
	}
	if _, err := c.list(c.petra, c.nora); err != nil {
		t.Errorf("a teacher reads every student: %v", err)
	}
	if _, err := c.list(c.noraCtx, c.mael); code(err) != codes.PermissionDenied {
		t.Errorf("another student: %v", err)
	}
	if _, err := c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID}); code(err) != codes.PermissionDenied {
		t.Errorf("a student asks for a coach's list: %v", err)
	}
	// Nora has none yet: her own list is empty and the dialog is offered.
	mine, err := c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{})
	if err != nil || len(mine.Appointments) != 0 || !mine.Enabled {
		t.Fatalf("Nora's: %v %v", mine, err)
	}
	// An info-only guardian reads nothing of it.
	c.exec(`UPDATE student_guardians SET info_only = true WHERE student_id = $1::uuid`, c.mael)
	if _, err := c.list(guardian, c.mael); code(err) != codes.PermissionDenied {
		t.Errorf("an info-only guardian: %v", err)
	}
}

// UJ-16.S56 the notices go to the child and, where the grid's switch is on, the guardians; a note alone tells nobody.
func TestCoaching_notices(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	mirjam := c.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
	got, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "")
	if err != nil || got.Appointment.StartsAt != "11:00" || got.Appointment.WindowId != c.tue3 {
		t.Fatalf("a window: %v %v", got, err)
	}
	if c.told(plans.KindCoachingNew, c.noraUser) != 1 || c.told(plans.KindCoachingNew, mirjam) != 1 || c.told(plans.KindCoachingNew, c.lukasID) != 0 {
		t.Fatal("Nora and her guardian are told, the coach is not")
	}
	// A note alone tells nobody; a moved time tells her once with old and new.
	edit := got.Appointment
	edit.Note = "Gruppenraum"
	if _, err := c.save(c.lukas, edit, ""); err != nil || c.count(`SELECT count(*)::integer FROM notifications WHERE kind <> $1`, plans.KindCoachingNew) != 0 ||
		c.auditRows("COACHING_CHANGED") != 2 {
		t.Fatalf("a note: %v", err)
	}
	edit.WindowId, edit.StartsAt, edit.EndsAt, edit.Note = "", "11:15", "11:45", "Gruppenraum"
	if _, err := c.save(c.lukas, edit, ""); err != nil || c.told(plans.KindCoachingChanged, c.noraUser) != 1 || c.told(plans.KindCoachingChanged, mirjam) != 1 {
		t.Fatalf("a moved time: %v", err)
	}
	var payload []byte
	if err := c.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 LIMIT 1`, plans.KindCoachingChanged).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, _ := notify.ParseParams(payload)
	if got := plans.CoachingRenderers()[plans.KindCoachingChanged].Render(i18n.DeCH, notify.View{Params: params}).What; got != "Coaching-Zeit geändert: Dienstag 11:00–12:00 → Dienstag 11:15–11:45, ab 27.10.2026 (Lukas Meier)." {
		t.Errorf("changed: %q", got)
	}
	// Removing tells the same people.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: edit.Id, IdempotencyKey: key()}); err != nil ||
		c.told(plans.KindCoachingRemoved, c.noraUser) != 1 || c.told(plans.KindCoachingRemoved, mirjam) != 1 || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 0 {
		t.Fatalf("removed: %v", err)
	}
	if got := plans.CoachingRenderers()[plans.KindCoachingRemoved].Render(i18n.En, notify.View{Params: notify.Params{Subject: "Lukas Meier", After: "2|11:00|12:00|2026-10-27"}}).What; got != "Coaching appointment cancelled: Tuesday 11:00–12:00, from 27.10.2026 (Lukas Meier)." {
		t.Errorf("removed: %q", got)
	}
	if got := plans.CoachingRenderers()[plans.KindCoachingNew].Render(i18n.En, notify.View{Params: notify.Params{After: "x"}}).What; !strings.Contains(got, "x") {
		t.Errorf("an unreadable time is shown as stored: %q", got)
	}

	// With the switch off only the child is told, and a child without a login: nobody, and no email job.
	c.settings(c.grid, true, 0, false)
	before := c.count(`SELECT count(*)::integer FROM notifications`)
	jobs := c.count(`SELECT count(*)::integer FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.mael), ""); err != nil ||
		c.count(`SELECT count(*)::integer FROM notifications`) != before || c.count(`SELECT count(*)::integer FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail) != jobs {
		t.Fatalf("Mael: %v", err)
	}
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil || c.told(plans.KindCoachingNew, c.noraUser) != 2 || c.told(plans.KindCoachingNew, mirjam) != 1 {
		t.Fatalf("only Nora: %v", err)
	}
}

// UJ-16.E46 the warnings: overlap with an enrolment, the marked windows and the maximum; they are saved with a reason.
func TestCoaching_warnings(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	// Nora is enrolled in an offering on Tuesday W3 (11:00-12:00).
	pottery := c.offer("Töpfern", 2, 3, 3, 0, true)
	if _, err := c.enrol(c.noraCtx, pottery, ""); err != nil {
		t.Fatal(err)
	}
	// The check lists the overlap and saves nothing; saving without a reason is refused and saves nothing.
	check, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: weekly(c.tue3, "", "", c.nora), CheckOnly: true})
	if err != nil || len(check.Warnings) != 1 || check.Warnings[0].Code != plans.WarnCoachingOverlap || check.Warnings[0].Title != "Töpfern" ||
		check.Warnings[0].StudentName != "Norah Keller" || check.Warnings[0].StartsAt != "11:00" || check.Appointment != nil {
		t.Fatalf("check: %v %v", check, err)
	}
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); code(err) != codes.FailedPrecondition || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 0 {
		t.Fatalf("no reason: %v", err)
	}
	saved, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "Mit der Töpferei abgesprochen")
	if err != nil || len(saved.Warnings) != 1 || saved.Appointment.OverrideReason != "Mit der Töpferei abgesprochen" ||
		c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND override AND reason = 'Mit der Töpferei abgesprochen'`) != 1 {
		t.Fatalf("with a reason: %v %v", saved, err)
	}
	// Both cards carry the mark; the family does not read the reason.
	got, _ := c.list(c.noraCtx, "")
	if len(got) != 1 || !got[0].Overlap || len(got[0].OverlapOfferingIds) != 1 || got[0].OverlapOfferingIds[0] != pottery || got[0].OverrideReason != "" {
		t.Fatalf("her list: %v", got)
	}
	if got, _ := c.list(c.lukas, c.nora); got[0].OverrideReason == "" {
		t.Errorf("the coach reads the reason: %v", got)
	}
	// An enrolment at the time of an appointment: confirmed, the hint *Coaching*, no CLASH.
	zeichnen := c.offer("Zeichnen", 2, 3, 3, 0, true)
	_ = zeichnen
	hint := c.offer("Theater", 2, 3, 3, 0, true)
	if one, err := c.enrol(c.as(c.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, c.nora)), hint, ""); err != nil || !one.Coaching {
		t.Errorf("the hint: %v %v", one, err)
	}

	// Touching times do not overlap; a time inside does, also against another appointment.
	if w, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true,
		Appointment: weekly("", "12:00", "12:30", c.nora)}); len(w.GetWarnings()) != 0 {
		t.Errorf("touching: %v", w.Warnings)
	}
	w, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: weekly("", "11:30", "12:30", c.nora)})
	if err != nil || len(w.Warnings) < 2 {
		t.Fatalf("inside: %v %v", w, err)
	}
	titles := map[string]bool{}
	for _, x := range w.Warnings {
		titles[x.Title] = true
	}
	if !titles["Coaching"] || !titles["Töpfern"] {
		t.Errorf("the other appointment and the offering: %v", w.Warnings)
	}
	// An offering the coach teaches overlaps too, without a student.
	lukasOffer := c.offer("Mathematik: Prozentrechnen", 3, 1, 1, 0, true)
	c.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, lukasOffer, c.lukasID)
	wed := weekly("", "08:45", "09:15", c.nora)
	wed.Weekday, wed.FirstDay = 3, cday(2026, 10, 28)
	if w, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: wed}); len(w.GetWarnings()) != 1 ||
		w.Warnings[0].StudentId != "" || w.Warnings[0].Title != "Mathematik: Prozentrechnen" {
		t.Errorf("her own offering: %v", w)
	}

	// The marked windows: another window, or an own time, is a warning; the marked one is not.
	c.settings(c.grid, true, 0, true, c.tue3)
	other := weekly("", "15:00", "15:30", c.mael)
	got2, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: other})
	if err != nil || len(got2.Warnings) != 1 || got2.Warnings[0].Code != plans.WarnCoachingWindow {
		t.Fatalf("outside: %v %v", got2, err)
	}
	if _, err := c.save(c.lukas, other, ""); code(err) != codes.FailedPrecondition {
		t.Errorf("outside without a reason: %v", err)
	}
	if w, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: weekly(c.tue3, "", "", c.mael)}); len(w.GetWarnings()) != 0 {
		t.Errorf("a marked window: %v", w.Warnings)
	}

	// The maximum per week: a second weekly appointment of Mael is over a maximum of one.
	c.settings(c.grid, true, 1, true)
	if _, err := c.save(c.lukas, weekly("", "15:00", "15:30", c.mael), ""); err != nil {
		t.Fatal(err)
	}
	biweekly := weekly("", "16:00", "16:30", c.mael)
	biweekly.Repeat = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY
	over, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: biweekly})
	if err != nil || len(over.Warnings) != 1 || over.Warnings[0].Code != plans.WarnCoachingMax || over.Warnings[0].Week.GetDay() != 26 || over.Warnings[0].StudentName != "Mael Wyss" {
		t.Fatalf("over the maximum: %v %v", over, err)
	}
	leo := c.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	once := weekly("", "16:00", "16:30", leo)
	once.Repeat, once.LastDay = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 10, 27)
	if over, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: once}); len(over.GetWarnings()) != 0 {
		t.Errorf("a first one: %v", over.Warnings)
	}
}

// Two saves at once cannot both pass the maximum without a reason.
func TestCoaching_maximumConcurrent(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.settings(c.grid, true, 1, true)
	var wg sync.WaitGroup
	results := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := []string{"13:30", "14:00", "14:30", "15:00"}[i]
			end := []string{"14:00", "14:30", "15:00", "15:30"}[i]
			_, results[i] = c.save(c.lukas, weekly("", start, end, c.mael), "")
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range results {
		if err == nil {
			ok++
		} else if code(err) != codes.FailedPrecondition {
			t.Errorf("a loser: %v", err)
		}
	}
	if ok != 1 || c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
		t.Fatalf("%d passed", ok)
	}
}

// UJ-16.E47 who may change and who may read.
func TestCoaching_rights(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
	if err != nil {
		t.Fatal(err)
	}
	id := saved.Appointment.Id
	ben := c.id(`SELECT student_id::text FROM students WHERE first_name = 'Ben' AND last_name = 'Aeschlimann'`)
	secretary := c.as(c.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	rows, audits := c.count(`SELECT count(*)::integer FROM coaching_appointments`), c.auditRows("COACHING_CHANGED")
	notices := c.count(`SELECT count(*)::integer FROM notifications`)
	for name, ctx := range map[string]context.Context{"another teacher": c.simon, "secretary": secretary, "student": c.noraCtx, "guardian": c.mirjam} {
		if _, err := c.save(ctx, weekly("", "15:00", "15:30", c.nora), ""); code(err) != codes.PermissionDenied {
			t.Errorf("%s saves: %v", name, err)
		}
		if _, err := c.svc.DeleteCoachingAppointment(ctx, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: id, IdempotencyKey: key()}); code(err) != codes.PermissionDenied {
			t.Errorf("%s deletes: %v", name, err)
		}
	}
	// Her own coachee only: Ben's coach is Miriam Hofer.
	if _, err := c.save(c.lukas, weekly("", "15:00", "15:30", ben), ""); code(err) != codes.PermissionDenied {
		t.Errorf("a stranger's coachee: %v", err)
	}
	if c.count(`SELECT count(*)::integer FROM coaching_appointments`) != rows || c.auditRows("COACHING_CHANGED") != audits || c.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Fatal("a refused change leaves traces")
	}
	// The school admin changes it for every coach; the deputy of the coach in her period.
	if _, err := c.save(c.admin, weekly("", "15:00", "15:30", c.nora), ""); err != nil {
		t.Errorf("the admin: %v", err)
	}
	if got := c.id(`SELECT coach_user_id::text FROM coaching_appointments WHERE starts_at = '15:00'`); got != c.lukasID {
		t.Errorf("the coach of the first student: %v", got)
	}
	petra := c.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	c.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-10-06', '2026-10-08', '[]'), $3)`, c.lukasID, petra, c.clock.Now())
	if _, err := c.save(c.petra, weekly("", "16:00", "16:30", c.nora), ""); err != nil {
		t.Errorf("the deputy: %v", err)
	}
	if got := c.id(`SELECT coach_user_id::text FROM coaching_appointments WHERE starts_at = '16:00' LIMIT 1`); got != petra {
		t.Errorf("her name stands on it: %v", got)
	}
	// The admin may name the coach, and an unknown one is refused.
	named := weekly("", "16:30", "17:00", c.nora)
	named.CoachUserId = petra
	if got, err := c.save(c.admin, named, ""); err != nil || got.Appointment.CoachName != "Petra Lang" {
		t.Errorf("a named coach: %v %v", got, err)
	}
	named.CoachUserId = key()
	if _, err := c.save(c.admin, named, ""); code(err) != codes.InvalidArgument {
		t.Errorf("an unknown coach: %v", err)
	}
	// A change of someone else's appointment and a missing one.
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: key(), IdempotencyKey: key()}); code(err) != codes.NotFound {
		t.Errorf("a missing one: %v", err)
	}
	edit := saved.Appointment
	edit.StudentIds = []string{ben}
	if _, err := c.save(c.lukas, edit, ""); code(err) != codes.PermissionDenied {
		t.Errorf("moving her appointment to a stranger's coachee: %v", err)
	}
	edit.Id = key()
	edit.StudentIds = []string{c.nora}
	if _, err := c.save(c.lukas, edit, ""); code(err) != codes.NotFound {
		t.Errorf("a missing one: %v", err)
	}
	if _, err := c.svc.SaveCoachingAppointment(context.Background(), &epochsv1.SaveCoachingAppointmentRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := c.svc.DeleteCoachingAppointment(context.Background(), &epochsv1.DeleteCoachingAppointmentRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := c.svc.ListCoachingAppointments(context.Background(), &epochsv1.ListCoachingAppointmentsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
}

// UJ-15.E36 UJ-17.E74 a grid with the switch off takes none and shows none; the data is kept.
func TestCoaching_off(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	c.settings(c.grid, false, 0, true)
	if _, err := c.save(c.lukas, weekly("", "14:00", "14:30", c.nora), ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_off") {
		t.Fatalf("off: %v", err)
	}
	got, err := c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{})
	if err != nil || len(got.Appointments) != 0 || got.Enabled {
		t.Fatalf("none shown: %v %v", got, err)
	}
	if c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
		t.Fatal("the data is kept")
	}
	c.settings(c.grid, true, 0, true)
	if got, _ := c.list(c.noraCtx, ""); len(got) != 1 {
		t.Errorf("back on: %v", got)
	}
}

// A window that becomes a fixed block loses the mark *Coaching wählbar*.
func TestCoaching_fixedBlockDropsTheMark(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.settings(c.grid, true, 0, true, c.tue3)
	c.exec(`UPDATE time_windows SET kind = 'FIXED', label = 'Mittag' WHERE time_window_id = $1::uuid`, c.tue3)
	if c.count(`SELECT count(*)::integer FROM coaching_windows`) != 0 {
		t.Fatal("the mark stays")
	}
	// A fixed block cannot take an appointment.
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_fixed_block") {
		t.Errorf("a fixed block: %v", err)
	}
}

// The form of a request, and a group of students with edits in place.
func TestCoaching_formAndGroup(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	good := func() *epochsv1.CoachingAppointment { return weekly("", "13:30", "14:00", c.nora) }
	for name, mutate := range map[string]func(*epochsv1.CoachingAppointment){
		"student_ids":  func(a *epochsv1.CoachingAppointment) { a.StudentIds = nil },
		"student_ids2": func(a *epochsv1.CoachingAppointment) { a.StudentIds = []string{"x"} },
		"weekday":      func(a *epochsv1.CoachingAppointment) { a.Weekday = 6 },
		"time":         func(a *epochsv1.CoachingAppointment) { a.StartsAt = "14:00" },
		"time2":        func(a *epochsv1.CoachingAppointment) { a.StartsAt, a.EndsAt = "1:30", "14:00" },
		"repeat":       func(a *epochsv1.CoachingAppointment) { a.Repeat = 0 },
		"first_day":    func(a *epochsv1.CoachingAppointment) { a.FirstDay = cday(2026, 10, 28) },
		"first_day2":   func(a *epochsv1.CoachingAppointment) { a.FirstDay = nil },
		"last_day":     func(a *epochsv1.CoachingAppointment) { a.LastDay = cday(2026, 10, 20) },
		"last_day2": func(a *epochsv1.CoachingAppointment) {
			a.Repeat, a.LastDay = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE, cday(2026, 11, 3)
		},
		"note":           func(a *epochsv1.CoachingAppointment) { a.Note = strings.Repeat("ä", 121) },
		"appointment_id": func(a *epochsv1.CoachingAppointment) { a.Id = "x" },
		"window_id":      func(a *epochsv1.CoachingAppointment) { a.WindowId, a.StartsAt, a.EndsAt = "x", "", "" },
	} {
		a := good()
		mutate(a)
		want := strings.TrimRight(name, "2")
		if _, err := c.save(c.lukas, a, ""); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A window of another weekday or grid, an unknown student, a long reason, a bad key.
	thu := c.id(`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = 4 AND position = 3`, c.grid)
	if _, err := c.save(c.lukas, weekly(thu, "", "", c.nora), ""); code(err) != codes.InvalidArgument {
		t.Errorf("another weekday's window: %v", err)
	}
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", key()), ""); code(err) != codes.NotFound {
		t.Errorf("an unknown student: %v", err)
	}
	if _, err := c.save(c.lukas, good(), strings.Repeat("x", 501)); code(err) != codes.InvalidArgument {
		t.Errorf("a long reason: %v", err)
	}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: good()}); code(err) != codes.InvalidArgument {
		t.Errorf("no key: %v", err)
	}
	if _, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: good(), CheckOnly: true}); code(err) != codes.InvalidArgument {
		t.Errorf("no key to check: %v", err)
	}
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad appointment: %v", err)
	}
	if _, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad student: %v", err)
	}
	if _, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID, StudentId: c.nora}); code(err) != codes.InvalidArgument {
		t.Errorf("both: %v", err)
	}
	if _, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.nora, EpochId: key()}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	// A group: each student is told; the last day is the end of the school year; one student leaves, one comes.
	leo := c.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	group, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, leo, c.mael), "")
	if err != nil || len(group.Appointment.StudentIds) != 3 || c.auditRows("COACHING_CHANGED") != 3 {
		t.Fatalf("group: %v %v", group, err)
	}
	edit := group.Appointment
	edit.StudentIds = []string{c.nora, leo}
	edit.LastDay = cday(2026, 12, 15)
	if _, err := c.save(c.lukas, edit, ""); err != nil || c.told(plans.KindCoachingRemoved, c.id(`SELECT coalesce(user_id, uuidv7())::text FROM students WHERE student_id = $1::uuid`, c.mael)) != 0 ||
		c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindCoachingRemoved) != 2 || c.auditRows("COACHING_CHANGED") != 6 ||
		c.count(`SELECT count(*)::integer FROM coaching_appointment_students`) != 2 {
		t.Fatalf("edit: %v", err)
	}
	// An appointment of one day, the epoch asked for and the days of a school holiday.
	one := weekly("", "15:00", "15:30", c.nora)
	one.Repeat = epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE
	if saved, err := c.save(c.lukas, one, ""); err != nil || saved.Appointment.LastDay.GetDay() != 27 {
		t.Fatalf("once: %v %v", saved, err)
	}
	c.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Herbstferien', '2026-10-27', '2026-10-27' FROM academic_years LIMIT 1`)
	if w, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: one}); len(w.GetWarnings()) != 0 {
		t.Errorf("a holiday has no days: %v", w.Warnings)
	}
	epoch := c.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	if got, err := c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{EpochId: epoch}); err != nil || len(got.Appointments) != 0 {
		t.Errorf("an earlier epoch: %v %v", got, err)
	}
}

// Two grids: the students of one appointment must use one grid.
func TestCoaching_mixedGrids(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	site := c.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	grid := c.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, site)
	c.exec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, c.mael, site)
	if c.id(`SELECT student_grid_id($1::uuid, '2026-10-27')::text`, c.mael) == c.id(`SELECT student_grid_id($1::uuid, '2026-10-27')::text`, c.nora) {
		t.Fatal("Mael and Nora must use different grids")
	}
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.mael, c.nora), ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_mixed_grids") {
		t.Fatalf("mixed: %v", err)
	}
	// The grid of Mael has the switch off.
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.mael), ""); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_off") {
		t.Fatalf("her grid is off: %v", err)
	}
	c.settings(grid, true, 0, true)
	c.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) VALUES ($1::uuid, true, $2) ON CONFLICT DO NOTHING`, c.grid, c.clock.Now())
	if _, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.mael), ""); err != nil {
		t.Fatalf("her own grid: %v", err)
	}
}

// UJ-15.S49 the week plan PDF shows the card without WS.
func TestCoaching_weekPlanPdf(t *testing.T) {
	c := newCoachSite(t)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	biweekly := weekly("", "13:45", "14:15", c.nora)
	biweekly.Weekday, biweekly.FirstDay, biweekly.Repeat, biweekly.Note = 4, cday(2026, 10, 29), epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY, "Büro"
	if _, err := c.save(c.lukas, biweekly, ""); err != nil {
		t.Fatal(err)
	}
	outside := weekly("", "17:00", "17:30", c.nora)
	outside.Weekday, outside.FirstDay, outside.Repeat = 5, cday(2026, 10, 30), epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE
	if _, err := c.save(c.lukas, outside, ""); err != nil {
		t.Fatal(err)
	}
	pdf, err := c.site.svc.GetWeekPlanPdf(c.noraCtx, &epochsv1.GetWeekPlanPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	wants(t, pdf.File.Data, "Coaching", "Lukas Meier · Zimmer 4", "11:00–12:00", "alle zwei Wochen", "Lukas Meier · Büro", "13:45–14:15")
	// Another language prints the repetition in it.
	c.exec(`UPDATE users SET preferred_locale = 'en' WHERE user_id = $1::uuid`, c.noraUser)
	pdf, err = c.site.svc.GetWeekPlanPdf(c.noraCtx, &epochsv1.GetWeekPlanPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	wants(t, pdf.File.Data, "every two weeks", "once")
	// The coach's overview carries it too; with the switch off nothing is printed.
	coach := plans.NewCoachService(c.site.svc)
	over, err := coach.GetWeekOverviewPdf(c.lukas, &epochsv1.GetWeekOverviewPdfRequest{})
	if err != nil {
		t.Fatal(err)
	}
	wants(t, over.File.Data, "Lukas Meier · Zimmer 4")
	c.settings(c.grid, false, 0, true)
	pdf, _ = c.site.svc.GetWeekPlanPdf(c.noraCtx, &epochsv1.GetWeekPlanPdfRequest{})
	lacks(t, pdf.File.Data, "Zimmer 4")
}

// A table that cannot be written makes the call INTERNAL and leaves nothing.
func TestCoaching_failures(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ table, op string }{
		{"coaching_appointments", "INSERT"}, {"coaching_appointment_students", "INSERT"}, {"admin_audit_log", "INSERT"},
		{"notifications", "INSERT"}, {"domain_events", "INSERT"}, {"processed_commands", "INSERT"},
	} {
		undo := c.plant(p.table, p.op)
		if _, err := c.save(c.lukas, weekly("", "15:00", "15:30", c.nora), ""); code(err) != codes.Internal {
			t.Errorf("save with %s %s failing: %v", p.table, p.op, err)
		}
		undo()
	}
	for _, p := range []struct{ table, op string }{
		{"coaching_appointments", "UPDATE"}, {"coaching_appointment_students", "DELETE"}, {"coaching_appointment_students", "INSERT"},
	} {
		undo := c.plant(p.table, p.op)
		edit := saved.Appointment
		edit.StudentIds = []string{c.mael}
		if _, err := c.save(c.lukas, edit, ""); code(err) != codes.Internal {
			t.Errorf("edit with %s %s failing: %v", p.table, p.op, err)
		}
		undo()
	}
	undo := c.plant("coaching_appointments", "DELETE")
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: saved.Appointment.Id, IdempotencyKey: key()}); code(err) != codes.Internal {
		t.Errorf("delete: %v", err)
	}
	undo()
	if c.count(`SELECT count(*)::integer FROM coaching_appointments`) != 1 {
		t.Fatal("a failed change leaves a trace")
	}
	for _, table := range []string{"coaching_grid_settings", "coaching_appointments", "students", "school_holidays", "epochs", "time_windows", "module_offerings", "enrolments"} {
		c.exec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
		failed := 0
		for _, err := range []error{
			second(c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{})),
			second(c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{CoachUserId: c.lukasID})),
			second(c.save(c.lukas, weekly("", "15:00", "15:30", c.nora), "")),
			second(c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: weekly("", "15:00", "15:30", c.nora)})),
			second(c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: saved.Appointment.Id, IdempotencyKey: key()})),
		} {
			if code(err) == codes.Internal {
				failed++
			}
		}
		if failed == 0 {
			t.Errorf("no call failed without %s", table)
		}
		c.exec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
	}
	c.pool.Close()
	if _, err := c.list(c.noraCtx, ""); code(err) != codes.Internal {
		t.Errorf("without a database: %v", err)
	}
}

// Appointments on alternate weeks do not overlap, a removal tells the day it takes effect, and the offices read.
func TestCoaching_biweeklyAndRemoval(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	a := weekly("", "13:30", "14:00", c.nora)
	a.Repeat = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY
	first, err := c.save(c.lukas, a, "")
	if err != nil {
		t.Fatal(err)
	}
	b := weekly("", "13:30", "14:00", c.nora)
	b.Repeat, b.FirstDay = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY, cday(2026, 11, 3)
	if w, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: b}); err != nil || len(w.Warnings) != 0 {
		t.Fatalf("alternate weeks: %v %v", w, err)
	}
	if w, _ := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), CheckOnly: true, Appointment: weekly("", "13:30", "14:00", c.nora)}); len(w.GetWarnings()) != 1 {
		t.Errorf("a weekly one meets it: %v", w)
	}
	// An enrolment of an offering without a fixed time holds no hint.
	free := c.offer("Zeichnen", 0, 0, 0, 0, true)
	if one, err := c.enrol(c.noraCtx, free, ""); err != nil || one.Coaching {
		t.Errorf("no fixed time: %v %v", one, err)
	}
	// Removed after the first day: the notice says from today on.
	c.clock.Set(time.Date(2026, 11, 10, 9, 0, 0, 0, c.clock.Now().Location()))
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: first.Appointment.Id, IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := c.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindCoachingRemoved, c.noraUser).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if params, _ := notify.ParseParams(payload); !strings.HasSuffix(params.After, "|2026-11-10") {
		t.Errorf("from today on: %q", params.After)
	}
	// The secretary reads every student's appointments; a stranger's id and a student of nobody's are denied.
	secretary := c.as(c.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	if _, err := c.list(secretary, c.nora); err != nil {
		t.Errorf("the secretary reads: %v", err)
	}
	if _, err := c.list(secretary, key()); code(err) != codes.PermissionDenied {
		t.Errorf("an unknown student: %v", err)
	}
	if _, err := c.list(c.mirjam, ""); code(err) != codes.PermissionDenied {
		t.Errorf("a guardian without a child named: %v", err)
	}
}
