package plans

// The overview of the week plans (wish #457; REQ-CUST-ACAD-091; UJ-16.S81 to S84, E81, E82): the weeks of many children below each other, and the
// same plans as one PDF. A week is laid out as the printed week plan (printouts.PlanOverview), so the two never differ, and the plans of all children are
// read together: the number of queries does not grow with them.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// PlanOverviewEventType is the live event of a changed setting (scope school).
const PlanOverviewEventType = "schulkern.epochs.v1.PlanOverviewLevelsChanged"

// PlanOverviewAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school): "<level>: true" or "<level>: false".
const PlanOverviewAuditField = "epoch_plan_overview"

const (
	// overviewPiece is how many children one message of the overview holds: a full week is about 3 KB, the limit of a message 256 KiB.
	overviewPiece = 25
	// maxWeekPlans is the most children a request names.
	maxWeekPlans = 1000
)

// PlanOverviewService implements PlanOverviewService on the feature's plans.
type PlanOverviewService struct {
	epochsv1.UnimplementedPlanOverviewServiceServer
	s *Service
}

// NewPlanOverviewService returns the service.
func NewPlanOverviewService(s *Service) *PlanOverviewService { return &PlanOverviewService{s: s} }

// currentEpoch is the epoch with the ID, without one the epoch that runs today, else the one being planned.
func (o *PlanOverviewService) currentEpoch(ctx context.Context, now time.Time, id string) (catalog.Epoch, error) {
	e, err := epochByID(ctx, o.s.pool, now, id)
	if err != nil || id != "" {
		return e, err
	}
	year, err := catalog.List(ctx, o.s.pool, e.YearID)
	if err != nil {
		return e, err
	}
	today := catalog.Day(now)
	for _, x := range year {
		if !today.Before(x.First) && !today.After(x.Last) {
			return x, nil
		}
	}
	return e, nil
}

// group are the children the caller reads together.
type group struct {
	list []people.ListedStudent
	// coaches: the caller is the coach of one of them herself.
	coaches bool
}

// group finds the children of the school whose plans the caller reads in the overview, by last name: those enrolled today, in the summer those of the
// epoch's year. The office reads all, a teacher those of each site and level where she acts as a coach today: her work decides, not
// where she says she works. A child who is kept from her is not there (keptFrom).
func (o *PlanOverviewService) group(ctx context.Context, p session.Principal, now time.Time, e catalog.Epoch) (group, error) {
	s, today := o.s, catalog.Day(now)
	var out group
	day, err := NewCoachService(s).readingDay(ctx, now, e)
	if err != nil {
		return out, err
	}
	// Between two school years nobody is enrolled today: the children of an epoch to come are those of its first day.
	if in, err := catalog.SchoolDay(ctx, s.pool, day); err != nil {
		return out, err
	} else if !in.Equal(day) {
		day = e.First
	}
	list, err := people.EnrolledStudents(ctx, s.pool, day)
	if err != nil {
		return out, err
	}
	kept, err := s.keptFrom(ctx, p, today)
	if err != nil {
		return out, err
	}
	rel, err := people.CoachRelationsAt(ctx, s.pool, day, today, p.UserID)
	if err != nil {
		return out, err
	}
	type place struct{ site, level string }
	mine := map[place]bool{}
	for _, st := range list {
		if rel.CoachOf(st.ID) {
			mine[place{st.SiteID, st.LevelID}] = true
		}
	}
	for _, st := range list {
		if (p.Roles&authz.Office != 0 || mine[place{st.SiteID, st.LevelID}]) && !kept(st.ID) {
			out.list = append(out.list, st)
			out.coaches = out.coaches || st.CoachID == p.UserID
		}
	}
	return out, nil
}

// checkChoice refuses an ID that is no UUID.
func checkChoice(c *epochsv1.PlanOverviewChoice) error {
	for _, id := range []string{c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId(), c.GetClassId()} {
		if id != "" && !isUUID(id) {
			return status.Error(codes.InvalidArgument, "choice")
		}
	}
	return nil
}

// kept is what the caller chose last; ok is false before the first choice.
func (o *PlanOverviewService) kept(ctx context.Context, userID string) (c *epochsv1.PlanOverviewChoice, ok bool, err error) {
	rows, err := o.s.pool.Query(ctx, `SELECT coalesce(site_id::text, ''), coalesce(level_id::text, ''), coalesce(coach_user_id::text, ''), coalesce(class_id::text, '')
		FROM plan_overview_choices WHERE user_id = $1::uuid`, userID)
	if err != nil {
		return nil, false, err
	}
	c = &epochsv1.PlanOverviewChoice{}
	_, err = pgx.ForEachRow(rows, []any{&c.SiteId, &c.LevelId, &c.CoachUserId, &c.ClassId}, func() error { ok = true; return nil })
	return c, ok, err
}

// narrow applies the choice, part after part, to the children and says after each part what the next one can be. A part that fits nobody is all.
func (o *PlanOverviewService) narrow(ctx context.Context, list []people.ListedStudent, want *epochsv1.PlanOverviewChoice, head *epochsv1.PlanOverviewHead) ([]people.ListedStudent, error) {
	sites, err := people.Sites(ctx, o.s.pool)
	if err != nil {
		return nil, err
	}
	levels, err := settings.ReadLevels(ctx, o.s.pool)
	if err != nil {
		return nil, err
	}
	head.Choice = &epochsv1.PlanOverviewChoice{}
	has := func(of func(people.ListedStudent) string) map[string]bool {
		out := map[string]bool{}
		for _, st := range list {
			out[of(st)] = true
		}
		delete(out, "")
		return out
	}
	pick := func(id string, there map[string]bool, chosen *string, of func(people.ListedStudent) string) {
		if there[id] {
			*chosen = id
			list = slices.DeleteFunc(slices.Clone(list), func(st people.ListedStudent) bool { return of(st) != id })
		}
	}
	site := func(st people.ListedStudent) string { return st.SiteID }
	there := has(site)
	for _, x := range sites {
		if there[x.ID] {
			head.Sites = append(head.Sites, &epochsv1.PlanOverviewOption{Id: x.ID, Name: x.Name})
		}
	}
	pick(want.GetSiteId(), there, &head.Choice.SiteId, site)
	level := func(st people.ListedStudent) string { return st.LevelID }
	there = has(level)
	for _, x := range levels {
		if there[x.ID] {
			head.Levels = append(head.Levels, &epochsv1.PlanOverviewOption{Id: x.ID, Name: x.Name})
		}
	}
	pick(want.GetLevelId(), there, &head.Choice.LevelId, level)
	coach := func(st people.ListedStudent) string { return st.CoachID }
	class := func(st people.ListedStudent) string { return st.ClassID }
	// The coaches and the classes in the order of their names.
	options := func(of, name func(people.ListedStudent) string) []*epochsv1.PlanOverviewOption {
		var out []*epochsv1.PlanOverviewOption
		seen := map[string]bool{"": true}
		for _, st := range list {
			if id := of(st); !seen[id] {
				seen[id] = true
				out = append(out, &epochsv1.PlanOverviewOption{Id: id, Name: name(st)})
			}
		}
		slices.SortFunc(out, func(a, b *epochsv1.PlanOverviewOption) int { return people.Naturally(a.Name, b.Name) })
		return out
	}
	head.Coaches = options(coach, func(st people.ListedStudent) string { return st.CoachName })
	pick(want.GetCoachUserId(), has(coach), &head.Choice.CoachUserId, coach)
	head.Classes = options(class, func(st people.ListedStudent) string { return st.ClassName })
	pick(want.GetClassId(), has(class), &head.Choice.ClassId, class)
	return list, nil
}

// GetPlanOverview reads the weeks of the children. See the contract in plan_overview.proto.
func (o *PlanOverviewService) GetPlanOverview(req *epochsv1.GetPlanOverviewRequest, stream grpc.ServerStreamingServer[epochsv1.GetPlanOverviewResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	if err := checkChoice(req.GetChoice()); err != nil {
		return err
	}
	if ids := req.GetStudentIds(); len(ids) > maxWeekPlans || slices.ContainsFunc(ids, func(id string) bool { return !isUUID(id) }) {
		return status.Error(codes.InvalidArgument, "student_ids")
	}
	head, children, err := o.overview(ctx, p, req)
	if err != nil {
		return o.s.done("reading the week plans", err)
	}
	for {
		n := min(overviewPiece, len(children))
		if err := stream.Send(&epochsv1.GetPlanOverviewResponse{Head: head, Children: children[:n]}); err != nil {
			return err
		}
		if head, children = nil, children[n:]; len(children) == 0 {
			return nil
		}
	}
}

func (o *PlanOverviewService) overview(ctx context.Context, p session.Principal, req *epochsv1.GetPlanOverviewRequest) (*epochsv1.PlanOverviewHead, []*epochsv1.PlanOverviewChild, error) {
	s, now := o.s, o.s.clock.Now()
	e, err := o.currentEpoch(ctx, now, req.GetEpochId())
	if err != nil {
		return nil, nil, err
	}
	g, err := o.group(ctx, p, now, e)
	if err != nil {
		return nil, nil, err
	}
	head := &epochsv1.PlanOverviewHead{Epoch: catalog.EpochProto(e, now), Readable: int32(len(g.list))}
	if head.Epochs, err = epochChoices(ctx, s.pool, now); err != nil {
		return nil, nil, err
	}
	if g.coaches {
		head.OwnCoachId = p.UserID
	}
	want := req.GetChoice()
	if want == nil {
		var ok bool
		if want, ok, err = o.kept(ctx, p.UserID); err != nil {
			return nil, nil, err
		} else if !ok {
			want.CoachUserId = head.OwnCoachId
		}
	}
	list, err := o.narrow(ctx, g.list, want, head)
	if err != nil {
		return nil, nil, err
	}
	if ids := req.GetStudentIds(); len(ids) > 0 {
		list = slices.DeleteFunc(slices.Clone(list), func(st people.ListedStudent) bool { return !slices.Contains(ids, st.ID) })
	}
	on, err := overviewLevels(ctx, s.pool)
	if err != nil {
		return nil, nil, err
	}
	var shown []people.ListedStudent
	for _, l := range on {
		if !l.Enabled && slices.ContainsFunc(list, func(st people.ListedStudent) bool { return st.LevelID == l.LevelId }) {
			head.WithoutOverview = append(head.WithoutOverview, l.Name)
		}
	}
	for _, st := range list {
		if slices.ContainsFunc(on, func(l *epochsv1.PlanOverviewLevel) bool { return l.Enabled && l.LevelId == st.LevelID }) {
			shown = append(shown, st)
		}
	}
	weeks, err := o.weeks(ctx, p, now, e, shown)
	if err != nil {
		return nil, nil, err
	}
	names := people.ShortNames(g.list)
	children := make([]*epochsv1.PlanOverviewChild, len(list))
	for i, st := range list {
		children[i] = &epochsv1.PlanOverviewChild{StudentId: st.ID, Name: names[st.ID], CoachName: st.CoachName, ClassName: st.ClassName, Week: weeks[st.ID]}
	}
	return head, children, nil
}

// weeks lays out the weeks of the students, by student.
func (o *PlanOverviewService) weeks(ctx context.Context, p session.Principal, now time.Time, e catalog.Epoch, list []people.ListedStudent) (map[string]*epochsv1.PlanOverviewWeek, error) {
	if len(list) == 0 {
		return nil, nil
	}
	s := o.s
	views, coaching, err := planViews(ctx, s.pool, now, e, list)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, st := range list {
		ids[i] = st.ID
	}
	// The half-days of today, of an epoch to come those of its first day, of a past one those of its last.
	day := epochDay(e, now)
	known, err := s.halfDays.Attended(ctx, s.pool, ids, day, day.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	var tag string
	if err := s.pool.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&tag); err != nil {
		return nil, err
	}
	taken, err := takenBy(ctx, s.pool, e, ids)
	if err != nil {
		return nil, err
	}
	noon, err := settings.ReadNoon(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	pc := printouts.Context{Locale: i18n.Parse(tag), Coaching: coaching}
	out := map[string]*epochsv1.PlanOverviewWeek{}
	for _, v := range views {
		attends := halfdays.All
		if periods := known[v.StudentId]; len(periods) > 0 {
			attends = periods[0].Attends
		}
		out[v.StudentId] = pc.PlanOverview(v, attends, noon, func(w *epochsv1.GridWindow) bool {
			_, free := freeIn(w, taken[v.StudentId])
			return free
		})
	}
	return out, nil
}

// planViews are the week plans of several students as planView reads one, with what the printed plan and the overview draw: the offerings are only
// those a student holds, and a plan that is not saved, or whose target may be stale, has no target yet (settleTargets).
func planViews(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, list []people.ListedStudent) ([]*epochsv1.GetCoacheePlanResponse, map[string][]*epochsv1.CoachingAppointment, error) {
	ids := make([]string, len(list))
	for i, st := range list {
		ids[i] = st.ID
	}
	names, err := namesIn(ctx, db, e, ids...)
	if err != nil {
		return nil, nil, err
	}
	plans, err := plansOf(ctx, db, now, ids, e.ID)
	if err != nil {
		return nil, nil, err
	}
	coaching, err := coachingCards(ctx, db, e, ids)
	if err != nil {
		return nil, nil, err
	}
	// A student sees every offering she is enrolled in, whatever its grid (student_sees_offering).
	held, err := listReleased(ctx, db, e.ID, `o.offering_id IN (SELECT en.offering_id FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.epoch_id = $1::uuid AND pl.student_id = ANY($2::uuid[]) AND en.status NOT IN ('CANCELLED', 'REJECTED'))`, ids)
	if err != nil {
		return nil, nil, err
	}
	offering := map[string]*epochsv1.Offering{}
	for _, x := range held {
		offering[x.Id] = x
	}
	type grid struct {
		id, name string
		windows  []*epochsv1.GridWindow
	}
	of, grids := map[string]string{}, map[string]*grid{}
	rows, err := db.Query(ctx, `SELECT s.id::text, g.time_grid_id::text, g.name FROM (SELECT id, student_grid_in_epoch(id, $2::uuid, $3::date) AS grid
		FROM unnest($1::uuid[]) id) s JOIN time_grids g ON g.time_grid_id = s.grid`, ids, e.ID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, nil, err
	}
	var student string
	var g grid
	if _, err := pgx.ForEachRow(rows, []any{&student, &g.id, &g.name}, func() error {
		of[student] = g.id
		if grids[g.id] == nil {
			grids[g.id] = &grid{id: g.id, name: g.name}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for _, x := range grids {
		if x.windows, err = windowsOfGrid(ctx, db, x.id); err != nil {
			return nil, nil, err
		}
	}
	epoch := catalog.EpochProto(e, now)
	out := make([]*epochsv1.GetCoacheePlanResponse, 0, len(list))
	for _, st := range list {
		g := grids[of[st.ID]]
		if g == nil {
			g = &grid{}
		}
		v := &epochsv1.GetCoacheePlanResponse{StudentId: st.ID, Name: names[st.ID].name, FirstName: names[st.ID].first, ClassName: names[st.ID].class,
			CoachName: st.CoachName, Plan: plans[st.ID], Grid: &epochsv1.GetWeekGridResponse{StudentId: st.ID, Epoch: epoch, GridId: g.id, GridName: g.name}}
		// Each week numbers the lines of its windows and places the offerings of other grids for itself.
		for _, w := range g.windows {
			v.Grid.Windows = append(v.Grid.Windows, proto.Clone(w).(*epochsv1.GridWindow))
		}
		for _, en := range v.Plan.Enrolments {
			if x := offering[en.OfferingId]; x != nil {
				v.Grid.Offerings = append(v.Grid.Offerings, proto.Clone(x).(*epochsv1.Offering))
			}
		}
		markOtherGrid(v.Grid.Offerings, g.id)
		placeByGrid(v.Grid.Offerings, g.id)
		v.Grid.ExtraWindows = extraWindows(v.Grid.Windows, timesOf(v.Grid.Offerings, v.Plan.SelfModules, coaching[st.ID]))
		v.HasPlan = len(v.Plan.Enrolments) > 0
		out = append(out, v)
	}
	return out, coaching, nil
}

// settleTargets gives the plans that are not saved the target a new plan would get, as planOf does for one.
func settleTargets(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, views []*epochsv1.GetCoacheePlanResponse) error {
	var ids []string
	for _, v := range views {
		if v.Plan.Id == "" {
			ids = append(ids, v.StudentId)
		}
	}
	rows, err := db.Query(ctx, `SELECT id::text, coalesce(student_level_in_epoch(id, $2::uuid, $3::date)::text, '') FROM unnest($1::uuid[]) id`,
		ids, e.ID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	levels := map[string]string{}
	var id, level string
	if _, err := pgx.ForEachRow(rows, []any{&id, &level}, func() error { levels[id] = level; return nil }); err != nil {
		return err
	}
	targets, err := TargetsWithoutPlan(ctx, db, e.ID, levels)
	for _, v := range views {
		if t, ok := targets[v.StudentId]; ok {
			v.Plan.TargetMinTenths, v.Plan.TargetMaxTenths, v.Plan.TargetIndividual = t.Min, t.Max, t.Individual
		}
	}
	return err
}

// ExportWeekPlans prints the week plans of the students as one PDF. See the contract in plan_overview.proto.
func (o *PlanOverviewService) ExportWeekPlans(req *epochsv1.ExportWeekPlansRequest, stream grpc.ServerStreamingServer[epochsv1.ExportWeekPlansResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	ids := req.GetStudentIds()
	if len(ids) == 0 || len(ids) > maxWeekPlans || slices.ContainsFunc(ids, func(id string) bool { return !isUUID(id) }) {
		return status.Error(codes.InvalidArgument, "student_ids")
	}
	name, data, n, err := o.weekPlans(ctx, p, req.GetEpochId(), ids)
	if err != nil {
		return o.s.done("printing the week plans", err)
	}
	for piece := range slices.Chunk(data, maxPDF) {
		if err := stream.Send(&epochsv1.ExportWeekPlansResponse{File: &epochsv1.ExportFile{FileName: name, ContentType: "application/pdf", Data: piece, Rows: int32(n)}}); err != nil {
			return err
		}
	}
	return nil
}

func (o *PlanOverviewService) weekPlans(ctx context.Context, p session.Principal, epochID string, ids []string) (name string, data []byte, n int, err error) {
	s, now := o.s, o.s.clock.Now()
	e, err := o.currentEpoch(ctx, now, epochID)
	if err != nil {
		return "", nil, 0, err
	}
	g, err := o.group(ctx, p, now, e)
	if err != nil {
		return "", nil, 0, err
	}
	at := map[string]people.ListedStudent{}
	for _, st := range g.list {
		at[st.ID] = st
	}
	var list []people.ListedStudent
	for _, id := range ids {
		if st, ok := at[id]; ok {
			list = append(list, st)
			delete(at, id)
		}
	}
	if len(list) == 0 {
		return "", nil, 0, status.Error(codes.PermissionDenied, "student")
	}
	views, coaching, err := planViews(ctx, s.pool, now, e, list)
	if err != nil {
		return "", nil, 0, err
	}
	if err := settleTargets(ctx, s.pool, now, e, views); err != nil {
		return "", nil, 0, err
	}
	pc, err := printouts.LoadContext(ctx, s.pool, p.UserID, now)
	if err != nil {
		return "", nil, 0, err
	}
	if pc.Completions, err = completionStates(ctx, s.pool, now, e, views...); err != nil {
		return "", nil, 0, err
	}
	pc.Coaching = coaching
	printed := make([]string, len(list))
	for i, st := range list {
		printed[i] = st.ID
	}
	if pc.Texts, pc.Week, err = s.printedTexts(ctx, p, now, e, nil, printed...); err != nil {
		return "", nil, 0, err
	}
	return "wochenplaene-epoche-" + strconv.Itoa(e.Number) + ".pdf", printouts.WeekPlans(pc, e, views), len(list), nil
}

// SavePlanOverviewChoice keeps the caller's choice. See the contract in plan_overview.proto.
func (o *PlanOverviewService) SavePlanOverviewChoice(ctx context.Context, req *epochsv1.SavePlanOverviewChoiceRequest) (*epochsv1.SavePlanOverviewChoiceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	c := req.GetChoice()
	if err := checkChoice(c); err != nil {
		return nil, err
	}
	out := &epochsv1.SavePlanOverviewChoiceResponse{}
	err = o.s.command(ctx, p, req.GetIdempotencyKey(), "SavePlanOverviewChoice", out, func(tx pgx.Tx, now time.Time) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO plan_overview_choices (user_id, site_id, level_id, coach_user_id, class_id, updated_at)
			SELECT $1::uuid, s, l, u, c, $6 FROM (SELECT NULLIF($2, '')::uuid s, NULLIF($3, '')::uuid l, NULLIF($4, '')::uuid u, NULLIF($5, '')::uuid c) x
			WHERE (s IS NULL OR EXISTS (SELECT 1 FROM sites WHERE site_id = s)) AND (l IS NULL OR EXISTS (SELECT 1 FROM school_levels WHERE level_id = l))
			  AND (u IS NULL OR EXISTS (SELECT 1 FROM users WHERE user_id = u)) AND (c IS NULL OR EXISTS (SELECT 1 FROM classes WHERE class_id = c))
			ON CONFLICT (user_id) DO UPDATE SET site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id, coach_user_id = EXCLUDED.coach_user_id,
			       class_id = EXCLUDED.class_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId(), c.GetClassId(), now)
		if err == nil && tag.RowsAffected() == 0 {
			return status.Error(codes.NotFound, "choice")
		}
		return err
	})
	if err != nil {
		return nil, o.s.done("keeping a choice", err)
	}
	return out, nil
}

// overviewLevels is every level in the order of its grades with whether it has the overview.
func overviewLevels(ctx context.Context, db catalog.DB) ([]*epochsv1.PlanOverviewLevel, error) {
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, err
	}
	on, err := stringsOf(ctx, db, `SELECT level_id::text FROM plan_overview_levels WHERE enabled`)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.PlanOverviewLevel, 0, len(levels))
	for _, l := range levels {
		out = append(out, &epochsv1.PlanOverviewLevel{LevelId: l.ID, Name: l.Name, Enabled: slices.Contains(on, l.ID)})
	}
	return out, nil
}

// ListPlanOverviewLevels lists the levels with their setting (the school admin, authz). See the contract in plan_overview.proto.
func (o *PlanOverviewService) ListPlanOverviewLevels(ctx context.Context, _ *epochsv1.ListPlanOverviewLevelsRequest) (*epochsv1.ListPlanOverviewLevelsResponse, error) {
	levels, err := overviewLevels(ctx, o.s.pool)
	if err != nil {
		return nil, o.s.done("listing the levels with the overview", err)
	}
	return &epochsv1.ListPlanOverviewLevelsResponse{Levels: levels}, nil
}

// SavePlanOverviewLevel changes the setting of a level (the school admin, authz). See the contract in plan_overview.proto.
func (o *PlanOverviewService) SavePlanOverviewLevel(ctx context.Context, req *epochsv1.SavePlanOverviewLevelRequest) (*epochsv1.SavePlanOverviewLevelResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetLevelId()) {
		return nil, status.Error(codes.InvalidArgument, "level_id")
	}
	out := &epochsv1.SavePlanOverviewLevelResponse{}
	err = o.s.command(ctx, p, req.GetIdempotencyKey(), "SavePlanOverviewLevel", out, func(tx pgx.Tx, now time.Time) error {
		// Two saves run one after the other, so the audit row names the true value before.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('plan_overview_levels'))`); err != nil {
			return err
		}
		if out.Levels, err = overviewLevels(ctx, tx); err != nil {
			return err
		}
		at := slices.IndexFunc(out.Levels, func(l *epochsv1.PlanOverviewLevel) bool { return l.LevelId == strings.ToLower(req.GetLevelId()) })
		if at < 0 {
			return status.Error(codes.NotFound, "level")
		}
		l := out.Levels[at]
		if l.Enabled == req.GetEnabled() {
			return nil
		}
		text := func(on bool) string { return l.Name + ": " + strconv.FormatBool(on) }
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: PlanOverviewAuditField, Before: text(l.Enabled), After: text(!l.Enabled)}); err != nil {
			return err
		}
		l.Enabled = !l.Enabled
		if err := SetPlanOverview(ctx, tx, now, p.UserID, l.LevelId, l.Enabled); err != nil {
			return err
		}
		// A message without fields always marshals.
		payload, _ := proto.Marshal(&epochsv1.PlanOverviewLevelsChanged{})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: PlanOverviewEventType,
			EntityID: audit.SchoolID, RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, o.s.done("saving the levels with the overview", err)
	}
	return out, nil
}

// SetPlanOverview writes whether a level has the overview, by a person or "" for the demo's seed.
func SetPlanOverview(ctx context.Context, tx pgx.Tx, now time.Time, by, level string, enabled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO plan_overview_levels (level_id, enabled, updated_by, updated_at) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4)
		ON CONFLICT (level_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`, level, enabled, by, now)
	return err
}
