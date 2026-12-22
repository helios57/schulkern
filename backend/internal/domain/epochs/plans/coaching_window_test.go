package plans_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// An ended appointment does not hold its window (REQ-CUST-ACAD-054, REQ-CUST-ACAD-006): from its last day on the window can be removed,
// moved to another weekday or made a fixed block, and the ended appointment keeps its weekday and time.
func TestCoaching_endedOnesReleaseTheWindow(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(w *corev1.TimeWindow) bool{
		"removed": func(*corev1.TimeWindow) bool { return false },
		"moved": func(w *corev1.TimeWindow) bool {
			w.Weekday, w.StartsAt, w.EndsAt = 1, "17:00", "18:00"
			return true
		},
		"a fixed block": func(w *corev1.TimeWindow) bool {
			w.Kind, w.Label = corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, "Zu"
			return true
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCoachSite(t)
			// Every second Tuesday from 27.10. to Friday 20.11.: the last day is 10.11.
			a := weekly(c.tue3, "", "", c.nora)
			a.Repeat, a.LastDay = epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY, cday(2026, 11, 20)
			saved, err := c.save(c.lukas, a, "")
			if err != nil {
				t.Fatal(err)
			}
			svc := c.settingsService()
			save := func() error {
				cur, err := svc.GetSchoolSettings(c.admin, &corev1.GetSchoolSettingsRequest{})
				if err != nil {
					t.Fatal(err)
				}
				var list []*corev1.TimeWindow
				for _, w := range cur.Settings.TimeWindows {
					w = &corev1.TimeWindow{Id: w.Id, Weekday: w.Weekday, Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Kind: w.Kind, Label: w.Label, GridId: w.GridId}
					if w.Id != c.tue3 || change(w) {
						list = append(list, w)
					}
				}
				_, err = svc.SaveTimeWindows(c.admin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: list, OverrideReason: "x"})
				return err
			}
			uses := func() int {
				got, err := plans.CoachingUsage{}.ListUses(context.Background(), c.pool, c.clock.Now())
				if err != nil || got.WindowOpen[c.tue3] != got.Windows[c.tue3] || got.Grids[c.grid] != 1 {
					t.Fatalf("uses: %+v %v", got, err)
				}
				return got.Windows[c.tue3]
			}
			// On its last day it still holds the window; the day after it does not, although its last day is stored as 20.11.
			c.at(2026, 11, 10)
			if uses() != 1 {
				t.Error("on the last day the window is free")
			}
			if err := save(); err == nil || !strings.Contains(err.Error(), "time_window_in_use:2.3") {
				t.Fatalf("still in use: %v", err)
			}
			c.at(2026, 11, 11)
			if uses() != 0 {
				t.Error("an ended appointment holds the window")
			}
			if err := save(); err != nil {
				t.Fatalf("after the end: %v", err)
			}
			if got := c.id(`SELECT weekday || ' ' || to_char(starts_at, 'HH24:MI') || '-' || to_char(ends_at, 'HH24:MI') || ' ' || (window_id IS NULL)
				FROM coaching_appointments WHERE appointment_id = $1::uuid`, saved.Appointment.Id); got != "2 11:00-12:00 true" {
				t.Errorf("the ended appointment: %s", got)
			}
		})
	}
}
