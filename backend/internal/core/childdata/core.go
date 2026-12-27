package childdata

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The builtin blocks of the form that core fills.
const (
	BlockPersonal   = "PERSONAL"
	BlockOwnContact = "OWN_CONTACT"
	BlockContacts   = "CONTACTS"
)

// maxCodes is the most nationalities or languages of a child.
const maxCodes = 5

// reasonOf is what a correction of an imported field keeps: the reason the office gave, else that the family said so.
func reasonOf(t Taking) string {
	if t.Reason != "" {
		return t.Reason
	}
	return "Formular der Familie"
}

// refusal turns the errors of core's packages into answers.
func refusal(err error) error {
	var field contacts.InvalidError
	switch {
	case errors.As(err, &field):
		return command.Invalid(field.Field)
	case errors.Is(err, contacts.ErrFull):
		return command.Refused("full")
	case errors.Is(err, contacts.ErrLast):
		return command.Refused("last")
	case errors.Is(err, contacts.ErrStale), errors.Is(err, contacts.ErrUnknown):
		return command.Stale()
	case errors.Is(err, crypto.ErrOpen):
		return command.Refused("unreadable")
	}
	if name, ok := people.InvalidField(err); ok {
		return command.Invalid(name)
	}
	return err
}

func readBirth(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
	var day *time.Time
	if err := tx.QueryRow(ctx, `SELECT birth_date FROM students WHERE student_id = $1::uuid`, student).Scan(&day); err != nil || day == nil {
		return nil, err
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(*day)}}, nil
}

func readBirths(ctx context.Context, tx pgx.Tx, _ time.Time, students []string) (map[string]Got, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, birth_date FROM students WHERE student_id = ANY($1::uuid[]) AND birth_date IS NOT NULL`, students)
	if err != nil {
		return nil, err
	}
	out := map[string]Got{}
	var id string
	var day time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		out[id] = Got{Value: &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(day)}}}
		return nil
	})
	return out, err
}

func checkBirth(_ context.Context, _ pgx.Tx, now time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
	day, ok := command.Day(v.GetDay())
	if today := command.Today(now); !ok || !day.Before(today) || day.Before(today.AddDate(-30, 0, 0)) {
		return nil, command.Invalid("birth_date")
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(day)}}, nil
}

// statistics reads a child's data for the statistics with the AHV number opened.
func statistics(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, student string) (people.Statistics, error) {
	s, err := people.ReadStatistics(ctx, tx, keys, student)
	if errors.Is(err, crypto.ErrOpen) {
		err = ErrUnreadable
	}
	return s, err
}

func setStatistics(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, t Taking, set func(s *people.Statistics)) error {
	s, err := people.ReadStatistics(ctx, tx, keys, t.Student)
	if err != nil {
		return err
	}
	set(&s)
	before, after, did, err := people.SetStatistics(ctx, tx, keys, t.Student, s)
	if err != nil || !did {
		return err
	}
	return audit.Append(ctx, tx, t.Now, audit.Entry{ActorUserID: t.Actor.UserID, ActorRoles: t.Actor.Roles, Action: audit.StatisticsChanged,
		SubjectKind: audit.KindStudent, SubjectID: t.Student, Field: "statistics", Before: before, After: after})
}
