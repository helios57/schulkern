package printouts

import (
	"strconv"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// standing is the plan state of a coachee with her total against the target and the decisions that are open:
// "Eingereicht · 20,5 WS · Ziel 22–24 · 1 offen".
func (c Context) standing(x *epochsv1.Coachee) string {
	state := c.t(i18n.PrintNoPlan, nil)
	if x.GetHasPlan() {
		switch x.GetState() {
		case epochsv1.PlanState_PLAN_STATE_SUBMITTED:
			state = c.t(i18n.PrintStateSent, nil)
		case epochsv1.PlanState_PLAN_STATE_CONFIRMED:
			state = c.t(i18n.PrintStateDone, nil)
		default:
			state = c.t(i18n.PrintStateDraft, nil)
		}
	}
	s := c.t(i18n.PrintStanding, map[string]string{"state": state, "ws": c.tenths(x.GetTotalTenths()),
		"target": c.target(x.GetTargetMinTenths(), x.GetTargetMaxTenths())})
	if n := x.GetOpenDecisions(); n > 0 {
		s += " · " + c.t(i18n.PrintOpen, map[string]string{"n": strconv.Itoa(int(n))})
	}
	return s
}

// WeekOverview is the week overview (*Wochenübersicht*) of a coach for an epoch: a summary page with one row per coachee, then the
// week plan of each coachee on a page of its own (a very full week continues on another), in the order of the summary. views holds the plan of each coachee in the same order.
func WeekOverview(c Context, e catalog.Epoch, coach string, coachees []*epochsv1.Coachee, views []*epochsv1.GetCoacheePlanResponse) ([]byte, error) {
	rows := make([][]string, len(coachees))
	for i, x := range coachees {
		rows[i] = []string{x.GetName(), x.GetClassName(), c.standing(x)}
	}
	lh := c.letterhead([]pdf.Fact{
		{Label: c.t(i18n.ExportColCoach, nil), Value: coach},
		{Label: c.t(i18n.ExportFactEpoch, nil), Value: c.t(i18n.ExportEpoch, map[string]string{"n": strconv.Itoa(e.Number), "first": Day(e.First), "last": Day(e.Last)})},
		{Label: c.t(i18n.PrintFactCoachees, nil), Value: strconv.Itoa(len(coachees)) + c.searched()},
	})
	table := pdf.Table{
		Title: c.t(i18n.PrintOverviewTitle, map[string]string{"name": coach}),
		Columns: []pdf.Column{
			{Header: c.t(i18n.ExportColName, nil), Weight: 3}, {Header: c.t(i18n.ExportColClass, nil), Weight: 1.4},
			{Header: c.t(i18n.PrintColStanding, nil), Weight: 5},
		},
		Rows: rows, Letterhead: lh,
	}
	pages, err := table.Pages()
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		plan, _ := c.drawWeekPlan(e, v)
		pages = append(pages, plan...)
	}
	return compose(pages, lh), nil
}
