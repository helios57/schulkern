package schedules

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
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// settingsProto is the rules as the settings page shows them: every level of the school, also one without mandatory half-days.
func (s *Service) settingsProto(ctx context.Context, db Querier, r rules) (*schedulesv1.ScheduleSettings, error) {
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, err
	}
	out := &schedulesv1.ScheduleSettings{MinHalfDays: int32(r.minimum), NoticeDays: int32(r.notice), EpochStartOnly: r.epochStart, Version: r.version,
		HasEpochs: s.hooks.HasTerms()}
	for _, l := range levels {
		out.Levels = append(out.Levels, &schedulesv1.LevelHalfDays{LevelId: l.ID, Name: l.Name, Mandatory: r.mandatory[l.ID].String()})
	}
	return out, nil
}

// text is the rules as the audit trail stores them before and after a change.
func text(p *schedulesv1.ScheduleSettings) string {
	type level struct {
		Name      string `json:"name"`
		Mandatory string `json:"mandatory"`
	}
	v := struct {
		Minimum    int32   `json:"minimum"`
		Notice     int32   `json:"notice_days"`
		EpochStart bool    `json:"epoch_start"`
		Levels     []level `json:"levels"`
	}{Minimum: p.MinHalfDays, Notice: p.NoticeDays, EpochStart: p.EpochStartOnly, Levels: []level{}}
	for _, l := range p.Levels {
		if l.Mandatory != halfdays.Mask(0).String() {
			v.Levels = append(v.Levels, level{l.Name, l.Mandatory})
		}
	}
	b, _ := json.Marshal(v) // plain structs always marshal
	return string(b)
}

// GetScheduleSettings returns the rules of the school.
func (s *Service) GetScheduleSettings(ctx context.Context, _ *schedulesv1.GetScheduleSettingsRequest) (*schedulesv1.GetScheduleSettingsResponse, error) {
	out := &schedulesv1.GetScheduleSettingsResponse{}
	err := s.read(ctx, func(tx pgx.Tx) error {
		r, err := loadRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Settings, err = s.settingsProto(ctx, tx, r)
		return err
	})
	if err != nil {
		return nil, s.done("reading the settings", err)
	}
	return out, nil
}

// SaveScheduleSettings saves the rules; approved timetables stay as they are.
func (s *Service) SaveScheduleSettings(ctx context.Context, req *schedulesv1.SaveScheduleSettingsRequest) (*schedulesv1.SaveScheduleSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case req.GetMinHalfDays() < minHalfDays || req.GetMinHalfDays() > halfdays.Count:
		return nil, status.Error(codes.InvalidArgument, "min_half_days")
	case req.GetNoticeDays() < 0 || req.GetNoticeDays() > maxNoticeDays:
		return nil, status.Error(codes.InvalidArgument, "notice_days")
	}
	mandatory := map[string]halfdays.Mask{}
	for _, l := range req.GetLevels() {
		if _, twice := mandatory[l.GetLevelId()]; twice || !isUUID(l.GetLevelId()) {
			return nil, status.Error(codes.InvalidArgument, "levels")
		}
		m, err := halfdays.Parse(l.GetMandatory())
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "mandatory")
		}
		mandatory[l.GetLevelId()] = m
	}
	out := &schedulesv1.SaveScheduleSettingsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveScheduleSettings", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM schedule_settings FOR UPDATE`); err != nil {
			return err
		}
		r, err := loadRules(ctx, tx, false)
		if err != nil {
			return err
		}
		if r.version != req.GetExpectedVersion() {
			return status.Error(codes.Aborted, "version")
		}
		before, err := s.settingsProto(ctx, tx, r)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, l := range before.Levels {
			known[l.LevelId] = true
		}
		if _, err := tx.Exec(ctx, `DELETE FROM schedule_level_halfdays`); err != nil {
			return err
		}
		for id, m := range mandatory {
			if !known[id] {
				return status.Error(codes.InvalidArgument, "levels")
			}
			if m == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schedule_level_halfdays (level_id, mandatory_mask) VALUES ($1::uuid, $2::text::bit(10))`, id, m.String()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE schedule_settings SET min_halfdays = $1, notice_days = $2, epoch_start_only = $3, row_version = row_version + 1`,
			req.GetMinHalfDays(), req.GetNoticeDays(), req.GetEpochStartOnly()); err != nil {
			return err
		}
		if r, err = loadRules(ctx, tx, false); err != nil {
			return err
		}
		if out.Settings, err = s.settingsProto(ctx, tx, r); err != nil {
			return err
		}
		out.SavedAt = timestamppb.New(now)
		if text(before) == text(out.Settings) {
			return nil
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "half_days", Before: text(before), After: text(out.Settings)}); err != nil {
			return err
		}
		payload, err := proto.Marshal(&schedulesv1.ScheduleSettingsChanged{})
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: EventSettings, EntityID: audit.SchoolID,
			RowVersion: r.version, Payload: payload})
	})
	if err != nil {
		return nil, s.done("saving the settings", err)
	}
	return out, nil
}
