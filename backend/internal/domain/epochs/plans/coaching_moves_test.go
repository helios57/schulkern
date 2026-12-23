package plans_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The coaching appointments follow every change of a student's coach (slice 2F.9e; REQ-CUST-ACAD-054): the roster import, another
// class teacher, and a move that runs at the same time as a save.

// hooks are the hooks of the installation with the feature on.
func hooks() *people.Hooks {
	h := &people.Hooks{}
	h.AddPlans(plans.Facts{})
	return h
}

// has counts the appointments of the coach that hold the student on a day from the clock's day on.
func (c *coachSite) has(coach, student string) int {
	c.t.Helper()
	return c.count(`SELECT count(*)::integer FROM coaching_appointments a JOIN coaching_appointment_students s USING (appointment_id)
		WHERE a.coach_user_id = $1::uuid AND s.student_id = $2::uuid AND (a.last_day IS NULL OR a.last_day >= $3::date)`,
		coach, student, c.clock.Now().Format(time.DateOnly))
}

// importRoster runs the dry run and the commit of the two files as the school admin.
func (c *coachSite) importRoster(students, staff string) {
	c.t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		c.t.Fatal(err)
	}
	svc := adapters.NewService(c.pool, c.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "", hooks()).WithFieldKeys(keys)
	admin := c.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	sess := c.id(`
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at,
		                           last_seen_at, second_factor_at)
		VALUES ($1::uuid, sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '15 minutes', sha256(gen_random_uuid()::text::bytea),
		        $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $2, $2, $2) RETURNING session_id::text`, admin, c.clock.Now())
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: admin, SessionID: sess, Roles: authz.RoleSchoolAdmin})
	dry, err := svc.DryRunRoster(ctx, &corev1.DryRunRosterRequest{StudentsCsv: []byte(students), StaffCsv: []byte(staff)})
	if err != nil || !dry.Run.GetCommittable() {
		c.t.Fatalf("dry run: %v %v", dry, err)
	}
	if _, err := svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: dry.Run.Id}); err != nil {
		c.t.Fatal(err)
	}
}

// The two roster files with Noah in a class and the class teachers of OS 7/8 and OS 8/9; everyone else is missing from them, which
// changes nobody's class.
func rosterFiles(noahsClass, petrasClass, simonsClass string) (students, staff string) {
	students = `external_id;first_name;last_name;birth_date;grade;class;student_email;guardian1_first_name;guardian1_last_name;guardian1_email;guardian2_first_name;guardian2_last_name;guardian2_email
S-1037;Noah;Stucki;2013-01-01;9;` + noahsClass + `;noah.stucki@example.ch;;;;;;
`
	staff = `external_id;first_name;last_name;email;roles;class
P-105;Petra;Lang;petra.lang@example.ch;teacher;` + petrasClass + `
P-103;Simon;Hunziker;simon.hunziker@example.ch;teacher;` + simonsClass + `
`
	return students, staff
}

// The roster import moves Noah to another class and then gives the class of Ronja another teacher: each leaves the group of the old
// coach in the import's transaction, and the group stays changeable.
func TestCoaching_rosterImportMovesTheCoach(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 3)
	petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
	pupil := func(last string) string {
		return c.id(`SELECT student_id::text FROM students WHERE last_name = $1`, last)
	}
	noah, ronja, lena := pupil("Stucki"), pupil("Zürcher"), pupil("Flückiger")
	// Noah and Ronja have the class teacher of OS 7/8 as their coach; Lena was given Petra Lang by hand and keeps her.
	c.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = ANY($1::uuid[])`, []string{noah, ronja})
	c.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lena, petraID)
	group, err := c.save(c.petra, weekly("", "13:30", "14:00", noah, ronja, lena), "")
	if err != nil {
		t.Fatal(err)
	}
	c.importRoster(rosterFiles("OS 8/9", "OS 7/8", "OS 8/9"))
	if c.has(petraID, noah) != 0 || c.has(petraID, ronja) != 1 || c.has(petraID, lena) != 1 {
		t.Fatalf("after another class: Noah %d, Ronja %d, Lena %d", c.has(petraID, noah), c.has(petraID, ronja), c.has(petraID, lena))
	}
	// The weeks before stay with Noah, and the group can be changed.
	if n := c.count(`SELECT count(*)::integer FROM coaching_appointment_students WHERE student_id = $1::uuid`, noah); n != 1 {
		t.Errorf("Noah's weeks before: %d", n)
	}
	edit := weekly("", "13:30", "14:00", ronja, lena)
	edit.Id, edit.Note = group.Appointment.Id, "Zimmer 7"
	if _, err := c.save(c.petra, edit, ""); err != nil {
		t.Fatalf("the group is stuck: %v", err)
	}

	// The two classes swap their teachers.
	c.importRoster(rosterFiles("OS 8/9", "OS 8/9", "OS 7/8"))
	if c.has(petraID, ronja) != 0 || c.has(petraID, lena) != 1 {
		t.Fatalf("after another class teacher: Ronja %d, Lena %d", c.has(petraID, ronja), c.has(petraID, lena))
	}
	// One audit row each, by the person who ran the import, from the day the student leaves on; none for Lena.
	admin := c.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	left := func(student string) int {
		return c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND actor_user_id = $2::uuid
			AND before_value LIKE '2 13:30-14:00 WEEKLY 2026-11-03..%' AND after_value IS NULL`, student, admin)
	}
	if left(noah) != 1 || left(ronja) != 1 || left(lena) != 0 {
		t.Errorf("audit rows: Noah %d, Ronja %d, Lena %d", left(noah), left(ronja), left(lena))
	}
	// The trail has the changed coaches themselves too: the child's page reads them there (REQ-CUST-GOV-065).
	for name, x := range map[string]struct {
		id   string
		want int
	}{"Noah": {noah, 1}, "Ronja": {ronja, 1}, "Lena": {lena, 0}} {
		if n := c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACH_CHANGED' AND subject_id = $1 AND actor_user_id = $2::uuid
			AND before_value = 'Petra Lang'`, x.id, admin); n != x.want {
			t.Errorf("%s left Petra %d times in the trail, want %d", name, n, x.want)
		}
	}
	// Nobody is told by an import.
	if n := c.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1`, plans.KindCoachingRemoved); n != 0 {
		t.Errorf("%d notices", n)
	}
}

// A class whose teacher is cleared leaves its students without a coach: they leave her appointments too.
func TestCoaching_clearedClassTeacher(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
	noah := c.id(`SELECT student_id::text FROM students WHERE last_name = 'Stucki'`)
	c.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, noah)
	if _, err := c.save(c.petra, weekly("", "13:30", "14:00", noah), ""); err != nil {
		t.Fatal(err)
	}
	svc := people.NewService(c.pool, c.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(hooks())
	if _, err := svc.SaveClass(c.admin, &corev1.SaveClassRequest{IdempotencyKey: key(), ConfirmNoCoach: true, Name: "OS 7/8",
		ClassId: c.id(`SELECT class_id::text FROM classes WHERE name = 'OS 7/8'`)}); err != nil {
		t.Fatal(err)
	}
	if n := c.has(petraID, noah); n != 0 {
		t.Errorf("%d appointments left", n)
	}
}

// waiting waits until n sessions of the test's database wait for a lock, or until over says there is nothing to wait for.
func (c *coachSite) waiting(what string, n int, over func() bool) {
	c.t.Helper()
	testfx.Eventually(c.t, what, func() bool {
		return over() || c.count(`SELECT count(*)::integer FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) >= n
	})
}

func none() bool { return false }

// A coach move and a save of the old coach at the same time end as if one had run after the other, and neither breaks the other's
// locks. Not parallel: it reads the count of the transactions that ran again.
func TestCoaching_moveAgainstASave(t *testing.T) {
	bg := context.Background()

	t.Run("the move first: the save waits and then finds the new coach", func(t *testing.T) {
		c := newCoachSite(t)
		c.at(2026, 11, 3)
		petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
		adminID := c.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
		group, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), "")
		if err != nil {
			t.Fatal(err)
		}
		retries := catalog.RetryCount()
		tx, err := c.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(bg) }()
		now := c.clock.Now()
		m, err := people.MoveCoachees(bg, tx, now, catalog.Day(now), people.Actor{UserID: adminID, Roles: authz.RoleSchoolAdmin}, []string{c.nora}, petraID, "",
			notify.NewBatch(adminID, now))
		if err != nil {
			t.Fatal(err)
		}
		// Lukas changes the group while the move has not committed; the move then goes on to the appointments.
		saved := make(chan error, 1)
		go func() {
			edit := weekly("", "15:00", "15:30", c.nora, c.mael)
			edit.Id = group.Appointment.Id
			_, err := c.save(c.lukas, edit, "")
			saved <- err
		}()
		c.waiting("the save waits for the move", 1, none)
		if err := (plans.Facts{}).CoachChanged(bg, tx, now, people.Actor{}, m.Moved, m.Coaches); err != nil {
			t.Fatalf("the move: %v", err)
		}
		if err := tx.Commit(bg); err != nil {
			t.Fatal(err)
		}
		if err := <-saved; code(err) != codes.PermissionDenied {
			t.Errorf("the save of the old coach: %v", err)
		}
		if n := c.has(c.lukasID, c.nora); n != 0 {
			t.Errorf("Nora stays in %d appointments of her old coach", n)
		}
		if n := catalog.RetryCount() - retries; n != 0 {
			t.Errorf("%d transactions ran again: the locks crossed", n)
		}
	})

	t.Run("the save first: the move waits and then takes her out of the new appointment", func(t *testing.T) {
		c := newCoachSite(t)
		c.at(2026, 11, 3)
		petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
		retries := catalog.RetryCount()
		// The save has checked the coach and waits to write: its grid's row is held.
		hold, err := c.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(bg) }()
		if _, err := hold.Exec(bg, `SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, c.grid); err != nil {
			t.Fatal(err)
		}
		saved, moved := make(chan error, 1), make(chan error, 1)
		go func() {
			_, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
			saved <- err
		}()
		c.waiting("the save waits for the grid", 1, none)
		svc := people.NewService(c.pool, c.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(hooks())
		go func() {
			_, err := svc.MoveCoachees(c.admin, &corev1.MoveCoacheesRequest{IdempotencyKey: key(), StudentIds: []string{c.nora}, CoachUserId: petraID})
			moved <- err
		}()
		c.waiting("the move waits for the save", 2, func() bool { return len(moved) == 1 })
		if err := hold.Commit(bg); err != nil {
			t.Fatal(err)
		}
		if err := <-saved; err != nil {
			t.Errorf("the save: %v", err)
		}
		if err := <-moved; err != nil {
			t.Errorf("the move: %v", err)
		}
		if n := c.has(c.lukasID, c.nora); n != 0 {
			t.Errorf("Nora stays in %d appointments of her old coach", n)
		}
		if n := catalog.RetryCount() - retries; n != 0 {
			t.Errorf("%d transactions ran again: the locks crossed", n)
		}
	})
}

// An appointment that has not begun keeps its first week when it moves to an earlier weekday, and its first day when only the time
// changes.
func TestCoaching_earlierWeekdayInTheFirstWeek(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 2)
	thursday := weekly("", "13:30", "14:00", c.nora)
	thursday.Weekday, thursday.FirstDay = 4, cday(2026, 11, 12)
	saved, err := c.save(c.lukas, thursday, "")
	if err != nil {
		t.Fatal(err)
	}
	thursday.Id, thursday.StartsAt, thursday.EndsAt = saved.Appointment.Id, "14:00", "14:30"
	if got, err := c.save(c.lukas, thursday, ""); err != nil || got.Appointment.FirstDay.GetDay() != 12 {
		t.Fatalf("another time: %v %v", got, err)
	}
	tuesday := weekly("", "14:00", "14:30", c.nora)
	tuesday.Id = saved.Appointment.Id
	if got, err := c.save(c.lukas, tuesday, ""); err != nil || got.Appointment.FirstDay.GetDay() != 10 || got.Appointment.Id != saved.Appointment.Id {
		t.Fatalf("an earlier weekday: %v %v", got, err)
	}
	// Never before the day the change begins.
	monday := weekly("", "14:00", "14:30", c.nora)
	monday.Id, monday.Weekday = saved.Appointment.Id, 1
	if got, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{IdempotencyKey: key(), Appointment: monday, FromDay: cday(2026, 11, 10)}); err != nil ||
		got.Appointment.FirstDay.GetDay() != 16 {
		t.Fatalf("from the day on: %v %v", got, err)
	}
}

// Without from_day a change and a removal begin today: no call rewrites the weeks before.
func TestCoaching_withoutADayFromToday(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	saved, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora), "")
	if err != nil {
		t.Fatal(err)
	}
	c.at(2026, 11, 11)
	edit := weekly("", "15:00", "15:30", c.nora)
	edit.Id = saved.Appointment.Id
	next, err := c.save(c.lukas, edit, "")
	if err != nil || next.Appointment.Id == saved.Appointment.Id || next.Appointment.FirstDay.GetDay() != 17 {
		t.Fatalf("changed: %v %v", next, err)
	}
	if first, last, _ := c.period(saved.Appointment.Id); first != "2026-10-27" || last != "2026-11-16" {
		t.Errorf("the weeks before: %s %s", first, last)
	}
	c.at(2026, 11, 25)
	if _, err := c.svc.DeleteCoachingAppointment(c.lukas, &epochsv1.DeleteCoachingAppointmentRequest{AppointmentId: next.Appointment.Id, IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if first, last, _ := c.period(next.Appointment.Id); first != "2026-11-17" || last != "2026-11-30" {
		t.Errorf("removed from today on: %s %s", first, last)
	}
}

// A child that joins or leaves a group leaves no trace with the others: no audit row and no question about a warning that was
// answered when the appointment was entered; the reason of then stays with the appointment.
func TestCoaching_groupChangeLeavesTheOthersAlone(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	if _, err := c.enrol(c.noraCtx, c.offer("Töpfern", 2, 3, 3, 0, true), ""); err != nil {
		t.Fatal(err)
	}
	saved, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "Abgesprochen")
	if err != nil {
		t.Fatal(err)
	}
	rows := func(student string, override bool) int {
		return c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND override = $2`, student, override)
	}
	c.at(2026, 11, 2)
	both := weekly(c.tue3, "", "", c.nora, c.mael)
	both.Id = saved.Appointment.Id
	joined, err := c.save(c.lukas, both, "")
	if err != nil || len(joined.Warnings) != 0 || joined.Appointment.OverrideReason != "Abgesprochen" {
		t.Fatalf("Mael joins: %v %v", joined, err)
	}
	if rows(c.nora, true) != 1 || rows(c.nora, false) != 0 || rows(c.mael, false) != 1 || rows(c.mael, true) != 0 {
		t.Errorf("rows: Nora %d+%d, Mael %d+%d", rows(c.nora, true), rows(c.nora, false), rows(c.mael, true), rows(c.mael, false))
	}
	alone := weekly(c.tue3, "", "", c.nora)
	alone.Id = joined.Appointment.Id
	left, err := c.save(c.lukas, alone, "")
	if err != nil || left.Appointment.OverrideReason != "Abgesprochen" {
		t.Fatalf("Mael leaves: %v %v", left, err)
	}
	if rows(c.nora, true) != 1 || rows(c.nora, false) != 0 || rows(c.mael, false) != 2 || rows(c.mael, true) != 0 {
		t.Errorf("rows after: Nora %d+%d, Mael %d+%d", rows(c.nora, true), rows(c.nora, false), rows(c.mael, true), rows(c.mael, false))
	}
	// A child that joins is checked: over the maximum it is a warning about her alone.
	if _, err := c.save(c.lukas, weekly("", "15:00", "15:30", c.mael), ""); err != nil {
		t.Fatal(err)
	}
	c.settings(c.grid, true, 1, true)
	both.Id = left.Appointment.Id
	check, err := c.svc.SaveCoachingAppointment(c.lukas, &epochsv1.SaveCoachingAppointmentRequest{Appointment: both, CheckOnly: true})
	if err != nil || len(check.Warnings) != 1 || check.Warnings[0].Code != plans.WarnCoachingMax || check.Warnings[0].StudentId != c.mael {
		t.Fatalf("over the maximum: %v %v", check, err)
	}
	if _, err := c.save(c.lukas, both, ""); code(err) != codes.FailedPrecondition {
		t.Errorf("without a reason: %v", err)
	}
}

// A change that begins in the last week of the epoch: the old card says until when, one that runs to its last day in the epoch does not.
func TestCoaching_endsInTheLastWeekOfTheEpoch(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	var last time.Time
	var epoch string
	if err := c.pool.QueryRow(context.Background(), `SELECT epoch_id::text, upper(active_period) - 1 FROM epochs WHERE number = 2`).Scan(&epoch, &last); err != nil {
		t.Fatal(err)
	}
	if last.Weekday() != time.Friday {
		t.Fatalf("the epoch ends on a %s", last.Weekday())
	}
	wednesday := weekly("", "13:30", "14:00", c.nora)
	wednesday.Weekday, wednesday.FirstDay = 3, cday(2026, 10, 28)
	saved, err := c.save(c.lukas, wednesday, "")
	if err != nil {
		t.Fatal(err)
	}
	ends := func() map[string]bool {
		got, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.nora, EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, a := range got.Appointments {
			out[a.Id] = a.EndsInEpoch
		}
		return out
	}
	if got := ends(); got[saved.Appointment.Id] {
		t.Error("it runs on after the epoch")
	}
	// Monday of the last week: from then on Friday instead of Wednesday.
	monday := last.AddDate(0, 0, -4)
	c.at(monday.Year(), monday.Month(), monday.Day())
	friday := weekly("", "13:30", "14:00", c.nora)
	friday.Id, friday.Weekday = saved.Appointment.Id, 5
	next, err := c.save(c.lukas, friday, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := ends(); !got[saved.Appointment.Id] || got[next.Appointment.Id] || len(got) != 2 {
		t.Errorf("ends in the epoch: %v (old %s)", got, saved.Appointment.Id)
	}
}

// The list of coachees says whether the grid takes appointments: *Coaching eintragen* is offered only then, also to a deputy, who
// enters one for several coachees of the coach.
func TestCoaching_coacheesOfAGridThatIsOn(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
	c.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-10-05', '2026-10-20', '[]'), $3)`,
		c.lukasID, petraID, c.clock.Now())
	coach := plans.NewCoachService(c.site.svc)
	for _, on := range []bool{true, false} {
		c.settings(c.grid, on, 0, true)
		got, err := coach.ListCoachees(c.petra, &epochsv1.ListCoacheesRequest{})
		if err != nil || len(got.Coachees) == 0 || len(got.DeputyFor) != 1 {
			t.Fatalf("the list: %v %v", got, err)
		}
		for _, x := range append(got.Coachees, got.DeputyFor[0].Coachees...) {
			if x.CoachingEnabled != on || x.GridId != c.grid {
				t.Errorf("%s: enabled %t, want %t", x.Name, x.CoachingEnabled, on)
			}
		}
	}
	c.settings(c.grid, true, 0, true)
	group, err := c.save(c.petra, weekly("", "13:30", "14:00", c.nora, c.mael), "")
	if err != nil || group.Appointment.CoachUserId != c.lukasID || len(group.Appointment.StudentIds) != 2 {
		t.Fatalf("the deputy's group: %v %v", group, err)
	}
}
