package yearreport

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The notices of the timeline (YEAR-REPORT §5; slice 6B.8; UJ-02.S90, E84): on the day the reports open, and some days before a stage ends, each person with
// something open is told how much and until when, once. The jobs ask the template when they run, so a day that moved takes its notice along.

// The jobs; the payload of the second is "<template>:<stage>".
const (
	JobOpens    = "learning.year_report_opens"
	JobReminder = "learning.year_report_reminder"
)

// The notices. Params: Before how many, After the day.
const (
	KindOpens      = "learning.year_report_opens"
	KindDue        = "learning.year_report_due"
	KindDueReading = "learning.year_report_due_reading"
	KindDueFinish  = "learning.year_report_due_finish"
)

// morning is when a notice of a day goes out.
func morning(day time.Time, now time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), visibleHour, 0, 0, 0, now.Location())
}

// remindOn is the day of the reminder of a stage: remind days before its last one, but never before the reports are open, when nobody could write.
func remindOn(opens, due time.Time, remind int) time.Time {
	if day := due.AddDate(0, 0, -remind); day.After(opens) {
		return day
	}
	return opens
}

// queueTimeline queues the notices of a timeline. A job that finds another day, or that its notice went out, does nothing, so each save may queue them
// anew.
func queueTimeline(ctx context.Context, tx pgx.Tx, now time.Time, templateID string, opens time.Time, remind int, stages [4]stage) error {
	mark := ":" + strconv.FormatInt(now.UnixNano(), 36)
	if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: feature, Kind: JobOpens, Payload: []byte(templateID), RunAt: morning(opens, now),
		IdempotencyKey: JobOpens + ":" + templateID + mark}); err != nil {
		return err
	}
	for i, x := range stages {
		if !x.used || x.due == nil || remind == 0 || x.due.Before(dayOf(now)) {
			continue
		}
		id := templateID + ":" + strconv.Itoa(i)
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: feature, Kind: JobReminder, Payload: []byte(id), RunAt: morning(remindOn(opens, *x.due, remind), now),
			IdempotencyKey: JobReminder + ":" + id + mark}); err != nil {
			return err
		}
	}
	return nil
}

// owed is what one person has open.
type owed struct {
	things map[string]bool
	due    *time.Time
}

// tally counts for each person what is open in the reports of a template: each part once, with the first day one of them is due.
func (w *standing) tally(t *template, count func(c *child, parts []part, add func(who []person, key string, due *time.Time))) map[string]*owed {
	out := map[string]*owed{}
	for _, c := range w.children {
		if c.templateID != t.id || c.closed || c.report.finished() || c.report.correcting() {
			continue
		}
		count(c, t.parts(c, render(t, c, w.school, w.admins), w.admins), func(who []person, key string, due *time.Time) {
			for _, p := range who {
				o := out[p.id]
				if o == nil {
					o = &owed{things: map[string]bool{}}
					out[p.id] = o
				}
				if o.things[key] = true; due != nil && (o.due == nil || due.Before(*o.due)) {
					o.due = due
				}
			}
		})
	}
	return out
}

// tell writes one notice for each person.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, kind string, all map[string]*owed) error {
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	batch := notify.NewBatch("", now)
	for _, id := range ids {
		o := all[id]
		if err := tellOwn(ctx, tx, batch, kind, notify.Params{Before: strconv.Itoa(len(o.things)), After: dayWords(o.due)}, []person{{id: id}}); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// forTemplate runs a notice of a template that is locked, so two runs tell nobody twice, and skips one that is gone or whose year is over.
func (s *Reports) forTemplate(ctx context.Context, id string, do func(tx pgx.Tx, now time.Time, t *template) error) error {
	now := s.Clock.Now()
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT template_id::text FROM year_report_templates WHERE template_id = $1::uuid FOR UPDATE`, id).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		t, err := loadTemplate(ctx, tx, now, id)
		if err != nil || dayOf(now).After(t.yearLast) {
			return err
		}
		return do(tx, now, t)
	}))
}

func (t *template) yearOfIt() year {
	return year{id: t.year, name: t.yearName, first: t.yearFirst, last: t.yearLast}
}

// opening reports whether a part is only an opening sentence, which nobody but whoever answers for the report has to look at.
func (x part) opening() bool { return x.field.key.part == partOpening && x.stage == stageFeedback }

// RunOpens is the handler of JobOpens.
func (s *Reports) RunOpens(ctx context.Context, job jobs.Job) error {
	return s.forTemplate(ctx, string(job.Payload), func(tx pgx.Tx, now time.Time, t *template) error {
		tag, err := tx.Exec(ctx, `UPDATE year_report_templates SET opened_told_at = $2 WHERE template_id = $1::uuid AND opened_told_at IS NULL AND opens_on <= $3::date`, t.id, now, iso(dayOf(now)))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		w, err := s.standing(ctx, tx, now, t.yearOfIt())
		if err != nil {
			return err
		}
		return tell(ctx, tx, now, KindOpens, w.tally(t, func(c *child, parts []part, add func([]person, string, *time.Time)) {
			for _, x := range parts {
				if !x.opening() {
					add(x.who, x.key(c), t.stages[x.stage].due)
				}
			}
		}))
	})
}

// RunReminder is the handler of JobReminder.
func (s *Reports) RunReminder(ctx context.Context, job jobs.Job) error {
	id, n, _ := strings.Cut(string(job.Payload), ":")
	i, err := strconv.Atoi(n)
	if err != nil || i < 0 || i >= len(stageNames) {
		return nil
	}
	return s.forTemplate(ctx, id, func(tx pgx.Tx, now time.Time, t *template) error {
		x, today := t.stages[i], dayOf(now)
		if !x.used || x.due == nil || t.remindDays == 0 || today.Before(remindOn(t.opensOn, *x.due, t.remindDays)) || today.After(*x.due) {
			return nil // another day now; the save that set it queued its own job
		}
		tag, err := tx.Exec(ctx, `UPDATE year_report_stages SET reminded_at = $3 WHERE template_id = $1::uuid AND stage = $2 AND reminded_at IS NULL`, t.id, stageNames[i], now)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		w, err := s.standing(ctx, tx, now, t.yearOfIt())
		if err != nil {
			return err
		}
		kind := map[int]string{stageFeedback: KindDue, stageWriting: KindDue, stageReading: KindDueReading, stageFinish: KindDueFinish}[i]
		return tell(ctx, tx, now, kind, w.tally(t, func(c *child, parts []part, add func([]person, string, *time.Time)) {
			switch i {
			case stageReading:
				if c.report != nil && c.report.state == stateReading {
					add([]person{c.report.reader}, c.id, x.due)
				}
			case stageFinish:
				add(c.answersFor(w.admins), c.id, x.due)
			default:
				for _, p := range parts {
					if p.stage == i && !p.opening() {
						add(p.who, p.key(c), x.due)
					}
				}
			}
		}))
	})
}
