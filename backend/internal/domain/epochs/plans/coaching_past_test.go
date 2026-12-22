package plans_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// saveWindows saves the windows of the default grid, each changed by edit (false leaves it out), with extra ones added.
func (c *coachSite) saveWindows(edit func(w *corev1.TimeWindow) bool, extra ...*corev1.TimeWindow) error {
	c.t.Helper()
	svc := c.settingsService()
	cur, err := svc.GetSchoolSettings(c.admin, &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		c.t.Fatal(err)
	}
	list := extra
	for _, w := range cur.Settings.TimeWindows {
		w = &corev1.TimeWindow{Id: w.Id, Weekday: w.Weekday, Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Kind: w.Kind, Label: w.Label, GridId: w.GridId}
		if edit(w) {
			list = append(list, w)
		}
	}
	_, err = svc.SaveTimeWindows(c.admin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: list, OverrideReason: "x"})
	return err
}

// later gives Tuesday W3 the time 11:15-12:15: its position stays, so it may be in use.
func (c *coachSite) later(w *corev1.TimeWindow) bool {
	if w.Id == c.tue3 {
		w.StartsAt, w.EndsAt = "11:15", "12:15"
	}
	return true
}

// late moves Tuesday W3 to 17:00-18:00 on the same weekday (its position changes with it, so nothing may take place in it any more).
func (c *coachSite) late(w *corev1.TimeWindow) bool {
	if w.Id == c.tue3 {
		w.StartsAt, w.EndsAt = "17:00", "18:00"
	}
	return true
}

// rows lists the appointments as "2026-10-27..2026-11-10 11:00-12:00 own" by first day, as the week plan and its PDF read them.
func (c *coachSite) rows() string {
	c.t.Helper()
	return c.id(`SELECT coalesce(string_agg(a.first_day || '..' || coalesce(a.last_day::text, '') || ' ' || to_char(coalesce(a.starts_at, w.starts_at), 'HH24:MI') || '-' ||
			to_char(coalesce(a.ends_at, w.ends_at), 'HH24:MI') || CASE WHEN a.window_id IS NULL THEN ' own' ELSE ' window' END
			|| ' ' || (SELECT count(*) FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id), '; ' ORDER BY a.first_day), '')
		FROM coaching_appointments a LEFT JOIN time_windows w ON w.time_window_id = a.window_id`)
}

// A new time on the same weekday: what has taken place keeps the old one, what still takes place follows the window.
func TestCoaching_aNewWindowTimeKeepsThePast(t *testing.T) {
	t.Parallel()
	biweekly := epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY
	for _, tc := range []struct {
		name     string
		last     int // of November; 0 none
		repeat   epochsv1.CoachingRepeat
		day      int // of November: the day of the save
		position bool
		want     string
	}{
		{"ended earlier this week", 10, 0, 11, false, "2026-10-27..2026-11-10 11:00-12:00 own 2"},
		{"no day left, the stored last day to come", 13, 0, 11, false, "2026-10-27..2026-11-13 11:00-12:00 own 2"},
		{"ends today", 10, 0, 10, false, "2026-10-27..2026-11-09 11:00-12:00 own 2; 2026-11-10..2026-11-10 11:15-12:15 window 2"},
		{"running", 0, 0, 11, false, "2026-10-27..2026-11-16 11:00-12:00 own 2; 2026-11-17.. 11:15-12:15 window 2"},
		{"running every second week", 0, biweekly, 11, false, "2026-10-27..2026-11-23 11:00-12:00 own 2; 2026-11-24.. 11:15-12:15 window 2"},
		{"not begun", 0, 0, 0, false, "2026-10-27.. 11:15-12:15 window 2"},
		{"only the position, ended", 10, 0, 11, true, "2026-10-27..2026-11-10 11:00-12:00 window 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCoachSite(t)
			a := weekly(c.tue3, "", "", c.nora, c.mael)
			if tc.repeat != 0 {
				a.Repeat = tc.repeat
			}
			if tc.last > 0 {
				a.LastDay = cday(2026, 11, tc.last)
			}
			if _, err := c.save(c.lukas, a, ""); err != nil {
				t.Fatal(err)
			}
			if tc.day > 0 {
				c.at(2026, 11, tc.day)
			}
			edit, extra := c.late, []*corev1.TimeWindow(nil)
			if strings.Contains(tc.want, "11:15") {
				edit = c.later
			}
			if tc.position {
				edit = func(*corev1.TimeWindow) bool { return true }
				extra = []*corev1.TimeWindow{{Weekday: 2, StartsAt: "06:00", EndsAt: "06:30", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}}
			}
			if err := c.saveWindows(edit, extra...); err != nil {
				t.Fatal(err)
			}
			if got := c.rows(); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
			// Nora reads the same times.
			got, err := c.svc.ListCoachingAppointments(c.noraCtx, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.nora, EpochId: c.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
			list := got.GetAppointments()
			if err != nil || len(list) != strings.Count(tc.want, ";")+1 || !strings.Contains(tc.want, list[0].StartsAt) {
				t.Errorf("Nora reads %v %v", list, err)
			}
		})
	}
}

// Every write of the kept past that fails reaches the save, and nothing of it stays.
func TestCoaching_keepPastFails(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	c.at(2026, 11, 11)
	before := c.rows()
	for _, p := range []struct{ table, op string }{
		{"coaching_appointments", "INSERT"}, {"coaching_appointments", "UPDATE"}, {"coaching_appointment_students", "INSERT"},
	} {
		undo := c.plant(p.table, p.op)
		if err := c.saveWindows(c.later); code(err) != codes.Internal {
			t.Errorf("%s %s failing: %v", p.table, p.op, err)
		}
		undo()
	}
	if got := c.rows(); got != before {
		t.Errorf("a failed save leaves %s", got)
	}
	if err := c.saveWindows(c.later); err != nil {
		t.Errorf("without a failure: %v", err)
	}
}

// An appointment saved while the window becomes a fixed block: whoever comes first wins, and none ends in a fixed block.
func TestCoaching_saveAgainstAFixedBlock(t *testing.T) {
	bg := context.Background()
	fixed := func(c *coachSite) func(w *corev1.TimeWindow) bool {
		return func(w *corev1.TimeWindow) bool {
			if w.Id == c.tue3 {
				w.Kind, w.Label = corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, "Zu"
			}
			return true
		}
	}
	t.Run("the appointment first", func(t *testing.T) {
		t.Parallel()
		c := newCoachSite(t)
		// The save has read the window and waits to write: its coach's row is held.
		hold, err := c.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(bg) }()
		if _, err := hold.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR UPDATE`, c.lukasID); err != nil {
			t.Fatal(err)
		}
		saved, blocked := make(chan error, 1), make(chan error, 1)
		go func() {
			_, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "")
			saved <- err
		}()
		c.waiting("the save waits for the coach", 1, none)
		go func() { blocked <- c.saveWindows(fixed(c)) }()
		c.waiting("the settings wait for the save", 2, func() bool { return len(blocked) == 1 })
		if err := hold.Commit(bg); err != nil {
			t.Fatal(err)
		}
		if err := <-saved; err != nil {
			t.Errorf("the save: %v", err)
		}
		if err := <-blocked; err == nil || !strings.Contains(err.Error(), "time_window_in_use:2.3") {
			t.Errorf("the settings: %v", err)
		}
	})
	t.Run("the settings first", func(t *testing.T) {
		t.Parallel()
		c := newCoachSite(t)
		tx, err := c.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(bg) }()
		if _, err := tx.Exec(bg, `UPDATE time_windows SET kind = 'FIXED', label = 'Zu' WHERE time_window_id = $1::uuid`, c.tue3); err != nil {
			t.Fatal(err)
		}
		saved := make(chan error, 1)
		go func() {
			_, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "")
			saved <- err
		}()
		c.waiting("the save waits for the window", 1, func() bool { return len(saved) == 1 })
		if err := tx.Commit(bg); err != nil {
			t.Fatal(err)
		}
		if err := <-saved; code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "coaching_fixed_block") {
			t.Errorf("the save: %v", err)
		}
	})
}

// The settings remove a grid in the order row, windows: a save that waits for the grid holds none of its windows, so the two never wait
// for each other.
func TestCoaching_saveHoldsNoWindowOfAGridBeingRemoved(t *testing.T) {
	t.Parallel()
	bg := context.Background()
	c := newCoachSite(t)
	tx, err := c.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	if _, err := tx.Exec(bg, `SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, c.grid); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), "")
		saved <- err
	}()
	c.waiting("the save waits for the grid", 1, none)
	if _, err := tx.Exec(bg, `SELECT 1 FROM time_windows WHERE grid_id = $1::uuid FOR UPDATE NOWAIT`, c.grid); err != nil {
		t.Errorf("the save holds a window: %v", err)
	}
	_ = tx.Rollback(bg)
	if err := <-saved; err != nil {
		t.Errorf("the save: %v", err)
	}
}

// Nora's module and her coaching follow each other on Tuesday (W2 09:45-10:45 and W3 from 11:00 on). When W2 grows into the time the
// coaching had and W3 moves after it, neither the weeks before nor the weeks to come carry the mark Überschneidung, and Nora, whom both
// windows concern, gets one notice with both.
func TestCoaching_twoWindowsMoveTogether(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	tue2 := c.id(`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = 2 AND position = 2`, c.grid)
	c.exec(`UPDATE time_windows SET starts_at = '09:45', ends_at = '10:45' WHERE time_window_id = $1::uuid`, tue2)
	if _, err := c.enrol(c.noraCtx, c.offer("Töpfern", 2, 2, 2, 0, true), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	c.at(2026, 11, 11)
	c.exec(`DELETE FROM notifications`)
	if err := c.saveWindows(func(w *corev1.TimeWindow) bool {
		switch w.Id {
		case tue2:
			w.StartsAt, w.EndsAt = "10:15", "11:15"
		case c.tue3:
			w.StartsAt, w.EndsAt = "11:15", "12:15"
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := c.rows(), "2026-10-27..2026-11-16 11:00-12:00 own 1; 2026-11-17.. 11:15-12:15 window 1"; got != want {
		t.Fatalf("got %s", got)
	}
	got, err := c.svc.ListCoachingAppointments(c.lukas, &epochsv1.ListCoachingAppointmentsRequest{StudentId: c.nora, EpochId: c.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
	if err != nil || len(got.Appointments) != 2 {
		t.Fatalf("the list: %v %v", got, err)
	}
	for _, a := range got.Appointments {
		if a.Overlap || len(a.OverlapOfferingIds) != 0 {
			t.Errorf("from %v: a false mark", a.FirstDay)
		}
	}
	for name, user := range map[string]string{"Nora": c.noraUser, "her mother": c.user("mirjam@example.ch"), "her coach": c.lukasID} {
		if n := c.told(offerings.KindWindowChanged, user); n != 1 {
			t.Errorf("%s got %d notices", name, n)
		}
	}
	payload := c.id(`SELECT encode(payload, 'escape') FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindWindowChanged, c.noraUser)
	if !strings.Contains(payload, "2 09:45 10:45 10:15 11:15;2 11:00 12:00 11:15 12:15") {
		t.Errorf("Nora's notice: %q", payload)
	}
}
