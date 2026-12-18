package completions

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The notes of a student's epoch (slice 2F.4; REQ-CUST-ACAD-024, -037; UJ-15.S32, S35, E17, E19; PROFILES §3, "Weekly and epoch
// reflection" and "Mein Ziel"): the reflection of each school week and of the epoch, and her goal. The student, or a guardian of a
// child without a login, writes until the epoch is over; the student, her guardians (not information only), every teacher and the
// school admin read. Nothing is required and saving tells nobody; the open screens of her circle, every teacher and the office follow.

// NotesEventType is the live event of a weekly or epoch reflection or a goal saved.
const NotesEventType = "schulkern.epochs.v1.PlanNotesChanged"

// maxGoal is the longest goal of an epoch plan.
const maxGoal = 200

// denyOr is what a caller without sight gets: PERMISSION_DENIED, also for something that does not exist, so the answer does not
// tell whether it does; a teacher and the school admin, who read everything, get NOT_FOUND for it.
func denyOr(p session.Principal, err error, what string) error {
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound && (p.Roles.Has(authz.RoleTeacher) || p.Roles.Has(authz.RoleSchoolAdmin)) {
		return err
	}
	return status.Error(codes.PermissionDenied, what)
}

// studentSight resolves the student of a request ("" is the caller's own record) and what the caller may do with her notes.
func studentSight(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, student string) (string, string, sight, error) {
	if student == "" {
		if err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&student); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", "", sight{}, status.Error(codes.PermissionDenied, "student")
			}
			return "", "", sight{}, err
		}
	} else if !isUUID(student) {
		return "", "", sight{}, status.Error(codes.InvalidArgument, "student_id")
	}
	var first string
	if err := db.QueryRow(ctx, `SELECT first_name FROM students WHERE student_id = $1::uuid`, student).Scan(&first); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", sight{}, denyOr(p, status.Error(codes.NotFound, "student"), "student")
		}
		return "", "", sight{}, err
	}
	sg, err := sightOf(ctx, db, now, p, student, true)
	if err != nil {
		return "", "", sight{}, err
	}
	if !sg.read {
		return "", "", sight{}, status.Error(codes.PermissionDenied, "student")
	}
	return student, first, sg, nil
}

// epochFacts are the days of an epoch.
type epochFacts struct {
	id          string
	number      int
	first, last time.Time
}

// epochOf reads an epoch; id "" is the one that runs today, else the latest that has started. NOT_FOUND "epoch" for none.
func epochOf(ctx context.Context, db catalog.DB, today time.Time, id string) (epochFacts, error) {
	var e epochFacts
	var err error
	const cols = `SELECT epoch_id::text, number, lower(active_period), upper(active_period) - 1 FROM epochs `
	switch {
	case id == "":
		err = db.QueryRow(ctx, cols+`WHERE lower(active_period) <= $1::date ORDER BY (active_period @> $1::date) DESC, lower(active_period) DESC LIMIT 1`,
			dateText(today)).Scan(&e.id, &e.number, &e.first, &e.last)
	case !isUUID(id):
		return e, status.Error(codes.InvalidArgument, "epoch_id")
	default:
		err = db.QueryRow(ctx, cols+`WHERE epoch_id = $1::uuid`, id).Scan(&e.id, &e.number, &e.first, &e.last)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return e, status.Error(codes.NotFound, "epoch")
	}
	return e, err
}

// announce tells the open screens of the office, every teacher and the student's circle that something of her epoch changed.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, student, typ, entity string, payload proto.Message) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	for _, u := range circle {
		if sc := events.UserScope(u); !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	raw, err := proto.Marshal(payload)
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: typ, EntityID: entity, RowVersion: now.UnixMicro(), Payload: raw})
}

// reflectionsView reads the reflections of a student for an epoch.
func reflectionsView(ctx context.Context, db catalog.DB, today time.Time, student, first string, e epochFacts, can bool) (*epochsv1.PlanReflections, error) {
	over := today.After(e.last)
	out := &epochsv1.PlanReflections{StudentId: student, FirstName: first, EpochId: e.id, EpochNumber: int32(e.number), FirstDay: localDate(e.first),
		LastDay: localDate(e.last), CanEdit: can && !over, Over: over, EpochAnswers: normalAnswers(nil)}
	rows, err := db.Query(ctx, `SELECT week_start, payload FROM plan_reflections WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, e.id)
	if err != nil {
		return nil, err
	}
	type row struct {
		week *time.Time
		raw  []byte
	}
	saved, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.week, &x.raw)
	})
	if err != nil {
		return nil, err
	}
	byWeek := map[string][]string{}
	for _, r := range saved {
		st := &epochsv1.StoredPlanReflection{}
		if err := proto.Unmarshal(r.raw, st); err != nil {
			return nil, err
		}
		if r.week == nil {
			out.EpochAnswers = normalAnswers(st.Answers)
		} else {
			byWeek[dateText(*r.week)] = normalAnswers(st.Answers)
		}
	}
	weeks, err := offerings.SchoolWeeks(ctx, db, e.id)
	if err != nil {
		return nil, err
	}
	for _, w := range weeks {
		a, ok := byWeek[dateText(w)]
		if !ok {
			a = normalAnswers(nil)
		}
		out.Weeks = append(out.Weeks, &epochsv1.ReflectionWeek{WeekStart: localDate(w), WeekEnd: localDate(w.AddDate(0, 0, 4)), Answers: a, Filled: anyText(a)})
	}
	rows, err = db.Query(ctx, `SELECT epoch_id::text, number FROM epochs WHERE lower(active_period) <= $1::date ORDER BY lower(active_period) DESC LIMIT 12`, dateText(today))
	if err != nil {
		return nil, err
	}
	out.Epochs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.ReflectionEpoch, error) {
		x := &epochsv1.ReflectionEpoch{}
		var n int
		err := r.Scan(&x.EpochId, &n)
		x.Number = int32(n)
		return x, err
	})
	return out, err
}

// normalAnswers returns exactly three answers.
func normalAnswers(a []string) []string {
	out := make([]string, answers)
	copy(out, a)
	return out
}

func anyText(a []string) bool {
	for _, x := range a {
		if x != "" {
			return true
		}
	}
	return false
}

// GetPlanReflections reads the weekly and epoch reflections. See the contract in completions.proto.
func (s *Service) GetPlanReflections(ctx context.Context, req *epochsv1.GetPlanReflectionsRequest) (*epochsv1.GetPlanReflectionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	now := s.clock.Now()
	student, first, sg, err := studentSight(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("reading the sight", err)
	}
	e, err := epochOf(ctx, s.db, catalog.Day(now), req.GetEpochId())
	if err != nil {
		return nil, s.done("reading the epoch", err)
	}
	out, err := reflectionsView(ctx, s.db, catalog.Day(now), student, first, e, sg.edit)
	if err != nil {
		return nil, s.done("reading the reflections", err)
	}
	return &epochsv1.GetPlanReflectionsResponse{Reflections: out}, nil
}

// SavePlanReflection saves the answers of one week or of the epoch. See the contract in completions.proto.
func (s *Service) SavePlanReflection(ctx context.Context, req *epochsv1.SavePlanReflectionRequest) (*epochsv1.SavePlanReflectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if req.GetEpochId() == "" {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	week, ok := dayOf(req.GetWeekStart())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "week_start")
	}
	if len(req.GetAnswers()) > answers {
		return nil, status.Error(codes.InvalidArgument, "answers")
	}
	next := &epochsv1.StoredPlanReflection{}
	for _, a := range req.GetAnswers() {
		a = strings.TrimSpace(a)
		if utf8.RuneCountInString(a) > maxText {
			return nil, status.Error(codes.InvalidArgument, "answers")
		}
		next.Answers = append(next.Answers, a)
	}
	next.Answers = normalAnswers(next.Answers)
	out := &epochsv1.PlanReflections{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SavePlanReflection", out, func(tx pgx.Tx, now time.Time) error {
		student, first, sg, err := studentSight(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !sg.edit {
			return status.Error(codes.PermissionDenied, "student")
		}
		e, err := epochOf(ctx, tx, catalog.Day(now), req.GetEpochId())
		if err != nil {
			return err
		}
		today := catalog.Day(now)
		if today.After(e.last) {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		if week != "" {
			weeks, err := offerings.SchoolWeeks(ctx, tx, e.id)
			if err != nil {
				return err
			}
			found := false
			for _, w := range weeks {
				found = found || dateText(w) == week
			}
			if !found {
				return status.Error(codes.InvalidArgument, "week_start")
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reflections:' || $1 || $2))`, student, e.id); err != nil {
			return err
		}
		var weekArg *string
		if week != "" {
			weekArg = &week
		}
		var raw []byte
		err = tx.QueryRow(ctx, `SELECT payload FROM plan_reflections WHERE student_id = $1::uuid AND epoch_id = $2::uuid AND week_start IS NOT DISTINCT FROM $3::date`,
			student, e.id, weekArg).Scan(&raw)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		cur := &epochsv1.StoredPlanReflection{}
		if len(raw) > 0 {
			if err := proto.Unmarshal(raw, cur); err != nil {
				return err
			}
		}
		cur.Answers = normalAnswers(cur.Answers)
		if len(raw) == 0 || !proto.Equal(cur, next) {
			body, err := proto.MarshalOptions{Deterministic: true}.Marshal(next)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO plan_reflections (student_id, epoch_id, week_start, payload, updated_by, updated_at) VALUES ($1::uuid, $2::uuid, $3::date, $4, $5::uuid, $6)
				ON CONFLICT (student_id, epoch_id, week_start) DO UPDATE SET payload = EXCLUDED.payload, updated_by = EXCLUDED.updated_by,
				       updated_at = EXCLUDED.updated_at, row_version = plan_reflections.row_version + 1`, student, e.id, weekArg, body, p.UserID, now); err != nil {
				return err
			}
			if err := announce(ctx, tx, now, student, NotesEventType, student, &epochsv1.PlanNotesChanged{StudentId: student, EpochId: e.id}); err != nil {
				return err
			}
		}
		v, err := reflectionsView(ctx, tx, today, student, first, e, true)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
	if err != nil {
		return nil, s.done("saving the reflection", err)
	}
	return &epochsv1.SavePlanReflectionResponse{Reflections: out}, nil
}

// goalView reads the goal of a student for an epoch.
func goalView(ctx context.Context, db catalog.DB, today time.Time, student string, e epochFacts, can bool) (*epochsv1.MyGoal, error) {
	var goal string
	err := db.QueryRow(ctx, `SELECT my_goal FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, e.id).Scan(&goal)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	over := today.After(e.last)
	return &epochsv1.MyGoal{StudentId: student, EpochId: e.id, Goal: goal, CanEdit: can && !over, Over: over}, nil
}

// GetMyGoal reads the goal of an epoch. See the contract in completions.proto.
func (s *Service) GetMyGoal(ctx context.Context, req *epochsv1.GetMyGoalRequest) (*epochsv1.GetMyGoalResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if req.GetEpochId() == "" {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	now := s.clock.Now()
	student, _, sg, err := studentSight(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("reading the sight", err)
	}
	e, err := epochOf(ctx, s.db, catalog.Day(now), req.GetEpochId())
	if err != nil {
		return nil, s.done("reading the epoch", err)
	}
	out, err := goalView(ctx, s.db, catalog.Day(now), student, e, sg.edit)
	if err != nil {
		return nil, s.done("reading the goal", err)
	}
	return &epochsv1.GetMyGoalResponse{Goal: out}, nil
}

// SaveMyGoal saves the goal of an epoch. See the contract in completions.proto.
func (s *Service) SaveMyGoal(ctx context.Context, req *epochsv1.SaveMyGoalRequest) (*epochsv1.SaveMyGoalResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if req.GetEpochId() == "" {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	goal := strings.TrimSpace(req.GetGoal())
	if utf8.RuneCountInString(goal) > maxGoal {
		return nil, status.Error(codes.InvalidArgument, "goal")
	}
	out := &epochsv1.MyGoal{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveMyGoal", out, func(tx pgx.Tx, now time.Time) error {
		student, _, sg, err := studentSight(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !sg.edit {
			return status.Error(codes.PermissionDenied, "student")
		}
		e, err := epochOf(ctx, tx, catalog.Day(now), req.GetEpochId())
		if err != nil {
			return err
		}
		today := catalog.Day(now)
		if today.After(e.last) {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('goal:' || $1 || $2))`, student, e.id); err != nil {
			return err
		}
		var was string
		err = tx.QueryRow(ctx, `SELECT my_goal FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, e.id).Scan(&was)
		missing := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !missing {
			return err
		}
		if missing && goal == "" || !missing && was == goal {
			v, err := goalView(ctx, tx, today, student, e, true)
			if err != nil {
				return err
			}
			proto.Merge(out, v)
			return nil
		}
		if missing {
			// A draft plan is made when the student has none; its state is never changed by a goal.
			if _, err := plans.PlanFor(ctx, tx, now, student, e.id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE epoch_plans SET my_goal = $3 WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, e.id, goal); err != nil {
			return err
		}
		if err := announce(ctx, tx, now, student, NotesEventType, student, &epochsv1.PlanNotesChanged{StudentId: student, EpochId: e.id}); err != nil {
			return err
		}
		v, err := goalView(ctx, tx, today, student, e, true)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
	if err != nil {
		return nil, s.done("saving the goal", err)
	}
	return &epochsv1.SaveMyGoalResponse{Goal: out}, nil
}
