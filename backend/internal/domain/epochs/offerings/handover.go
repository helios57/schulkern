package offerings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
)

// Handover is the people.Lifecycle of the epochs feature (slice 5C.3; REQ-CUST-GOV-013; UJ-11.S4): a teacher who leaves
// hands three kinds of things to her successor, each offering and module by itself. Her offerings of the epochs that run on
// her last day or later, as the lead or the second teacher: the families, coaches and other teachers of a released one are
// told of the new teacher, as after any change (tellChange). The offerings of this school year whose epoch is over and whose
// completion sheet still has an open participant, so that somebody can fill it in: only the trail names the change. And her
// modules of the catalog. Everything else that is over keeps its teachers, and what she recorded stays under her name.
type Handover struct{}

// The kinds of its units.
const (
	unitOffering = "offerings"
	unitSheet    = "sheets"
	unitModule   = "modules"
)

// Units lists her offerings, her open completion sheets and her modules.
func (Handover) Units(ctx context.Context, db people.Querier, userID string, lastDay time.Time) ([]people.HandoverUnit, error) {
	rows, err := db.Query(ctx, `
		SELECT kind, id, name, '{}'::text[], true FROM (
			SELECT CASE WHEN upper(e.active_period) > $2::date THEN 1 ELSE 2 END AS n,
			       CASE WHEN upper(e.active_period) > $2::date THEN 'offerings' ELSE 'sheets' END AS kind, o.offering_id::text AS id,
			       CASE WHEN upper(e.active_period) > $2::date THEN '' ELSE m.title END AS name
			FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id JOIN modules m ON m.module_id = o.module_id
			JOIN module_offering_teachers t ON t.offering_id = o.offering_id
			WHERE t.user_id = $1::uuid AND CASE WHEN upper(e.active_period) > $2::date THEN o.status <> 'CANCELLED'
			      ELSE o.status = 'RELEASED'
			           AND e.academic_year_id = (SELECT y.academic_year_id FROM released_years y WHERE lower(y.period) <= $2::date ORDER BY lower(y.period) DESC LIMIT 1)
			           AND EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED' AND NOT en.trial
			                       AND NOT EXISTS (SELECT 1 FROM module_completions c WHERE c.enrolment_id = en.enrolment_id)) END
			UNION ALL SELECT 3, 'modules', module_id::text, '' FROM modules WHERE owner_user_id = $1::uuid AND archived_at IS NULL) x
		ORDER BY n, name COLLATE "und-x-icu", id`, userID, lastDay.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[people.HandoverUnit])
}

// HandOver gives one of them to the successor.
func (Handover) HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h people.Handover, u people.HandoverUnit, batch *notify.Batch) error {
	if u.Kind == unitModule {
		_, err := tx.Exec(ctx, `UPDATE modules SET owner_user_id = $2::uuid, updated_at = $3, row_version = row_version + 1 WHERE module_id = $1::uuid`,
			u.ID, h.To.ID, now)
		return err
	}
	// The school's own reading of the offering, whoever planned the exit.
	p := session.Principal{UserID: h.Actor.UserID, Roles: authz.RoleSchoolAdmin}
	if p.UserID == "" {
		p.UserID = h.To.ID
	}
	return handOver(ctx, tx, p, now, h, u, batch)
}

func handOver(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, h people.Handover, u people.HandoverUnit, batch *notify.Batch) error {
	id := u.ID
	before, err := one(ctx, tx, p, now, id)
	if err != nil {
		return err
	}
	was, err := teacherIDs(ctx, tx, id)
	if err != nil {
		return err
	}
	var lead bool
	if err := tx.QueryRow(ctx, `DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid RETURNING lead`, id, h.From).Scan(&lead); err != nil {
		return err
	}
	if lead {
		// The successor leads it, also when she was its second teacher.
		if _, err := tx.Exec(ctx, `DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid`, id, h.To.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT $1::uuid, $2::uuid, $3
		WHERE NOT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`, id, h.To.ID, lead); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET updated_at = $2, row_version = row_version + 1 WHERE offering_id = $1::uuid`, id, now); err != nil {
		return err
	}
	after, err := one(ctx, tx, p, now, id)
	if err != nil {
		return err
	}
	if after.status == Released {
		is, err := teacherIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		if u.Kind == unitOffering {
			if err := tellChanged(ctx, tx, batch, now, before.offering, after.offering, was, is, nil, "", h.From, h.To.ID); err != nil {
				return err
			}
		}
		if err := auditChange(ctx, tx, session.Principal{UserID: h.Actor.UserID, Roles: h.Actor.Roles}, now, before.offering, after.offering, ""); err != nil {
			return err
		}
	}
	return changed(ctx, tx, now, after.offering)
}

// Begin locks all her offerings before the first unit: a unit may lock the special days, and no offering is locked after them (covers).
func (Handover) Begin(ctx context.Context, tx pgx.Tx, p people.HandoverPlan) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM module_offerings WHERE offering_id IN (SELECT offering_id FROM module_offering_teachers WHERE user_id = $1::uuid) ORDER BY offering_id FOR UPDATE`, p.From)
	return err
}

// End judges the decisions about usual offerings on the days of a special day, when every offering of hers, the special ones too, is with whoever has it now.
func (Handover) End(ctx context.Context, tx pgx.Tx, now time.Time, _ people.HandoverPlan, batch *notify.Batch) error {
	return covers.Finish(ctx, tx, now, batch)
}

var (
	_ people.Lifecycle = Handover{}
	_ people.Bracket   = Handover{}
)
