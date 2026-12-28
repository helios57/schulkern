package reports

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/texts"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The settings *Erklärungen zur Modulübersicht* (REQ-CUST-ACAD-102, -103; UJ-17.S215, E217; board SettingsSchool).

// OverviewAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school): title, body and percent before and after
// as JSON; "standard": true stands for the text of the program.
const OverviewAuditField = "overview_explanation"

// OverviewEventType is the live event of a change (scope school).
const OverviewEventType = "schulkern.epochs.v1.OverviewSettingsChanged"

const (
	maxExplanationTitle = 120
	maxExplanationBody  = 4000
)

func overviewProto(o catalog.OverviewSettings, l i18n.Locale) *epochsv1.OverviewSettings {
	title, body := o.Text(l)
	return &epochsv1.OverviewSettings{Title: title, Body: body, PassPercent: int32(o.PassPercent), RowVersion: o.Version}
}

func overviewJSON(o catalog.OverviewSettings) string {
	b, _ := json.Marshal(struct {
		Standard bool   `json:"standard,omitempty"`
		Title    string `json:"title,omitempty"`
		Body     string `json:"body,omitempty"`
		Percent  int    `json:"percent"`
	}{!o.Written, o.Title, o.Body, o.PassPercent}) // plain values always marshal
	return string(b)
}

// localeOf is the language a person reads the program in.
func localeOf(ctx context.Context, db settings.DB, user string) (i18n.Locale, error) {
	var tag string
	err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, user).Scan(&tag)
	return i18n.Parse(tag), err
}

// overviewFrom checks what was typed. The text of the program, in whatever language, is stored as such.
func overviewFrom(in *epochsv1.OverviewSettings) (catalog.OverviewSettings, error) {
	body := strings.TrimSpace(strings.ReplaceAll(in.GetBody(), "\r\n", "\n"))
	o := catalog.OverviewSettings{Written: true, Title: strings.Join(strings.Fields(in.GetTitle()), " "), Body: body, PassPercent: int(in.GetPassPercent())}
	switch {
	case utf8.RuneCountInString(o.Title) > maxExplanationTitle:
		return o, command.Invalid("title")
	case utf8.RuneCountInString(o.Body) > maxExplanationBody:
		return o, command.Invalid("body")
	case o.PassPercent < 1 || o.PassPercent > 100:
		return o, command.Invalid("pass_percent")
	}
	if _, err := texts.Used(catalog.OverviewWords, o.Title, o.Body); err != nil {
		return o, err
	}
	for _, l := range i18n.Locales {
		if title, body := catalog.StandardExplanation(l); o.Title == title && o.Body == body {
			o.Written, o.Title, o.Body = false, "", ""
		}
	}
	return o, nil
}

// GetOverviewSettings reads the settings. See the contract in reports.proto.
func (s *Service) GetOverviewSettings(ctx context.Context, _ *epochsv1.GetOverviewSettingsRequest) (*epochsv1.GetOverviewSettingsResponse, error) {
	p, err := caller(ctx, authz.ActionSettings)
	if err != nil {
		return nil, err
	}
	l, err := localeOf(ctx, s.db, p.UserID)
	if err != nil {
		return nil, s.done("reading a language", err)
	}
	o, err := catalog.ReadOverviewSettings(ctx, s.db)
	if err != nil {
		return nil, s.done("reading the settings of the overview", err)
	}
	school, err := settings.ReadSchool(ctx, s.db)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	out := &epochsv1.GetOverviewSettingsResponse{Settings: overviewProto(o, l), Placeholders: catalog.OverviewWords, Shown: o.Shown(l, school.Name)}
	out.StandardTitle, out.StandardBody = catalog.StandardExplanation(l)
	return out, nil
}

// PreviewOverviewSettings shows a text as it would look. See the contract in reports.proto.
func (s *Service) PreviewOverviewSettings(ctx context.Context, req *epochsv1.PreviewOverviewSettingsRequest) (*epochsv1.PreviewOverviewSettingsResponse, error) {
	p, err := caller(ctx, authz.ActionSettings)
	if err != nil {
		return nil, err
	}
	o, err := overviewFrom(req.GetSettings())
	if err != nil {
		return nil, err
	}
	l, err := localeOf(ctx, s.db, p.UserID)
	if err != nil {
		return nil, s.done("reading a language", err)
	}
	school, err := settings.ReadSchool(ctx, s.db)
	if err != nil {
		return nil, s.done("reading the school", err)
	}
	return &epochsv1.PreviewOverviewSettingsResponse{Shown: o.Shown(l, school.Name)}, nil
}

// SaveOverviewSettings saves the settings. See the contract in reports.proto.
func (s *Service) SaveOverviewSettings(ctx context.Context, req *epochsv1.SaveOverviewSettingsRequest) (*epochsv1.SaveOverviewSettingsResponse, error) {
	p, err := caller(ctx, authz.ActionSettings)
	if err != nil {
		return nil, err
	}
	after, err := overviewFrom(req.GetSettings())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveOverviewSettingsResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveOverviewSettings", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('overview_settings'))`); err != nil {
			return err
		}
		l, err := localeOf(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		school, err := settings.ReadSchool(ctx, tx)
		if err != nil {
			return err
		}
		before, err := catalog.ReadOverviewSettings(ctx, tx)
		if err != nil {
			return err
		}
		after.Version = before.Version
		same := after == before
		if !same {
			if req.GetSettings().GetRowVersion() != before.Version {
				return command.Stale()
			}
			after.Version++
		}
		out.Settings, out.Shown = overviewProto(after, l), after.Shown(l, school.Name)
		if same {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO overview_settings (title, body, pass_percent, updated_by, updated_at) VALUES (CASE WHEN $1 THEN $2 END, CASE WHEN $1 THEN $3 END, $4, $5::uuid, $6)
			ON CONFLICT (only_row) DO UPDATE SET title = EXCLUDED.title, body = EXCLUDED.body, pass_percent = EXCLUDED.pass_percent, updated_by = EXCLUDED.updated_by,
			       updated_at = EXCLUDED.updated_at, row_version = overview_settings.row_version + 1`,
			after.Written, after.Title, after.Body, after.PassPercent, p.UserID, now); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: OverviewAuditField, Before: overviewJSON(before), After: overviewJSON(after)}); err != nil {
			return err
		}
		payload, err := proto.Marshal(&epochsv1.OverviewSettingsChanged{})
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: OverviewEventType, EntityID: audit.SchoolID,
			RowVersion: now.UnixMicro(), Payload: payload})
	})
}
