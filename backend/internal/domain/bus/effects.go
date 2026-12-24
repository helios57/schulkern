package bus

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

type effects struct{}

// Effects is what the bus says about an absence before it is reported (presence.Effects): the child has a ride on one of these half-days, and
// nobody tells the driver by himself, so whoever reports the child absent does.
func Effects() presence.Effects { return effects{} }

// AbsenceEffects names the lines that she would ride, each on the half-day to which its trip belongs (bus_afternoon).
func (effects) AbsenceEffects(ctx context.Context, db presence.Querier, _ time.Time, p presence.AbsencePlan) ([]presence.Effect, error) {
	days, out, home := make([]time.Time, 0, len(p.Days)), make([]bool, 0, len(p.Days)), make([]bool, 0, len(p.Days))
	for _, d := range p.Days {
		away := d.After.Without(d.Before)
		days, out, home = append(days, d.Day), append(out, away.Morning), append(home, away.Afternoon)
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT r.name FROM unnest($2::date[], $3::bool[], $4::bool[]) x(day, morning, afternoon)
		CROSS JOIN LATERAL bus_rides(x.day, x.day) v JOIN bus_routes r USING (route_id)
		WHERE v.student_id = $1::uuid AND v.stops_at IS NOT NULL AND CASE WHEN bus_afternoon(v.direction, v.weekday, v.school_time) THEN x.afternoon ELSE x.morning END ORDER BY 1`, p.StudentID, days, out, home)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	return []presence.Effect{{
		Title:   i18n.T(p.Locale, i18n.NoticeTopicBus, nil),
		Text:    i18n.T(p.Locale, i18n.BusEffect, map[string]string{"lines": strings.Join(lines, ", ")}),
		Warning: i18n.T(p.Locale, i18n.BusEffectTell, nil),
	}}, nil
}
