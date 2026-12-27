package familyform

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Start registers the job of the morning and plans the next one.
func (s *Service) Start(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobDaily, func(ctx context.Context, _ jobs.Job) error {
		return jobs.Classify("database", s.daily(ctx))
	})
	return NextMorning(ctx, s.pool, s.clock.Now())
}

// NextMorning plans the job of the next morning, once there has been a check: before the first one nobody is asked anything.
func NextMorning(ctx context.Context, db interface {
	jobs.DB
	people.Querier
}, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT EXISTS (SELECT 1 FROM family_form_checks)`)
	if err != nil {
		return err
	}
	if any, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil || !any {
		return err
	}
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), dailyHour, 0, 0, 0, clock.Zurich)
	if !at.After(z) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, dailyHour, 0, 0, 0, clock.Zurich)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobDaily, RunAt: at, IdempotencyKey: JobDaily + ":" + at.Format(time.DateOnly)})
}

// Register names the topic of the notices and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicFamilyForm)
	for kind, key := range map[string]i18n.Key{KindAsked: i18n.NoticeFamilyFormAsked, KindPassedOn: i18n.NoticeFamilyFormPassedOn, KindOther: i18n.NoticeFamilyFormOther, KindTaken: i18n.NoticeFamilyFormTaken, KindClosed: i18n.NoticeFamilyFormClosed,
		KindDeclined: i18n.NoticeFamilyFormDeclined, KindEntered: i18n.NoticeFamilyFormEntered, KindDue: i18n.NoticeFamilyFormDue, KindEntry: i18n.NoticeFamilyFormEntry,
		KindReminder: i18n.NoticeFamilyFormReminder} {
		notify.RegisterTopic(kind, i18n.NoticeTopicFamilyForm)
		var view authz.Role
		desk := kind == KindAsked || kind == KindPassedOn
		if desk {
			view = authz.Office
		}
		notices.Register(kind, notify.Renderer{AboutStudent: true, MessageInText: true, View: view, Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := i18n.T(l, key, map[string]string{"student": v.Student.Name(), "date": v.Params.Until})
			if v.Params.Message != "" {
				text += " " + i18n.T(l, i18n.NoticeFamilyFormReason, map[string]string{"reason": v.Params.Message})
			}
			link := "/family-form/" + v.SubjectID
			switch {
			case v.Params.After == hasLeft:
				link = "/"
			case desk:
				link = "/family-form/changes/" + v.SubjectID
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicFamilyForm, nil), What: text, Link: link}
		}})
	}
}

// NewService returns the service and registers the fields of the school in the directory; wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, keys *crypto.Keys, data *childdata.Directory, hooks *people.Hooks, wake func()) *Service {
	s := &Service{pool: pool, clock: c, keys: keys, data: data, hooks: hooks, run: command.Runner{Feature: "familyform", Pool: pool, Clock: c, Log: log, Wake: wake}}
	data.AddSource(s.ownFields)
	return s
}

// Maintain closes what waits for children who have left, and deletes what is over (DATA-MODEL §5): an answer nobody touched for a year, a change a year after its
// decision, and everything about a child a year after she left.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, left, err := attending.At(ctx, tx, command.Today(now))
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(left))
		for id := range left {
			ids = append(ids, id)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT student_id::text FROM family_form_changes WHERE state = 'WAITING' AND student_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		waiting, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		// Whoever comes back is new: her family is asked again (askNew).
		if _, err := tx.Exec(ctx, `DELETE FROM family_form_asks WHERE student_id = ANY($1::uuid[])`, ids); err != nil {
			return err
		}
		gone := []string{}
		for id, l := range left {
			if !l.Since.AddDate(1, 0, 0).After(command.Today(now)) {
				gone = append(gone, id)
			}
		}
		if err := people.LockStudents(ctx, tx, slices.Concat(gone, waiting)); err != nil {
			return err
		}
		slices.Sort(waiting)
		for _, id := range waiting {
			if err := closeLeft(ctx, tx, now, id); err != nil {
				return err
			}
		}
		for _, sql := range []string{
			`DELETE FROM family_form_answers WHERE saved_at < $1 OR student_id = ANY($2::uuid[])`,
			`DELETE FROM family_form_changes WHERE decided_at < $1 OR student_id = ANY($2::uuid[])`,
			`DELETE FROM child_field_values WHERE $1::timestamptz IS NOT NULL AND student_id = ANY($2::uuid[])`,
			`DELETE FROM family_form_confirmations WHERE $1::timestamptz IS NOT NULL AND student_id = ANY($2::uuid[])`,
		} {
			if _, err := tx.Exec(ctx, sql, now.AddDate(-1, 0, 0), gone); err != nil {
				return err
			}
		}
		return nil
	})
}
