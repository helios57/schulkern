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
	"github.com/helios57/schulkern/backend/internal/core/session"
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

// Maintain ends what is over (DATA-MODEL §5). Of what waits when a child has left, a no and an answer that is more careful than the one it replaces hold now, because
// nobody takes them over any more; a yes is deleted, like whatever waits from somebody who may not decide any more, and the answers go a year after a child has left.
func (s *Service) Maintain(ctx context.Context, now time.Time) error {
	today := command.Today(now)
	_, left, err := attending.At(ctx, s.pool, today)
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
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT student_id::text FROM permission_requests WHERE student_id = ANY($1::uuid[]) ORDER BY 1`, gone)
	if err != nil {
		return err
	}
	waits, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range waits {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.settle(ctx, tx, now, id) }); err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM permission_requests WHERE user_id IS NOT NULL AND NOT may_consent(user_id, student_id, $1::date)`, command.ISO(today)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM permission_answers WHERE student_id = ANY($1::uuid[])`, old)
		return err
	})
}

// settle ends what waits about a child who has left.
func (s *Service) settle(ctx context.Context, tx pgx.Tx, now time.Time, student string) error {
	if err := lock(ctx, tx, student); err != nil {
		return err
	}
	today := command.ISO(command.Today(now))
	ids, err := column(ctx, tx, `
		SELECT q.request_id::text FROM permission_waiting($2::date) q JOIN permission_texts t ON t.topic_id = q.topic_id
		LEFT JOIN permission_held h ON h.topic_id = q.topic_id AND h.student_id = q.student_id AND h.user_id IS NOT DISTINCT FROM q.user_id AND h.text_version = t.text_version
		WHERE q.student_id = $1::uuid AND (q.choice = 0 OR q.choice < h.choice)`, student, today)
	if err != nil {
		return err
	}
	list, err := taken(ctx, tx, today, ids)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM permission_requests WHERE student_id = $1::uuid`, student); err != nil {
		return err
	}
	if len(list) > 0 {
		if err := s.apply(ctx, tx, now, session.Principal{}, student, list, false); err != nil {
			return err
		}
	}
	return announce(ctx, tx, now, student)
}
