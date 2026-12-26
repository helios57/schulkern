package people

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Member is how somebody stands with the team on a day; the zero Member never belonged to it.
type Member struct {
	// Roles are her functions of the day; of somebody who only comes those that begin.
	Roles authz.Role
	// Here: she works at the school. An account that is locked while it has a function is neither here nor gone.
	Here bool
	// From is the first day of somebody who has no function yet but gets one, zero for everybody else.
	From time.Time
	// Since is the first day on which she was not there any more, zero for whoever is there or comes (again).
	Since time.Time
}

// TeamAt is the one answer to who works at the school, who comes and who has left it, as attending.At is for the children; with IDs it is about these alone, and whoever
// never belonged to the team is not in it. Only an exit that was carried out makes somebody gone, and not before the day on which it was: who lost her functions without
// one, or has one that begins on a day to come, has not left. Nor has who came back and whose last
// function is over, until that end is carried out (ApplyRoleTerms) and is an exit of its own: the one of before says nothing about her any more.
func TeamAt(ctx context.Context, db Querier, now time.Time, ids ...string) (map[string]Member, error) {
	if len(ids) == 0 {
		ids = nil // an empty list is about everybody too
	}
	rows, err := db.Query(ctx, `
		WITH d AS (SELECT ($1::timestamptz AT TIME ZONE 'Europe/Zurich')::date AS today)
		SELECT x.id, x.roles, x.acts, coalesce(c.roles, 0), c.since, e.since FROM (
		    SELECT u.user_id, u.user_id::text AS id, u.roles & $2 <> 0 AS holds, roles_at(u.user_id, u.roles, $1) & $2 AS roles, u.status <> 'LOCKED' AS acts
		    FROM users u WHERE $3::uuid[] IS NULL OR u.user_id = ANY($3)) x
		LEFT JOIN LATERAL (SELECT bit_or(t.role) AS roles, min(t.valid_from) AS since FROM role_terms t, d
		    WHERE t.user_id = x.user_id AND t.role & $2 <> 0 AND t.valid_from IS NOT NULL AND coalesce(t.valid_until, 'infinity') >= d.today) c ON x.roles = 0
		LEFT JOIN LATERAL (SELECT max(greatest(s.last_day + 1, (s.ended_at AT TIME ZONE 'Europe/Zurich')::date)) AS since FROM staff_exits s
		    WHERE s.user_id = x.user_id AND s.state IN ('ENDED', 'DONE')) e ON x.roles = 0 AND NOT x.holds AND c.since IS NULL
		WHERE x.roles <> 0 OR c.since IS NOT NULL OR e.since IS NOT NULL`, now, int32(authz.StaffRoles), ids)
	if err != nil {
		return nil, fmt.Errorf("people: reading who is of the team: %w", err)
	}
	out := map[string]Member{}
	var id string
	var roles, coming int32
	var acts bool
	var from, since *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &roles, &acts, &coming, &from, &since}, func() error {
		m := Member{Roles: authz.Role(roles | coming), Here: roles != 0 && acts}
		if from != nil {
			m.From = *from
		}
		if since != nil {
			m.Since = *since
		}
		out[id] = m
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading who is of the team: %w", err)
	}
	return out, nil
}
