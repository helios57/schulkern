// Package kitchen knows what the kitchen list shows of a child from core's own data, and tells the open lists when that changed. The features that change it
// (health the tags and the safety flag, people and the adapters the name and the enrolment) and the one that shows it (meals) never see each other.
package kitchen

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventChanged is the type of the live event.
var EventChanged = string((&corev1.KitchenListChanged{}).ProtoReflect().Descriptor().FullName())

// list is the entity of the event: there is one list, and the event names no child.
const list = "00000000-0000-0000-0000-000000000000"

// DB is a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Seen is what the kitchen shows of some children at a moment.
type Seen struct {
	day      time.Time
	students []string
	shown    string
}

// See reads what the kitchen shows of the children from the day of now on. A child who is no longer enrolled is on no list, whatever is stored of
// her. Whether she eats is the lunch's own knowledge, which announces its changes itself.
func See(ctx context.Context, tx DB, now time.Time, students ...string) (Seen, error) {
	// What is no ID is nobody's: the change itself says so.
	students = slices.DeleteFunc(slices.Clone(students), func(id string) bool { _, err := uuid.Parse(id); return err != nil })
	seen := Seen{day: now, students: students}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name || ' ' || x.days::text
		FROM students s CROSS JOIN LATERAL (
			SELECT range_agg(e.active_period) * datemultirange(daterange($2::date, NULL)) AS days FROM student_enrollments e WHERE e.student_id = s.student_id) x
		WHERE s.student_id = ANY($1::uuid[]) AND NOT isempty(x.days) ORDER BY s.student_id`, students, now.Format(time.DateOnly))
	if err != nil {
		return Seen{}, fmt.Errorf("kitchen: reading the children: %w", err)
	}
	type child struct{ ID, Text string }
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return Seen{}, fmt.Errorf("kitchen: reading the children: %w", err)
	}
	tags, err := diet.Consented(ctx, tx, students)
	if err != nil {
		return Seen{}, err
	}
	flagged, err := diet.Flagged(ctx, tx, students)
	if err != nil {
		return Seen{}, err
	}
	var b strings.Builder
	for _, c := range children {
		fmt.Fprintln(&b, c.ID, c.Text, tags[c.ID], flagged[c.ID])
	}
	seen.shown = b.String()
	return seen, nil
}

// Tell appends the live event when the kitchen shows something else of the children now, for its list and for the lunch list of the care staff, who read the tags too; it names nobody. Call it after the change, in its transaction.
func (s Seen) Tell(ctx context.Context, tx DB, now time.Time) error {
	after, err := See(ctx, tx, s.day, s.students...)
	if err != nil || after.shown == s.shown {
		return err
	}
	payload, err := proto.Marshal(&corev1.KitchenListChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeKitchen, events.ScopeCare}, Type: EventChanged, EntityID: list, RowVersion: now.UnixMicro(), Payload: payload})
}

// Watch runs a change of the children and tells the kitchen when it shows something else afterwards.
func Watch(ctx context.Context, tx DB, now time.Time, students []string, change func() error) error {
	before, err := See(ctx, tx, now, students...)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	return before.Tell(ctx, tx, now)
}
