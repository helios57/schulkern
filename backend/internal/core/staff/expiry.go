package staff

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// RecoveryTTL is how long an opened recovery waits for its approval: the check in person is a matter of the day.
const RecoveryTTL = 24 * time.Hour

// JobRecoveryExpiry ends a recovery that nobody decided within RecoveryTTL.
const JobRecoveryExpiry = "staff.recovery_expiry"

// The payload of JobRecoveryExpiry: message RecoveryExpiryJob { string recovery_id = 1; }.
const expiryRecovery protowire.Number = 1

func enqueueExpiry(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRecoveryExpiry, RunAt: now.Add(RecoveryTTL),
		Payload: protowire.AppendString(protowire.AppendTag(nil, expiryRecovery, protowire.BytesType), id)})
}

// Register adds the package's jobs to the runner.
func (s *Service) Register(r *jobs.Runner) *Service {
	r.Register(JobRecoveryExpiry, s.expireRecovery)
	return s
}

// expireRecovery is the handler of JobRecoveryExpiry: a recovery still open ends, and the opener and the person are told.
func (s *Service) expireRecovery(ctx context.Context, job jobs.Job) error {
	id, err := decodeExpiry(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("staff: a recovery expiry job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return ExpireRecovery(ctx, tx, now, id) })
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// ExpireRecovery ends the recovery when it is still open and RecoveryTTL has passed; otherwise nothing happens.
func ExpireRecovery(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	r := people.EndedRecovery{ID: id}
	err := tx.QueryRow(ctx, `SELECT user_id::text, opened_by::text FROM recovery_requests WHERE recovery_id = $1::uuid`, id).Scan(&r.UserID, &r.OpenedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the account is gone
	}
	if err != nil {
		return fmt.Errorf("staff: reading a recovery: %w", err)
	}
	accounts, err := lockAccounts(ctx, tx, r.UserID, r.OpenedBy)
	if err != nil {
		return err
	}
	r.Name = accounts[r.UserID].name
	tag, err := tx.Exec(ctx, `
		UPDATE recovery_requests SET state = 'EXPIRED', decided_at = $2 WHERE recovery_id = $1::uuid AND state = 'OPEN' AND opened_at <= $3`,
		id, now, now.Add(-RecoveryTTL))
	if err != nil {
		return fmt.Errorf("staff: ending a recovery: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil // decided meanwhile
	}
	return people.RecoveryEnded(ctx, tx, now, r, Expired)
}

func decodeExpiry(payload []byte) (string, error) {
	id := ""
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if number == expiryRecovery && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", protowire.ParseError(n)
			}
			id, payload = value, payload[n:]
			continue
		}
		// A field a later version added.
		if n = protowire.ConsumeFieldValue(number, kind, payload); n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if !isUUID(id) {
		return "", errors.New("staff: the job names no recovery")
	}
	return id, nil
}
