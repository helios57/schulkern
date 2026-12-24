package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The workload target of a plan (slice 2D.25; REQ-CUST-ACAD-048; DATA-MODEL §4, "Workload"): one of the bands of the student's
// level (level_workload_bands, the defaults 16-18, 22-24 and 28 WS without bands of its own) or an individual target set for her
// current level. The minimum is the lowest value of her level's bands, or the from of the plan's individual target.

// reader is what the target reads need from the database.
type reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// levelOf is the ID of the student's level in an epoch (her own by hand or the one of her grade; the epoch keeps the level it
// began with, issue #361); "" for a student without a level or who is not enrolled then, whose bands are the defaults.
func levelOf(ctx context.Context, db reader, now time.Time, student, epoch string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `SELECT coalesce(student_level_in_epoch($1::uuid, $2::uuid, $3::date)::text, '')`,
		student, epoch, catalog.Day(now).Format(time.DateOnly)).Scan(&id)
	return id, err
}

// levelIn is the student's level today as a plan shows it, with the name of the level that counts in the plan's epoch when that
// is another one; nil while she is not enrolled today.
func levelIn(ctx context.Context, db reader, now time.Time, student, epoch string) (*commonv1.StudentLevel, error) {
	l, err := people.ReadStudentLevel(ctx, db, catalog.Day(now), student)
	if err != nil || l == nil {
		return nil, err
	}
	out := people.LevelProto(l)
	err = db.QueryRow(ctx, `
		SELECT coalesce((SELECT name FROM school_levels WHERE level_id = student_level_in_epoch($1::uuid, $2::uuid, $3::date) AND level_id::text <> $4), '')`,
		student, epoch, catalog.Day(now).Format(time.DateOnly), l.LevelID).Scan(&out.EpochLevelName)
	return out, err
}

// bandProtos are the bands in order as the messages carry them.
func bandProtos(bands []settings.Band) []*epochsv1.Band {
	out := make([]*epochsv1.Band, len(bands))
	for i, b := range bands {
		out[i] = &epochsv1.Band{Index: int32(i + 1), MinTenths: int32(b.From), MaxTenths: int32(b.To)}
	}
	return out
}

// lowestBand is the band with the lowest from (the first of equals); the bands are never empty.
func lowestBand(bands []settings.Band) settings.Band {
	low := bands[0]
	for _, b := range bands[1:] {
		if b.From < low.From {
			low = b
		}
	}
	return low
}

// bandsOf reads the bands of the student's level in the epoch and the lowest value of them (the minimum of a plan without an individual
// target), in tenths of a WS.
func bandsOf(ctx context.Context, db reader, now time.Time, student, epoch string) ([]*epochsv1.Band, int32, error) {
	level, err := levelOf(ctx, db, now, student, epoch)
	if err != nil {
		return nil, 0, err
	}
	return bandsOfLevel(ctx, db, level)
}

func bandsOfLevel(ctx context.Context, db reader, level string) ([]*epochsv1.Band, int32, error) {
	bands, _, err := catalog.LevelBands(ctx, db, level)
	if err != nil {
		return nil, 0, err
	}
	return bandProtos(bands), int32(lowestBand(bands).From), nil
}

// minimumOf is the minimum of a plan: the from of its individual target, else the lowest band value of her level.
func minimumOf(plan *epochsv1.Plan, lowest int32) int32 {
	if plan.TargetIndividual {
		return plan.TargetMinTenths
	}
	return lowest
}

// target is a plan's target as stored.
type target struct {
	lo, hi     int
	individual bool
	level      string
}

// lastTargets reads the target of the last plan before an epoch ($2) of each student ($1): of the epochs before it, not of the plan made last,
// because a target holds from its epoch on (wish #475). An individual one holds for its school year alone: in another one it is none.
const lastTargets = `
	SELECT DISTINCT ON (pl.student_id) pl.student_id::text, (pl.target_min_ws * 10)::integer, (pl.target_max_ws * 10)::integer,
	       pl.target_individual AND e.academic_year_id = n.academic_year_id, coalesce(pl.target_level_id::text, '')
	FROM epoch_plans pl JOIN epochs e ON e.epoch_id = pl.epoch_id JOIN epochs n ON n.epoch_id = $2::uuid AND lower(e.active_period) < lower(n.active_period)
	WHERE pl.student_id = ANY($1::uuid[]) ORDER BY pl.student_id, lower(e.active_period) DESC, pl.plan_id DESC`

// newTarget is the target of a plan of the epoch that is made now: the one of the student's plan before it when it is an individual
// target of this school year set for her level in the epoch, or when its from and to equal one of the bands of that level (by value); else the
// lowest band of that level (DATA-MODEL §4, "Workload").
func newTarget(ctx context.Context, db reader, now time.Time, student, epoch string) (target, error) {
	level, err := levelOf(ctx, db, now, student, epoch)
	if err != nil {
		return target{}, err
	}
	bands, _, err := catalog.LevelBands(ctx, db, level)
	if err != nil {
		return target{}, err
	}
	var last target
	err = db.QueryRow(ctx, lastTargets, []string{student}, epoch).Scan(new(string), &last.lo, &last.hi, &last.individual, &last.level)
	if errors.Is(err, pgx.ErrNoRows) {
		return nextTarget(bands, level, nil), nil
	}
	if err != nil {
		return target{}, err
	}
	return nextTarget(bands, level, &last), nil
}

// nextTarget is the target that follows the student's latest one (nil for none) with the bands of her level.
func nextTarget(bands []settings.Band, level string, last *target) target {
	if last != nil {
		for _, b := range bands {
			if b.From == last.lo && b.To == last.hi {
				return target{lo: b.From, hi: b.To, level: level}
			}
		}
		if last.individual && last.level != "" && last.level == level {
			return target{lo: last.lo, hi: last.hi, individual: true, level: level}
		}
	}
	low := lowestBand(bands)
	return target{lo: low.From, hi: low.To, level: level}
}

// Target is the target of a plan for the reports (slice 2G.1), in tenths of a WS.
type Target struct {
	Min, Max   int32
	Individual bool
}

// TargetsWithoutPlan are the targets a new plan of each student would get (newTarget), for students who have no plan in the epoch: levels
// holds the level of each. Two queries for any number of students.
func TargetsWithoutPlan(ctx context.Context, db reader, epoch string, levels map[string]string) (map[string]Target, error) {
	own, err := catalog.AllLevelBands(ctx, db)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(levels))
	for id := range levels {
		ids = append(ids, id)
	}
	rows, err := db.Query(ctx, lastTargets, ids, epoch)
	if err != nil {
		return nil, err
	}
	last := map[string]target{}
	var id string
	var t target
	if _, err := pgx.ForEachRow(rows, []any{&id, &t.lo, &t.hi, &t.individual, &t.level}, func() error { last[id] = t; return nil }); err != nil {
		return nil, err
	}
	out := map[string]Target{}
	for id, level := range levels {
		bands := own[level]
		if len(bands) == 0 {
			bands = catalog.DefaultBands()
		}
		var prev *target
		if l, ok := last[id]; ok {
			prev = &l
		}
		n := nextTarget(bands, level, prev)
		out[id] = Target{Min: int32(n.lo), Max: int32(n.hi), Individual: n.individual}
	}
	return out, nil
}

// targetFrom gives the plans of the later epochs of the school year the target that was set for an epoch: it holds from there on (wish #475).
// Epochs without a plan take it over when one is made. The epochs that are over are earlier, so none of them changes. A band is one of her level:
// an epoch in which she is on another level keeps its target. An individual target is hers alone and holds there too. It returns the number of the
// first epoch whose plan had another target and that target; 0 when none had.
func targetFrom(ctx context.Context, tx querier, now time.Time, student, epoch string, t target) (first int, was target, err error) {
	rows, err := tx.Query(ctx, `
		UPDATE epoch_plans pl SET target_min_ws = $3::numeric / 10, target_max_ws = $4::numeric / 10, target_individual = $5,
		       target_level_id = student_level_in_epoch($1::uuid, e.epoch_id, $8::date), updated_at = $7, row_version = pl.row_version + 1
		FROM epochs e, epochs s
		WHERE s.epoch_id = $2::uuid AND e.epoch_id = pl.epoch_id AND e.academic_year_id = s.academic_year_id AND lower(e.active_period) > lower(s.active_period)
		  AND pl.student_id = $1::uuid AND (pl.target_min_ws, pl.target_max_ws, pl.target_individual) IS DISTINCT FROM ($3::numeric / 10, $4::numeric / 10, $5)
		  AND ($5 OR student_level_in_epoch($1::uuid, e.epoch_id, $8::date) IS NOT DISTINCT FROM NULLIF($6, '')::uuid)
		RETURNING e.number, (old.target_min_ws * 10)::integer, (old.target_max_ws * 10)::integer`,
		student, epoch, t.lo, t.hi, t.individual, t.level, now, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return 0, was, err
	}
	var number int
	var x target
	_, err = pgx.ForEachRow(rows, []any{&number, &x.lo, &x.hi}, func() error {
		if first == 0 || number < first {
			first, was = number, x
		}
		return nil
	})
	return first, was, err
}

// lastYearTarget is the individual target a student had at the end of the school year before the epoch's, for the coach to take over: nil when
// she had none or has one of this year already, which is also a band of the same from and to: plan is the one shown, made already or not.
func lastYearTarget(ctx context.Context, db reader, student, epoch string, plan *epochsv1.Plan) (*epochsv1.TargetRange, error) {
	var out epochsv1.TargetRange
	err := db.QueryRow(ctx, `
		WITH n AS (SELECT y.academic_year_id, y.period FROM epochs e JOIN academic_years y ON y.academic_year_id = e.academic_year_id WHERE e.epoch_id = $2::uuid),
		     before AS (SELECT y.academic_year_id FROM academic_years y, n WHERE lower(y.period) < lower(n.period) ORDER BY lower(y.period) DESC LIMIT 1),
		     last AS (SELECT pl.* FROM epoch_plans pl JOIN epochs e ON e.epoch_id = pl.epoch_id JOIN before b ON b.academic_year_id = e.academic_year_id
		              WHERE pl.student_id = $1::uuid ORDER BY lower(e.active_period) DESC LIMIT 1)
		SELECT (target_min_ws * 10)::integer, (target_max_ws * 10)::integer FROM last
		WHERE target_individual AND (target_min_ws, target_max_ws) <> ($3::numeric / 10, $4::numeric / 10) AND NOT EXISTS (SELECT 1 FROM epoch_plans pl JOIN epochs e ON e.epoch_id = pl.epoch_id JOIN n ON n.academic_year_id = e.academic_year_id
		    WHERE pl.student_id = $1::uuid AND (pl.target_individual OR (pl.target_min_ws, pl.target_max_ws) = (last.target_min_ws, last.target_max_ws)))`,
		student, epoch, plan.TargetMinTenths, plan.TargetMaxTenths).Scan(&out.FromTenths, &out.ToTenths)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &out, err
}
