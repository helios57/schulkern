package plans_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// REQ-CUST-SAFE-012: the time windows of the school say nothing about a child kept from the school admin: no count, no warning and no refusal differs
// where only she uses a window or a grid. Her family is told of a new time all the same, and somebody else removes what is unused.
func TestSaveTimeWindows_saysNothingOfAKeptChild(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	fri := c.id(`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = 5 AND position = 1`, c.grid)
	// What only she has: an appointment on Tuesday, a self module on Friday and one in a grid of its own.
	c.exec(`DELETE FROM module_offerings WHERE weekday IN (2, 5)`)
	if _, err := c.save(c.lukas, weekly(c.tue3, "", "", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	other := c.id(`WITH s AS (INSERT INTO sites (name) VALUES ('Nord') RETURNING site_id) INSERT INTO time_grids (name, site_id) SELECT 'Nord', site_id FROM s RETURNING time_grid_id::text`)
	for _, grid := range []string{c.grid, other} {
		c.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, grid_id, submitted_at, created_at, updated_at)
			SELECT $1::uuid, epoch_id, 'Vogel', 1, 5, 1, $2::uuid, $3, $3, $3 FROM epochs WHERE number = 2`, c.nora, grid, c.clock.Now())
	}
	svc := c.settingsService()
	_, guard := namedfx.Named(t, c.admin, c.pool, c.clock, c.nora)
	var now *corev1.SchoolSettings
	save := func(change func(w *corev1.TimeWindow) bool) (*corev1.SaveTimeWindowsResponse, error) {
		cur, err := svc.GetSchoolSettings(c.admin, &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		req := &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version}
		for _, w := range cur.Settings.TimeWindows {
			if w.GridId == c.grid && change(w) {
				req.TimeWindows = append(req.TimeWindows, w)
			}
		}
		got, err := svc.SaveTimeWindows(guard(c.admin, "/schulkern.core.v1.SettingsService/SaveTimeWindows", req), req)
		if err == nil && got.Settings != nil {
			now = got.Settings
		}
		return got, err
	}
	for _, id := range []string{c.tue3, fri} {
		if _, err := save(func(w *corev1.TimeWindow) bool { return w.Id != id }); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "someone_else") {
			t.Errorf("removing a window of hers: %v", err)
		}
	}
	got, err := save(func(w *corev1.TimeWindow) bool {
		if w.Id == c.tue3 || w.Id == fri {
			w.EndsAt = w.EndsAt[:4] + "1"
		}
		return true
	})
	if err != nil || len(got.Warnings)+len(got.InUse) != 0 {
		t.Fatalf("another time: %v %v", got, err)
	}
	if n := c.told(offerings.KindWindowChanged, c.noraUser); n != 1 {
		t.Errorf("she is told %d times", n)
	}
	for _, w := range now.TimeWindows {
		if (w.Id == c.tue3 || w.Id == fri) && (w.InUse || w.Uses+w.OpenUses+w.Enrolments != 0) {
			t.Errorf("the settings count her: %v", w)
		}
	}
	for _, g := range now.TimeGrids {
		if g.Id == other && (g.InUse || g.Uses != 0) {
			t.Errorf("the settings count her grid: %v", g)
		}
	}
	// Where another child has the same, the warning counts that one alone.
	c.exec(`INSERT INTO coaching_appointment_students (appointment_id, student_id) SELECT appointment_id, $1::uuid FROM coaching_appointments`, c.mael)
	c.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, grid_id, submitted_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'Vogel', 1, 5, 1, $2::uuid, $3, $3, $3 FROM epochs WHERE number = 2`, c.mael, c.grid, c.clock.Now())
	got, err = save(func(w *corev1.TimeWindow) bool {
		if w.Id == c.tue3 || w.Id == fri {
			w.EndsAt = w.EndsAt[:4] + "2"
		}
		return true
	})
	if err != nil || len(got.InUse) != 2 || got.InUse[0].Enrolments != 1 || got.InUse[1].Enrolments != 1 {
		t.Errorf("the warning counts %v %v", got, err)
	}
	del := &corev1.DeleteTimeGridRequest{IdempotencyKey: key(), ExpectedVersion: now.Version, GridId: other}
	if _, err := svc.DeleteTimeGrid(guard(c.admin, "/schulkern.core.v1.SettingsService/DeleteTimeGrid", del), del); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "someone_else") {
		t.Errorf("removing her grid: %v", err)
	}
	// Whether a level or a room is unused is not said either.
	for name, section := range map[string]*corev1.SaveSchoolSettingsRequest{
		"levels": {Section: &corev1.SaveSchoolSettingsRequest_Levels{Levels: &corev1.LevelList{}}},
		"rooms":  {Section: &corev1.SaveSchoolSettingsRequest_Rooms{Rooms: &corev1.RoomList{}}},
	} {
		c.exec(`UPDATE module_offerings SET room_id = NULL`)
		c.exec(`UPDATE time_grids SET level_id = NULL WHERE level_id IS NOT NULL`)
		section.IdempotencyKey, section.ExpectedVersion = key(), now.Version
		if _, err := svc.SaveSchoolSettings(guard(c.admin, "/schulkern.core.v1.SettingsService/SaveSchoolSettings", section), section); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "someone_else") {
			t.Errorf("removing %s: %v", name, err)
		}
	}
}
