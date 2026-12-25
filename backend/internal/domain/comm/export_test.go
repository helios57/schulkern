package comm

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

func plain(pool *pgxpool.Pool, c clock.Clock) *Service {
	return NewService(feature.Deps{Pool: pool, Clock: c, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

// SendSome is one step of the job for the only sending there is.
func SendSome(pool *pgxpool.Pool, c clock.Clock) func(ctx context.Context) (int, error) {
	s := plain(pool, c)
	return func(ctx context.Context) (int, error) {
		var id string
		if err := pool.QueryRow(context.WithoutCancel(ctx), `SELECT sending_id::text FROM comm_sendings`).Scan(&id); err != nil {
			return 0, err
		}
		return s.sendSome(ctx, id)
	}
}

// SendJob runs the job with a payload.
func SendJob(pool *pgxpool.Pool, c clock.Clock, payload []byte) error {
	return plain(pool, c).sendJob(context.Background(), jobs.Job{Kind: JobSend, Payload: payload})
}

// StringPayload is the payload of a job that names one thing.
func StringPayload(text string) []byte { return stringPayload(text) }

// FollowJob and FileJob run the jobs with a payload.
func FollowJob(pool *pgxpool.Pool, c clock.Clock, payload []byte) error {
	return plain(pool, c).followJob(context.Background(), jobs.Job{Kind: JobFollow, Payload: payload})
}

func FollowSeriesJob(pool *pgxpool.Pool, c clock.Clock, payload []byte) error {
	return plain(pool, c).followSeriesJob(context.Background(), jobs.Job{Kind: JobFollowSeries, Payload: payload})
}

func FileJob(pool *pgxpool.Pool, c clock.Clock, blobs *blob.Store) error {
	s := plain(pool, c)
	s.Blobs = blobs
	return s.fileJob(context.Background(), jobs.Job{Kind: JobFile})
}

// DeliverJob runs the delivery of a message with a payload.
func DeliverJob(pool *pgxpool.Pool, c clock.Clock, payload []byte) error {
	return plain(pool, c).deliverJob(context.Background(), jobs.Job{Kind: JobDeliver, Payload: payload})
}

// AbsenceJob runs the look at an absence with a payload.
func AbsenceJob(pool *pgxpool.Pool, c clock.Clock, payload []byte) error {
	return plain(pool, c).absenceJob(context.Background(), jobs.Job{Kind: JobAbsence, Payload: payload})
}

// ArrivalOf is who reads a message on the place of a teacher, and when; "" as reader when she takes no part.
func ArrivalOf(pool *pgxpool.Pool, hooks *people.Hooks, at time.Time, teacher, student string) (reader string, when time.Time, waits bool, err error) {
	s := NewService(feature.Deps{People: hooks})
	a, ok, err := s.arrivalOf(context.Background(), pool, at, teacher, student)
	if err != nil || !ok {
		return "", time.Time{}, false, err
	}
	return a.readerName, a.at, a.waits != nil, nil
}

// QuietUntil is when a message written at the instant arrives.
func QuietUntil(q *commv1.QuietHours, at time.Time) time.Time {
	return quiet{from: q.GetFrom(), until: q.GetUntil(), weekend: q.GetWeekend()}.ends(at)
}

func PhonesJob(pool *pgxpool.Pool, c clock.Clock) error {
	return plain(pool, c).phonesJob(context.Background(), jobs.Job{Kind: JobPhones})
}

// FollowRound runs the look of the morning at a round.
func FollowRound(pool *pgxpool.Pool, c clock.Clock, id string) error {
	return plain(pool, c).followRoundJob(context.Background(), jobs.Job{Kind: JobFollowRound, Payload: stringPayload(id)})
}
