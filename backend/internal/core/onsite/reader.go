package onsite

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Counters are the roles that read the attendance list.
const Counters = authz.RoleTeacher | authz.RoleCareStaff | authz.RoleSecretary | authz.RoleSchoolAdmin

// each runs do for every row.
func each(rows pgx.Rows, into []any, do func()) error {
	_, err := pgx.ForEachRow(rows, into, func() error { do(); return nil })
	return err
}

// Announce tells the open lists of who is where that something changed: the pages of the office, the teachers and the care staff read again. It names
// nobody.
func Announce(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return tellLists(ctx, tx, now, events.ScopeOffice, events.ScopeTeachers, events.ScopeCare)
}

func tellLists(ctx context.Context, tx pgx.Tx, now time.Time, scopes ...string) error {
	payload, err := proto.Marshal(&corev1.OnsiteChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType,
		EntityID: audit.SchoolID, RowVersion: 1, Payload: payload})
}
