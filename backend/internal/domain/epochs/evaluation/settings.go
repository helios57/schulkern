package evaluation

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The reminders of open completions as a setting of the school (slice 2F.10; UJ-17.S91, E91; board SettingsSchool).

// RemindersAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school): the reminders before and
// after as {"count":3,"first":7,"second":14,"third":7}.
const RemindersAuditField = "completion_reminders"

// RemindersEventType is the live event of a change (scope school).
const RemindersEventType = "schulkern.epochs.v1.CompletionRemindersChanged"

// maxDays is the most days of a reminder.
const maxDays = 99

func remindersProto(r catalog.CompletionReminders) *epochsv1.CompletionReminders {
	return &epochsv1.CompletionReminders{Count: int32(r.Count), FirstDays: int32(r.First), SecondDays: int32(r.Second), ThirdDays: int32(r.Third), RowVersion: r.Version}
}

func remindersJSON(r catalog.CompletionReminders) string {
	b, _ := json.Marshal(struct {
		Count  int `json:"count"`
		First  int `json:"first"`
		Second int `json:"second"`
		Third  int `json:"third"`
	}{r.Count, r.First, r.Second, r.Third}) // four numbers always marshal
	return string(b)
}

// GetCompletionReminders reads the reminders that hold. See the contract in evaluation.proto.
func (s *Service) GetCompletionReminders(ctx context.Context, _ *epochsv1.GetCompletionRemindersRequest) (*epochsv1.GetCompletionRemindersResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	r, err := catalog.ReadCompletionReminders(ctx, s.pool)
	if err != nil {
		return nil, s.done("reading the reminders", err)
	}
	return &epochsv1.GetCompletionRemindersResponse{Reminders: remindersProto(r)}, nil
}

// SaveCompletionReminders saves the reminders. See the contract in evaluation.proto.
func (s *Service) SaveCompletionReminders(ctx context.Context, req *epochsv1.SaveCompletionRemindersRequest) (*epochsv1.SaveCompletionRemindersResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionSettings); err != nil {
		return nil, err
	}
	in := req.GetReminders()
	if in.GetCount() < 0 || in.GetCount() > 3 {
		return nil, status.Error(codes.InvalidArgument, "count")
	}
	for i, f := range []struct {
		name string
		days int32
	}{{"first_days", in.GetFirstDays()}, {"second_days", in.GetSecondDays()}, {"third_days", in.GetThirdDays()}} {
		if i < int(in.GetCount()) && (f.days < 1 || f.days > maxDays) {
			return nil, status.Error(codes.InvalidArgument, f.name)
		}
	}
	out := &epochsv1.SaveCompletionRemindersResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveCompletionReminders", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completion_reminder_settings'))`); err != nil {
			return err
		}
		before, err := catalog.ReadCompletionReminders(ctx, tx)
		if err != nil {
			return err
		}
		// The days of a reminder beyond the count stay as they are.
		after := before
		after.Count = int(in.GetCount())
		for i, f := range []struct {
			days *int
			in   int32
		}{{&after.First, in.GetFirstDays()}, {&after.Second, in.GetSecondDays()}, {&after.Third, in.GetThirdDays()}} {
			if i < after.Count {
				*f.days = int(f.in)
			}
		}
		if after != before {
			if in.GetRowVersion() != before.Version {
				return status.Error(codes.Aborted, "stale")
			}
			after.Version++
		}
		out.Reminders, out.SavedAt = remindersProto(after), timestamppb.New(now)
		if after == before {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO completion_reminder_settings (count, first_days, second_days, third_days, updated_by, updated_at)
			VALUES ($1, $2, $3, $4, $5::uuid, $6)
			ON CONFLICT (only_row) DO UPDATE SET count = EXCLUDED.count, first_days = EXCLUDED.first_days, second_days = EXCLUDED.second_days,
			       third_days = EXCLUDED.third_days, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at,
			       row_version = completion_reminder_settings.row_version + 1`,
			after.Count, after.First, after.Second, after.Third, p.UserID, now); err != nil {
			return err
		}
		if err := catalog.ScheduleCompletionJobs(ctx, tx, now, ""); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: RemindersAuditField, Before: remindersJSON(before), After: remindersJSON(after)}); err != nil {
			return err
		}
		payload, err := proto.Marshal(&epochsv1.CompletionRemindersChanged{})
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: RemindersEventType, EntityID: audit.SchoolID,
			RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, s.done("saving the reminders", err)
	}
	return out, nil
}
