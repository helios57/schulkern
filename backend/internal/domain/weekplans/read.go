package weekplans

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

var errDenied = command.Denied("student")

// Service implements WeekPlanService.
type Service struct {
	weekplansv1.UnimplementedWeekPlanServiceServer
	run    command.Runner
	keys   *crypto.Keys
	people *people.Hooks
	blobs  *blob.Store
	// printing lets few files be made at a time: each holds its pictures in memory.
	printing chan struct{}
}

// NewService returns the service. hooks may be nil: no child has a goal then.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, hooks *people.Hooks, blobs *blob.Store) *Service {
	return &Service{run: command.Runner{Feature: Name, Pool: pool, Clock: c, Log: log}, keys: keys, people: hooks, blobs: blobs, printing: make(chan struct{}, 2)}
}

// aad binds a look back to its child and its plan.
func aad(studentID, planID string) crypto.Binding {
	return crypto.AAD(studentID, "week_plan_reflection/"+planID)
}

// monday is the first day of the week of the day.
func monday(day time.Time) time.Time { return day.AddDate(0, 0, -(int(day.Weekday())+6)%7) }

// header is a plan without its tasks.
type header struct {
	id, student string
	first, last time.Time
	released    bool
	hidden      bool
	leftOut     []string
	version     int64
	tasks, done int32
}

func (h header) summary() *weekplansv1.WeekPlanSummary {
	return &weekplansv1.WeekPlanSummary{Id: h.id, FirstDay: command.WireDay(h.first), LastDay: command.WireDay(h.last), Released: h.released, Tasks: h.tasks, Done: h.done}
}

// headers reads plans p on a condition, the newest first; the condition begins its parameters at $1.
func headers(ctx context.Context, db people.Querier, where string, args ...any) ([]header, error) {
	rows, err := db.Query(ctx, `
		SELECT p.plan_id::text, p.student_id::text, p.first_day, p.last_day, p.released_at IS NOT NULL, p.reflection_hidden, p.left_out::text[], p.row_version,
		       (SELECT count(*)::int FROM week_plan_tasks t WHERE t.plan_id = p.plan_id), (SELECT count(t.done_at)::int FROM week_plan_tasks t WHERE t.plan_id = p.plan_id)
		FROM week_plans p WHERE `+where+` ORDER BY p.first_day DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the plans: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h header, err error) {
		return h, r.Scan(&h.id, &h.student, &h.first, &h.last, &h.released, &h.hidden, &h.leftOut, &h.version, &h.tasks, &h.done)
	})
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the plans: %w", err)
	}
	return out, nil
}

// plansOf are the plans of a child the caller may know of, the newest first.
func plansOf(ctx context.Context, db people.Querier, x sight) ([]header, error) {
	return headers(ctx, db, `p.student_id = $1::uuid AND (p.released_at IS NOT NULL OR $2)`, x.ID, x.makes)
}

// plan reads a plan with everything the caller may know of.
func (s *Service) plan(ctx context.Context, db people.Querier, x sight, h header) (*weekplansv1.WeekPlan, error) {
	fail := func(err error) (*weekplansv1.WeekPlan, error) {
		return nil, fmt.Errorf("weekplans: reading a plan: %w", err)
	}
	out := &weekplansv1.WeekPlan{Id: h.id, FirstDay: command.WireDay(h.first), LastDay: command.WireDay(h.last), Released: h.released, RowVersion: h.version}
	// The class and the coach of its first day, so an old plan keeps its class.
	err := db.QueryRow(ctx, `
		SELECT c.name, coalesce(u.first_name || ' ' || u.last_name, '') FROM student_enrollments e JOIN classes c USING (class_id)
		LEFT JOIN users u ON u.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`, x.ID, command.ISO(h.first)).Scan(&out.ClassName, &out.CoachName)
	if errors.Is(err, pgx.ErrNoRows) {
		out.ClassName, out.CoachName = x.ClassName, x.CoachName
	} else if err != nil {
		return fail(err)
	}
	rows, err := db.Query(ctx, `SELECT area_id::text, name FROM week_plan_areas WHERE plan_id = $1::uuid ORDER BY place, area_id`, h.id)
	if err != nil {
		return fail(err)
	}
	areas := map[string]*weekplansv1.WeekPlanArea{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		areas[id] = &weekplansv1.WeekPlanArea{Id: id, Name: name}
		out.Areas = append(out.Areas, areas[id])
		return nil
	}); err != nil {
		return fail(err)
	}
	if rows, err = db.Query(ctx, `
		SELECT coalesce(area_id::text, ''), task_id::text, text, important, goal, material, link, own, done_at IS NOT NULL,
		       coalesce(picture_id::text, ''), table_columns, table_rows, `+cellsOf+`
		FROM week_plan_tasks t WHERE plan_id = $1::uuid ORDER BY own, place, task_id`, h.id); err != nil {
		return fail(err)
	}
	tasks := map[string]*weekplansv1.WeekPlanTask{}
	t := &weekplansv1.WeekPlanTask{}
	var area string
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*weekplansv1.WeekPlanTask, error) {
		t = &weekplansv1.WeekPlanTask{}
		var columns, cells []string
		var lines int32
		if err := r.Scan(&area, &t.Id, &t.Text, &t.Important, &t.Goal, &t.Material, &t.Link, &t.Own, &t.Done, &t.PictureId, &columns, &lines, &cells); err != nil {
			return nil, err
		}
		t.Table = wireTable(columns, lines, cells)
		if a := areas[area]; a != nil {
			a.Tasks = append(a.Tasks, t)
		} else {
			out.Loose = append(out.Loose, t)
		}
		return t, nil
	})
	if err != nil {
		return fail(err)
	}
	for _, t := range list {
		tasks[t.Id] = t
	}
	if rows, err = db.Query(ctx, `
		SELECT s.task_id::text, s.step_id::text, s.text, s.done FROM week_plan_steps s JOIN week_plan_tasks t USING (task_id) WHERE t.plan_id = $1::uuid
		ORDER BY s.place, s.step_id`, h.id); err != nil {
		return fail(err)
	}
	var step weekplansv1.WeekPlanStep
	if _, err := pgx.ForEachRow(rows, []any{&id, &step.Id, &step.Text, &step.Done}, func() error {
		tasks[id].Steps = append(tasks[id].Steps, &weekplansv1.WeekPlanStep{Id: step.Id, Text: step.Text, Done: step.Done})
		return nil
	}); err != nil {
		return fail(err)
	}
	if out.Reflection, err = s.reflection(ctx, db, x, h); err != nil {
		return fail(err)
	}
	return out, nil
}

// reflection reads the look back of a plan as the caller may know of it: whoever writes it always gets one; for everybody else a hidden one, an empty one and
// none at all are the same.
func (s *Service) reflection(ctx context.Context, db people.Querier, x sight, h header) (*weekplansv1.WeekPlanReflection, error) {
	if h.hidden && !x.reflects() {
		return nil, nil
	}
	out := &weekplansv1.WeekPlanReflection{Hidden: h.hidden}
	var value []byte
	err := db.QueryRow(ctx, `SELECT value_sealed, row_version FROM week_plan_reflections WHERE plan_id = $1::uuid`, h.id).Scan(&value, &out.RowVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		if x.reflects() {
			return out, nil
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stored := &weekplansv1.StoredReflection{}
	if plain, err := s.keys.Open(value, aad(x.ID, h.id)); err != nil || proto.Unmarshal(plain, stored) != nil {
		out.Unreadable = true
		return out, nil
	}
	out.Insights, out.Progress, out.Challenges = stored.Insights, stored.Progress, stored.Challenges
	if stored.Insights+stored.Progress+stored.Challenges == "" && !x.reflects() {
		return nil, nil
	}
	return out, nil
}

// GetWeekPlans reads one child. See the contract in weekplans.proto.
func (s *Service) GetWeekPlans(ctx context.Context, req *weekplansv1.GetWeekPlansRequest) (*weekplansv1.GetWeekPlansResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if id := req.GetStudentId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("student_id")
	}
	if id := req.GetPlanId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("plan_id")
	}
	out := &weekplansv1.GetWeekPlansResponse{}
	if err := s.run.Read(ctx, "reading the week plans of a child", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		student := req.GetStudentId()
		own, guarded, err := childrenOf(ctx, tx, today, p)
		if err != nil {
			return err
		}
		if student == "" || student == own || guarded[student] {
			if err := s.choices(ctx, tx, today, own, guarded, out); err != nil {
				return err
			}
			if student == "" {
				if len(out.Children) == 0 {
					return nil
				}
				student = out.Children[0].Id
			}
		}
		x, err := s.one(ctx, tx, now, p, student)
		if err != nil {
			return err
		}
		plans, err := plansOf(ctx, tx, x)
		if err != nil {
			return err
		}
		if !x.gone.IsZero() && len(plans) > 0 {
			years, _, err := keepYears(ctx, tx)
			if err != nil {
				return err
			}
			out.DeletedOn = command.WireDay(goneOn(x.gone, years))
		}
		out.StudentId, out.Name = x.ID, people.ShortNames([]people.ListedStudent{x.ListedStudent})[x.ID]
		out.CanEdit, out.CanTick, out.CanAdd = x.makes && x.levelOn, x.ticks() && x.levelOn, x.own && x.levelOn
		out.CanReflect, out.CanHide = x.reflects() && x.levelOn, x.coach && x.levelOn
		at := -1
		for i, h := range plans {
			out.Plans = append(out.Plans, h.summary())
			if req.GetPlanId() == h.id {
				at = i
			}
		}
		switch {
		case req.GetPlanId() != "" && at < 0:
			return command.Missing("plan")
		case len(plans) == 0:
			return nil
		case at < 0:
			// The latest that has begun; the plans to come stand above it.
			if at = slices.IndexFunc(plans, func(h header) bool { return !h.first.After(today) }); at < 0 {
				at = len(plans) - 1
			}
		}
		out.Plan, err = s.plan(ctx, tx, x, plans[at])
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// choices are the caller's own children who have a plan or whose level works with them; without any of those all, so the page can say that there is none.
func (s *Service) choices(ctx context.Context, tx pgx.Tx, today time.Time, own string, guarded map[string]bool, out *weekplansv1.GetWeekPlansResponse) error {
	ids := []string{}
	if own != "" {
		ids = append(ids, own)
	}
	for id := range guarded {
		ids = append(ids, id)
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name, EXISTS (SELECT 1 FROM week_plans p WHERE p.student_id = s.student_id AND p.released_at IS NOT NULL)
		       OR EXISTS (SELECT 1 FROM week_plan_levels l WHERE l.enabled AND l.level_id = student_level_id(s.student_id, $2::date, $2::date)) AS has
		FROM students s WHERE s.student_id = ANY($1::uuid[]) ORDER BY s.first_name COLLATE "und-x-icu", s.student_id`, ids, command.ISO(today))
	if err != nil {
		return err
	}
	var id, name string
	var has bool
	var all []*weekplansv1.WeekPlanOption
	if _, err := pgx.ForEachRow(rows, []any{&id, &name, &has}, func() error {
		x := &weekplansv1.WeekPlanOption{Id: id, Name: name}
		if all = append(all, x); has {
			out.Children = append(out.Children, x)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(out.Children) == 0 {
		out.Children = all
	}
	return nil
}

// checkChoice refuses an id that is no UUID.
func checkChoice(c *weekplansv1.WeekPlanChoice) error {
	for _, id := range []string{c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId()} {
		if id != "" && !command.IsUUID(id) {
			return command.Invalid("choice")
		}
	}
	return nil
}

// ListWeekPlans lists the children of the staff with the plan of a week. See the contract in weekplans.proto.
func (s *Service) ListWeekPlans(ctx context.Context, req *weekplansv1.ListWeekPlansRequest) (*weekplansv1.ListWeekPlansResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkChoice(req.GetChoice()); err != nil {
		return nil, err
	}
	p.Roles &= authz.RoleTeacher | authz.RoleCareStaff | authz.RoleSchoolAdmin // her own children stand on her page as a guardian
	out := &weekplansv1.ListWeekPlansResponse{}
	if err := s.run.Read(ctx, "listing the week plans", func(tx pgx.Tx, now time.Time) error {
		day, ok := command.Day(req.GetDay())
		if !ok {
			day = command.Today(now)
		}
		first := monday(day)
		friday := first.AddDate(0, 0, 4)
		out.FirstDay, out.LastDay = command.WireDay(first), command.WireDay(first.AddDate(0, 0, 6))
		var school bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM school_days($1::date, $2::date))`, command.ISO(first), command.ISO(friday)).Scan(&school); err != nil {
			return err
		}
		out.NoSchool = !school
		on, err := levelsOn(ctx, tx)
		if err != nil {
			return err
		}
		out.Off = len(on) == 0
		all, err := s.sights(ctx, tx, now, p)
		if err != nil {
			return err
		}
		all = slices.DeleteFunc(all, func(x sight) bool { return !x.levelOn })
		want := req.GetChoice()
		if want == nil {
			if want, err = kept(ctx, tx, p, all); err != nil {
				return err
			}
		}
		list, err := narrow(ctx, tx, all, want, out)
		if err != nil {
			return err
		}
		ids, makes, listed := make([]string, len(list)), []string{}, make([]people.ListedStudent, len(all))
		for i, x := range list {
			if ids[i] = x.ID; x.makes {
				makes = append(makes, x.ID)
			}
		}
		for i, x := range all {
			listed[i] = x.ListedStudent
		}
		// The plan of a week is the latest one that begins in it or holds on its Friday: from Tuesday to Tuesday the old one ends in the week of the new one.
		plans, err := headers(ctx, tx, `p.student_id = ANY($1::uuid[]) AND (p.released_at IS NOT NULL OR p.student_id = ANY($2::uuid[])) AND p.first_day <= $3::date`,
			ids, makes, command.ISO(friday))
		if err != nil {
			return err
		}
		names := people.ShortNames(listed)
		for _, x := range list {
			row := &weekplansv1.WeekPlanRow{StudentId: x.ID, Name: names[x.ID], ClassName: x.ClassName, CoachName: x.CoachName, CanEdit: x.makes}
			for _, h := range plans { // the newest first
				if h.student != x.ID {
					continue
				}
				if row.Plan == nil && (!h.first.Before(first) || !h.last.Before(friday)) {
					row.Plan = h.summary()
				} else if row.LastUntil == nil {
					row.LastUntil = command.WireDay(h.last)
				}
			}
			row.Missing = x.makes && row.Plan == nil && school
			out.Rows = append(out.Rows, row)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// kept is what the caller chose last; before her first choice her own coachees.
func kept(ctx context.Context, tx pgx.Tx, p session.Principal, all []sight) (*weekplansv1.WeekPlanChoice, error) {
	c := &weekplansv1.WeekPlanChoice{}
	err := tx.QueryRow(ctx, `SELECT coalesce(site_id::text, ''), coalesce(level_id::text, ''), coalesce(coach_user_id::text, '') FROM week_plan_choices WHERE user_id = $1::uuid`, p.UserID).
		Scan(&c.SiteId, &c.LevelId, &c.CoachUserId)
	if errors.Is(err, pgx.ErrNoRows) {
		if slices.ContainsFunc(all, func(x sight) bool { return x.CoachID == p.UserID }) {
			c.CoachUserId = p.UserID
		}
		return c, nil
	}
	return c, err
}

// narrow applies the choice, part after part, and says after each part what the next one can be. A part that fits nobody is all.
func narrow(ctx context.Context, tx pgx.Tx, list []sight, want *weekplansv1.WeekPlanChoice, out *weekplansv1.ListWeekPlansResponse) ([]sight, error) {
	out.Choice = &weekplansv1.WeekPlanChoice{}
	pick := func(options []*weekplansv1.WeekPlanOption, id string, chosen *string, of func(sight) string) []*weekplansv1.WeekPlanOption {
		options = slices.DeleteFunc(options, func(o *weekplansv1.WeekPlanOption) bool {
			return !slices.ContainsFunc(list, func(x sight) bool { return of(x) == o.Id })
		})
		if slices.ContainsFunc(options, func(o *weekplansv1.WeekPlanOption) bool { return o.Id == id }) {
			*chosen = id
			list = slices.DeleteFunc(slices.Clone(list), func(x sight) bool { return of(x) != id })
		}
		return options
	}
	sites, err := people.Sites(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, x := range sites {
		out.Sites = append(out.Sites, &weekplansv1.WeekPlanOption{Id: x.ID, Name: x.Name})
	}
	out.Sites = pick(out.Sites, want.GetSiteId(), &out.Choice.SiteId, func(x sight) string { return x.SiteID })
	levels, err := settings.ReadLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, x := range levels {
		out.Levels = append(out.Levels, &weekplansv1.WeekPlanOption{Id: x.ID, Name: x.Name})
	}
	out.Levels = pick(out.Levels, want.GetLevelId(), &out.Choice.LevelId, func(x sight) string { return x.LevelID })
	seen := map[string]bool{"": true}
	for _, x := range list {
		if !seen[x.CoachID] {
			seen[x.CoachID] = true
			out.Coaches = append(out.Coaches, &weekplansv1.WeekPlanOption{Id: x.CoachID, Name: x.CoachName})
		}
	}
	slices.SortFunc(out.Coaches, func(a, b *weekplansv1.WeekPlanOption) int { return people.Naturally(a.Name, b.Name) })
	out.Coaches = pick(out.Coaches, want.GetCoachUserId(), &out.Choice.CoachUserId, func(x sight) string { return x.CoachID })
	return list, nil
}

// SaveWeekPlanChoice keeps the caller's choice. See the contract in weekplans.proto.
func (s *Service) SaveWeekPlanChoice(ctx context.Context, req *weekplansv1.SaveWeekPlanChoiceRequest) (*weekplansv1.SaveWeekPlanChoiceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	c := req.GetChoice()
	if err := checkChoice(c); err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveWeekPlanChoiceResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlanChoice", out, func(tx pgx.Tx, now time.Time) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO week_plan_choices (user_id, site_id, level_id, coach_user_id, updated_at)
			SELECT $1::uuid, s, l, u, $5 FROM (SELECT NULLIF($2, '')::uuid s, NULLIF($3, '')::uuid l, NULLIF($4, '')::uuid u) x
			WHERE (s IS NULL OR EXISTS (SELECT 1 FROM sites WHERE site_id = s)) AND (l IS NULL OR EXISTS (SELECT 1 FROM school_levels WHERE level_id = l))
			  AND (u IS NULL OR EXISTS (SELECT 1 FROM users WHERE user_id = u))
			ON CONFLICT (user_id) DO UPDATE SET site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id, coach_user_id = EXCLUDED.coach_user_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId(), now)
		if err == nil && tag.RowsAffected() == 0 {
			return command.Missing("choice")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWeekPlanStart reads what the form of a plan offers. See the contract in weekplans.proto.
func (s *Service) GetWeekPlanStart(ctx context.Context, req *weekplansv1.GetWeekPlanStartRequest) (*weekplansv1.GetWeekPlanStartResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetStudentId()) {
		return nil, command.Invalid("student_id")
	}
	if id := req.GetPlanId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("plan_id")
	}
	day, ok := command.Day(req.GetDay())
	if req.GetDay() != nil && !ok {
		return nil, command.Invalid("day")
	}
	out := &weekplansv1.GetWeekPlanStartResponse{}
	if err := s.run.Read(ctx, "reading what a week plan begins with", func(tx pgx.Tx, now time.Time) error {
		x, err := s.one(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !x.makes {
			return errDenied
		}
		out.Name, out.LevelOn = people.ShortNames([]people.ListedStudent{x.ListedStudent})[x.ID], x.levelOn
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT areas FROM week_plan_levels WHERE level_id = NULLIF($1, '')::uuid), '{}')`, x.LevelID).Scan(&out.Areas); err != nil {
			return err
		}
		plans, err := plansOf(ctx, tx, x)
		if err != nil {
			return err
		}
		before := 0 // of a new plan: the latest, for a chosen week the latest that begins before it is over
		week := monday(day)
		if !day.IsZero() {
			for before < len(plans) && !plans[before].first.Before(week.AddDate(0, 0, 7)) {
				before++
			}
		}
		if req.GetPlanId() != "" {
			at := slices.IndexFunc(plans, func(h header) bool { return h.id == req.GetPlanId() })
			if at < 0 {
				return command.Missing("plan")
			}
			if out.Plan, err = s.plan(ctx, tx, x, plans[at]); err != nil {
				return err
			}
			out.LeftOut = plans[at].leftOut
			before = at + 1
		}
		var previous *header
		if before < len(plans) {
			previous = &plans[before]
			if out.Previous, err = s.plan(ctx, tx, x, *previous); err != nil {
				return err
			}
			if out.Open, err = openTasks(ctx, tx, *previous); err != nil {
				return err
			}
		}
		first, last := nextDays(command.Today(now), previous)
		if !day.IsZero() {
			first, last = daysIn(week, previous)
		}
		out.FirstDay, out.LastDay = command.WireDay(first), command.WireDay(last)
		out.Goal, err = s.people.GoalOf(ctx, tx, now, x.ID)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// openTasks are the tasks of a plan and of all the plans of the child before it that are not done and that nobody decided about: no plan took them over or
// left them out. They stay proposed until somebody does (REQ-CUST-ACAD-096), the newest plan first.
func openTasks(ctx context.Context, tx pgx.Tx, from header) ([]*weekplansv1.OpenWeekPlanTask, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.first_day, p.last_day, coalesce(a.name, ''), t.task_id::text, t.text, t.important, t.goal, t.material, t.link, t.own,
		       ARRAY(SELECT s.text FROM week_plan_steps s WHERE s.task_id = t.task_id ORDER BY s.place, s.step_id),
		       ARRAY(SELECT s.step_id::text FROM week_plan_steps s WHERE s.task_id = t.task_id ORDER BY s.place, s.step_id),
		       ARRAY(SELECT s.done FROM week_plan_steps s WHERE s.task_id = t.task_id ORDER BY s.place, s.step_id),
		       coalesce(t.picture_id::text, ''), t.table_columns, t.table_rows, `+cellsOf+`
		FROM week_plans p JOIN week_plan_tasks t USING (plan_id) LEFT JOIN week_plan_areas a USING (area_id)
		WHERE p.student_id = $1::uuid AND p.first_day <= $2::date AND t.done_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM week_plan_tasks n WHERE n.taken_from = t.task_id)
		  AND NOT EXISTS (SELECT 1 FROM week_plans n WHERE n.student_id = p.student_id AND t.task_id = ANY (n.left_out))
		ORDER BY p.first_day DESC, a.place NULLS LAST, a.area_id, t.own, t.place, t.task_id`, from.student, command.ISO(from.first))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*weekplansv1.OpenWeekPlanTask, error) {
		o := &weekplansv1.OpenWeekPlanTask{Task: &weekplansv1.WeekPlanTask{}}
		t := o.Task
		var first, last time.Time
		var texts, ids, columns, cells []string
		var done []bool
		var lines int32
		if err := r.Scan(&first, &last, &o.Area, &t.Id, &t.Text, &t.Important, &t.Goal, &t.Material, &t.Link, &t.Own, &texts, &ids, &done, &t.PictureId, &columns, &lines, &cells); err != nil {
			return nil, err
		}
		t.Table = wireTable(columns, lines, cells)
		o.FirstDay, o.LastDay = command.WireDay(first), command.WireDay(last)
		for i := range ids {
			t.Steps = append(t.Steps, &weekplansv1.WeekPlanStep{Id: ids[i], Text: texts[i], Done: done[i]})
		}
		return o, nil
	})
}

// daysIn are the days to propose for a chosen week: as long as the plan before and from the same weekday on. Without a plan before, and where that one began
// in the same week, it is what nextDays says of its Monday.
func daysIn(week time.Time, previous *header) (first, last time.Time) {
	if previous == nil || !previous.first.Before(week) {
		return nextDays(week, previous)
	}
	first = week.AddDate(0, 0, int(previous.first.Sub(monday(previous.first)).Hours()/24))
	return first, first.Add(previous.last.Sub(previous.first))
}

// nextDays are the days to propose for the plan after this one: as long as this one, from its last day on where it went from one weekday to the same (from
// coaching to coaching), else on the same weekdays of the next week. None that is over already, and none that ends today where today is the
// coaching the next one begins with, also when one of them did not take place. Without a plan before it is the school week of today.
func nextDays(today time.Time, previous *header) (first, last time.Time) {
	if previous == nil {
		if first = monday(today); today.After(first.AddDate(0, 0, 4)) {
			first = first.AddDate(0, 0, 7)
		}
		return first, first.AddDate(0, 0, 4)
	}
	days := int(previous.last.Sub(previous.first).Hours() / 24)
	step, open := days, today // the first last day that still holds
	if days == 0 || days%7 != 0 {
		step = (days/7 + 1) * 7
	} else {
		open = today.AddDate(0, 0, 1)
	}
	first = previous.first.AddDate(0, 0, step)
	for first.AddDate(0, 0, days).Before(open) {
		first = first.AddDate(0, 0, step)
	}
	return first, first.AddDate(0, 0, days)
}
