// Package sealed is the rotation of the field keys (REQ-TECH-OPS-007, ADR-07; UJ-12.S5): every column that holds a value sealed by internal/crypto
// is declared where it is written, by core and by each feature (feature.Feature.Sealed), and Rotate seals what an older key sealed with the newest
// one. The installation works meanwhile: both keys open, one value is one statement, and a value somebody saves at that moment stays as she saved it.
package sealed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// Column is a column of sealed values. ID is the uuid column of the table that names the row and stands in the AAD, Field the field's name there. Where the name
// differs from row to row, FieldColumn is the column that holds it instead, and both together name the row.
type Column struct {
	Table, ID, Column  string
	Field, FieldColumn string
	// Health marks the health tier: its rotation is an entry of the access log.
	Health bool
}

// Name is table.column.
func (c Column) Name() string { return c.Table + "." + c.Column }

// Result is what a run did to one column.
type Result struct {
	Column
	// Rotated were sealed anew, Current stood under the newest key before; Unreadable do not open with the configured keys and stay as they are.
	Rotated, Current, Unreadable int
	// Late are values that somebody sealed with an older key behind the run: an instance still runs with the old order of the keys.
	Late int
}

// DB is the pool or a connection: every value is a transaction of its own.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// batch is how many rows are named at once; their values are read one by one.
const batch = 200

// Rotate seals every value of the columns with the newest key. It holds no lock but that of the one value it writes, for one statement, so no save waits
// for it. A run that ends early has done a part; the next one goes on, because it looks for the values that another key sealed. A value that does
// not open is counted and left alone.
func Rotate(ctx context.Context, db DB, keys *crypto.Keys, now time.Time, columns []Column) ([]Result, error) {
	if keys == nil || keys.Version() == 0 {
		return nil, errors.New("no field key is configured (SCHULKERN_FIELD_KEYS)")
	}
	var out []Result
	for _, c := range columns {
		r, err := rotate(ctx, db, keys, now, c)
		out = append(out, r)
		if err != nil {
			return out, fmt.Errorf("%s: %w", c.Name(), err)
		}
	}
	return out, nil
}

func rotate(ctx context.Context, db DB, keys *crypto.Keys, now time.Time, c Column) (Result, error) {
	r := Result{Column: c}
	table, id, column := pgx.Identifier{c.Table}.Sanitize(), pgx.Identifier{c.ID}.Sanitize(), pgx.Identifier{c.Column}.Sanitize()
	// The first two bytes are the version of the key; a value too short to have one counts as another key's.
	old := column + ` IS NOT NULL AND (octet_length(` + column + `) < 2 OR substr(` + column + `, 1, 2) <> $1)`
	field := `'` + c.Field + `'::text` // a constant of the code
	if c.FieldColumn != "" {
		field = pgx.Identifier{c.FieldColumn}.Sanitize() + `::text`
	}
	row := ` WHERE ` + id + ` = $1::uuid AND ` + field + ` = $2`
	version := []byte{byte(keys.Version() >> 8), byte(keys.Version())}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+column+` IS NOT NULL AND NOT (`+old+`)`, version).Scan(&r.Current); err != nil {
		return r, err
	}
	logged := !c.Health
	type value struct{ ID, Field string }
	for after := (value{ID: "00000000-0000-0000-0000-000000000000"}); ; {
		rows, err := db.Query(ctx, `SELECT `+id+`::text, `+field+` FROM `+table+` WHERE `+old+` AND (`+id+`, `+field+`) > ($2::uuid, $3) ORDER BY `+id+`, `+field+` LIMIT $4`,
			version, after.ID, after.Field, batch)
		if err != nil {
			return r, err
		}
		values, err := pgx.CollectRows(rows, pgx.RowToStructByPos[value])
		if err != nil {
			return r, err
		}
		if len(values) == 0 {
			if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+old, version).Scan(&r.Late); err != nil {
				return r, err
			}
			r.Late = max(r.Late-r.Unreadable, 0)
			return r, nil
		}
		for _, x := range values {
			if !logged {
				if err := note(ctx, db, now, c); err != nil {
					return r, err
				}
				logged = true
			}
			done, err := one(ctx, db, keys, x.ID, x.Field, `SELECT `+column+` FROM `+table+row, `UPDATE `+table+` SET `+column+` = $3`+row+` AND `+column+` = $4`)
			switch {
			case errors.Is(err, crypto.ErrOpen):
				r.Unreadable++
			case err != nil:
				return r, err
			case done:
				r.Rotated++
			default:
				r.Current++
			}
		}
		after = values[len(values)-1]
	}
}

// one seals one value anew. The update applies only to the value that was read: when somebody saved another one in between, that one is looked at,
// so a save is never overwritten with what stood there before. What is written was opened again and compared, because the old value is gone after it. False means that there was nothing to do any more.
func one(ctx context.Context, db DB, keys *crypto.Keys, id, field, read, write string) (bool, error) {
	aad := crypto.AAD(id, field)
	for {
		var held []byte
		err := db.QueryRow(ctx, read, id, field).Scan(&held)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (held == nil || keys.IsCurrent(held))) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		plain, err := keys.Open(held, aad)
		if err != nil {
			return false, err
		}
		sealed, err := keys.Seal(plain, aad)
		if err != nil {
			return false, err
		}
		if again, err := keys.Open(sealed, aad); err != nil || !bytes.Equal(again, plain) {
			return false, errors.New("the new value does not open to the old text")
		}
		tag, err := db.Exec(ctx, write, id, field, sealed, held)
		if err != nil || tag.RowsAffected() == 1 {
			return err == nil, err
		}
	}
}

// note writes the one entry of a run over a column of the health tier, before the first value is opened.
func note(ctx context.Context, db DB, now time.Time, c Column) error {
	if ok, err := accesslog.Installed(ctx, db); err != nil || !ok {
		return err
	}
	_, err := accesslog.Append(ctx, db, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Update, Fields: []string{c.Field}, Purpose: "KEY_ROTATION"})
	return err
}
