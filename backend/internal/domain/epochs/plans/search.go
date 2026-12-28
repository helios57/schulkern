package plans

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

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
	student, canAct, _, err := studentFor(ctx, s.pool, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochOf(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.SearchOfferingsResponse{Epoch: catalog.EpochProto(e, now), CanAct: canAct}
	if out.EnrolledBy, err = enrolledByOf(ctx, s.pool, now, student); err != nil {
		return nil, s.done("reading who enrols", err)
	}
	if out.CoachUserId, err = coachOf(ctx, s.pool, student, now); err != nil {
		return nil, s.done("reading the coach", err)
	}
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
	markOtherGrid(all, gridID)
	if out.Types, err = kinds.List(ctx, s.pool, gridID, false); err != nil {
		return nil, s.done("listing the kinds", err)
	}
	byID := map[string]*epochsv1.Offering{}
	for _, o := range all {
		byID[o.Id] = o
	}
	tm, err := loadTravel(ctx, s.pool, e.ID)
	if err != nil {
		return nil, s.done("reading the travel times", err)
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
	var found []string
	query := strings.ToLower(strings.TrimSpace(req.GetQuery()))
	for _, o := range all {
		if o.SubjectName != "" {
			subjects[o.SubjectName] = true
		}
		f := o.Fields
		var clash []*epochsv1.Clash
		for _, h := range held {
			if h.id != o.Id && tm.overlap(h.offering, o) {
				clash = append(clash, clashOf(h.enrolment, h.offering, o, !now.Before(closes)))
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
		out.Hits = append(out.Hits, hit)
		found = append(found, o.ModuleId)
	}
	rules, err := rulesForEach(ctx, s.pool, student, found, e, catalog.Day(now))
	if err != nil {
		return nil, s.done("evaluating the rules", err)
	}
	for _, hit := range out.Hits {
		hit.Rules = rules[hit.Offering.ModuleId]
		hit.Warnings = warningsOf(hit.Rules, anyStays(hit.ClashWith), !now.Before(closes))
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

// travelMap holds the sites of an epoch's offerings and the travel minutes between the sites (slice 2E.9); it is empty while no pair of
// sites has a time, and then overlap decides alone.
type travelMap struct {
	site    map[string]string
	minutes map[[2]string]int
}

// loadTravel reads the travel times and, when there are any, the site of each offering of the epoch.
func loadTravel(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, epochID string) (travelMap, error) {
	t := travelMap{}
	rows, err := db.Query(ctx, `SELECT site_a::text, site_b::text, minutes FROM site_travel`)
	if err != nil {
		return t, err
	}
	for rows.Next() {
		var a, b string
		var n int
		if err := rows.Scan(&a, &b, &n); err != nil {
			return t, err
		}
		if t.minutes == nil {
			t.minutes = map[[2]string]int{}
		}
		t.minutes[[2]string{a, b}] = n
	}
	if err := rows.Err(); err != nil || t.minutes == nil {
		return t, err
	}
	rows, err = db.Query(ctx, `SELECT offering_id::text, coalesce(offering_site_id(grid_id, room_id)::text, '') FROM module_offerings WHERE epoch_id = $1::uuid`, epochID)
	if err != nil {
		return t, err
	}
	t.site = map[string]string{}
	for rows.Next() {
		var id, site string
		if err := rows.Scan(&id, &site); err != nil {
			return t, err
		}
		t.site[id] = site
	}
	return t, rows.Err()
}

// overlap is overlap, and also true for two offerings at different sites whose gap on that day is shorter than the travel time
// between the sites.
func (t travelMap) overlap(a, b *epochsv1.Offering) bool {
	if overlap(a, b) {
		return true
	}
	fa, fb := a.Fields, b.Fields
	sa, sb := t.site[a.Id], t.site[b.Id]
	if t.minutes == nil || sa == "" || sb == "" || sa == sb || fa.Weekday == 0 || fa.Weekday != fb.Weekday || a.StartsAt == "" || b.StartsAt == "" {
		return false
	}
	need := t.minutes[[2]string{min(sa, sb), max(sa, sb)}]
	gap := max(minutesOf(b.StartsAt)-minutesOf(a.EndsAt), minutesOf(a.StartsAt)-minutesOf(b.EndsAt))
	return need > 0 && gap < need
}

// clashOf names the choice of an enrolment that overlaps the offering of the pick, with its real times, and whether the pick takes it
// out (the rule of enrolOne).
func clashOf(enrolmentID string, o, pick *epochsv1.Offering, closed bool) *epochsv1.Clash {
	f, p := o.Fields, pick.Fields
	goes := enrolmentID != "" && !closed && !o.GetSeries().GetWholeYear() && !pick.GetSeries().GetWholeYear() && f.GridId == p.GridId &&
		p.LastWindow > p.FirstWindow && f.FirstWindow > p.FirstWindow && f.LastWindow <= p.LastWindow
	return &epochsv1.Clash{EnrolmentId: enrolmentID, Title: title(o), Weekday: f.Weekday, StartsAt: o.StartsAt, EndsAt: o.EndsAt, Goes: goes}
}

// anyStays tells whether a pick clashes with a choice that stays.
func anyStays(with []*epochsv1.Clash) bool {
	return slices.ContainsFunc(with, func(c *epochsv1.Clash) bool { return !c.Goes })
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
