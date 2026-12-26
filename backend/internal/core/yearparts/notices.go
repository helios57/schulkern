package yearparts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The kinds of notices about a part (PROFILES §3, *Changes and who is informed*), after the category of the package that owns the part and registers their
// texts. Each is about the reader's own account; Params.Subject is the name of the school year and the related record its ID. They go to the team alone.
const (
	// KindOpen: she has the part from now on; Params.After is the deadline, "" for none.
	KindOpen = ".part_open"
	// KindWithdrawn: she has it no more.
	KindWithdrawn = ".part_withdrawn"
	// KindDeadline: it is to be confirmed by another day (Params.After).
	KindDeadline = ".part_deadline"
	// KindNews: what changed; Params.After has a line for each entry she sees, Params.Message the word of the school admin.
	KindNews = ".part_news"
	// KindTold: the same for whoever has nothing to confirm: only entries that go, or a school admin.
	KindTold = ".part_told"
	// KindReminder: the deadline (Params.After) is over and she has not confirmed.
	KindReminder = ".part_reminder"
	// KindFeedback goes to the school admins: somebody of the team wrote back; Params.Before is the entry it is about, "" for the whole part.
	KindFeedback = ".part_feedback"
)

// JobRemind reminds who has not confirmed a part after its deadline; its payload is "<year>|<part>|<deadline>".
const JobRemind = "yearparts.remind"

type notice struct{ deadline, lines, message, about string }

type teller struct {
	batch *notify.Batch
	year  year
	kind  string
	told  int32
}

func (s *Service) teller(actor string, now time.Time, y year, part Part) *teller {
	return &teller{batch: notify.NewBatch(actor, now), year: y, kind: s.content[part].Category()}
}

func (t *teller) tell(ctx context.Context, tx pgx.Tx, kind string, n notice, who []string) error {
	got, err := t.batch.Add(ctx, tx, notify.Notice{Kind: t.kind + kind, SubjectKind: notify.SubjectAccount, RelatedID: t.year.ID,
		Params: notify.Params{Subject: t.year.Name, After: n.deadline + n.lines, Before: n.about, Message: n.message}}, who...)
	t.told += int32(len(got))
	return err
}

// split compares who had a part with who has it: who is new, who stays and who has it no more. The school admins, who read it anyway, are left out.
func split(had, has []Reader) (fresh, still, gone []string) {
	in := map[string]bool{}
	for _, r := range had {
		in[r.UserID] = true
	}
	for _, r := range has {
		switch {
		case r.Admin:
		case in[r.UserID]:
			still = append(still, r.UserID)
		default:
			fresh = append(fresh, r.UserID)
		}
		delete(in, r.UserID)
	}
	for _, r := range had {
		if in[r.UserID] && !r.Admin {
			gone = append(gone, r.UserID)
		}
	}
	return fresh, still, gone
}

func ids(list []Owes) []string {
	var out []string
	for _, o := range list {
		out = append(out, o.UserID)
	}
	return out
}

// remindAt queues the reminder for the morning after the deadline. The job reads what holds then, so another deadline makes it do nothing.
func remindAt(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, part Part, deadline *time.Time) error {
	if deadline == nil {
		return nil
	}
	payload := yearID + "|" + string(part) + "|" + command.ISO(*deadline)
	at := time.Date(deadline.Year(), deadline.Month(), deadline.Day()+1, 7, 0, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRemind, Payload: []byte(payload), RunAt: at, IdempotencyKey: JobRemind + ":" + payload})
}

// Remind is the job of the reminder: once for a deadline, to whoever owes a confirmation then.
func (s *Service) Remind(ctx context.Context, job jobs.Job) error {
	f := strings.Split(string(job.Payload), "|")
	if len(f) != 3 || s.content[Part(f[1])] == nil {
		return errors.New("yearparts: the job names no part")
	}
	part := Part(f[1])
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		tag, err := tx.Exec(ctx, `UPDATE year_parts SET reminded = true WHERE academic_year_id = $1::uuid AND part = $2 AND deadline = $3::date AND NOT reminded`, f[0], f[1], f[2])
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		y, err := yearOf(ctx, tx, f[0])
		if err != nil {
			return err
		}
		owes, err := s.Missing(ctx, tx, now, y.ID, part)
		if err != nil {
			return err
		}
		deadline, err := time.Parse(time.DateOnly, f[2])
		if err != nil {
			return err
		}
		t := s.teller("", now, y, part)
		if err := t.tell(ctx, tx, KindReminder, notice{deadline: deadline.Format("02.01.2006")}, ids(owes)); err != nil {
			return err
		}
		return t.batch.Close(ctx, tx)
	}))
}
