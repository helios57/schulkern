package plans

import (
	"context"
	"sort"
	"strings"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// SearchOfferings lists the released offerings of an epoch that match the text and the filters.
func (s *Service) SearchOfferings(ctx context.Context, req *epochsv1.SearchOfferingsRequest) (*epochsv1.SearchOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, err := readStudent(ctx, s.pool, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochOf(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.SearchOfferingsResponse{Epoch: catalog.EpochProto(e, now)}
	// The epochs of its school year, for the epoch choice (slice 2D.21).
	year, err := catalog.List(ctx, s.pool, e.YearID)
	if err != nil {
		return nil, s.done("listing the epochs", err)
	}
	for _, y := range year {
		out.Epochs = append(out.Epochs, catalog.EpochProto(y, now))
	}
	all, err := releasedOfferings(ctx, s.pool, e.ID, student, catalog.Day(now))
	if err != nil {
		return nil, s.done("listing the offerings", err)
	}
	if out.Plan, err = planOf(ctx, s.pool, s.clock.Now(), student, e.ID); err != nil {
		return nil, s.done("reading the plan", err)
	}
	out.Total = int32(len(all))
	// The Arten of the student's grid for the filter *Art* (slice 2D.11); the usage counts are the school admin's.
	gridID, _, err := studentGrid(ctx, s.pool, student, e, now)
	if err != nil {
		return nil, s.done("reading the grid", err)
	}
	if out.Types, err = kinds.List(ctx, s.pool, gridID, false); err != nil {
		return nil, s.done("listing the kinds", err)
	}
	byID := map[string]*epochsv1.Offering{}
	for _, o := range all {
		byID[o.Id] = o
	}
	// The windows of the plan, by the module that holds them.
	var held []heldChoice
	for _, en := range out.Plan.Enrolments {
		if o := byID[en.OfferingId]; o != nil {
			held = append(held, heldChoice{id: o.Id, offering: o, enrolment: en.Id})
		}
	}
	// An approved self module with a window holds it like any other choice.
	for _, m := range out.Plan.SelfModules {
		if m.State == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED && m.Fields.Weekday != 0 {
			o := selfAsOffering(m)
			held = append(held, heldChoice{id: o.Id, offering: o})
		}
	}
	_, closes := e.Window()
	subjects := map[string]bool{}
	query := strings.ToLower(strings.TrimSpace(req.GetQuery()))
	for _, o := range all {
		if o.SubjectName != "" {
			subjects[o.SubjectName] = true
		}
		f := o.Fields
		var clash []*epochsv1.Clash
		for _, h := range held {
			if h.id != o.Id && overlap(h.offering, o) {
				clash = append(clash, clashOf(h.enrolment, h.offering))
			}
		}
		switch {
		case query != "" && !matches(o, query),
			req.GetSubject() != "" && o.SubjectName != req.GetSubject(),
			req.GetWeekday() != 0 && f.Weekday != req.GetWeekday(),
			req.GetNoFixedTime() && f.Weekday != 0,
			req.GetKind() != epochsv1.ModuleKind_MODULE_KIND_UNSPECIFIED && o.ModuleKind != req.GetKind(),
			req.GetOnlyFreeWindows() && heldBySelf(held, o, len(clash)),
			req.GetOnlyWithPlaces() && f.MaxParticipants > 0 && o.Enrolled+o.Requested >= f.MaxParticipants:
			continue
		}
		hit := &epochsv1.SearchHit{Offering: o, ClashWith: clash}
		if hit.Rules, err = rulesFor(ctx, s.pool, student, o.ModuleId, e, catalog.Day(now)); err != nil {
			return nil, s.done("evaluating the rules", err)
		}
		hit.Warnings = warningsOf(hit.Rules, len(clash) > 0, !now.Before(closes))
		out.Hits = append(out.Hits, hit)
	}
	for name := range subjects {
		out.Subjects = append(out.Subjects, name)
	}
	sort.Strings(out.Subjects)
	return out, nil
}

// heldChoice is an active enrolment of the plan with its offering.
type heldChoice struct {
	id        string
	offering  *epochsv1.Offering
	enrolment string
}

// heldBySelf is true for an offering the free-windows filter hides: one of the plan's own, or one
// that clashes with it.
func heldBySelf(held []heldChoice, o *epochsv1.Offering, clashes int) bool {
	if clashes > 0 {
		return true
	}
	for _, h := range held {
		if h.id == o.Id && o.Fields.Weekday != 0 {
			return true
		}
	}
	return false
}

// overlap tells whether two offerings overlap in real time: the same weekday, and each starts before the
// other ends (a window's times or an own time; touching ends are no clash). An offering without a fixed
// time takes none.
func overlap(a, b *epochsv1.Offering) bool {
	fa, fb := a.Fields, b.Fields
	return fa.Weekday != 0 && fa.Weekday == fb.Weekday && a.StartsAt != "" && b.StartsAt != "" &&
		a.StartsAt < b.EndsAt && b.StartsAt < a.EndsAt
}

// clashOf names the choice of an enrolment that overlaps, with its real times.
func clashOf(enrolmentID string, o *epochsv1.Offering) *epochsv1.Clash {
	return &epochsv1.Clash{EnrolmentId: enrolmentID, Title: title(o), Weekday: o.Fields.Weekday, StartsAt: o.StartsAt, EndsAt: o.EndsAt}
}

// title is the module title with its group.
func title(o *epochsv1.Offering) string {
	if g := o.Fields.GroupLabel; g != "" {
		return o.ModuleTitle + " · " + g
	}
	return o.ModuleTitle
}

// matches tells whether the lower-case text occurs in the title, the group, the topic, the subject or
// a teacher's name.
func matches(o *epochsv1.Offering, query string) bool {
	hay := append([]string{o.ModuleTitle, o.Fields.GroupLabel, o.Fields.Topic, o.SubjectName}, o.TeacherNames...)
	return strings.Contains(strings.ToLower(strings.Join(hay, "\n")), query)
}
