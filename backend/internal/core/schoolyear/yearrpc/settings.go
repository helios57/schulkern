package yearrpc

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"google.golang.org/protobuf/proto"
)

var rules = map[string]corev1.YearCoachRule{schoolyear.CoachStays: corev1.YearCoachRule_YEAR_COACH_RULE_KEEP, schoolyear.CoachOpen: corev1.YearCoachRule_YEAR_COACH_RULE_OPEN}

func settingsOf(s *corev1.YearSettings) schoolyear.Settings {
	out := schoolyear.Settings{LastGrade: int(s.GetLastGrade()), CheckWeeks: s.GetCheckWeeks(), WaitMinutes: int(s.GetReleaseWaitMinutes())}
	for name, rule := range rules {
		if rule == s.GetCoachOnLevelChange() {
			out.CoachRule = name
		}
	}
	return out
}

// GetYearSettings reads the settings of the preparation (slice 11A.2c, REQ-CUST-GOV-063; UJ-07.S34).
func (s *Service) GetYearSettings(ctx context.Context, _ *corev1.GetYearSettingsRequest) (*corev1.GetYearSettingsResponse, error) {
	out := &corev1.GetYearSettingsResponse{}
	err := s.run.Read(ctx, "reading the settings of the preparation", func(tx pgx.Tx, _ time.Time) error {
		is, err := schoolyear.ReadSettings(ctx, tx)
		if err != nil {
			return err
		}
		out.Settings = &corev1.YearSettings{LastGrade: int32(is.LastGrade), CoachOnLevelChange: rules[is.CoachRule], CheckWeeks: is.CheckWeeks, ReleaseWaitMinutes: int32(is.WaitMinutes)}
		y, ok, err := schoolyear.InPreparation(ctx, tx)
		if err != nil || !ok {
			return err
		}
		children, err := schoolyear.Children(ctx, tx, y.ID, y.First)
		if err != nil {
			return err
		}
		for _, n := range schoolyear.FinishingWith(children) {
			out.Finish = append(out.Finish, int32(n))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveYearSettings saves them. The proposal is computed at every read, so it follows at once.
func (s *Service) SaveYearSettings(ctx context.Context, req *corev1.SaveYearSettingsRequest) (*corev1.SaveYearSettingsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveYearSettingsResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveYearSettings", out, func(tx pgx.Tx, now time.Time) error {
		if err := schoolyear.SaveSettings(ctx, tx, now, schoolyear.Actor{UserID: p.UserID, Roles: p.Roles}, settingsOf(req.GetOpened()), settingsOf(req.GetSettings())); err != nil {
			return answer(err)
		}
		y, ok, err := schoolyear.InPreparation(ctx, tx)
		if err != nil || !ok {
			return err
		}
		return s.tell(ctx, tx, now, y.ID)
	})
}

// tell tells the open pages that the preparation is another one: those of the office, and those of the team that has a part of it.
func (s *Service) tell(ctx context.Context, tx pgx.Tx, now time.Time, yearID string) error {
	if s.changed != nil {
		if err := s.changed(ctx, tx, now, yearID); err != nil {
			return err
		}
	}
	// An empty message always marshals.
	payload, _ := proto.Marshal(&corev1.YearPreparationChanged{})
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: EventType, EntityID: yearID, RowVersion: now.UnixMicro(), Payload: payload})
}
