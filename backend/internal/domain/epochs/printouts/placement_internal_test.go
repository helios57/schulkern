package printouts

import (
	"strconv"
	"strings"
	"testing"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx/placement"
)

// The week plan PDF places the shared cases as the screens do (placement.cases.json).
func TestLayoutPlan_sharedCases(t *testing.T) {
	number := func(s string) int32 {
		n, err := strconv.Atoi(strings.TrimPrefix(s, "@"))
		if err != nil {
			t.Fatal(err)
		}
		return int32(n)
	}
	for _, c := range placement.Cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			grid := &epochsv1.GetWeekGridResponse{}
			for _, x := range c.Extra {
				f := strings.Fields(x)
				grid.ExtraWindows = append(grid.ExtraWindows, &epochsv1.GridWindow{Weekday: number(f[0]), StartsAt: f[1], EndsAt: f[2], Row: number(f[3])})
			}
			// The rows of the windows: the positions, moved down by the extra lines before them.
			for _, w := range c.Windows {
				f := strings.Fields(w)
				row := number(f[1])
				for line := int32(1); line <= row; line++ {
					for _, x := range grid.ExtraWindows {
						if x.Row == line {
							row++
							break
						}
					}
				}
				grid.Windows = append(grid.Windows, &epochsv1.GridWindow{Weekday: number(f[0]), Position: number(f[1]), Number: number(f[1]), StartsAt: f[2], EndsAt: f[3], Fixed: len(f) > 4, Label: "Block", Row: row})
			}
			plan := &epochsv1.Plan{}
			ctx := Context{Locale: i18n.DeCH, Coaching: map[string][]*epochsv1.CoachingAppointment{}}
			names := map[string]string{} // what the block is called on the paper: the title, or the coach of an appointment
			for _, i := range c.Items {
				f := strings.Fields(i)
				names[f[0]] = f[0]
				switch f[1] {
				case "offering":
					o := &epochsv1.Offering{Id: f[0], ModuleTitle: f[0], StartsAt: f[3], EndsAt: f[4], Fields: &epochsv1.OfferingFields{Weekday: number(f[2]), OwnStart: f[3], OwnEnd: f[4]}}
					if len(f) > 5 {
						o.Fields = &epochsv1.OfferingFields{Weekday: number(f[2]), FirstWindow: number(f[5]), LastWindow: number(f[6])}
					}
					grid.Offerings = append(grid.Offerings, o)
					plan.Enrolments = append(plan.Enrolments, &epochsv1.Enrolment{Id: f[0], OfferingId: f[0], Status: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED})
				case "self":
					plan.SelfModules = append(plan.SelfModules, &epochsv1.SelfModule{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED, StartsAt: f[3], EndsAt: f[4],
						Fields: &epochsv1.SelfModuleFields{Title: f[0], Weekday: number(f[2]), Window: 1}})
				case "coaching":
					ctx.Coaching["s"] = append(ctx.Coaching["s"], &epochsv1.CoachingAppointment{CoachName: f[0], Weekday: number(f[2]), StartsAt: f[3], EndsAt: f[4]})
				}
			}
			pl := ctx.layoutPlan(&epochsv1.GetCoacheePlanResponse{StudentId: "s", Grid: grid, Plan: plan}, false)
			if len(pl.outside) > 0 {
				t.Errorf("under the grid: %q", pl.outside)
			}
			for id, want := range c.Rows {
				found := false
				for _, b := range pl.blocks {
					if b.fixed || b.lead != names[id] && (len(b.info) == 0 || b.info[0] != names[id]) {
						continue
					}
					found = true
					if from, to := pl.rows[b.from].row, pl.rows[b.to].row; int(from) != want[0] || int(to) != want[len(want)-1] {
						t.Errorf("%s stands in the rows %d to %d, want %v", id, from, to, want)
					}
				}
				if !found {
					t.Errorf("%s is not placed", id)
				}
			}
		})
	}
}
