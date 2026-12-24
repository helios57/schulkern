package onsite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What somebody reads from whom a pickup restriction keeps a child (REQ-CUST-SAFE-012): the child is on no list of hers, and for the site of the
// child's class she reads no number, on any day, so that a list without the child never looks complete and says nothing about the day. The tables are
// named with their schema: for her the children kept from her are not in the others (people.Keeper).

// SitesOf are the sites of the classes in which the students are or will be from the earlier of the two days on. It does not ask where they are on a day.
func SitesOf(ctx context.Context, db Querier, students []string, today, day time.Time) (map[string]bool, error) {
	if day.After(today) {
		day = today
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT coalesce(coalesce(c.site_id, (SELECT site_id FROM public.sites ORDER BY site_id LIMIT 1))::text, '')
		FROM public.student_enrollments e JOIN public.classes c USING (class_id)
		WHERE e.student_id = ANY($1::uuid[]) AND e.active_period && daterange($2::date, NULL)`, students, day)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the sites of children: %w", err)
	}
	out := map[string]bool{}
	var site string
	if err := each(rows, []any{&site}, func() { out[site] = true }); err != nil {
		return nil, fmt.Errorf("onsite: reading the sites of children: %w", err)
	}
	return out, nil
}

// Counters are the roles that read the attendance list.
const Counters = authz.RoleTeacher | authz.RoleCareStaff | authz.RoleSecretary | authz.RoleSchoolAdmin

// WhoCounts is the name of somebody else who sees everybody of the site: whoever is planned there at the time, else a school admin; "" for nobody.
// No pickup restriction names her, for whatever child.
func WhoCounts(ctx context.Context, db Querier, now time.Time, d Day, siteID, at, readerID string) (string, error) {
	var there []string
	for _, e := range d.At(siteID, at).Here {
		if e.Kind == Grownup && e.Login {
			there = append(there, e.ID)
		}
	}
	var name string
	err := db.QueryRow(ctx, `
		SELECT u.first_name || ' ' || u.last_name FROM public.users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $6) AS bits) r
		WHERE u.user_id <> $1::uuid AND u.status = 'ACTIVE' AND (u.user_id = ANY($2::uuid[]) AND r.bits & $3 <> 0 OR r.bits & $4 <> 0)
		  AND NOT EXISTS (SELECT 1 FROM public.pickup_restrictions x LEFT JOIN public.guardians g ON g.guardian_id = x.guardian_id
		                  WHERE x.ended_at IS NULL AND (upper_inf(x.valid_period) OR upper(x.valid_period) > $5::date) AND u.user_id IN (x.user_id, g.user_id))
		ORDER BY u.user_id = ANY($2::uuid[]) DESC, u.first_name, u.last_name, u.user_id LIMIT 1`,
		readerID, slices.Clip(append([]string{}, there...)), int32(Counters), int32(authz.RoleSchoolAdmin), d.Date, now).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("onsite: reading who counts: %w", err)
	}
	return name, nil
}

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
