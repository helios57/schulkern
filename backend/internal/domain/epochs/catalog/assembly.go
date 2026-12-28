package catalog

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ReadCompletionReminders reads the reminders that hold.
func ReadCompletionReminders(ctx context.Context, db Reader) (CompletionReminders, error) {
	r := DefaultCompletionReminders
	err := db.QueryRow(ctx, `SELECT count, first_days, second_days, third_days, row_version FROM completion_reminder_settings`).
		Scan(&r.Count, &r.First, &r.Second, &r.Third, &r.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return r, fmt.Errorf("epochs: reading the completion reminders: %w", err)
	}
	return r, nil
}

// StartOf is the start (Europe/Zurich) of the day n days after d.
func StartOf(d time.Time, n int) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day()+n, 0, 0, 0, 0, clock.Zurich)
}

// CompletionJobs are the instants of the jobs after an epoch by their kind; a job that does not take place is missing.
func CompletionJobs(e Epoch, next Epoch, hasNext bool, r CompletionReminders) map[string]time.Time {
	out := map[string]time.Time{}
	if r.Count >= 1 {
		out[JobCompletionReminder1] = StartOf(e.ClosingLast, r.First)
	}
	if r.Count >= 2 {
		out[JobCompletionReminder2] = StartOf(e.ClosingLast, r.First+r.Second)
	}
	if hasNext {
		if r.Count >= 3 {
			out[JobCompletionReminder3] = StartOf(next.First, -r.Third)
		}
		out[JobCompletionNotice] = StartOf(next.First, 0)
	}
	return out
}

// CompletionPayload is the payload of a job after an epoch: the epoch and the instant it is for (OpenPayload reads it).
func CompletionPayload(epochID string, due time.Time) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	return protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), uint64(due.Unix()))
}

// ScheduleCompletionJobs queues the jobs after every epoch for the days that hold now, each once per epoch and instant and never for an
// instant that has passed, except the notice of the epoch before begun ("" for none): an epoch that got a first day which is not in the
// future any more, on whose first day nobody could be told. Saving an epoch moves its own days and those of the epoch before it, and a change of the school's setting
// moves all, so each of them calls it; a job queued for an earlier day finds its day moved and does nothing.
func ScheduleCompletionJobs(ctx context.Context, db DB, now time.Time, begun string) error {
	all, err := everyEpoch(ctx, db)
	if err != nil {
		return err
	}
	r, err := ReadCompletionReminders(ctx, db)
	if err != nil {
		return err
	}
	for i, e := range all {
		var next Epoch
		hasNext := false
		for _, n := range all[i+1:] {
			if n.First.After(e.First) {
				next, hasNext = n, true
				break
			}
		}
		at := CompletionJobs(e, next, hasNext, r)
		for _, kind := range []string{JobCompletionReminder1, JobCompletionReminder2, JobCompletionReminder3, JobCompletionNotice} {
			due, ok := at[kind]
			late := kind == JobCompletionNotice && begun != "" && next.ID == begun
			if !ok || (!due.After(now) && !late) {
				continue
			}
			if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: kind, Payload: CompletionPayload(e.ID, due), RunAt: due,
				IdempotencyKey: kind + ":" + e.ID + ":" + strconv.FormatInt(due.Unix(), 10)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnqueueCompletionsBackfill queues the backfill once (a start of the feature asks for it each time, the key makes it one job).
func EnqueueCompletionsBackfill(ctx context.Context, db jobs.DB, now time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobCompletionsBackfill, IdempotencyKey: JobCompletionsBackfill + ":v1"})
}

func scanEpoch(row pgx.Row) (Epoch, error) {
	var e Epoch
	var opens, closes time.Time
	var planning *time.Time
	err := row.Scan(&e.ID, &e.YearID, &e.Number, &e.First, &e.Last, &opens, &closes, &e.ClosingFirst, &e.ClosingLast,
		&e.DrawSeed, &e.Overridden, &e.Offerings, &e.Released, &planning, &e.YearReleased, &e.SpecialDays)
	if err != nil {
		return Epoch{}, err
	}
	if planning != nil {
		e.YearPlanningFrom = *planning
	}
	e.EnrolFirst, e.EnrolLast = Day(opens), Day(closes)
	e.ClosesAt = closes.In(clock.Zurich).Format("15:04")
	return e, nil
}

// everyEpoch reads the epochs of every school year in the order of their first days.
func everyEpoch(ctx context.Context, db DB) ([]Epoch, error) {
	rows, err := db.Query(ctx, selectEpoch+` ORDER BY lower(active_period), number`)
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Epoch, error) { return scanEpoch(row) })
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	return out, nil
}

// TrialReminderAt is the start (Europe/Zurich) of the eighth day of the epoch: the day after its first week.
func TrialReminderAt(d Dates) time.Time {
	return time.Date(d.First.Year(), d.First.Month(), d.First.Day()+7, 0, 0, 0, 0, clock.Zurich)
}

// PlanReminderAt is the start (Europe/Zurich) of the seventh day before the first day of the epoch.
func PlanReminderAt(d Dates) time.Time {
	return time.Date(d.First.Year(), d.First.Month(), d.First.Day()-7, 0, 0, 0, 0, clock.Zurich)
}

// EnqueueRemindersBackfill queues the backfill once (a start of the feature asks for it each time, the key makes it one job).
func EnqueueRemindersBackfill(ctx context.Context, db jobs.DB, now time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobRemindersBackfill, IdempotencyKey: JobRemindersBackfill + ":v1"})
}

// ScheduleReminders queues the two reminders of the coach for the dates of the epoch, each due at its instant, once per epoch and
// instant (a handler reminds once per epoch besides). An instant that has passed needs none. Saving an epoch again with other
// dates queues them for the new instants; the earlier jobs find their instant moved and do nothing.
func ScheduleReminders(ctx context.Context, db jobs.DB, now time.Time, epochID string, d Dates) error {
	for _, r := range []struct {
		kind string
		at   time.Time
	}{{JobTrialReminder, TrialReminderAt(d)}, {JobPlanReminder, PlanReminderAt(d)}} {
		if !r.at.After(now) {
			continue
		}
		payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
		payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(r.at.Unix()))
		if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: r.kind, Payload: payload, RunAt: r.at,
			IdempotencyKey: r.kind + ":" + epochID + ":" + strconv.FormatInt(r.at.Unix(), 10)}); err != nil {
			return err
		}
	}
	return nil
}

// ScheduleAllReminders queues the reminders of every epoch: for the epochs that existed before the reminders did (the backfill), and for
// those the demo writes without saving each.
func ScheduleAllReminders(ctx context.Context, db DB, now time.Time) error {
	list, err := everyEpoch(ctx, db)
	if err != nil {
		return err
	}
	for _, e := range list {
		if err := ScheduleReminders(ctx, db, now, e.ID, e.Dates); err != nil {
			return err
		}
	}
	return nil
}

// RegisterTopic names the topic of the neutral email of the notice (*Plan geändert*).
func RegisterTopic() {
	notify.RegisterTopic(KindEpochChanged, i18n.NoticeTopicPlanChanged)
	notify.RegisterTopic(KindYearPlanningOpen, i18n.NoticeTopicYearPlanning)
}

// Renderer is the text of the notice in the notification list; it links to the plan.
func Renderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		was, is := strings.Split(v.Params.Before, ";"), strings.Split(v.Params.After, ";")
		if len(was) != 8 || len(is) != 8 {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil), Link: "/"}
		}
		show := func(a, b string) string {
			f := func(d string) string {
				t, err := time.Parse(time.DateOnly, d)
				if err != nil {
					return d
				}
				return t.Format("02.01.2006")
			}
			return f(a) + "–" + f(b)
		}
		var parts []string
		add := func(key i18n.Key, old, new string) {
			if old != new {
				parts = append(parts, i18n.T(l, key, map[string]string{"old": old, "new": new}))
			}
		}
		add(i18n.NoticeEpochDates, show(was[1], was[2]), show(is[1], is[2]))
		add(i18n.NoticeEpochEnrol, show(was[3], was[4])+" "+was[5], show(is[3], is[4])+" "+is[5])
		add(i18n.NoticeEpochClosing, show(was[6], was[7]), show(is[6], is[7]))
		note := ""
		if v.Params.Message != "" {
			note = " «" + v.Params.Message + "»"
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
			What: i18n.T(l, i18n.NoticeEpochChanged, map[string]string{"n": was[0], "changes": strings.Join(parts, "; "), "note": note}), Link: "/"}
	}}
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return NewServiceOn(pool, c, log)
}

// NewServiceOn returns the service on a pool or a transaction.
func NewServiceOn(db Conn, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: db, clock: c, log: log}
}

// YearRenderer is the text of the notice in the notification list: it links to the planner.
func YearRenderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, _ notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearPlanning, nil), What: i18n.T(l, i18n.NoticeYearPlanningOpen, nil), Link: "/plan"}
	}}
}
