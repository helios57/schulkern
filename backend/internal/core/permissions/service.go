// Package permissions is what a family allows (REQ-CUST-GOV-083, -084; slice 9B.20): photos and videos, the village at noon, taking away a phone, and whatever
// else the school asks. The school decides what is asked on which level (settings.go); a guardian with consent authority and, where the school wants it, the child
// answer (answers.go); an answer waits until the office takes it over, and the team reads what is allowed (allowed.go). What holds is one rule for core and
// every feature, permission_choice in the database (migration 0601); the photos of comm ask it through photo_consent.
package permissions

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event (payload PermissionsChanged).
var EventType = string((&corev1.PermissionsChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements PermissionService.
type Service struct {
	corev1.UnimplementedPermissionServiceServer
	pool  *pgxpool.Pool
	run   command.Runner
	hooks *people.Hooks
}

// NewService returns the service; wake starts the job runner after a commit.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *people.Hooks, wake func()) *Service {
	return &Service{pool: pool, hooks: hooks, run: command.Runner{Feature: "permissions", Pool: pool, Clock: c, Log: log, Wake: wake}}
}

var errDenied = command.Denied("student")

// announce tells the open pages of the team, of the guardians of a child and of the child herself that something about her permissions changed; "" is a topic,
// which everybody's pages follow. It names no topic and no answer.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	scopes, entity := []string{events.ScopeSchool}, audit.SchoolID
	if student != "" {
		scopes, entity = []string{events.ScopeOffice, events.ScopeTeachers, events.ScopeCare}, student
		family, err := column(ctx, tx, `
			SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only
			UNION SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL`, student, command.ISO(command.Today(now)))
		if err != nil {
			return err
		}
		for _, id := range family {
			scopes = append(scopes, events.UserScope(id))
		}
	}
	b, err := proto.Marshal(&corev1.PermissionsChanged{StudentId: student})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entity, Payload: b})
}

// column reads one column of texts.
func column(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// lock serialises what is answered and taken over for a child.
func lock(ctx context.Context, tx pgx.Tx, student string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('permissions:' || $1))`, student)
	return err
}

// Maintain deletes what is over (DATA-MODEL §5): what waits for the office when the child has left or whoever answered may not decide any more, and the answers a
// year after a child has left.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		today := command.Today(now)
		_, left, err := attending.At(ctx, tx, today)
		if err != nil {
			return err
		}
		gone, old := []string{}, []string{}
		for id, l := range left {
			gone = append(gone, id)
			if !l.Since.AddDate(1, 0, 0).After(today) {
				old = append(old, id)
			}
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM permission_requests WHERE student_id = ANY($1::uuid[]) OR user_id IS NOT NULL AND NOT may_consent(user_id, student_id, $2::date)`, gone, command.ISO(today)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM permission_answers WHERE student_id = ANY($1::uuid[])`, old)
		return err
	})
}
