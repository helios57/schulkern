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
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The self-reflection of an enrolment (slice 2F.3; REQ-CUST-ACAD-020; UJ-15.S27, E12, E15, E16; PROFILES §3, "Self-reflection: fill
// in / view"): the student, or a guardian of a child without a login, rates the learning goals and answers three questions before the
// assessment, and after the completion is recorded fills in a short review. The first part is read-only once the completion is
// recorded. Nothing is required and saving tells nobody; the open screens of her circle, every teacher and the office follow live.

// ReflectionEventType is the live event of a self-reflection saved.
const ReflectionEventType = "schulkern.epochs.v1.SelfReflectionChanged"

// answers is the number of answers before the assessment.
const answers = 3

// sight is what a caller may do with one student's school data in this slice.
type sight struct {
	read, edit bool
}

// sightOf decides who reads a student's completions and self-reflection and who fills the latter in: the student herself and a
// guardian with custody or academic view who is not information only read; a guardian fills in for a child without a login; every
// teacher and the school admin read when staff is set. Anyone else (another student, an information-only guardian, the secretary)
// has no sight.
func sightOf(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, student string, staff bool) (sight, error) {
	var own string
	err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&own)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sight{}, err
	}
	if own == student {
		return sight{read: true, edit: true}, nil
	}
	if staff && (p.Roles.Has(authz.RoleTeacher) || p.Roles.Has(authz.RoleSchoolAdmin)) {
		return sight{read: true}, nil
	}
	rel, err := people.Relations(ctx, db, catalog.Day(now), p.UserID)
	if err != nil {
		return sight{}, err
	}
	if !p.Roles.Has(authz.RoleGuardian) || !rel.ActsFor(student) {
		return sight{}, nil
	}
	var login bool
	if err := db.QueryRow(ctx, `SELECT user_id IS NOT NULL FROM students WHERE student_id = $1::uuid`, student).Scan(&login); err != nil {
		return sight{}, err
	}
	return sight{read: true, edit: !login}, nil
}

// reflection is what a self-reflection depends on: the enrolment's student, offering and completion.
type reflection struct {
	student, firstName, offering, title, topic, teachers string
	epochNumber                                          int
	goals                                                []string
	individual                                           bool
	recorded                                             bool
	assessed                                             *time.Time
	sheet                                                []byte
	stored                                               []byte
}

// reflectionOf reads a confirmed, non-trial enrolment with its offering, its sheet and the saved self-reflection; NOT_FOUND
// "enrolment" for any other.
func reflectionOf(ctx context.Context, db catalog.DB, enrolment string) (reflection, error) {
	var r reflection
	err := db.QueryRow(ctx, `
		SELECT pl.student_id::text, st.first_name, o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), coalesce(o.topic, ''),
		       ep.number, coalesce(en.individual_goals, m.learning_goals), en.individual_goals IS NOT NULL, mc.enrolment_id IS NOT NULL, mc.assessed_on, mc.goal_ratings, sr.payload,
		       coalesce((SELECT string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.last_name, u.first_name)
		                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id), '')
		FROM enrolments en
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		JOIN epochs ep ON ep.epoch_id = o.epoch_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		LEFT JOIN self_reflections sr ON sr.enrolment_id = en.enrolment_id
		WHERE en.enrolment_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.trial`, enrolment).
		Scan(&r.student, &r.firstName, &r.offering, &r.title, &r.topic, &r.epochNumber, &r.goals, &r.individual, &r.recorded, &r.assessed, &r.sheet, &r.stored, &r.teachers)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, status.Error(codes.NotFound, "enrolment")
	}
	return r, err
}

// storedOf reads the payload of a self-reflection, normalised: no trailing unrated goals and exactly three answers.
func storedOf(raw []byte) (*epochsv1.StoredSelfReflection, error) {
	s := &epochsv1.StoredSelfReflection{}
	if len(raw) > 0 {
		if err := proto.Unmarshal(raw, s); err != nil {
			return nil, err
		}
	}
	return normal(s), nil
}

func normal(s *epochsv1.StoredSelfReflection) *epochsv1.StoredSelfReflection {
	for n := len(s.Levels); n > 0 && s.Levels[n-1] == epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED; n-- {
		s.Levels = s.Levels[:n-1]
	}
	for len(s.Answers) < answers {
		s.Answers = append(s.Answers, "")
	}
	return s
}

// firstPartSame tells whether two self-reflections agree on the ratings and the answers, the part that is read-only once the
// completion is recorded.
func firstPartSame(a, b *epochsv1.StoredSelfReflection) bool {
	if len(a.Levels) != len(b.Levels) || len(a.Answers) != len(b.Answers) {
		return false
	}
	for i := range a.Levels {
		if a.Levels[i] != b.Levels[i] {
			return false
		}
	}
	for i := range a.Answers {
		if a.Answers[i] != b.Answers[i] {
			return false
		}
	}
	return true
}

// cut keeps the ratings of the first n goals: a goal the module lost before the completion was recorded has no place on the sheet, so
// its rating is no part of what is read-only.
func cut(s *epochsv1.StoredSelfReflection, n int) *epochsv1.StoredSelfReflection {
	c := proto.Clone(s).(*epochsv1.StoredSelfReflection)
	if len(c.Levels) > n {
		c.Levels = c.Levels[:n]
	}
	return normal(c)
}

// reflectionView is the self-reflection with the goals as they are shown: the sheet's goals with the teacher's rating once the
// completion is recorded, else the module's current goals.
func reflectionView(enrolment string, r reflection, can bool) (*epochsv1.SelfReflection, error) {
	st, err := storedOf(r.stored)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SelfReflection{EnrolmentId: enrolment, StudentId: r.student, FirstName: r.firstName, OfferingId: r.offering, Title: r.title,
		EpochNumber: int32(r.epochNumber), Teachers: r.teachers, Topic: r.topic, Answers: st.Answers, Recorded: r.recorded, CanEdit: can,
		Review: &epochsv1.ReflectionReview{EstimateRight: st.EstimateRight, PreparationGood: st.PreparationGood, Next: st.Next}}
	if r.assessed != nil {
		out.AssessedOn = localDate(*r.assessed)
	}
	for _, g := range goalsOf(r.sheet, r.goals) {
		rg := &epochsv1.ReflectionGoal{Text: g.Text}
		if r.recorded {
			rg.TeacherLevel = g.Level
		}
		out.Goals = append(out.Goals, rg)
	}
	for i, l := range st.Levels {
		if i < len(out.Goals) {
			out.Goals[i].SelfLevel = l
		}
	}
	out.Individual = r.individual
	for _, at := range st.Rerate {
		if int(at) < len(out.Goals) && out.Goals[at].SelfLevel == epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED {
			out.Goals[at].Rerate = true
		}
	}
	return out, nil
}

// applySelf puts the student's own ratings next to the teacher's on a sheet.
func applySelf(goals []*epochsv1.GoalRating, raw []byte) {
	st, err := storedOf(raw)
	if err != nil {
		return
	}
	for i, l := range st.Levels {
		if i < len(goals) {
			goals[i].SelfLevel = l
		}
	}
}

// denied is what a caller without sight of an enrolment gets: PERMISSION_DENIED, also for an enrolment that does not exist, so the
// answer does not tell whether it does. A teacher and the school admin, who read every one, get NOT_FOUND for it.
func denied(p session.Principal, err error) error {
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound && (p.Roles.Has(authz.RoleTeacher) || p.Roles.Has(authz.RoleSchoolAdmin)) {
		return err
	}
	return status.Error(codes.PermissionDenied, "enrolment")
}

// GetSelfReflection reads the self-reflection of one enrolment. See the contract in completions.proto.
func (s *Service) GetSelfReflection(ctx context.Context, req *epochsv1.GetSelfReflectionRequest) (*epochsv1.GetSelfReflectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id := req.GetEnrolmentId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	r, err := reflectionOf(ctx, s.db, id)
	if err != nil {
		if status.Code(err) != codes.NotFound {
			return nil, s.done("reading the self-reflection", err)
		}
		return nil, denied(p, err)
	}
	sg, err := sightOf(ctx, s.db, s.clock.Now(), p, r.student, true)
	if err != nil {
		return nil, s.done("reading the sight", err)
	}
	if !sg.read {
		return nil, status.Error(codes.PermissionDenied, "enrolment")
	}
	out, err := reflectionView(id, r, sg.edit)
	if err != nil {
		return nil, s.done("reading the self-reflection", err)
	}
	return &epochsv1.GetSelfReflectionResponse{Reflection: out}, nil
}

// SaveSelfReflection saves the self-reflection of one enrolment. See the contract in completions.proto.
func (s *Service) SaveSelfReflection(ctx context.Context, req *epochsv1.SaveSelfReflectionRequest) (*epochsv1.SaveSelfReflectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id := req.GetEnrolmentId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	next, err := checkReflection(req)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SelfReflection{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveSelfReflection", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reflection:' || $1))`, id); err != nil {
			return err
		}
		r, err := reflectionOf(ctx, tx, id)
		if err != nil {
			if status.Code(err) != codes.NotFound {
				return err
			}
			return denied(p, err)
		}
		sg, err := sightOf(ctx, tx, now, p, r.student, false)
		if err != nil {
			return err
		}
		if !sg.edit {
			return status.Error(codes.PermissionDenied, "enrolment")
		}
		shown := len(goalsOf(r.sheet, r.goals))
		if len(next.Levels) > shown {
			return status.Error(codes.InvalidArgument, "goal_levels")
		}
		cur, err := storedOf(r.stored)
		if err != nil {
			return err
		}
		if r.recorded && !firstPartSame(cut(cur, shown), cut(next, shown)) {
			return status.Error(codes.FailedPrecondition, "reflection_locked")
		}
		next.Rerate = cur.Rerate
		raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(next)
		if err != nil {
			return err
		}
		if len(r.stored) == 0 || !proto.Equal(cur, next) {
			if _, err := tx.Exec(ctx, `
				INSERT INTO self_reflections (enrolment_id, payload, updated_by, updated_at) VALUES ($1::uuid, $2, $3::uuid, $4)
				ON CONFLICT (enrolment_id) DO UPDATE SET payload = EXCLUDED.payload, updated_by = EXCLUDED.updated_by,
				       updated_at = EXCLUDED.updated_at, row_version = self_reflections.row_version + 1`, id, raw, p.UserID, now); err != nil {
				return err
			}
			r.stored = raw
			circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), r.student, r.offering)
			if err != nil {
				return err
			}
			scopes := []string{events.ScopeOffice, events.ScopeTeachers}
			for _, u := range circle {
				if sc := events.UserScope(u); !contains(scopes, sc) {
					scopes = append(scopes, sc)
				}
			}
			payload, err := proto.Marshal(&epochsv1.SelfReflectionChanged{EnrolmentId: id})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: ReflectionEventType, EntityID: id, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
				return err
			}
		}
		v, err := reflectionView(id, r, true)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
	if err != nil {
		return nil, s.done("saving the self-reflection", err)
	}
	return &epochsv1.SaveSelfReflectionResponse{Reflection: out}, nil
}

// checkReflection validates a request and returns what it would store.
func checkReflection(req *epochsv1.SaveSelfReflectionRequest) (*epochsv1.StoredSelfReflection, error) {
	next := &epochsv1.StoredSelfReflection{}
	for _, l := range req.GetGoalLevels() {
		if l < epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED || l > epochsv1.GoalLevel_GOAL_LEVEL_VERY_GOOD {
			return nil, status.Error(codes.InvalidArgument, "goal_levels")
		}
		next.Levels = append(next.Levels, l)
	}
	if len(req.GetAnswers()) > answers {
		return nil, status.Error(codes.InvalidArgument, "answers")
	}
	for _, a := range req.GetAnswers() {
		a = strings.TrimSpace(a)
		if utf8.RuneCountInString(a) > maxText {
			return nil, status.Error(codes.InvalidArgument, "answers")
		}
		next.Answers = append(next.Answers, a)
	}
	rv := req.GetReview()
	next.Next = strings.TrimSpace(rv.GetNext())
	yes := func(v epochsv1.YesNo) bool {
		return v >= epochsv1.YesNo_YES_NO_UNSPECIFIED && v <= epochsv1.YesNo_YES_NO_NO
	}
	if utf8.RuneCountInString(next.Next) > maxText || !yes(rv.GetEstimateRight()) || !yes(rv.GetPreparationGood()) {
		return nil, status.Error(codes.InvalidArgument, "review")
	}
	next.EstimateRight, next.PreparationGood = rv.GetEstimateRight(), rv.GetPreparationGood()
	return normal(next), nil
}
