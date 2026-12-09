package offerings

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// DefaultEpoch is the epoch the office's lists open on (see nextEpoch); "" without epochs.
func DefaultEpoch(eps []*epochsv1.Epoch) string { return nextEpoch(eps) }

// FillCounts sets enrolled, requested, waitlisted, rule_count and drawn on the offerings for the
// office's and the teachers' views (slice 2B.6; UJ-17.S68, UJ-02.S9): the confirmed students without
// trials, the requests waiting for the draw, the waitlist, the rules of the module and whether the draw
// ran. The families never get them.
func FillCounts(ctx context.Context, db querier, list []*epochsv1.Offering) error {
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
	rows, err = db.Query(ctx, `SELECT offering_id::text FROM draw_runs WHERE offering_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	drawn, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	ran := map[string]bool{}
	for _, id := range drawn {
		ran[id] = true
	}
	for _, o := range list {
		c := byOffering[o.Id]
		o.Enrolled, o.Requested, o.Waitlisted = c.enrolled, c.requested, c.waitlisted
		o.RuleCount, o.Drawn = rules[o.ModuleId], ran[o.Id]
	}
	return nil
}

// Limited lists the released offerings of an epoch with a maximum, as the caller sees them, with the
// counts (the office's enrolment overview).
func Limited(ctx context.Context, db querier, p session.Principal, epochID string) ([]*epochsv1.Offering, error) {
	rows, err := list(ctx, db, p, `WHERE o.epoch_id = $2::uuid AND o.status = 'RELEASED' AND o.max_participants > 0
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
	return out, FillCounts(ctx, db, out)
}

// Get reads one offering as the caller sees it, with the counts: NOT_FOUND for none, a draft or a
// personal offering she may not see.
func Get(ctx context.Context, db querier, p session.Principal, id string) (*epochsv1.Offering, error) {
	r, err := one(ctx, db, p, id)
	if err != nil {
		return nil, err
	}
	return r.offering, FillCounts(ctx, db, []*epochsv1.Offering{r.offering})
}
