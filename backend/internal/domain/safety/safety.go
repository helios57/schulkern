// Package safety is the feature of the attendance and the emergencies (ADR-24, PLAN Phase 7): it begins with the prepared texts of an
// urgent message to the whole school (slice 6C.0), which slice 7A.6 sends. It imports only core and the shared libraries; disabled, its
// service answers UNIMPLEMENTED and its data stays.
package safety

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "safety"

// Feature is the safety feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&safetyv1.BroadcastTemplateService_ServiceDesc, &safetyv1.AttendanceService_ServiceDesc, &safetyv1.MissingCaseService_ServiceDesc, &safetyv1.RollCallService_ServiceDesc},
		SchoolYear: feature.SchoolYear{Nothing: "who is at the school is asked on the day, and cases, drills and templates belong to no school year"},
		Register: func(r *feature.Registrar) error {
			r.Service(&safetyv1.BroadcastTemplateService_ServiceDesc, NewTemplates(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log}))
			attendance := NewAttendance(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}, r.Onsite, r.Duty)
			r.Service(&safetyv1.AttendanceService_ServiceDesc, attendance)
			r.Job(JobQuiet, attendance.Quiet)
			missing := NewMissing(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}).WithPresence(r.Presence)
			r.Service(&safetyv1.MissingCaseService_ServiceDesc, missing)
			r.Job(JobUndecided, missing.Undecided)
			r.Job(JobWindow, missing.Silent)
			calls := NewRollCalls(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}, r.Onsite, r.Duty, r.FieldKeys)
			r.Service(&safetyv1.RollCallService_ServiceDesc, calls)
			r.Job(JobRollDay, calls.PlanDay)
			r.Job(JobRollDue, calls.Due)
			if r.Pool != nil {
				if err := rollDay(context.Background(), r.Pool, r.Clock.Now(), command.Today(r.Clock.Now())); err != nil {
					return err
				}
			}
			if r.Notices != nil {
				r.Notices.Register(KindAlarm, notify.Renderer{Render: renderAlarm})
				r.Notices.Register(KindMissing, notify.Renderer{MessageInText: true, Render: renderMissing})
				r.Notices.Register(KindRollCall, notify.Renderer{MessageInText: true, Render: renderRollCall})
			}
			// Nobody mutes an alarm, and its push does not wait until the phone wakes up.
			notify.RegisterUrgent(KindMissing)
			notify.RegisterUrgent(KindAlarm)
			notify.RegisterTopic(KindMissing, i18n.NoticeTopicMissing)
			notify.RegisterCategory(KindMissing, notify.CategoryPeople)
			notify.RegisterTopic(KindRollCall, i18n.NoticeTopicRollCall)
			notify.RegisterCategory(KindRollCall, notify.CategoryPeople)
			notify.RegisterTopic(KindAlarm, i18n.NoticeTopicAlarm)
			notify.RegisterCategory(KindAlarm, notify.CategoryPeople)
			// An absence and changed half-days move somebody on the open lists.
			r.OnFact(presence.FactAbsenceChanged, func(ctx context.Context, tx pgx.Tx, fact feature.Fact) error {
				f, ok := fact.(presence.AbsenceChanged)
				if !ok {
					return nil
				}
				if err := reported(ctx, tx, r.Presence, f); err != nil {
					return err
				}
				if err := calls.expected(ctx, tx, f.At, f.StudentID); err != nil {
					return err
				}
				return onsite.Announce(ctx, tx, f.At)
			})
			if r.HalfDays != nil {
				r.HalfDays.AddFollower(follower{calls})
			}
			return nil
		},
	}
}

// EventTemplates is the type of the live event of a change of the templates.
var EventTemplates = string((&safetyv1.BroadcastTemplatesChanged{}).ProtoReflect().Descriptor().FullName())

const (
	maxName  = 80
	maxTitle = 120
	maxBody  = 2000
)

// Templates implements BroadcastTemplateService.
type Templates struct {
	safetyv1.UnimplementedBroadcastTemplateServiceServer
	run command.Runner
}

// NewTemplates returns the service.
func NewTemplates(run command.Runner) *Templates { return &Templates{run: run} }

// read reads the templates by name; an ID narrows it to one.
func read(ctx context.Context, db command.Querier, id string) ([]*safetyv1.BroadcastTemplate, error) {
	rows, err := db.Query(ctx, `
		SELECT t.template_id::text, t.name, t.row_version, coalesce(x.locale, ''), coalesce(x.title, ''), coalesce(x.body, '')
		FROM broadcast_templates t LEFT JOIN broadcast_template_texts x USING (template_id)
		WHERE t.removed_at IS NULL AND ($1 = '' OR t.template_id = NULLIF($1, '')::uuid)
		ORDER BY lower(t.name), t.template_id, array_position(ARRAY['de-CH', 'fr-CH', 'it-CH', 'en'], x.locale)`, id)
	if err != nil {
		return nil, err
	}
	var out []*safetyv1.BroadcastTemplate
	var of, name, locale, title, body string
	var version int64
	_, err = pgx.ForEachRow(rows, []any{&of, &name, &version, &locale, &title, &body}, func() error {
		if n := len(out); n == 0 || out[n-1].Id != of {
			out = append(out, &safetyv1.BroadcastTemplate{Id: of, Name: name, Version: version})
		}
		if last := out[len(out)-1]; locale != "" {
			last.Texts = append(last.Texts, &safetyv1.BroadcastText{Locale: locale, Title: title, Body: body})
		}
		return nil
	})
	return out, err
}

// ListBroadcastTemplates lists the templates.
func (s *Templates) ListBroadcastTemplates(ctx context.Context, _ *safetyv1.ListBroadcastTemplatesRequest) (*safetyv1.ListBroadcastTemplatesResponse, error) {
	out := &safetyv1.ListBroadcastTemplatesResponse{}
	err := s.run.Read(ctx, "reading the templates", func(tx pgx.Tx, _ time.Time) error {
		languages, err := settings.ReadLanguages(ctx, tx)
		if err != nil {
			return err
		}
		out.DefaultLocale = string(languages.Default)
		for _, l := range languages.Offered {
			out.Locales = append(out.Locales, string(l))
		}
		out.Templates, err = read(ctx, tx, "")
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// clean checks the texts of a request; a language with neither a title nor a text has none.
func clean(w *safetyv1.BroadcastTemplate) (name string, texts []*safetyv1.BroadcastText, err error) {
	if w.GetId() != "" && !command.IsUUID(w.GetId()) {
		return "", nil, command.Invalid("template_id")
	}
	if name, err = command.Name("name", w.GetName(), maxName); err != nil {
		return "", nil, err
	}
	for _, x := range w.GetTexts() {
		l := x.GetLocale()
		if !slices.Contains(i18n.Locales, i18n.Locale(l)) || slices.ContainsFunc(texts, func(o *safetyv1.BroadcastText) bool { return o.Locale == l }) {
			return "", nil, command.Invalid("locale")
		}
		title, err1 := command.Text("", x.GetTitle(), maxTitle)
		body, err2 := command.Text("", x.GetBody(), maxBody)
		if err1 != nil || err2 != nil || (title == "") != (body == "") {
			return "", nil, command.Invalid("text:" + l)
		}
		if title != "" {
			texts = append(texts, &safetyv1.BroadcastText{Locale: l, Title: title, Body: body})
		}
	}
	return name, texts, nil
}

// audited is a template as the audit row holds it.
func audited(t *safetyv1.BroadcastTemplate) string {
	texts := map[string][2]string{}
	for _, x := range t.GetTexts() {
		texts[x.GetLocale()] = [2]string{x.GetTitle(), x.GetBody()}
	}
	b, _ := json.Marshal(map[string]any{"name": t.GetName(), "texts": texts})
	return string(b)
}

// lock locks a template and compares its version; it returns the template as it is, for the audit row.
func lock(ctx context.Context, tx pgx.Tx, id string, version int64) (string, error) {
	if !command.IsUUID(id) {
		return "", command.Invalid("template_id")
	}
	var now int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM broadcast_templates WHERE template_id = $1::uuid AND removed_at IS NULL FOR UPDATE`, id).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", command.Missing("template")
	}
	if err != nil {
		return "", err
	}
	if now != version {
		return "", command.Stale()
	}
	list, err := read(ctx, tx, id)
	if err != nil {
		return "", err
	}
	return audited(list[0]), nil
}

// SaveBroadcastTemplate creates or saves a template.
func (s *Templates) SaveBroadcastTemplate(ctx context.Context, req *safetyv1.SaveBroadcastTemplateRequest) (*safetyv1.SaveBroadcastTemplateResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	name, texts, err := clean(req.GetTemplate())
	if err != nil {
		return nil, err
	}
	out := &safetyv1.SaveBroadcastTemplateResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveBroadcastTemplate", out, func(tx pgx.Tx, now time.Time) error {
		languages, err := settings.ReadLanguages(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(texts, func(x *safetyv1.BroadcastText) bool { return x.Locale == string(languages.Default) }) {
			return command.Invalid("text:" + string(languages.Default))
		}
		id, before := req.GetTemplate().GetId(), ""
		if id == "" {
			err = tx.QueryRow(ctx, `INSERT INTO broadcast_templates (name) VALUES ($1) RETURNING template_id::text`, name).Scan(&id)
		} else {
			if before, err = lock(ctx, tx, id, req.GetTemplate().GetVersion()); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE broadcast_templates SET name = $2, row_version = row_version + 1 WHERE template_id = $1::uuid`, id, name)
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return command.Invalid("name_taken")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM broadcast_template_texts WHERE template_id = $1::uuid`, id); err != nil {
			return err
		}
		for _, x := range texts {
			if _, err := tx.Exec(ctx, `INSERT INTO broadcast_template_texts (template_id, locale, title, body) VALUES ($1::uuid, $2, $3, $4)`, id, x.Locale, x.Title, x.Body); err != nil {
				return err
			}
		}
		list, err := read(ctx, tx, id)
		if err != nil {
			return err
		}
		out.Template = list[0]
		return changed(ctx, tx, now, p, before, audited(list[0]))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveBroadcastTemplate removes a template.
func (s *Templates) RemoveBroadcastTemplate(ctx context.Context, req *safetyv1.RemoveBroadcastTemplateRequest) (*safetyv1.RemoveBroadcastTemplateResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.RemoveBroadcastTemplateResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveBroadcastTemplate", out, func(tx pgx.Tx, now time.Time) error {
		before, err := lock(ctx, tx, req.GetTemplateId(), req.GetVersion())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE broadcast_templates SET removed_at = $2, row_version = row_version + 1 WHERE template_id = $1::uuid`, req.GetTemplateId(), now); err != nil {
			return err
		}
		return changed(ctx, tx, now, p, before, "")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// listID is the entity of the live events: there is one list of templates.
const listID = "00000000-0000-0000-0000-000000000000"

// changed writes the audit row and the live event of a change; the same texts again write nothing.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after string) error {
	if before == after {
		return nil
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "broadcast_template", Before: before, After: after}); err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: EventTemplates, EntityID: listID, RowVersion: now.UnixMicro()})
}

// follower tells the open attendance lists of changed half-days, and looks at the finished ones of today at once.
type follower struct{ calls *RollCalls }

// HalfDaysChanged implements halfdays.Follower.
func (f follower) HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, _ string, c halfdays.Change) error {
	if err := f.calls.expected(ctx, tx, now, c.StudentID); err != nil {
		return err
	}
	return onsite.Announce(ctx, tx, now)
}
