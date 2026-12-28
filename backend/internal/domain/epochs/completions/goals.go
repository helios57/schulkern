package completions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The individual learning goals of one participant (slice 2F.5; REQ-CUST-ACAD-031; UJ-16.S28, E15 to E19; PROFILES §3, "Module
// completion (with a participant's individual learning goals)"): the teachers of the offering and the school admin replace the
// module's goals for one participant, or take the replacement back, until the completion of the enrolment is recorded.

// The limits of the goals.
const (
	maxGoals    = 15
	maxGoalText = 200
)

// cleanGoals trims each line, drops the blank ones and checks the limits; INVALID_ARGUMENT "goals_count" or "goals_length".
func cleanGoals(lines []string) ([]string, error) {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	if len(out) > maxGoals {
		return nil, status.Error(codes.InvalidArgument, "goals_count")
	}
	for _, l := range out {
		if utf8.RuneCountInString(l) > maxGoalText {
			return nil, status.Error(codes.InvalidArgument, "goals_length")
		}
	}
	return out, nil
}

// carry moves the student's self-ratings from the goals she had to the goals she gets: a goal whose text is unchanged keeps its
// rating wherever it now stands; a rated goal that is gone leaves its rating behind, and the goal at its position, if it is new, is
// marked to be rated again.
func carry(st *epochsv1.StoredSelfReflection, was, now []string) {
	rated := func(i int) bool {
		return i < len(st.Levels) && st.Levels[i] != epochsv1.GoalLevel_GOAL_LEVEL_UNSPECIFIED
	}
	used := make([]bool, len(was))
	levels := make([]epochsv1.GoalLevel, len(now))
	from := make([]int, len(now))
	for j, g := range now {
		from[j] = -1
		for i, w := range was {
			if !used[i] && w == g {
				used[i], from[j] = true, i
				break
			}
		}
		if from[j] >= 0 && from[j] < len(st.Levels) {
			levels[j] = st.Levels[from[j]]
		}
	}
	var rerate []int32
	for j := range now {
		if from[j] < 0 && j < len(was) && !used[j] && rated(j) {
			rerate = append(rerate, int32(j))
		}
	}
	st.Levels, st.Rerate = levels, rerate
}

// SetIndividualGoals sets or resets the learning goals of one participant. See the contract in completions.proto.
func (s *Service) SetIndividualGoals(ctx context.Context, req *epochsv1.SetIndividualGoalsRequest) (*epochsv1.SetIndividualGoalsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionCompletionRecord) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id := req.GetEnrolmentId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	goals, err := cleanGoals(req.GetGoals())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SetIndividualGoalsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetIndividualGoals", out, func(tx pgx.Tx, now time.Time) error {
		var offering string
		err := tx.QueryRow(ctx, `SELECT offering_id::text FROM enrolments WHERE enrolment_id = $1::uuid`, id).Scan(&offering)
		if errors.Is(err, pgx.ErrNoRows) {
			return denied(p, status.Error(codes.NotFound, "enrolment"))
		}
		if err != nil {
			return err
		}
		// The sheet of the offering and the self-reflection are written by others too: one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, offering); err != nil {
			return err
		}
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
		var teaches bool
		var own, module []string
		var actor, title string
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid),
			       en.individual_goals, m.learning_goals, m.title || coalesce(' · ' || o.group_label, ''),
			       (SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = $2::uuid)
			FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
			WHERE en.enrolment_id = $1::uuid`, id, p.UserID).Scan(&teaches, &own, &module, &title, &actor); err != nil {
			return err
		}
		if !teaches && !p.Roles.Has(authz.RoleSchoolAdmin) {
			return status.Error(codes.PermissionDenied, "enrolment")
		}
		if r.recorded {
			return status.Error(codes.FailedPrecondition, "completion_recorded")
		}
		next := goals
		kind := KindGoalsSet
		if req.GetToModule() {
			next, kind = module, KindGoalsReset
		}
		same := slices.Equal(next, r.goals)
		if req.GetToModule() {
			same = !r.individual
		}
		if !same {
			var column []string
			if !req.GetToModule() {
				column = next
			}
			if _, err := tx.Exec(ctx, `UPDATE enrolments SET individual_goals = $2, updated_at = $3, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`,
				id, column, now); err != nil {
				return err
			}
			if len(r.stored) > 0 {
				st, err := storedOf(r.stored)
				if err != nil {
					return err
				}
				carry(st, r.goals, next)
				raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(normal(st))
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE self_reflections SET payload = $2, updated_by = $3::uuid, updated_at = $4, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`,
					id, raw, p.UserID, now); err != nil {
					return err
				}
			}
			circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), r.student, r.offering)
			if err != nil {
				return err
			}
			batch := notify.NewBatch(p.UserID, now)
			if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: r.student, RelatedID: r.offering,
				Params: notify.Params{Before: title, Subject: actor}}, circle...); err != nil {
				return err
			}
			if err := batch.Close(ctx, tx); err != nil {
				return err
			}
			scopes := []string{events.ScopeOffice, events.ScopeTeachers}
			for _, u := range circle {
				if sc := events.UserScope(u); !contains(scopes, sc) {
					scopes = append(scopes, sc)
				}
			}
			for _, ev := range []struct {
				typ     string
				payload proto.Message
			}{{ReflectionEventType, &epochsv1.SelfReflectionChanged{EnrolmentId: id}}, {EventType, &epochsv1.CompletionsChanged{OfferingId: r.offering}}} {
				payload, err := proto.Marshal(ev.payload)
				if err != nil {
					return err
				}
				if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: ev.typ, EntityID: id, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
					return err
				}
			}
		}
		f, err := facts(ctx, tx, p, r.offering)
		if err != nil {
			return err
		}
		v, err := view(ctx, tx, p, now, r.offering, f)
		if err != nil {
			return err
		}
		for _, row := range v.Rows {
			if row.EnrolmentId == id {
				out.Row = row
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("setting the individual goals", err)
	}
	return &epochsv1.SetIndividualGoalsResponse{Row: out.Row}, nil
}
