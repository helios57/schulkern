package offerings

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// SettledSQL is the SQL condition (a boolean expression) that the places of the offering named by the SQL
// expression offering are settled at the instant now (a parameter such as "$2"): its draw has run (a
// draw_runs row), or its epoch's enrolment window has closed and no request is left to draw. A limited
// offering whose requests fit its places is confirmed at the close without a draw run (ADR-27); from then on
// free places are taken directly. An offering of a whole-year series with a maximum is settled with its series
// (slice 2D.24, offering_series.settled_at): the one draw of the series ran, or every window had closed when it got the
// maximum; an offering that left such a series stays settled, as an enrolment the series' draw decided says.
func SettledSQL(offering, now string) string {
	return fmt.Sprintf(`COALESCE((SELECT ss.settled_at IS NOT NULL FROM module_offerings wo JOIN offering_series ss ON ss.series_id = wo.series_id
		            WHERE wo.offering_id = %[1]s AND ss.whole_year AND wo.max_participants > 0),
		(EXISTS (SELECT 1 FROM draw_runs sd WHERE sd.offering_id = %[1]s)
		OR EXISTS (SELECT 1 FROM enrolments sw JOIN draw_runs sx ON sx.draw_run_id = sw.draw_run_id
		           WHERE sw.offering_id = %[1]s AND sx.series_id IS NOT NULL)
		OR (EXISTS (SELECT 1 FROM module_offerings so JOIN epochs se ON se.epoch_id = so.epoch_id
		            WHERE so.offering_id = %[1]s AND upper(se.enrolment_window) <= %[2]s)
		    AND NOT EXISTS (SELECT 1 FROM enrolments sr WHERE sr.offering_id = %[1]s AND sr.status = 'REQUESTED'))))`, offering, now)
}

// FillCounts sets enrolled, requested, waitlisted, rule_count and drawn on the offerings for the
// office's and the teachers' views (slice 2B.6; UJ-17.S68, UJ-02.S9): the confirmed students without
// trials, the requests waiting for the draw, the waitlist, the rules of the module and whether the places are
// settled (drawn: see SettledSQL; the time of the draw comes from the run row only). The families never get them.
func FillCounts(ctx context.Context, db querier, now time.Time, list []*epochsv1.Offering) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	modules := make([]string, len(list))
	for i, o := range list {
		ids[i], modules[i] = o.Id, o.ModuleId
	}
	type counts struct{ enrolled, requested, waitlisted int32 }
	byOffering := map[string]counts{}
	rows, err := db.Query(ctx, `
		SELECT offering_id::text,
		       (count(*) FILTER (WHERE status = 'CONFIRMED' AND NOT trial))::integer,
		       (count(*) FILTER (WHERE status = 'REQUESTED'))::integer,
		       (count(*) FILTER (WHERE status = 'WAITLISTED'))::integer
		FROM enrolments WHERE offering_id = ANY($1::uuid[]) GROUP BY offering_id`, ids)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c struct {
		id string
		counts
	}, err error) {
		err = r.Scan(&c.id, &c.enrolled, &c.requested, &c.waitlisted)
		return c, err
	})
	if err != nil {
		return err
	}
	for _, c := range found {
		byOffering[c.id] = c.counts
	}
	rows, err = db.Query(ctx, `SELECT module_id::text, count(*)::integer FROM module_rules WHERE module_id = ANY($1::uuid[]) GROUP BY module_id`, modules)
	if err != nil {
		return err
	}
	rules := map[string]int32{}
	ruled, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c struct {
		id string
		n  int32
	}, err error) {
		err = r.Scan(&c.id, &c.n)
		return c, err
	})
	if err != nil {
		return err
	}
	for _, c := range ruled {
		rules[c.id] = c.n
	}
	rows, err = db.Query(ctx, `SELECT o.offering_id::text, EXISTS (SELECT 1 FROM draw_runs lr WHERE lr.offering_id = o.offering_id OR (lr.series_id IS NOT NULL AND lr.series_id = o.series_id)) FROM module_offerings o
		WHERE o.offering_id = ANY($1::uuid[]) AND o.max_participants > 0 AND `+SettledSQL("o.offering_id", "$2"), ids, now)
	if err != nil {
		return err
	}
	type settled struct {
		id      string
		lottery bool
	}
	drawn, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x settled, err error) {
		err = r.Scan(&x.id, &x.lottery)
		return x, err
	})
	if err != nil {
		return err
	}
	ran, lottery := map[string]bool{}, map[string]bool{}
	for _, x := range drawn {
		ran[x.id], lottery[x.id] = true, x.lottery
	}
	for _, o := range list {
		c := byOffering[o.Id]
		o.Enrolled, o.Requested, o.Waitlisted = c.enrolled, c.requested, c.waitlisted
		o.RuleCount, o.Drawn, o.Lottery = rules[o.ModuleId], ran[o.Id], lottery[o.Id]
	}
	return nil
}

// Limited lists the released offerings of an epoch with a maximum or a minimum, as the caller sees them, with
// the counts (the office's enrolment overview; an under-filled one is cancelled there, slice 2D.3).
func Limited(ctx context.Context, db querier, now time.Time, p session.Principal, epochID string) ([]*epochsv1.Offering, error) {
	rows, err := list(ctx, db, p, now, `WHERE o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND (o.max_participants > 0 OR o.min_participants > 0)
		ORDER BY o.weekday NULLS LAST, o.first_window NULLS LAST, lower(m.title), o.group_label NULLS FIRST, m.code, o.offering_id`, epochID)
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.Offering
	for _, r := range rows {
		if r.visible(p) {
			out = append(out, r.offering)
		}
	}
	return out, FillCounts(ctx, db, now, out)
}

// Get reads one offering as the caller sees it, with the counts: NOT_FOUND for none, a draft or a
// personal offering she may not see.
func Get(ctx context.Context, db querier, now time.Time, p session.Principal, id string) (*epochsv1.Offering, error) {
	r, err := one(ctx, db, p, now, id)
	if err != nil {
		return nil, err
	}
	return r.offering, FillCounts(ctx, db, now, []*epochsv1.Offering{r.offering})
}
