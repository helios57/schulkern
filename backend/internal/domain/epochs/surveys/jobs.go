package surveys

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The jobs of a survey, each due at the start of a day and queued once per survey and day; a job for a day that was moved since finds
// nothing to do. JobClose runs at the start of the day after the last one.
const (
	JobOpen  = "epochs.survey_open"
	JobClose = "epochs.survey_close"
)

// enqueue queues a job of a survey; its payload is that of catalog.OpenPayload (the ID and the instant).
func enqueue(ctx context.Context, tx pgx.Tx, now time.Time, kind, id string, at time.Time) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), id)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(at.Unix()))
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: "epochs", Kind: kind, Payload: payload, RunAt: at,
		IdempotencyKey: kind + ":" + id + ":" + strconv.FormatInt(at.Unix(), 10)})
}

func (v survey) closeAt() time.Time { return startOf(v.closes.AddDate(0, 0, 1)) }

// openSurvey opens a survey: everybody who may answer gets one notice, and the closing is queued. The caller holds the row.
func (s *Service) openSurvey(ctx context.Context, tx pgx.Tx, now time.Time, actor string, v survey) (survey, error) {
	if _, err := tx.Exec(ctx, `UPDATE surveys SET opened_at = $2, row_version = row_version + 1 WHERE survey_id = $1::uuid`, v.id, now); err != nil {
		return v, err
	}
	v.opened, v.version = true, v.version+1
	if err := enqueue(ctx, tx, now, JobClose, v.id, v.closeAt()); err != nil {
		return v, err
	}
	return v, tell(ctx, tx, now, actor, KindOpen, v, catalog.Day(now))
}

// remind tells those who have not answered and notes the day, so nobody is reminded twice on one day.
func remind(ctx context.Context, tx pgx.Tx, now time.Time, actor string, v survey) (survey, error) {
	today := catalog.Day(now)
	if err := tell(ctx, tx, now, actor, KindReminder, v, today); err != nil {
		return v, err
	}
	v.reminded = &today
	if _, err := tx.Exec(ctx, `UPDATE surveys SET reminded_on = $2 WHERE survey_id = $1::uuid`, v.id, dateText(today)); err != nil {
		return v, err
	}
	return v, changed(ctx, tx, now, v.id, events.ScopeSchool)
}

// job runs one step of a survey in a transaction that holds its row; a survey that is gone needs none.
func (s *Service) job(ctx context.Context, job jobs.Job, step func(tx pgx.Tx, now time.Time, v survey) error) error {
	id, _, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.log.Error("surveys: a job cannot be read", "class", "payload")
		return nil
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		v, err := find(ctx, tx, id, true)
		if status.Code(err) == codes.NotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return step(tx, s.clock.Now(), v)
	})
	return jobs.Classify("database", err)
}

// OpenJob opens a planned survey on its first day.
func (s *Service) OpenJob(ctx context.Context, job jobs.Job) error {
	return s.job(ctx, job, func(tx pgx.Tx, now time.Time, v survey) error {
		today := catalog.Day(now)
		if v.opened || today.Before(v.opens) {
			return nil
		}
		if today.After(v.closes) {
			// The server was off for the whole period: the survey stays planned, and the school admin gives it new days or withdraws it.
			return changed(ctx, tx, now, v.id, events.ScopeSchool)
		}
		if _, err := s.openSurvey(ctx, tx, now, "", v); err != nil {
			return err
		}
		return changed(ctx, tx, now, v.id, events.ScopeSchool)
	})
}

// CloseJob closes a survey after its last day and tells those who may read its results.
func (s *Service) CloseJob(ctx context.Context, job jobs.Job) error {
	return s.job(ctx, job, func(tx pgx.Tx, now time.Time, v survey) error {
		if !v.opened || v.closed || !catalog.Day(now).After(v.closes) {
			return nil
		}
		return s.closeSurvey(ctx, tx, now, v)
	})
}

func (s *Service) closeSurvey(ctx context.Context, tx pgx.Tx, now time.Time, v survey) error {
	if _, err := tx.Exec(ctx, `UPDATE surveys SET closed_at = $2, row_version = row_version + 1 WHERE survey_id = $1::uuid`, v.id, now); err != nil {
		return err
	}
	if err := storeCounts(ctx, tx, v); err != nil {
		return err
	}
	if err := tellResults(ctx, tx, now, v); err != nil {
		return err
	}
	return changed(ctx, tx, now, v.id, events.ScopeSchool)
}
