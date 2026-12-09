package plans

import (
	"context"
	"sort"
	"strings"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// SearchOfferings lists the released offerings of an epoch that match the text and the filters.
func (s *Service) SearchOfferings(ctx context.Context, req *epochsv1.SearchOfferingsRequest) (*epochsv1.SearchOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := studentOf(ctx, s.pool, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	now := s.clock.Now()
	e, err := epochOf(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.SearchOfferingsResponse{Epoch: catalog.EpochProto(e, now)}
	all, err := releasedOfferings(ctx, s.pool, e.ID)
	if err != nil {
		return nil, s.done("listing the offerings", err)
	}
	if out.Plan, err = planOf(ctx, s.pool, student, e.ID); err != nil {
		return nil, s.done("reading the plan", err)
	}
	out.Total = int32(len(all))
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
				clash = append(clash, &epochsv1.Clash{EnrolmentId: h.enrolment, Title: title(h.offering)})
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
		out.Hits = append(out.Hits, &epochsv1.SearchHit{Offering: o, ClashWith: clash})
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

// overlap tells whether two offerings take one of the same windows; an offering without windows
// (no fixed time, an own time) takes none.
func overlap(a, b *epochsv1.Offering) bool {
	fa, fb := a.Fields, b.Fields
	return fa.Weekday != 0 && fa.Weekday == fb.Weekday && fa.FirstWindow > 0 && fb.FirstWindow > 0 &&
		fa.FirstWindow <= fb.LastWindow && fb.FirstWindow <= fa.LastWindow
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
