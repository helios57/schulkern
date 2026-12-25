package logins

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// overSQL is whether the logins l of the child s are due on the day $1: $2 are the children who left KeepDays ago or earlier (goneFor), whom childrenSQL
// finds no more; for a child without any enrolment, KeepDays after the last change.
var overSQL = `CASE WHEN EXISTS (SELECT 1 FROM student_enrollments x WHERE x.student_id = s.student_id) THEN s.student_id = ANY($2::uuid[])
	ELSE (l.updated_at AT TIME ZONE 'Europe/Zurich')::date + ` + strconv.Itoa(KeepDays) + ` <= $1::date END`

// goneFor are the children, all or those of the IDs, whose last day is KeepDays over. Who has left is for attending.At to say.
func goneFor(ctx context.Context, db attending.Querier, today time.Time, ids ...string) ([]string, error) {
	_, left, err := attending.At(ctx, db, today, ids...)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for id, last := range left {
		if !last.AddDate(0, 0, 1+KeepDays).After(today) {
			out = append(out, id)
		}
	}
	return out, nil
}

// Retention deletes the logins of the children who left more than 30 days ago and the entries of the log older than a year. It is the feature's
// maintenance hook and runs every night, whether the feature is on or off. One child is one transaction, so a run that is interrupted goes on the
// next night.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	fail := func(err error) error { return fmt.Errorf("logins: retention: %w", err) }
	today := command.Today(now)
	gone, err := goneFor(ctx, pool, today)
	if err != nil {
		return fail(err)
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT l.student_id::text FROM student_logins l JOIN students s USING (student_id) WHERE `+overSQL, command.ISO(today), gone)
	if err != nil {
		return fail(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fail(err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			// The condition is asked again: a child who came back meanwhile keeps her logins. A login without a value leaves no entry.
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			still, err := goneFor(ctx, tx, today, id)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `
			WITH held AS (
				SELECT v.name FROM login_services v
				WHERE EXISTS (SELECT 1 FROM student_login_values x WHERE x.student_id = $3::uuid AND x.service_id = v.service_id)),
			gone AS (
				DELETE FROM student_logins l USING students s WHERE s.student_id = l.student_id AND l.student_id = $3::uuid AND `+overSQL+` RETURNING 1)
			INSERT INTO login_log (at, actor_role, action, reason, student_id, services)
			SELECT $4, $5, $6, $7, $3::uuid, array_agg(name ORDER BY lower(name)) FROM held WHERE EXISTS (SELECT 1 FROM gone) HAVING count(*) > 0`,
				command.ISO(today), still, id, now, systemRole, actionDeleted, reasonRetention)
			return err
		}); err != nil {
			return fail(err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM login_log WHERE at < $1`, now.AddDate(-LogYears, 0, 0)); err != nil {
		return fail(err)
	}
	return nil
}

// Fixture is a service with the logins of some children, for the fixtures and the demo (internal/seed): made up, and written without an entry of the log.
type Fixture struct {
	Name, Address string
	// Levels are the names of the levels it holds for; none for all.
	Levels []string
	Fields []FixtureField
	// Logins are the values in the order of the fields, by student ID.
	Logins map[string][]string
}

// FixtureField is a field of a Fixture.
type FixtureField struct {
	Name   string
	Secret bool
}

// Write writes a fixture. Without keys it writes the service alone.
func Write(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, x Fixture) error {
	var serviceID string
	if err := tx.QueryRow(ctx, `INSERT INTO login_services (name, address, all_levels) VALUES ($1, NULLIF($2, ''), $3) RETURNING service_id::text`,
		x.Name, x.Address, len(x.Levels) == 0).Scan(&serviceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO login_service_levels (service_id, level_id) SELECT $1::uuid, level_id FROM school_levels WHERE name = ANY($2)`,
		serviceID, append([]string{}, x.Levels...)); err != nil {
		return err
	}
	var fields []string
	for i, f := range x.Fields {
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO login_fields (service_id, name, secret, place) VALUES ($1::uuid, $2, $3, $4) RETURNING field_id::text`,
			serviceID, f.Name, f.Secret, i+1).Scan(&id); err != nil {
			return err
		}
		fields = append(fields, id)
	}
	if keys == nil {
		return nil
	}
	for studentID, values := range x.Logins {
		if _, err := tx.Exec(ctx, `INSERT INTO student_logins (student_id, service_id, updated_at) VALUES ($1::uuid, $2::uuid, $3)`, studentID, serviceID, now); err != nil {
			return err
		}
		for i, text := range values {
			if text == "" {
				continue
			}
			value, err := keys.Seal([]byte(text), aad(studentID, serviceID, fields[i]))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO student_login_values (student_id, service_id, field_id, value_sealed) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)`,
				studentID, serviceID, fields[i], value); err != nil {
				return err
			}
		}
	}
	return nil
}
