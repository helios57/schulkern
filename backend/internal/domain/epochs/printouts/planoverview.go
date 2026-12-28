package printouts

import (
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// PlanOverview is the week of a student as the overview of many children shows it (wish #457; REQ-CUST-ACAD-091): the same blocks in the same windows as
// her printed week plan, a line for each day, and beside them the self modules that wait. week are the half-days she is at school, parts is the school's day, free tells whether she
// is free at the time of a window (the one definition is the caller's: plans.takenBy).
func (c Context) PlanOverview(v *epochsv1.GetCoacheePlanResponse, week halfdays.Period, parts settings.Parts, free func(*epochsv1.GridWindow) bool) *epochsv1.PlanOverviewWeek {
	pl := c.layoutPlan(v, true)
	out := &epochsv1.PlanOverviewWeek{Unplaced: pl.untimed}
	at := map[[2]int]*epochsv1.GridWindow{}
	for _, w := range pl.windows {
		at[[2]int{int(w.Weekday), pl.rowOf(w)}] = w
	}
	morning := true
	for i := range pl.rows {
		var column *epochsv1.PlanOverviewColumn
		first, numbers := "", []int32{}
		for wd := 1; wd <= 5; wd++ {
			if w := at[[2]int{wd, i}]; w != nil {
				if column == nil {
					column, first = &epochsv1.PlanOverviewColumn{Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt}, w.StartsAt
				}
				first, numbers = min(first, w.StartsAt), append(numbers, w.Number)
			}
		}
		if column != nil {
			column.Number = windowNumber(numbers)
		}
		out.Columns = append(out.Columns, column)
		if morning = morning && halfdays.BeforeNoon(first, parts.Noon); morning {
			out.Morning++
		}
	}
	for wd := 1; wd <= 5; wd++ {
		day := &epochsv1.PlanOverviewDay{Weekday: int32(wd)}
		for i, column := range out.Columns {
			cell := &epochsv1.PlanOverviewCell{}
			day.Cells = append(day.Cells, cell)
			w := at[[2]int{wd, i}]
			if w == nil {
				continue
			}
			cell.Window = true
			if w.StartsAt != column.StartsAt || w.EndsAt != column.EndsAt {
				cell.StartsAt, cell.EndsAt = w.StartsAt, w.EndsAt
			}
			if w.Fixed {
				cell.FixedLabel = w.Label
			}
			cell.Absent = week.Away(wd, w.StartsAt, w.EndsAt, parts.Noon, parts.From, parts.Until)
			cell.Free = w.Position > 0 && !w.Fixed && !cell.Absent && free(w)
			for _, b := range pl.blocks {
				if b.weekday != wd || b.entry == nil || i < b.from || b.to < i {
					continue
				}
				entry := proto.Clone(b.entry).(*epochsv1.PlanOverviewEntry)
				// In a window of the grid only another time says something; an extra window is there for this time.
				if w.Position > 0 && entry.StartsAt == w.StartsAt && entry.EndsAt == w.EndsAt {
					entry.StartsAt, entry.EndsAt = "", ""
				}
				cell.Entries = append(cell.Entries, entry)
			}
		}
		out.Days = append(out.Days, day)
	}
	return out
}

// WeekPlans are the week plans of several students for an epoch in one file, each as WeekPlan draws it, with its own page numbers.
func WeekPlans(c Context, e catalog.Epoch, views []*epochsv1.GetCoacheePlanResponse) []byte {
	var all []*pdf.Page
	for _, v := range views {
		pages, lh := c.drawWeekPlan(e, v)
		for i, p := range pages {
			p.Footer(lh, i+1, len(pages))
		}
		all = append(all, pages...)
	}
	return pdf.Compose(all)
}
