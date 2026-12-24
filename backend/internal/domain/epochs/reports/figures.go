package reports

import (
	"cmp"
	"slices"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The figures of the reports (DATA-MODEL §4, *Figures*): this file is the one place that computes them, for the screen, the PDFs and the
// statistics.

// sum adds up counted modules. A module without weekly hours counts as a module; when there are modules and none has hours, the figures
// are those of the modules.
func sum(list []module) *epochsv1.ReportFigures {
	f := &epochsv1.ReportFigures{Modules: int32(len(list))}
	for _, m := range list {
		f.EnrolledTenths += m.tenths
		switch {
		case m.completed():
			f.CompletedModules++
			f.CompletedTenths += m.tenths
		case m.open():
			f.OpenModules++
			f.OpenTenths += m.tenths
		default:
			f.NotCompletedModules++
			f.NotCompletedTenths += m.tenths
		}
	}
	finish(f)
	return f
}

// finish sets what follows from the sums: the basis and the percentage.
func finish(f *epochsv1.ReportFigures) {
	f.ByModules = f.Modules > 0 && f.EnrolledTenths == 0
	f.Percent = percentOf(f.CompletedTenths, f.EnrolledTenths)
	if f.ByModules {
		f.Percent = percentOf(f.CompletedModules, f.Modules)
	}
}

// percentOf is a share as a whole percent, rounded half up; 0 of nothing.
func percentOf(part, whole int32) int32 {
	if whole == 0 {
		return 0
	}
	return (200*part + whole) / (2 * whole)
}

// bySubject are the sums by subject: the largest first (by hours, or by modules when the list has none), then the modules without a
// subject and the self modules.
func bySubject(list []module) []*epochsv1.SubjectFigures {
	groups := map[string][]module{}
	const none, self = "\x00none", "\x00self"
	for _, m := range list {
		key := m.subject
		switch {
		case m.self():
			key = self
		case key == "":
			key = none
		}
		groups[key] = append(groups[key], m)
	}
	out := make([]*epochsv1.SubjectFigures, 0, len(groups))
	for key, ms := range groups {
		s := &epochsv1.SubjectFigures{Group: epochsv1.SubjectGroup_SUBJECT_GROUP_SUBJECT, Name: key, Figures: sum(ms), Colour: ms[0].colour}
		switch key {
		case none:
			s.Group, s.Name = epochsv1.SubjectGroup_SUBJECT_GROUP_NONE, ""
		case self:
			s.Group, s.Name = epochsv1.SubjectGroup_SUBJECT_GROUP_SELF, ""
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b *epochsv1.SubjectFigures) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(b.Figures.EnrolledTenths, a.Figures.EnrolledTenths),
			cmp.Compare(b.Figures.Modules, a.Figures.Modules), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// stateOf is how far an epoch is for a student with this many modules.
func (f *facts) stateOf(e catalog.Epoch, modules int) epochsv1.ReportState {
	switch today := catalog.Day(f.now); {
	case today.After(e.Last):
		return epochsv1.ReportState_REPORT_STATE_ENDED
	case !today.Before(e.First):
		return epochsv1.ReportState_REPORT_STATE_RUNNING
	case modules > 0:
		return epochsv1.ReportState_REPORT_STATE_PLANNED
	}
	return epochsv1.ReportState_REPORT_STATE_EMPTY
}

// judge compares the figures of an epoch with its target: nil when modules are counted or nothing is planned yet; not judged while the
// epoch runs; before it starts the plan is compared.
func judge(state epochsv1.ReportState, f *epochsv1.ReportFigures, t plans.Target) *epochsv1.ReportTarget {
	if f.ByModules || state == epochsv1.ReportState_REPORT_STATE_EMPTY {
		return nil
	}
	out := &epochsv1.ReportTarget{MinTenths: t.Min, MaxTenths: t.Max, Individual: t.Individual, Standing: epochsv1.TargetStanding_TARGET_STANDING_OPEN}
	have := f.CompletedTenths
	switch state {
	case epochsv1.ReportState_REPORT_STATE_RUNNING:
		return out
	case epochsv1.ReportState_REPORT_STATE_PLANNED:
		have = f.EnrolledTenths
	}
	out.Standing = epochsv1.TargetStanding_TARGET_STANDING_REACHED
	if have < t.Min {
		out.Standing, out.MissingTenths = epochsv1.TargetStanding_TARGET_STANDING_UNDER, t.Min-have
	}
	return out
}
