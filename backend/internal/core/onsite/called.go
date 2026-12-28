package onsite

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Called is a child of a half-day whom the check-in of a site asks for (REQ-CUST-SAFE-001). From and Until say when she comes later or goes earlier.
type Called struct {
	Entry
	// Excused: she is reported absent for the whole half-day. Trip: she is away with the school. Nobody waits for either.
	Excused, Trip bool
}

// Called are the children of the half-day at the site, each on one list alone: who is expected there, and of the site's own children those who are reported
// absent or away with the school.
func (d Day) Called(siteID string, part settings.Part) []Called {
	var out []Called
	v := d.In(siteID, part)
	for _, e := range v.Here {
		if e.Kind == Child {
			out = append(out, Called{Entry: e})
		}
	}
	for _, e := range v.Away {
		if e.Why == OnTrip {
			out = append(out, Called{Entry: e, Trip: true})
		}
	}
	begin, end := d.Times.Window(part)
	for _, s := range d.People {
		if s.Kind != Child || s.SiteID != siteID {
			continue
		}
		gone, other := false, false
		for _, x := range s.Stays {
			if max(x.From, begin) < min(x.Until, end) {
				gone, other = gone || x.State == Gone, other || x.State != Gone
			}
		}
		if gone && !other {
			out = append(out, Called{Entry: Entry{Somebody: s, Level: s.LevelID}, Excused: true})
		}
	}
	at := make(map[string]int, len(d.People))
	for i, s := range d.People {
		at[s.ID] = i
	}
	slices.SortStableFunc(out, func(a, b Called) int { return at[a.ID] - at[b.ID] })
	return out
}

// Await says whether a child of a list is awaited at the site at an instant of its half-day.
type Await int

// What holds at the instant.
const (
	// Now: she should be here, or should have been: also while she is at another site after a time here.
	Now Await = iota
	// Coming: she comes, or comes back, at a time that is still ahead.
	Coming
	// Excused: reported absent, and not expected again in this half-day.
	Excused
	// Away: with the school somewhere else, and not back in this half-day.
	Away
)

// Awaits says what holds of a child at the instant "HH:MM", moved into the part of the day. at is when she comes for Coming, else since when she should be here;
// been: she was to be here before the instant already.
func (d Day) Awaits(s Somebody, siteID string, part settings.Part, clock string) (a Await, at string, been bool) {
	begin, end := d.Times.Window(part)
	clock = max(begin, min(clock, shifted(end, -1)))
	here := func(x Stay) bool { return x.State == Here && x.SiteID == siteID }
	next := ""
	at = begin
	for _, x := range s.Stays {
		switch {
		case !here(x) || max(x.From, begin) >= min(x.Until, end):
		case x.From > clock:
			if next == "" || x.From < next {
				next = x.From
			}
		default:
			been, at = true, max(x.From, begin)
		}
	}
	now, there := s.at(clock)
	switch {
	case there && here(now):
		return Now, at, been
	case next != "" && (!there || now.State != Here || !been):
		return Coming, next, been
	case there && now.State == Gone:
		return Excused, "", been
	case there && now.State == Trip:
		return Away, "", been
	}
	return Now, at, been
}

// OverNoon are the children who stay at the school over noon: they are expected there at midday, and something says so (presence.KnownAtNoon). On a day without a
// midday it is nobody.
func (h *Hooks) OverNoon(ctx context.Context, db Querier, d Day) (map[string]bool, error) {
	from, until := d.Times.Window(settings.Midday)
	var ids []string
	for _, s := range d.People {
		if s.Kind == Child && slices.ContainsFunc(s.Stays, func(x Stay) bool { return x.State == Here && max(x.From, from) < min(x.Until, until) }) {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := h.presence.KnownAtNoon(ctx, db, d.Date, ids)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(known, func(id string, _ bool) bool { return !slices.Contains(ids, id) })
	return known, nil
}

// Staffed reports whether the staff plan puts somebody with an account at the level of a site on the day; a site without a staff plan counts as staffed, because
// there nobody knows.
func (d Day) Staffed(siteID, levelID string) bool {
	return !d.Planned[siteID] || len(d.there(siteID, levelID)) > 0
}

// there are the accounts whom the day puts at a site with the level or for the whole site.
func (d Day) there(siteID, levelID string) []string {
	out := []string{}
	for _, s := range d.People {
		if s.Kind == Grownup && s.Login && slices.ContainsFunc(s.Stays, func(x Stay) bool {
			return x.State == Here && x.SiteID == siteID && (x.LevelID == "" || x.LevelID == levelID)
		}) {
			out = append(out, s.ID)
		}
	}
	return out
}

// HomeLevels are the levels of a site that somebody finds open: where her week puts her on the day, and those of the class that she leads.
func HomeLevels(ctx context.Context, db Querier, d Day, siteID, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, s := range d.People {
		for _, x := range s.Stays {
			if s.ID == userID && x.SiteID == siteID && x.LevelID != "" {
				out[x.LevelID] = true
			}
		}
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT coalesce(student_level_id(e.student_id, $2::date, $2::date)::text, '') FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE c.class_teacher_user_id = $1::uuid AND e.active_period @> $2::date
		  AND coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') = $3`, userID, d.Date, siteID)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the levels of a class teacher: %w", err)
	}
	levels, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the levels of a class teacher: %w", err)
	}
	for _, id := range levels {
		out[id] = true
	}
	return out, nil
}

// TeamAt are the active accounts that belong to a level of a site on the day (REQ-CUST-SAFE-001): teachers and care staff whom the day puts there with the level
// or for the whole site, the class teachers of its classes with a child of the level, and the coaches of its children; a child
// whom a pickup restriction keeps from somebody puts her in no team (REQ-CUST-SAFE-012). It is the one answer to who ticks, who finishes and who hears of it.
// Which children have the level the day has read already: working it out costs a query for each of them.
func TeamAt(ctx context.Context, db Querier, now time.Time, d Day, siteID, levelID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		WITH team AS (
		    SELECT unnest($1::uuid[]) AS user_id
		    UNION SELECT t.id FROM student_enrollments e JOIN classes c USING (class_id) CROSS JOIN unnest(ARRAY[c.class_teacher_user_id, e.coach_user_id]) t (id)
		    WHERE e.active_period @> $2::date AND e.student_id = ANY($3::uuid[]) AND NOT pickup_restricted(e.student_id, t.id, daterange($2::date, NULL)))
		SELECT u.user_id::text FROM users u JOIN (SELECT DISTINCT user_id FROM team) t USING (user_id)
		WHERE u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $4) & $5 <> 0 ORDER BY 1`,
		d.there(siteID, levelID), d.Date, d.enrolled[[2]string{siteID, levelID}], now, int32(authz.RoleTeacher|authz.RoleCareStaff))
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the team of a level: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the team of a level: %w", err)
	}
	return out, nil
}
