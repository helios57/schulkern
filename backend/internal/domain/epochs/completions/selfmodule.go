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
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The completion of an approved self module (slice 2F.2; REQ-CUST-ACAD-018, UJ-16.S13): the coach of the student (the school admin
// too) records status and comment; it shows as recorded by her, and the entry tells nobody, as for the completion of an offering; the
// one that completes the epoch sends the one notice of the epoch (package evaluation, slice 2F.10).

// selfFacts are the self module's student, title and whether the caller records it.
type selfFacts struct {
	student, epoch, title string
	records               bool
	// feedback: the student is on a feedback level, so her self modules have no completion (slice 2F.12).
	feedback bool
}

// selfFactsOf reads an APPROVED self module; NOT_FOUND "self_module" for any other.
func selfFactsOf(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, id string) (selfFacts, error) {
	var f selfFacts
	err := db.QueryRow(ctx, `
		SELECT sm.student_id::text, sm.epoch_id::text, sm.title FROM self_modules sm WHERE sm.self_module_id = $1::uuid AND sm.state = 'APPROVED'`, id).
		Scan(&f.student, &f.epoch, &f.title)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, status.Error(codes.NotFound, "self_module")
	}
	if err != nil {
		return f, err
	}
	e, err := catalog.Find(ctx, db, f.epoch)
	if err != nil {
		return f, err
	}
	coach, err := catalog.CoachFor(ctx, db, catalog.Day(now), e, f.student)
	if err != nil {
		return f, err
	}
	f.records = p.Roles.Has(authz.RoleSchoolAdmin) || (coach != "" && coach == p.UserID)
	switch err := refuseFeedbackLevel(ctx, db, now, f.epoch, f.student); status.Code(err) {
	case codes.OK:
	case codes.FailedPrecondition:
		f.feedback = true
	default:
		return f, err
	}
	return f, nil
}

func selfView(ctx context.Context, db catalog.DB, f selfFacts, id string) (*epochsv1.SelfModuleCompletion, error) {
	out := &epochsv1.SelfModuleCompletion{SelfModuleId: id, CanRecord: f.records && !f.feedback, FeedbackLevel: f.feedback}
	if f.feedback {
		return out, nil
	}
	var st string
	var at *time.Time
	err := db.QueryRow(ctx, `
		SELECT mc.status, mc.comment, coalesce(u.first_name || ' ' || u.last_name, ''), mc.recorded_at
		FROM self_module_completions mc LEFT JOIN users u ON u.user_id = mc.recorded_by WHERE mc.self_module_id = $1::uuid`, id).
		Scan(&st, &out.Comment, &out.RecordedByName, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Status = statusOf(st)
	if at != nil {
		out.RecordedOn = localDate(catalog.Day(*at))
	}
	return out, nil
}

// GetSelfModuleCompletion reads the completion of an approved self module. See the contract in completions.proto.
func (s *Service) GetSelfModuleCompletion(ctx context.Context, req *epochsv1.GetSelfModuleCompletionRequest) (*epochsv1.GetSelfModuleCompletionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionStudentPlansRead) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id := req.GetSelfModuleId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "self_module_id")
	}
	f, err := selfFactsOf(ctx, s.db, p, s.clock.Now(), id)
	if err != nil {
		return nil, s.done("reading the self module", err)
	}
	out, err := selfView(ctx, s.db, f, id)
	if err != nil {
		return nil, s.done("reading the self module completion", err)
	}
	return &epochsv1.GetSelfModuleCompletionResponse{Completion: out}, nil
}

// RecordSelfModuleCompletion records the completion of an approved self module. See the contract in completions.proto.
func (s *Service) RecordSelfModuleCompletion(ctx context.Context, req *epochsv1.RecordSelfModuleCompletionRequest) (*epochsv1.RecordSelfModuleCompletionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionCoachPlans) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id := req.GetSelfModuleId()
	if !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "self_module_id")
	}
	if req.GetStatus() != epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED && req.GetStatus() != epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED {
		return nil, status.Error(codes.InvalidArgument, "status")
	}
	comment := strings.TrimSpace(req.GetComment())
	if utf8.RuneCountInString(comment) > maxText {
		return nil, status.Error(codes.InvalidArgument, "comment")
	}
	next := Completed
	if req.GetStatus() == epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED {
		next = NotCompleted
	}
	out := &epochsv1.SelfModuleCompletion{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RecordSelfModuleCompletion", out, func(tx pgx.Tx, now time.Time) error {
		f, err := selfFactsOf(ctx, tx, p, now, id)
		if err != nil {
			return err
		}
		if !f.records {
			return status.Error(codes.PermissionDenied, "self_module")
		}
		if f.feedback {
			return status.Error(codes.FailedPrecondition, "feedback_level")
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, id); err != nil {
			return err
		}
		var was, wasComment string
		err = tx.QueryRow(ctx, `SELECT status, comment FROM self_module_completions WHERE self_module_id = $1::uuid`, id).Scan(&was, &wasComment)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if was == next && wasComment == comment {
			v, err := selfView(ctx, tx, f, id)
			if err != nil {
				return err
			}
			proto.Merge(out, v)
			return nil
		}
		// The plan before the entry, which completes the epoch when it is the last one (slice 2F.10).
		plan, err := plans.PlanFor(ctx, tx, now, f.student, f.epoch)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO self_module_completions (self_module_id, status, comment, recorded_by, recorded_at)
			VALUES ($1::uuid, $2, $3, $4::uuid, $5)
			ON CONFLICT (self_module_id) DO UPDATE SET status = EXCLUDED.status, comment = EXCLUDED.comment, recorded_by = EXCLUDED.recorded_by,
			       recorded_at = EXCLUDED.recorded_at, row_version = self_module_completions.row_version + 1`, id, next, comment, p.UserID, now); err != nil {
			return err
		}
		if err := evaluation.SettleAlone(ctx, tx, p.UserID, now, plan); err != nil {
			return err
		}
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), f.student)
		if err != nil {
			return err
		}
		scopes := []string{events.ScopeOffice, events.ScopeTeachers}
		for _, u := range circle {
			if sc := events.UserScope(u); !contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
		payload, err := proto.Marshal(&epochsv1.CompletionsChanged{SelfModuleId: id})
		if err != nil {
			return err
		}
		if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: id, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
			return err
		}
		v, err := selfView(ctx, tx, f, id)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
	if err != nil {
		return nil, s.done("recording the self module completion", err)
	}
	return &epochsv1.RecordSelfModuleCompletionResponse{Completion: out}, nil
}
