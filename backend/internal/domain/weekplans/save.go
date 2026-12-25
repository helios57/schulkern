package weekplans

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

const (
	// MaxAreas, MaxTasks and MaxSteps are how many areas a plan, tasks an area and steps a task have; MaxTasks also how many tasks of her own a child adds.
	MaxAreas, MaxTasks, MaxSteps = 12, 40, 20
	// maxName, maxText and maxDetail are the longest name of an area, text of a task or step, and goal, material or link.
	maxName, maxText, maxDetail = 60, 300, 500
	// maxDays is between the first and the last day of a plan.
	maxDays = 31
	// maxPlans is how many children get a task at once.
	maxPlans = 100
)

// EventChanged is the type of the live event of a changed plan or level.
var EventChanged = string((&weekplansv1.WeekPlansChanged{}).ProtoReflect().Descriptor().FullName())

// address reports whether a text is an address a browser opens: http or https, a host, and no user name or password in it. It returns the text with its
// scheme in lower case.
func address(text string) (string, bool) {
	if text == "" {
		return "", true
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || strings.ContainsAny(text, " \t\r\n") {
		return "", false
	}
	return u.Scheme + text[len(u.Scheme):], true
}

// checkTask reads a typed task.
func checkTask(in *weekplansv1.NewWeekPlanTask) (t *weekplansv1.NewWeekPlanTask, err error) {
	t = &weekplansv1.NewWeekPlanTask{Id: in.GetId(), Important: in.GetImportant(), TakenFrom: in.GetTakenFrom()}
	if t.Id != "" && !command.IsUUID(t.Id) {
		return nil, command.Invalid("tasks")
	}
	if t.TakenFrom != "" && (t.Id != "" || !command.IsUUID(t.TakenFrom)) {
		return nil, command.Invalid("taken_from")
	}
	if t.Text, err = command.Name("text", in.GetText(), maxText); err != nil {
		return nil, err
	}
	if t.Goal, err = command.Text("goal", in.GetGoal(), maxDetail); err != nil {
		return nil, err
	}
	if t.Material, err = command.Text("material", in.GetMaterial(), maxDetail); err != nil {
		return nil, err
	}
	if t.Link, err = command.Text("link", in.GetLink(), maxDetail); err != nil {
		return nil, err
	}
	var ok bool
	if t.Link, ok = address(t.Link); !ok {
		return nil, command.Invalid("link")
	}
	if t.PictureId = in.GetPictureId(); t.PictureId != "" && !command.IsUUID(t.PictureId) {
		return nil, command.Invalid("picture_id")
	}
	if t.Table, err = checkTable(in.GetTable()); err != nil {
		return nil, err
	}
	if len(in.GetSteps()) > MaxSteps {
		return nil, command.Invalid("steps")
	}
	for _, x := range in.GetSteps() {
		text, err := command.Name("steps", x.GetText(), maxText)
		if err != nil || x.GetId() != "" && !command.IsUUID(x.GetId()) {
			return nil, command.Invalid("steps")
		}
		t.Steps = append(t.Steps, &weekplansv1.NewWeekPlanStep{Id: x.GetId(), Text: text, Done: x.GetDone()})
	}
	return t, nil
}

// checkAreas reads the typed areas.
func checkAreas(list []*weekplansv1.NewWeekPlanArea) ([]*weekplansv1.NewWeekPlanArea, error) {
	if len(list) == 0 || len(list) > MaxAreas {
		return nil, command.Invalid("areas")
	}
	seen := map[string]bool{}
	var out []*weekplansv1.NewWeekPlanArea
	for _, in := range list {
		name, err := command.Name("name", in.GetName(), maxName)
		if err != nil {
			return nil, err
		}
		if seen[strings.ToLower(name)] || in.GetId() != "" && !command.IsUUID(in.GetId()) {
			return nil, command.Invalid("areas")
		}
		seen[strings.ToLower(name)] = true
		if len(in.GetTasks()) > MaxTasks {
			return nil, command.Invalid("tasks")
		}
		a := &weekplansv1.NewWeekPlanArea{Id: in.GetId(), Name: name}
		for _, x := range in.GetTasks() {
			t, err := checkTask(x)
			if err != nil {
				return nil, err
			}
			a.Tasks = append(a.Tasks, t)
		}
		out = append(out, a)
	}
	return out, nil
}

// child returns the child for a change of her plans, held until it is over; only whoever may do it, while her level works with them.
func (s *Service) child(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, studentID string, may func(sight) bool) (sight, error) {
	if err := people.LockStudents(ctx, tx, []string{studentID}); err != nil {
		return sight{}, err
	}
	x, err := s.one(ctx, tx, now, p, studentID)
	switch {
	case err != nil:
		return x, err
	case !may(x):
		return x, errDenied
	case !x.levelOn:
		return x, command.Refused("level_off")
	}
	return x, nil
}

func makes(x sight) bool { return x.makes }

// held reads a plan for a change and holds it, after its child: whoever may not know of it, a draft, gets the answer of one that is not there.
func (s *Service) held(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, planID string, may func(sight) bool) (sight, header, error) {
	var student string
	err := tx.QueryRow(ctx, `SELECT student_id::text FROM week_plans WHERE plan_id = $1::uuid`, planID).Scan(&student)
	if errors.Is(err, pgx.ErrNoRows) {
		return sight{}, header{}, command.Missing("plan")
	}
	if err != nil {
		return sight{}, header{}, fmt.Errorf("weekplans: finding a plan: %w", err)
	}
	x, err := s.child(ctx, tx, now, p, student, may)
	if err != nil {
		return x, header{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM week_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID); err != nil {
		return x, header{}, fmt.Errorf("weekplans: holding a plan: %w", err)
	}
	list, err := headers(ctx, tx, `p.plan_id = $1::uuid`, planID)
	if err != nil {
		return x, header{}, err
	}
	if len(list) == 0 || !list[0].released && !x.makes {
		return x, header{}, command.Missing("plan")
	}
	return x, list[0], nil
}

// changed tells the open pages of everybody who may know of the change that something of a plan is new, by ids alone. A draft and a hidden look back are
// told to those alone who know of them.
func (s *Service) changed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x sight, planID string, released, hidden bool) error {
	today := command.Today(now)
	kept, err := people.KeptFrom(ctx, tx, today, []string{x.ID})
	if err != nil {
		return err
	}
	scopes := []string{events.UserScope(p.UserID)}
	add := func(users ...string) {
		for _, id := range users {
			if sc := events.UserScope(id); id != "" && !kept[x.ID][id] && !slices.Contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
	}
	add(x.CoachID)
	admins, err := schoolAdmins(ctx, tx, now)
	if err != nil {
		return err
	}
	add(admins...)
	if released {
		var own string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT user_id::text FROM students WHERE student_id = $1::uuid), '')`, x.ID).Scan(&own); err != nil {
			return fmt.Errorf("weekplans: finding whom to tell: %w", err)
		}
		add(own)
	}
	if !hidden {
		deputy, err := people.DeputyFor(ctx, tx, today, x.CoachID, x.ID)
		if err != nil {
			return err
		}
		add(deputy)
	}
	if released && !hidden {
		guardians, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, x.ID)
		if err != nil {
			return err
		}
		for _, id := range people.UserIDs(guardians) { // as her parents they may know, whatever they are besides
			scopes = append(scopes, events.UserScope(id))
		}
		scopes = append(scopes, events.ScopeTeachers, events.ScopeCare)
	}
	return tell(ctx, tx, now, &weekplansv1.WeekPlansChanged{StudentId: x.ID, PlanId: planID}, planID, scopes...)
}

func schoolAdmins(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $1) & $2 <> 0`, now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return nil, fmt.Errorf("weekplans: finding the school admins: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func tell(ctx context.Context, tx pgx.Tx, now time.Time, what *weekplansv1.WeekPlansChanged, entity string, scopes ...string) error {
	payload, err := proto.Marshal(what)
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: entity, RowVersion: now.UnixMicro(), Payload: payload})
}

// SaveWeekPlan saves a plan as a whole. See the contract in weekplans.proto.
func (s *Service) SaveWeekPlan(ctx context.Context, req *weekplansv1.SaveWeekPlanRequest) (*weekplansv1.SaveWeekPlanResponse, error) {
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
	first, ok := command.Day(req.GetFirstDay())
	last, ok2 := command.Day(req.GetLastDay())
	if !ok || !ok2 || last.Before(first) || last.After(first.AddDate(0, 0, maxDays)) {
		return nil, command.Invalid("days")
	}
	leftOut := append([]string{}, req.GetLeftOut()...)
	if len(leftOut) > 2*MaxAreas*MaxTasks || slices.ContainsFunc(leftOut, func(id string) bool { return !command.IsUUID(id) }) {
		return nil, command.Invalid("left_out")
	}
	if _, err := checkAreas(req.GetAreas()); err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveWeekPlanResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlan", out, func(tx pgx.Tx, now time.Time) error {
		areas, err := checkAreas(req.GetAreas()) // anew: writing fills in the ids, and a transaction may run twice
		if err != nil {
			return err
		}
		x, h, err := s.opened(ctx, tx, now, p, req)
		if err != nil {
			return err
		}
		if h.id == "" {
			err = tx.QueryRow(ctx, `
				INSERT INTO week_plans (student_id, first_day, last_day, left_out, created_by, created_at) VALUES ($1::uuid, $2::date, $3::date, $4::uuid[], $5::uuid, $6)
				RETURNING plan_id::text, row_version`, x.ID, command.ISO(first), command.ISO(last), leftOut, p.UserID, now).Scan(&h.id, &h.version)
		} else {
			err = tx.QueryRow(ctx, `
				UPDATE week_plans SET first_day = $2::date, last_day = $3::date, left_out = $4::uuid[], row_version = row_version + 1 WHERE plan_id = $1::uuid
				RETURNING row_version`, h.id, command.ISO(first), command.ISO(last), leftOut).Scan(&h.version)
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "week_plans_first_day_key" {
			return command.Refused("days_taken")
		}
		if err != nil {
			return fmt.Errorf("weekplans: saving a plan: %w", err)
		}
		if err := writeAreas(ctx, tx, p, x.ID, h.id, areas); err != nil {
			return err
		}
		if req.GetRelease() && !h.released {
			if err := release(ctx, tx, now, p, h.id); err != nil {
				return err
			}
			h.released = true
		}
		out.PlanId, out.RowVersion = h.id, h.version
		return s.changed(ctx, tx, now, p, x, h.id, h.released, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// opened returns the child and the plan of a save; for a new plan its header has no id.
func (s *Service) opened(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *weekplansv1.SaveWeekPlanRequest) (sight, header, error) {
	if req.GetPlanId() == "" {
		x, err := s.child(ctx, tx, now, p, req.GetStudentId(), makes)
		return x, header{}, err
	}
	x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), makes)
	switch {
	case err != nil:
		return x, h, err
	case !strings.EqualFold(x.ID, req.GetStudentId()):
		return x, h, command.Missing("plan")
	case h.version != req.GetRowVersion():
		return x, h, command.Stale()
	}
	return x, h, nil
}

func release(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, planID string) error {
	if _, err := tx.Exec(ctx, `UPDATE week_plans SET released_at = $2, released_by = $3::uuid WHERE plan_id = $1::uuid`, planID, now, p.UserID); err != nil {
		return fmt.Errorf("weekplans: releasing a plan: %w", err)
	}
	return nil
}

// writeAreas makes the areas and the tasks of the coach what the form says. A task keeps its ticks; the tasks of the child stay, without an area when
// theirs goes.
func writeAreas(ctx context.Context, tx pgx.Tx, p session.Principal, studentID, planID string, areas []*weekplansv1.NewWeekPlanArea) error {
	fail := func(err error) error { return fmt.Errorf("weekplans: saving the tasks: %w", err) }
	keepAreas, keepTasks := []string{}, []string{}
	for _, a := range areas {
		if a.Id != "" {
			keepAreas = append(keepAreas, a.Id)
		}
		for _, t := range a.Tasks {
			if t.Id != "" {
				keepTasks = append(keepTasks, t.Id)
			}
		}
	}
	// Every id of the form names an area or a task of the coach in this plan, once.
	var known int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM week_plan_areas WHERE plan_id = $1::uuid AND area_id = ANY($2::uuid[]))
		+ (SELECT count(*) FROM week_plan_tasks WHERE plan_id = $1::uuid AND NOT own AND task_id = ANY($3::uuid[]))`, planID, keepAreas, keepTasks).Scan(&known); err != nil {
		return fail(err)
	}
	if known != len(keepAreas)+len(keepTasks) {
		return command.Stale()
	}
	if _, err := tx.Exec(ctx, `DELETE FROM week_plan_tasks WHERE plan_id = $1::uuid AND NOT own AND NOT (task_id = ANY($2::uuid[]))`, planID, keepTasks); err != nil {
		return fail(err)
	}
	for i, a := range areas {
		if a.Id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO week_plan_areas (plan_id, name, place) VALUES ($1::uuid, $2, $3) RETURNING area_id::text`, planID, a.Name, i+1).Scan(&a.Id); err != nil {
				return fail(err)
			}
			keepAreas = append(keepAreas, a.Id)
		} else if _, err := tx.Exec(ctx, `UPDATE week_plan_areas SET name = $2, place = $3 WHERE area_id = $1::uuid`, a.Id, a.Name, i+1); err != nil {
			return fail(err)
		}
		for j, t := range a.Tasks {
			if err := writeTask(ctx, tx, p, studentID, planID, a.Id, j+1, t); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE week_plan_tasks SET area_id = NULL WHERE plan_id = $1::uuid AND own AND NOT (area_id = ANY($2::uuid[]))`, planID, keepAreas); err != nil {
		return fail(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM week_plan_areas WHERE plan_id = $1::uuid AND NOT (area_id = ANY($2::uuid[]))`, planID, keepAreas); err != nil {
		return fail(err)
	}
	return nil
}

// writeTask saves a task of the coach with its steps. A task of a plan before that was the child's own stays one of hers; one
// that is gone meanwhile, because she removed it, is saved as a new one: nothing the coach typed is lost. One that was decided since the form was opened, because
// she ticked it off or another plan took it over or left it out, is refused: each task comes once (openTasks).
func writeTask(ctx context.Context, tx pgx.Tx, p session.Principal, studentID, planID, areaID string, place int, t *weekplansv1.NewWeekPlanTask) error {
	fail := func(err error) error { return fmt.Errorf("weekplans: saving a task: %w", err) }
	if t.PictureId != "" {
		if err := checkPicture(ctx, tx, p, studentID, t.PictureId); err != nil {
			return err
		}
	}
	columns := append([]string{}, t.Table.GetColumns()...)
	id := t.Id
	if id == "" {
		own, decided, from := false, false, t.TakenFrom
		if from != "" {
			err := tx.QueryRow(ctx, `
				SELECT t.own, t.done_at IS NOT NULL OR EXISTS (SELECT 1 FROM week_plan_tasks n WHERE n.taken_from = t.task_id)
				       OR EXISTS (SELECT 1 FROM week_plans n WHERE n.student_id = p.student_id AND n.plan_id <> $3::uuid AND t.task_id = ANY (n.left_out))
				FROM week_plan_tasks t JOIN week_plans p USING (plan_id) WHERE t.task_id = $1::uuid AND p.student_id = $2::uuid AND p.plan_id <> $3::uuid`,
				from, studentID, planID).Scan(&own, &decided)
			if errors.Is(err, pgx.ErrNoRows) {
				from = ""
			} else if err != nil {
				return fail(err)
			} else if decided {
				return command.Stale()
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO week_plan_tasks (plan_id, area_id, place, text, important, goal, material, link, own, taken_from, picture_id, table_columns, table_rows)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '')::uuid, NULLIF($11, '')::uuid, $12, $13) RETURNING task_id::text`,
			planID, areaID, place, t.Text, t.Important, t.Goal, t.Material, t.Link, own, from, t.PictureId, columns, t.Table.GetRows()).Scan(&id); err != nil {
			return fail(err)
		}
		if from != "" {
			// What stands in the table comes along as far as the new one goes; in the plan before nothing is lost.
			if _, err := tx.Exec(ctx, `
				INSERT INTO week_plan_cells (task_id, line, position, text)
				SELECT $1::uuid, line, position, text FROM week_plan_cells WHERE task_id = $2::uuid AND line <= $3 AND position <= $4`, id, from, t.Table.GetRows(), len(columns)); err != nil {
				return fail(err)
			}
		}
	} else if err := fits(ctx, tx, id, t.Table); err != nil {
		return err
	} else if _, err := tx.Exec(ctx, `
		UPDATE week_plan_tasks SET area_id = $2::uuid, place = $3, text = $4, important = $5, goal = $6, material = $7, link = $8,
			picture_id = NULLIF($9, '')::uuid, table_columns = $10, table_rows = $11 WHERE task_id = $1::uuid`,
		id, areaID, place, t.Text, t.Important, t.Goal, t.Material, t.Link, t.PictureId, columns, t.Table.GetRows()); err != nil {
		return fail(err)
	}
	kept := []string{}
	for _, x := range t.Steps {
		if x.Id != "" {
			kept = append(kept, x.Id)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM week_plan_steps WHERE task_id = $1::uuid AND NOT (step_id = ANY($2::uuid[]))`, id, kept); err != nil {
		return fail(err)
	}
	for i, x := range t.Steps {
		if x.Id == "" {
			if _, err := tx.Exec(ctx, `INSERT INTO week_plan_steps (task_id, place, text, done) VALUES ($1::uuid, $2, $3, $4)`, id, i+1, x.Text, x.Done); err != nil {
				return fail(err)
			}
			continue
		}
		tag, err := tx.Exec(ctx, `UPDATE week_plan_steps SET place = $3, text = $4 WHERE step_id = $1::uuid AND task_id = $2::uuid`, x.Id, id, i+1, x.Text)
		if err != nil {
			return fail(err)
		}
		if tag.RowsAffected() == 0 {
			return command.Stale()
		}
	}
	return nil
}
