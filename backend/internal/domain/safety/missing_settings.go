package safety

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// maxTakeOver is the longest time, in minutes, after which everybody who can decide hears again.
const maxTakeOver = 60

// rules are the row of safety_settings: who hears at once of a child missing after an alarm besides the school admins, whether the parents wait, and how long
// a decision may take.
type rules struct {
	office, coach, wait bool
	takeOver            time.Duration
	version             int64
}

func readRules(ctx context.Context, db command.Querier, lock string) (rules, error) {
	var r rules
	var minutes int
	err := db.QueryRow(ctx, `SELECT evacuation_tells_office, evacuation_tells_coach, evacuation_parents_wait, take_over_minutes::int, row_version FROM safety_settings`+lock).
		Scan(&r.office, &r.coach, &r.wait, &minutes, &r.version)
	r.takeOver = time.Duration(minutes) * time.Minute
	return r, err
}

// GetSafetySettings is who is told of a child missing after an alarm.
func (s *Missing) GetSafetySettings(ctx context.Context, _ *safetyv1.GetSafetySettingsRequest) (*safetyv1.GetSafetySettingsResponse, error) {
	if _, err := missingReader(ctx, authz.ActionDailySettings); err != nil {
		return nil, err
	}
	out := &safetyv1.GetSafetySettingsResponse{}
	err := s.run.Read(ctx, "reading who is told of a missing child", func(tx pgx.Tx, _ time.Time) error {
		r, err := readRules(ctx, tx, "")
		out.Settings = &safetyv1.SafetySettings{TellsOffice: r.office, TellsCoach: r.coach, ParentsWait: r.wait, TakeOverMinutes: int32(r.takeOver / time.Minute), Version: r.version}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveSafetySettings saves it.
func (s *Missing) SaveSafetySettings(ctx context.Context, req *safetyv1.SaveSafetySettingsRequest) (*safetyv1.SaveSafetySettingsResponse, error) {
	p, err := missingReader(ctx, authz.ActionDailySettings)
	if err != nil {
		return nil, err
	}
	w := req.GetSettings()
	if n := w.GetTakeOverMinutes(); n < 1 || n > maxTakeOver {
		return nil, command.Invalid("take_over_minutes")
	}
	out := &safetyv1.SaveSafetySettingsResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveSafetySettings", out, func(tx pgx.Tx, now time.Time) error {
		was, err := readRules(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		if was.version != w.GetVersion() {
			return command.Stale()
		}
		is := rules{office: w.GetTellsOffice(), coach: w.GetTellsCoach(), wait: w.GetParentsWait(), takeOver: time.Duration(w.GetTakeOverMinutes()) * time.Minute, version: was.version}
		if out.Version = was.version; is == was {
			return nil
		}
		if err := tx.QueryRow(ctx, `UPDATE safety_settings SET evacuation_tells_office = $1, evacuation_tells_coach = $2, evacuation_parents_wait = $3, take_over_minutes = $4, row_version = row_version + 1
			RETURNING row_version`, is.office, is.coach, is.wait, w.GetTakeOverMinutes()).Scan(&out.Version); err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			Field: "missing_child", Before: was.text(), After: is.text()})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// text is the setting as the audit row holds it.
func (r rules) text() string {
	b, _ := json.Marshal(struct {
		Office  bool `json:"office"`
		Coach   bool `json:"coach"`
		Wait    bool `json:"parents_wait"`
		Minutes int  `json:"take_over_minutes"`
	}{r.office, r.coach, r.wait, int(r.takeOver / time.Minute)})
	return string(b)
}
