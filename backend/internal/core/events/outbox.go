// Package events is the live chain (REALTIME-AND-TRANSPORT §2, REQ-TECH-DB-003, REQ-TECH-RPC-001,
// -002, -005): a change writes an event into domain_events in its own transaction (Append); one relay
// per installation, the leader, stamps published_seq in commit order and hands the events to the hub;
// the hub fans them out to the EventService streams whose scopes match.
//
// The relay never runs business logic, and nothing reads domain_events in IDENTITY order.
package events

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/outbox"
)

// The writing side of the outbox lives in internal/core/outbox (a leaf package, so that
// internal/core/notify can announce its notices); these names keep the callers as they are.

// Channel is the LISTEN/NOTIFY channel that wakes the relay.
const Channel = outbox.Channel

// DB is what Append needs: the transaction of the change.
type DB = outbox.DB

// New is an event to append.
type New = outbox.New

// Append writes an event in the caller's transaction and wakes the relay when it commits.
func Append(ctx context.Context, db DB, now time.Time, e New) error {
	return outbox.Append(ctx, db, now, e)
}

// UserScope is the scope of a person's own data.
func UserScope(userID string) string { return outbox.UserScope(userID) }

// SessionScope is the scope of one session's own data.
func SessionScope(sessionID string) string { return outbox.SessionScope(sessionID) }

// GridScope reaches the students of a time grid in a school year and their families (slice 2D.10).
func GridScope(gridID, yearID string) string { return outbox.GridScope(gridID, yearID) }

// ScopeSchool reaches every signed-in person.
const ScopeSchool = outbox.ScopeSchool

// ScopeOffice reaches the office.
const ScopeOffice = outbox.ScopeOffice

// ScopeTeachers reaches every teacher (slice 2D.9).
const ScopeTeachers = outbox.ScopeTeachers

// ScopeKitchen reaches the kitchen staff and the school admin (slice 3A.1).
const ScopeKitchen = outbox.ScopeKitchen

// ScopeCare reaches the care staff (slice 9B.7).
const ScopeCare = outbox.ScopeCare

// ScopeFinance reaches the finance role (slice 3A.1).
const ScopeFinance = outbox.ScopeFinance

