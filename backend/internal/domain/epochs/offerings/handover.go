package offerings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// Handover is the people.Lifecycle of the epochs feature (slice 5C.3; REQ-CUST-GOV-013; UJ-11.S4): a teacher who leaves
// hands her offerings of the epochs that are not over, as the lead or the second teacher, and her modules of the catalog
// to her successor. An epoch that is over keeps its teachers, and what she recorded stays under her name. The families,
// coaches and other teachers of a released offering are told of the new teacher, as after any change (tellChange).
type Handover struct{}

// goingOn are the offerings the teacher $1 teaches in an epoch that is not over on the day $2.
const goingOn = `
	FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id JOIN module_offering_teachers t ON t.offering_id = o.offering_id
	WHERE t.user_id = $1::uuid AND o.status <> 'CANCELLED' AND upper(e.active_period) > $2::date`

// ownModules are the modules the teacher $1 owns that are still used.
const ownModules = ` FROM modules WHERE owner_user_id = $1::uuid AND archived_at IS NULL`

// Holds counts her offerings and modules.
func (Handover) Holds(ctx context.Context, db people.Querier, userID string, after time.Time) ([]people.HandoverItem, error) {
	var offerings, modules int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*)`+goingOn+`), (SELECT count(*)`+ownModules+`)`, userID, after.Format(time.DateOnly)).
		Scan(&offerings, &modules); err != nil {
		return nil, err
	}
	var out []people.HandoverItem
	for _, item := range []people.HandoverItem{{Kind: "offerings", Count: offerings}, {Kind: "modules", Count: modules}} {
		if item.Count > 0 {
			out = append(out, item)
		}
	}
	return out, nil
}

// HandOver gives them to the successor.
func (Handover) HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h people.Handover, batch *notify.Batch) error {
	// The school's own reading of the offerings: every one of them, whoever planned the exit.
	p := session.Principal{UserID: h.Actor.UserID, Roles: authz.RoleSchoolAdmin}
	if p.UserID == "" {
		p.UserID = h.To
	}
	rows, err := tx.Query(ctx, `SELECT o.offering_id::text, o.series_id::text`+goingOn+` ORDER BY o.offering_id FOR UPDATE OF o`, h.From, h.After.Format(time.DateOnly))
	if err != nil {
		return err
	}
	type held struct {
		id     string
		series *string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o held, err error) { return o, r.Scan(&o.id, &o.series) })
	if err != nil {
		return err
	}
	for _, o := range list {
		if err := handOver(ctx, tx, p, now, h, o.id, batch); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE modules SET owner_user_id = $2::uuid, updated_at = $3, row_version = row_version + 1
		WHERE owner_user_id = $1::uuid AND archived_at IS NULL`, h.From, h.To, now)
	return err
}

func handOver(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, h people.Handover, id string, batch *notify.Batch) error {
	before, err := one(ctx, tx, p, id)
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
		if _, err := tx.Exec(ctx, `DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid`, id, h.To); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT $1::uuid, $2::uuid, $3
		WHERE NOT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`, id, h.To, lead); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET updated_at = $2, row_version = row_version + 1 WHERE offering_id = $1::uuid`, id, now); err != nil {
		return err
	}
	after, err := one(ctx, tx, p, id)
	if err != nil {
		return err
	}
	if after.status == Released {
		is, err := teacherIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := tellChanged(ctx, tx, batch, now, before.offering, after.offering, was, is, nil, "", h.From, h.To); err != nil {
			return err
		}
		if err := auditChange(ctx, tx, session.Principal{UserID: h.Actor.UserID, Roles: h.Actor.Roles}, now, before.offering, after.offering, ""); err != nil {
			return err
		}
	}
	return changed(ctx, tx, now, after.offering)
}

var _ people.Lifecycle = Handover{}
