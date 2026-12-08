// Package events is the live chain (REALTIME-AND-TRANSPORT §2, REQ-TECH-DB-003, REQ-TECH-RPC-001,
// -002, -005): a change writes an event into domain_events in its own transaction (Append); one relay
// per installation, the leader, stamps published_seq in commit order and hands the events to the hub;
// the hub fans them out to the EventService streams whose scopes match.
//
// The relay never runs business logic, and nothing reads domain_events in IDENTITY order.
package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Channel is the LISTEN/NOTIFY channel that wakes the relay.
const Channel = "outbox_wakeup"

// DB is what Append needs: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// New is an event to append.
type New struct {
	// Scopes say who may see it (REALTIME-AND-TRANSPORT §2.4): "user:<id>", "school", … The
	// payload must be safe for every one of them.
	Scopes     []string
	Type       string // the full name of the payload message
	EntityID   string // a UUID
	RowVersion int64
	Payload    []byte // Protobuf wire format
}

// Append writes an event in the caller's transaction and wakes the relay when it commits
// (pg_notify is delivered at commit). now is the instant of the injected clock.
func Append(ctx context.Context, db DB, now time.Time, e New) error {
	if len(e.Scopes) == 0 || e.Type == "" || e.EntityID == "" {
		return errors.New("events: an event needs scopes, a type and an entity")
	}
	payload := e.Payload
	if payload == nil {
		payload = []byte{}
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO domain_events (created_at, scopes, type, entity_id, row_version, payload)
		VALUES ($1, $2, $3, $4::uuid, $5, $6)`,
		now, e.Scopes, e.Type, e.EntityID, e.RowVersion, payload); err != nil {
		return fmt.Errorf("events: appending %s: %w", e.Type, err)
	}
	if _, err := db.Exec(ctx, `SELECT pg_notify($1, '')`, Channel); err != nil {
		return fmt.Errorf("events: notifying the relay: %w", err)
	}
	return nil
}

// UserScope is the scope of a person's own data.
func UserScope(userID string) string { return "user:" + userID }

// SessionScope is the scope of one session's own data: a demo visitor's feedback, which the other
// visitors on the same persona must not see.
func SessionScope(sessionID string) string { return "session:" + sessionID }

// ScopeSchool reaches every signed-in person.
const ScopeSchool = "school"

// ScopeOffice reaches the office: the secretary and the school admin (changes to the people of the
// school; the payload carries IDs only).
const ScopeOffice = "office"
