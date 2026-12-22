package plans

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/placement"
)

// The extra windows of the shared cases: the server gives the ones that the PDF and the screens are tested with.
func TestExtraWindows_sharedCases(t *testing.T) {
	t.Parallel()
	number := func(s string) int32 {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		return int32(n)
	}
	for _, c := range placement.Cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var windows []*epochsv1.GridWindow
			for _, w := range c.Windows {
				f := strings.Fields(w)
				windows = append(windows, &epochsv1.GridWindow{Weekday: number(f[0]), Position: number(f[1]), StartsAt: f[2], EndsAt: f[3], Fixed: len(f) > 4})
			}
			var offered []*epochsv1.Offering
			var selfs []*epochsv1.SelfModule
			var talks []*epochsv1.CoachingAppointment
			for _, i := range c.Items {
				f := strings.Fields(i)
				switch f[1] {
				case "offering":
					o := &epochsv1.Offering{StartsAt: f[3], EndsAt: f[4], Fields: &epochsv1.OfferingFields{Weekday: number(f[2]), OwnStart: f[3], OwnEnd: f[4]}}
					if len(f) > 5 {
						o.Fields = &epochsv1.OfferingFields{Weekday: number(f[2]), FirstWindow: number(f[5]), LastWindow: number(f[6])}
					}
					offered = append(offered, o)
				case "self":
					selfs = append(selfs, &epochsv1.SelfModule{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED, StartsAt: f[3], EndsAt: f[4],
						Fields: &epochsv1.SelfModuleFields{Weekday: number(f[2])}})
				case "coaching":
					talks = append(talks, &epochsv1.CoachingAppointment{Weekday: number(f[2]), StartsAt: f[3], EndsAt: f[4]})
				}
			}
			got := []string{}
			for _, w := range extraWindows(windows, timesOf(offered, selfs, talks)) {
				got = append(got, fmt.Sprintf("%d %s %s @%d", w.Weekday, w.StartsAt, w.EndsAt, w.Row))
			}
			if !slices.Equal(got, c.Extra) {
				t.Errorf("extra windows %q, want %q", got, c.Extra)
			}
		})
	}
}
