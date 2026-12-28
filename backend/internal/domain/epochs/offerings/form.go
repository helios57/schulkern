package offerings

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The Modulform of an offering (wish #427; REQ-CUST-ACAD-088; UJ-02.S112, S113, E106, E107). The module is the template; a teacher or
// the school admin may give one offering another form, also with enrolments. The rules follow the form of the offering. A change that
// takes weekly hours names the students whose plan falls below its target and needs a reason (WORKLOAD_LOW, ADR-23).

// wantsOtherForm tells whether a save with this Modulform changes the one the offering has; an offering that is not there wants none.
func wantsOtherForm(ctx context.Context, db querier, offeringID string, wanted epochsv1.ModuleKind) (bool, error) {
	if !isUUID(offeringID) {
		return false, nil
	}
	var now, template string
	var chosen bool
	err := db.QueryRow(ctx, `SELECT `+modules.LivedKind+`, m.kind, o.kind_chosen FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid`, offeringID).Scan(&now, &template, &chosen)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if want := modules.Kinds[wanted]; want != "" {
		return want != now, err
	}
	return chosen && template != now, err
}

// judgeForm fills the effect of another Modulform on the weekly hours: from what to what, how many plans count them, and which of them
// fall below the target, or below the minimum when they were below the target already.
func (s *Service) judgeForm(ctx context.Context, tx pgx.Tx, now time.Time, before, after *epochsv1.Offering, plans []PlanHours, out *epochsv1.OfferingEffect) error {
	out.HoursBefore, out.HoursAfter = before.WorkloadTenths, before.WorkloadTenths
	if before.ModuleKind == after.ModuleKind || before.WorkloadTenths == after.WorkloadTenths || s.Places == nil {
		return nil
	}
	kept := people.KeptBack(ctx) // the answer names the students, but nobody kept from the caller (REQ-CUST-SAFE-012)
	plans = slices.DeleteFunc(slices.Clone(plans), func(p PlanHours) bool { return slices.Contains(kept, p.Student) })
	out.HoursAfter, out.HoursStudents = after.WorkloadTenths, int32(len(plans))
	then, err := s.Places.Hours(ctx, tx, now, before.Id)
	if err != nil {
		return err
	}
	was := map[string]PlanHours{}
	for _, p := range plans {
		was[p.Student] = p
	}
	for _, p := range then {
		if slices.Contains(kept, p.Student) {
			continue
		}
		w := was[p.Student]
		switch {
		case w.Total >= p.Target && p.Total < p.Target:
			out.Short = append(out.Short, &epochsv1.ShortPlan{Name: p.Name, TotalTenths: p.Total, TargetTenths: p.Target})
		case w.Total >= p.Minimum && p.Total < p.Minimum:
			out.Short = append(out.Short, &epochsv1.ShortPlan{Name: p.Name, TotalTenths: p.Total, TargetTenths: p.Minimum})
		}
	}
	return nil
}

// hoursText is "1,5" or "2"; 0 for a form that counts none.
func hoursText(l i18n.Locale, tenths int) string {
	text := strings.TrimSuffix(strconv.FormatFloat(float64(tenths)/10, 'f', 1, 64), ".0")
	if l == i18n.En {
		return text
	}
	return strings.ReplaceAll(text, ".", ",")
}
