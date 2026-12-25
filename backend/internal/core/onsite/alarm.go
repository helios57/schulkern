package onsite

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Concerned are the active accounts that hear of an alarm at a site at an instant "HH:MM" of the day (REQ-CUST-SAFE-008; PROFILES §3, *Changes and who is
// informed*): whoever the staff plan puts there in this part of the day or a neighbouring one, the class teachers of the site, every member of the staff
// who has no plan, and the office. Outside the school day it is everybody who is planned there on the day.
func Concerned(ctx context.Context, db Querier, now time.Time, d Day, siteID, at string) ([]string, error) {
	var part settings.Part
	if at >= d.Times.Begins && at < d.Times.Ends {
		part = d.Times.At(at)
	}
	parts := slices.DeleteFunc(slices.Clone(settings.DayParts), func(p settings.Part) bool { from, until := d.Times.Window(p); return from >= until })
	here := slices.Index(parts, part)
	near := func(x Stay) bool {
		return part == 0 || slices.ContainsFunc(parts[max(here-1, 0):min(here+2, len(parts))], func(p settings.Part) bool {
			from, until := d.Times.Window(p)
			return x.From < until && x.Until > from
		})
	}
	there := []string{}
	for _, s := range d.People {
		if s.Kind == Grownup && s.Login && slices.ContainsFunc(s.Stays, func(x Stay) bool { return x.State == Here && x.SiteID == siteID && near(x) }) {
			there = append(there, s.ID)
		}
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text FROM users u CROSS JOIN LATERAL (SELECT roles_at(u.user_id, u.roles, $2) AS bits) r
		WHERE u.status = 'ACTIVE' AND (u.user_id = ANY($1::uuid[]) OR r.bits & $3 <> 0
		   OR r.bits & $4 <> 0 AND NOT EXISTS (
		        SELECT 1 FROM staff_members m JOIN staff_plan_parts p USING (member_id) WHERE m.user_id = u.user_id
		        AND p.valid_from >= coalesce((SELECT max(valid_from) FROM staff_plans s WHERE s.member_id = m.member_id AND s.valid_from <= $5::date), $5::date))
		   OR EXISTS (SELECT 1 FROM classes c JOIN released_years y USING (academic_year_id) WHERE c.class_teacher_user_id = u.user_id AND y.period @> $5::date
		        AND coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') = $6))
		ORDER BY u.user_id`, there, now, int32(authz.Office), int32(planned), d.Date, siteID)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading who hears of an alarm: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("onsite: reading who hears of an alarm: %w", err)
	}
	return out, nil
}

// ReadersWithoutNumbers are those of the accounts who read no number of a site, because a pickup restriction keeps a child of it from them, today or
// later (REQ-CUST-SAFE-012).
func ReadersWithoutNumbers(ctx context.Context, db Querier, today time.Time, siteID string, users []string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT a.id::text FROM pickup_restrictions x LEFT JOIN guardians g ON g.guardian_id = x.guardian_id
		CROSS JOIN LATERAL (VALUES (x.user_id), (g.user_id)) a (id)
		JOIN student_enrollments e ON e.student_id = x.student_id AND e.active_period && daterange($1::date, NULL) JOIN classes c USING (class_id)
		WHERE a.id = ANY($3::uuid[]) AND x.ended_at IS NULL AND (upper_inf(x.valid_period) OR upper(x.valid_period) > $1::date)
		  AND coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') = $2`, today, siteID, users)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading who reads no number: %w", err)
	}
	out := map[string]bool{}
	var id string
	if err := each(rows, []any{&id}, func() { out[id] = true }); err != nil {
		return nil, fmt.Errorf("onsite: reading who reads no number: %w", err)
	}
	return out, nil
}

// Everybody are the people who may turn up at an assembly point although nobody expects them: every adult of the school, also without a plan, and
// every child who is at the school, also before the classes of a new year are entered (attending.At), with the site and the level where she belongs; the list is as the reader may see it.
func Everybody(ctx context.Context, db Querier, now time.Time, d Day) ([]Entry, error) {
	var out []Entry
	for _, s := range d.People {
		out = append(out, Entry{Somebody: s, Level: s.LevelID})
	}
	known := map[string]bool{}
	for _, s := range d.People {
		known[s.ID] = true
	}
	children, _, err := people.WhoIsHere(ctx, db, d.Date)
	if err != nil {
		return nil, err
	}
	for _, s := range children {
		if !known[s.ID] {
			out = append(out, Entry{Somebody: Somebody{Kind: Child, ID: s.ID, First: s.FirstName, Last: s.LastName, Class: s.ClassName, SiteID: s.SiteID, LevelID: s.LevelID}, Level: s.LevelID})
		}
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name, u.last_name FROM users u
		WHERE u.status <> 'LOCKED' AND roles_at(u.user_id, u.roles, $1) & $2 <> 0 ORDER BY u.first_name, u.last_name, u.user_id`, now, int32(planned))
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the adults of the school: %w", err)
	}
	var id, first, last string
	if err := each(rows, []any{&id, &first, &last}, func() {
		if !known[id] {
			out = append(out, Entry{Somebody: Somebody{Kind: Grownup, ID: id, First: first, Last: last, Login: true}})
		}
	}); err != nil {
		return nil, fmt.Errorf("onsite: reading the adults of the school: %w", err)
	}
	return out, nil
}
