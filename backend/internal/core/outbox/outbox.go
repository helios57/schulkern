// Package outbox writes the events of the live chain (REALTIME-AND-TRANSPORT §2): Append puts an
// event into domain_events in the caller's transaction and wakes the relay at commit. It imports
// nothing of the core, so every core package can announce a change (internal/core/notify, which
// internal/core/auth needs, cannot import internal/core/events); internal/core/events re-exports it.
package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Channel is the LISTEN/NOTIFY channel that wakes the relay.
const Channel = "outbox_wakeup"

// DB is what Append needs: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Querier is a DB that reads too.
type Querier interface {
	DB
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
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
	// One round trip: the insert and the wake-up in one statement (an INSERT in WITH always runs).
	if _, err := db.Exec(ctx, `
		WITH appended AS (
		    INSERT INTO domain_events (created_at, scopes, type, entity_id, row_version, payload)
		    VALUES ($1, $2, $3, $4::uuid, $5, $6))
		SELECT pg_notify($7, '')`,
		now, e.Scopes, e.Type, e.EntityID, e.RowVersion, payload, Channel); err != nil {
		return fmt.Errorf("events: appending %s: %w", e.Type, err)
	}
	return nil
}

// AppendToUsers writes the same event without a payload for each account, on its own scope and with its own ID as the entity, so no
// event names another recipient: in one statement, because a notice to a class has a hundred recipients.
func AppendToUsers(ctx context.Context, db DB, now time.Time, typ string, userIDs []string) error {
	if len(userIDs) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `
		WITH appended AS (
		    INSERT INTO domain_events (created_at, scopes, type, entity_id, row_version, payload)
		    SELECT $1, ARRAY[$2 || u.id::text], $3, u.id, 1, '' FROM unnest($4::uuid[]) WITH ORDINALITY u (id, n) ORDER BY u.n)
		SELECT pg_notify($5, '')`,
		now, UserScope(""), typ, userIDs, Channel); err != nil {
		return fmt.Errorf("events: appending %s: %w", typ, err)
	}
	return nil
}

// UserScope is the scope of a person's own data.
func UserScope(userID string) string { return "user:" + userID }

// SessionScope is the scope of one session's own data: a demo visitor's feedback, which the other
// visitors on the same persona must not see.
func SessionScope(sessionID string) string { return "session:" + sessionID }

// GridScope reaches the students who use a time grid in a school year and their families (slice 2D.10;
// REALTIME-AND-TRANSPORT §2): the live events of an offering of that grid.
func GridScope(gridID, yearID string) string { return "grid:" + gridID + ":" + yearID }

// ScopeSchool reaches every signed-in person.
const ScopeSchool = "school"

// ScopeOffice reaches the office: the secretary and the school admin (changes to the people of the
// school; the payload carries IDs only).
const ScopeOffice = "office"

// ScopeTeachers reaches every teacher and the school admin (users with the role teacher or school admin; not kitchen, bus, care or finance staff):
// every teacher reads every student's plan (ADR-27), so a teacher with a plan open follows it live (slice 2D.9).
// The payload carries IDs only.
const ScopeTeachers = "teachers"

// ScopeKitchen reaches the kitchen staff and the school admin (slice 3A.1): the days whose meal count changed, never a reason.
const ScopeKitchen = "kitchen"

// ScopeCare reaches the care staff (slices 9B.7, 6C.0): that a list of the children or a group changed, never whose entry.
const ScopeCare = "care"

// ScopeFinance reaches the finance role (slice 3A.1): a change of what it keeps, the payload carries IDs only.
const ScopeFinance = "finance"
