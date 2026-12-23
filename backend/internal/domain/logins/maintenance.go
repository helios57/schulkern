package logins

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// overSQL is whether the logins l of the child s are due on the day $1: KeepDays after she left (logins_gone_from), the day from which childrenSQL finds
// her no more; for a child without any enrolment, KeepDays after the last change.
var overSQL = `CASE WHEN EXISTS (SELECT 1 FROM student_enrollments x WHERE x.student_id = s.student_id) THEN logins_gone_from(s.student_id)
	ELSE (l.updated_at AT TIME ZONE 'Europe/Zurich')::date END + ` + strconv.Itoa(KeepDays) + ` <= $1::date`

// Retention deletes the logins of the children who left more than 30 days ago and the entries of the log older than a year. It is the feature's
// maintenance hook and runs every night, whether the feature is on or off. One child is one statement, so a run that is interrupted goes on the
// next night.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	today := command.ISO(command.Today(now))
	rows, err := pool.Query(ctx, `SELECT DISTINCT l.student_id::text FROM student_logins l JOIN students s USING (student_id) WHERE `+overSQL, today)
	if err != nil {
		return fmt.Errorf("logins: retention: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("logins: retention: %w", err)
	}
	for _, id := range ids {
		// The condition is asked again: a child who came back meanwhile keeps her logins. A login without a value leaves no entry.
		if _, err := pool.Exec(ctx, `
			WITH held AS (
				SELECT v.name FROM login_services v
				WHERE EXISTS (SELECT 1 FROM student_login_values x WHERE x.student_id = $2::uuid AND x.service_id = v.service_id)),
			gone AS (
				DELETE FROM student_logins l USING students s WHERE s.student_id = l.student_id AND l.student_id = $2::uuid AND `+overSQL+` RETURNING 1)
			INSERT INTO login_log (at, actor_role, action, reason, student_id, services)
			SELECT $3, $4, $5, $6, $2::uuid, array_agg(name ORDER BY lower(name)) FROM held WHERE EXISTS (SELECT 1 FROM gone) HAVING count(*) > 0`,
			today, id, now, systemRole, actionDeleted, reasonRetention); err != nil {
			return fmt.Errorf("logins: retention: %w", err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM login_log WHERE at < $1`, now.AddDate(-LogYears, 0, 0)); err != nil {
		return fmt.Errorf("logins: retention: %w", err)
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
