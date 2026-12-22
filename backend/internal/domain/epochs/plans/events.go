package plans

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// planChanged sends the live event of a plan (PlanChanged: the student's ID only) to the scopes, and tells
// the office's people pages, whose counts of plans moved (the dashboard and the person page, slice 2C.5).
func planChanged(ctx context.Context, tx pgx.Tx, now time.Time, scopes []string, student string) error {
	if err := planChangedFor(ctx, tx, now, scopes, student); err != nil {
		return err
	}
	// Who teaches the student may be another one now, which other features show too.
	if err := people.TeachingChanged(ctx, tx, now, scopes); err != nil {
		return err
	}
	return officeFollows(ctx, tx, now, student)
}

// planChangedFor sends only the plan event of a student, for a change the people pages do not show. Every
// teacher gets it as well (scope teachers, slice 2D.9): every teacher reads every plan (ADR-27), and the payload
// is the student's ID alone.
func planChangedFor(ctx context.Context, tx events.DB, now time.Time, scopes []string, student string) error {
	if !slices.Contains(scopes, events.ScopeTeachers) {
		scopes = append(slices.Clone(scopes), events.ScopeTeachers)
	}
	payload, _ := proto.Marshal(&epochsv1.PlanChanged{StudentId: student})
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: PlanEventType, EntityID: student, RowVersion: 1, Payload: payload})
}

// officeFollows tells the office's open people pages that the plans changed (scope office, no content).
func officeFollows(ctx context.Context, tx pgx.Tx, now time.Time, entity string) error {
	payload, _ := proto.Marshal(&corev1.PeopleChanged{})
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: people.EventType, EntityID: entity, RowVersion: 1, Payload: payload})
}
