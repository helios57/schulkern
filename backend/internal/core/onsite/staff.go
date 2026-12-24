// Package onsite answers who is where at the school (REQ-CUST-SAFE-013): every list, count and printout, the assembly point and the lunch list ask
// Hooks.On, and none of them reckons by itself. It joins the week of the children with their absences (core/presence), what the features know of a
// child's place (Places), and the staff plan (*Einsatzplan*, REQ-CUST-GOV-055) with the week of every adult, single days that differ and absences
// without a reason. Day.At and Day.In read a day for a site: now, or in a part of the day. StaffPlanService keeps the plan.
package onsite

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// planned are the roles that work at the school: whoever only audits the data protection is in no plan.
const planned = authz.StaffRoles &^ authz.RoleDPOAuditor

// Person is an adult who can be planned.
type Person struct {
	// ID is what the API calls her: her account, or the member without a login.
	ID string
	// MemberID is her row in staff_members, "" while nothing is stored.
	MemberID string
	First    string
	Last     string
	// Roles are those of her account, 0 without one.
	Roles authz.Role
	// SiteID and LastDay belong to somebody without a login.
	SiteID  string
	LastDay time.Time
	Version int64
}

// Login reports whether she has an account.
func (p Person) Login() bool { return p.LastDay.IsZero() }

// Stand is how a person is planned in one part of a day.
type Stand struct {
	// There: she is expected. Away: she would be, but she is away. Differs: the day is not as her week.
	There, Away, Differs bool
	// SiteID is "" in a school without sites, LevelID for the whole site.
	SiteID, LevelID string
}

// Adult is a person with the parts of a range of days in which she is there, would be there, or that differ.
type Adult struct {
	Person
	Days map[time.Time]map[settings.Part]Stand
}

// adults is the one statement that says which adult is where: for each day the week that began last, instead of it what was entered for the day, and
// before both an absence. Nobody is anywhere after her last day (also a planned exit), with a locked account or on a day without a role of the staff.
const adults = `
	SELECT coalesce(m.user_id, m.member_id)::text, m.member_id::text, coalesce(u.first_name, m.first_name), coalesce(u.last_name, m.last_name),
	       coalesce(u.roles, 0), coalesce(m.site_id::text, ''), m.last_day, m.row_version,
	       d.day::date, part.part, week.member_id IS NOT NULL AND (d.school OR $7), one.there, away.absence_id IS NOT NULL,
	       coalesce(CASE WHEN one.there IS NULL THEN week.site_id ELSE one.site_id END, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text,
	       CASE WHEN one.there IS NULL THEN week.level_id ELSE one.level_id END::text
	FROM staff_members m LEFT JOIN users u USING (user_id)
	CROSS JOIN (SELECT day, day::date = ANY($3::date[]) AS school FROM generate_series($1::date, $2::date, interval '1 day') day) d
	CROSS JOIN unnest($4::int[]) part (part)
	LEFT JOIN staff_plan_parts week ON week.member_id = m.member_id AND week.weekday = extract(isodow FROM d.day) AND week.part = part.part
	     AND week.valid_from = (SELECT max(valid_from) FROM staff_plans p WHERE p.member_id = m.member_id AND p.valid_from <= d.day)
	LEFT JOIN staff_days one ON NOT $7 AND one.member_id = m.member_id AND one.day = d.day AND one.part = part.part
	LEFT JOIN LATERAL (SELECT absence_id FROM staff_absences a
	     WHERE NOT $7 AND a.member_id = m.member_id AND d.day BETWEEN a.first_day AND a.last_day AND get_bit(a.parts, part.part - 1) = 1 LIMIT 1) away ON true
	WHERE (m.last_day IS NULL OR d.day <= m.last_day) AND (m.user_id IS NULL OR (roles_at(u.user_id, u.roles, d.day + interval '12 hours') & $5 <> 0 AND u.status <> 'LOCKED'
	       AND NOT EXISTS (SELECT 1 FROM staff_exits e WHERE e.user_id = u.user_id AND e.state = 'PLANNED' AND e.last_day < d.day)))
	  AND (week.member_id IS NOT NULL OR one.there IS NOT NULL) AND ($6 = '' OR m.member_id::text = $6)
	ORDER BY 3, 4, 2, d.day, part.part`

// Adults are the adults who are in the plan on one of the days from first to last, by name, with where they are. A day without school holds only
// what was entered for the day itself, and in a school without a midday nobody is there at midday. member "" is everybody.
func Adults(ctx context.Context, db Querier, first, last time.Time, member string) ([]Adult, error) {
	return adultsOn(ctx, db, first, last, member, false)
}

// adultsOn is Adults; usual is the week alone, as if every day had school: without single days and absences.
func adultsOn(ctx context.Context, db Querier, first, last time.Time, member string, usual bool) ([]Adult, error) {
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return nil, err
	}
	open, err := presence.SchoolDays(ctx, db, first, last)
	if err != nil {
		return nil, err
	}
	shown := []int{int(settings.Morning), int(settings.Afternoon)}
	if parts.HasMidday() {
		shown = append(shown, int(settings.Midday))
	}
	rows, err := db.Query(ctx, adults, first, last, open, shown, int32(planned), member, usual)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the staff plan: %w", err)
	}
	var out []Adult
	var p Person
	var roles int32
	var lastDay *time.Time
	var day time.Time
	var part int
	var week, away bool
	var one *bool
	var site, level *string
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.MemberID, &p.First, &p.Last, &roles, &p.SiteID, &lastDay, &p.Version, &day, &part, &week, &one, &away, &site, &level}, func() error {
		p.Roles, p.LastDay = authz.Role(roles), time.Time{}
		if lastDay != nil {
			p.LastDay = *lastDay
		}
		s := Stand{There: week, Differs: one != nil}
		if one != nil {
			s.There = *one
		}
		if s.There {
			s.SiteID, s.LevelID = text(site), text(level)
		}
		if away {
			s.Away, s.There = s.There, false
		}
		if !s.There && !s.Away && !s.Differs {
			return nil // planned for a day without school
		}
		if len(out) == 0 || out[len(out)-1].MemberID != p.MemberID {
			out = append(out, Adult{Person: p, Days: map[time.Time]map[settings.Part]Stand{}})
		}
		days := out[len(out)-1].Days
		if days[day] == nil {
			days[day] = map[settings.Part]Stand{}
		}
		days[day][settings.Part(part)] = s
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the staff plan: %w", err)
	}
	return out, nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// live are the members of the staff plan whom adults counts on the day $1 or later: by $2 with a role ($3) of the staff and an account that is not
// locked, and nobody whose last day is over.
const live = `
	WITH live AS (
	    SELECT m.member_id, m.user_id, m.site_id FROM staff_members m LEFT JOIN users u USING (user_id)
	    WHERE (m.last_day IS NULL OR m.last_day >= $1::date) AND (m.user_id IS NULL OR (roles_at(u.user_id, u.roles, $2) & $3 <> 0 AND u.status <> 'LOCKED'
	           AND NOT EXISTS (SELECT 1 FROM staff_exits e WHERE e.user_id = u.user_id AND e.state = 'PLANNED' AND e.last_day < $1::date))))`

// Uses says which sites and levels the plans and visits of today and later name, so the settings keep them (settings.Usage).
type Uses struct{}

// ListUses implements settings.Usage.
func (Uses) ListUses(ctx context.Context, db settings.Querier, now time.Time) (settings.Uses, error) {
	out := settings.Uses{Sites: map[string]int{}, Levels: map[string]int{}}
	rows, err := db.Query(ctx, live+`, named AS (
		    SELECT p.site_id, p.level_id FROM staff_plan_parts p JOIN live USING (member_id)
		    WHERE p.valid_from >= coalesce((SELECT max(valid_from) FROM staff_plans s WHERE s.member_id = p.member_id AND s.valid_from <= $1::date), $1::date)
		    UNION ALL SELECT d.site_id, d.level_id FROM staff_days d JOIN live USING (member_id) WHERE d.day >= $1::date
		    UNION ALL SELECT site_id, NULL FROM live WHERE user_id IS NULL
		    UNION ALL SELECT site_id, level_id FROM visits WHERE day >= $1::date AND cancelled_at IS NULL)
		SELECT coalesce(site_id::text, ''), coalesce(level_id::text, ''), count(*) FROM named GROUP BY 1, 2`, today(now), now, int32(planned))
	if err != nil {
		return out, fmt.Errorf("onsite: counting the sites of the plan: %w", err)
	}
	var site, level string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&site, &level, &n}, func() error {
		if site != "" {
			out.Sites[site] += n
		}
		if level != "" {
			out.Levels[level] += n
		}
		return nil
	}); err != nil {
		return out, fmt.Errorf("onsite: counting the sites of the plan: %w", err)
	}
	return out, nil
}
