// Package sealed is the rotation of the field keys (REQ-TECH-OPS-007, ADR-07; UJ-12.S5): every column that holds a value sealed by internal/crypto
// is declared where it is written, by core and by each feature (feature.Feature.Sealed), and Rotate seals what an older key sealed with the newest
// one. The installation works meanwhile: both keys open, one value is one statement, and a value somebody saves at that moment stays as she saved it.
package sealed

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	// Label is what the access log and the outputs call the values where FieldColumn says only which one it is, like the ID of a document.
	Label string
	// Health marks the health tier: its rotation is an entry of the access log.
	Health bool
}

// Name is table.column.
func (c Column) Name() string { return c.Table + "." + c.Column }

// called is the name of a field for the access log.
func (c Column) called(field string) string {
	if c.Label != "" {
		return c.Label
	}
	return field
}

// sql are the quoted parts of a statement about the column: row names one value by $1 and $2.
func (c Column) sql() (table, id, column, field, row string) {
	table, id, column = pgx.Identifier{c.Table}.Sanitize(), pgx.Identifier{c.ID}.Sanitize(), pgx.Identifier{c.Column}.Sanitize()
	field = `'` + c.Field + `'::text` // a constant of the code
	if c.FieldColumn != "" {
		field = pgx.Identifier{c.FieldColumn}.Sanitize() + `::text`
	}
	return table, id, column, field, ` WHERE ` + id + ` = $1::uuid AND ` + field + ` = $2`
}

// Result is what a run did to one column.
type Result struct {
	Column
	// Rotated were sealed anew, Current stood under the newest key before.
	Rotated, Current int
	// GivenUp are the values the operator gave up, in this run or an earlier one, by their field: they wait for somebody who enters them anew.
	GivenUp map[string]int
	// Late are values that somebody sealed with an older key behind the run: an instance still runs with the old order of the keys.
	Late int
}

// DB is the pool or a connection: every value is a transaction of its own.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// batch is how many rows are read or named at once.
const batch = 200

// first is before every value.
var first = place{ID: "00000000-0000-0000-0000-000000000000"}

type place struct{ ID, Field string }

// Versions are the numbers of the keys that the stored values need, in order: what a backup of this database cannot be read without.
func Versions(ctx context.Context, db DB, columns []Column) ([]uint16, error) {
	found := map[uint16]bool{}
	for _, c := range columns {
		table, _, column, _, _ := c.sql()
		// A database that this release has not migrated yet has not every column.
		var exists bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`, c.Table, c.Column).
			Scan(&exists); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Name(), err)
		}
		if !exists {
			continue
		}
		rows, err := db.Query(ctx, `SELECT DISTINCT substr(`+column+`, 1, 2) FROM `+table+` WHERE octet_length(`+column+`) >= 2`)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Name(), err)
		}
		heads, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Name(), err)
		}
		for _, h := range heads {
			if !crypto.GivenUp(h) {
				found[binary.BigEndian.Uint16(h)] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// GiveUp says which values that do not open the operator gives up: they are marked (crypto.GiveUp) and no run asks for their key again.
type GiveUp struct {
	// Damaged are values that do not open although others show that their key is the right one.
	Damaged bool
	// Lost are the numbers of keys that are gone for good and stand in SCHULKERN_FIELD_KEYS no more.
	Lost []uint16
}

// Rotate opens every value first, also those the newest key sealed already, and starts only when all of them open: a key that was generated again under a number
// that was in use would else pass for the newest one, and the old key would go while values need it. It gives up what the operator says. Then it seals what another key sealed with the newest one. It holds no lock but that of the one
// value it writes, for one statement, so no save waits for it. A run that ends early has done a part; the next one goes on.
func Rotate(ctx context.Context, db DB, keys *crypto.Keys, now time.Time, columns []Column, give GiveUp) ([]Result, error) {
	if keys == nil || keys.Version() == 0 {
		return nil, errors.New("no field key is configured (SCHULKERN_FIELD_KEYS)")
	}
	for _, v := range give.Lost {
		if keys.Has(v) {
			return nil, fmt.Errorf("v%d stands in SCHULKERN_FIELD_KEYS, so it is not lost: when it is not the right key, take it out first; nothing was changed", v)
		}
	}
	if err := check(ctx, db, keys, now, columns, give); err != nil {
		return nil, err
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

// closed is a value that did not open.
type closed struct {
	column Column
	at     place
	held   []byte
}

// check opens every value and says which key does not fit or which value is damaged; what the operator gives up is marked, once everything else is in order. Each
// such value of the health tier is an entry of the access log.
func check(ctx context.Context, db DB, keys *crypto.Keys, now time.Time, columns []Column, give GiveUp) error {
	opened, failed := map[uint16]int{}, map[uint16][]closed{}
	for _, c := range columns {
		n, err := c.each(ctx, db, func(at place, held []byte) {
			if crypto.GivenUp(held) {
				return
			}
			var version uint16 // 0 for a value too short to have one
			if len(held) >= 2 {
				version = binary.BigEndian.Uint16(held)
			}
			if _, err := keys.Open(held, crypto.AAD(at.ID, at.Field)); err != nil {
				failed[version] = append(failed[version], closed{c, at, slices.Clone(held)})
				return
			}
			opened[version]++
		})
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name(), err)
		}
		if n > 0 && c.Health {
			if ok, err := accesslog.Installed(ctx, db); err != nil {
				return fmt.Errorf("%s: %w", c.Name(), err)
			} else if !ok {
				return fmt.Errorf("%s: the schema audit is missing, and no value of the health data is touched without an entry of the access log (OPERATIONS-AND-DEPLOYMENT §5.6)", c.Name())
			}
		}
	}
	var wrong []string
	var damaged, gone []closed
	for _, v := range slices.Sorted(maps.Keys(failed)) {
		switch {
		case v > 0 && !keys.Has(v) && slices.Contains(give.Lost, v):
			gone = append(gone, failed[v]...)
		case v > 0 && !keys.Has(v):
			wrong = append(wrong, fmt.Sprintf("v%d is missing: %s need it", v, count(failed[v])))
		case v > 0 && opened[v] == 0:
			wrong = append(wrong, fmt.Sprintf("the key given as v%d is not the one that sealed %s", v, count(failed[v])))
		default:
			damaged = append(damaged, failed[v]...)
		}
	}
	for _, x := range slices.Concat(damaged, gone) {
		if err := x.log(ctx, db, now); err != nil {
			return fmt.Errorf("%s: %w", x.column.Name(), err)
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("the keys in SCHULKERN_FIELD_KEYS do not fit the stored values: %s; nothing was changed", strings.Join(wrong, "; "))
	}
	if len(damaged) > 0 && !give.Damaged {
		return fmt.Errorf("these values do not open although their key fits, so they are damaged or stand in another row: %s; restore them from a backup, or give them up with --leave-damaged; nothing was changed", count(damaged))
	}
	for _, x := range slices.Concat(damaged, gone) {
		if err := x.giveUp(ctx, db); err != nil {
			return fmt.Errorf("%s: %w", x.column.Name(), err)
		}
	}
	return nil
}

// count says how many values of which column and field, "2 of students.ahv_number_sealed, 1 of …".
func count(list []closed) string {
	n := map[string]int{}
	for _, x := range list {
		n[x.column.of(x.at.Field)]++
	}
	return Counts(n)
}

// of is what an output calls the values of a field: table.column, and the field where one column holds several.
func (c Column) of(field string) string {
	if c.FieldColumn != "" && c.Label == "" {
		return c.Name() + " (" + field + ")"
	}
	return c.Name()
}

// Counts writes counts by name, "2 of a.b, 1 of c.d".
func Counts(n map[string]int) string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(n)) {
		out = append(out, fmt.Sprintf("%d of %s", n[name], name))
	}
	return strings.Join(out, ", ")
}

// giveUp marks the value, unless somebody saved another one meanwhile.
func (x closed) giveUp(ctx context.Context, db DB) error {
	table, _, column, _, row := x.column.sql()
	_, err := db.Exec(ctx, `UPDATE `+table+` SET `+column+` = $3`+row+` AND `+column+` = $4`, x.at.ID, x.at.Field, crypto.GiveUp(x.held), x.held)
	return err
}

func (x closed) log(ctx context.Context, db DB, now time.Time) error {
	if !x.column.Health {
		return nil
	}
	e := accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Failed, Fields: []string{x.column.called(x.at.Field)}, Purpose: "KEY_ROTATION"}
	if x.column.ID == "student_id" {
		e.Student = x.at.ID
	}
	_, err := accesslog.Append(ctx, db, e)
	return err
}

// each hands over every stored value of the column and returns how many there are.
func (c Column) each(ctx context.Context, db DB, f func(at place, held []byte)) (n int, err error) {
	table, id, column, field, _ := c.sql()
	for after := first; ; {
		rows, err := db.Query(ctx, `SELECT `+id+`::text, `+field+`, `+column+` FROM `+table+` WHERE `+column+` IS NOT NULL AND (`+id+`, `+field+`) > ($1::uuid, $2)
			ORDER BY `+id+`, `+field+` LIMIT $3`, after.ID, after.Field, batch)
		if err != nil {
			return n, err
		}
		got := 0
		var at place
		var held []byte
		if _, err := pgx.ForEachRow(rows, []any{&at.ID, &at.Field, &held}, func() error {
			got++
			f(at, held)
			return nil
		}); err != nil {
			return n, err
		}
		if n += got; got < batch {
			return n, nil
		}
		after = at
	}
}

func rotate(ctx context.Context, db DB, keys *crypto.Keys, now time.Time, c Column) (Result, error) {
	r := Result{Column: c, GivenUp: map[string]int{}}
	table, id, column, field, row := c.sql()
	// The first two bytes are the version of the key, 0 for a value given up; a value too short to have one counts as another key's.
	old := column + ` IS NOT NULL AND (octet_length(` + column + `) < 2 OR substr(` + column + `, 1, 2) NOT IN ($1, '\x0000'))`
	version := []byte{byte(keys.Version() >> 8), byte(keys.Version())}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE substr(`+column+`, 1, 2) = $1`, version).Scan(&r.Current); err != nil {
		return r, err
	}
	lost, err := db.Query(ctx, `SELECT `+field+`, count(*) FROM `+table+` WHERE substr(`+column+`, 1, 2) = '\x0000' GROUP BY 1`)
	if err != nil {
		return r, err
	}
	var name string
	var n int
	if _, err := pgx.ForEachRow(lost, []any{&name, &n}, func() error {
		r.GivenUp[c.of(name)] += n
		return nil
	}); err != nil {
		return r, err
	}
	noted := map[string]bool{} // the fields whose rotation is an entry already
	for after := first; ; {
		rows, err := db.Query(ctx, `SELECT `+id+`::text, `+field+` FROM `+table+` WHERE `+old+` AND (`+id+`, `+field+`) > ($2::uuid, $3) ORDER BY `+id+`, `+field+` LIMIT $4`,
			version, after.ID, after.Field, batch)
		if err != nil {
			return r, err
		}
		values, err := pgx.CollectRows(rows, pgx.RowToStructByPos[place])
		if err != nil {
			return r, err
		}
		if len(values) == 0 {
			if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+old, version).Scan(&r.Late); err != nil {
				return r, err
			}
			return r, nil
		}
		for _, x := range values {
			if name := c.called(x.Field); c.Health && !noted[name] {
				e := accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Update, Fields: []string{name}, Purpose: "KEY_ROTATION"}
				if _, err := accesslog.Append(ctx, db, e); err != nil {
					return r, err
				}
				noted[name] = true
			}
			done, err := one(ctx, db, keys, x, `SELECT `+column+` FROM `+table+row, `UPDATE `+table+` SET `+column+` = $3`+row+` AND `+column+` = $4`)
			switch {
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
// so a save is never overwritten with what stood there before. What is written was opened again and compared, because the old value is gone after it. False
// means that there was nothing to do any more.
func one(ctx context.Context, db DB, keys *crypto.Keys, at place, read, write string) (bool, error) {
	aad := crypto.AAD(at.ID, at.Field)
	for {
		var held []byte
		err := db.QueryRow(ctx, read, at.ID, at.Field).Scan(&held)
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
		tag, err := db.Exec(ctx, write, at.ID, at.Field, sealed, held)
		if err != nil || tag.RowsAffected() == 1 {
			return err == nil, err
		}
	}
}
