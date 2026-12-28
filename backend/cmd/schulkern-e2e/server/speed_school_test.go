//go:build e2e

package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The school of the measurement (speed_test.go): the example data of the demo, about 55 children, and nine copies of its families, classes and teachers with
// everything that hangs on them, so about 550 children with their plans, absences, lunches, messages and files. What the school has once stays once: its
// years, epochs, grids, sites, rooms, settings and offices.

// speedCopies is how many copies are added.
const speedCopies = 9

// speedKeys seal the values of the school. The database is kept between runs, so its key is the same in each: it protects nothing but invented data.
var speedKeys = "v1:" + strings.Repeat("0", 64)

// speedOnce are the tables of which a school has one set, however many children it has, and those of the machinery.
var speedOnce = []string{"academic_years", "epochs", "time_grids", "time_windows", "school_levels", "sites", "rooms", "subjects", "offering_types", "school_holidays", "school_dates", "school_settings",
	"demo_personas", "demo_seed", "demo_seed_stamp", "domain_events", "background_jobs", "processed_commands", "schema_migrations", "mail_outbox", "unused_files",
	"family_form_blocks", "document_kinds", "letter_templates", "year_report_templates", "permission_topics", "surveys", "communes", "bus_routes", "care_services"}

// speedSchool is the template of the school. Its name holds everything it depends on but the code of the services, so that a run before a change and one
// after it measure the same school.
func speedSchool(at time.Time) testfx.DerivedTemplate {
	return testfx.DerivedTemplate{Variant: fmt.Sprintf("speed 4 copies=%d now=%s", speedCopies, at.UTC().Format(time.RFC3339)), Fill: func(ctx context.Context, db *pgx.ConnConfig) error {
		dir, err := os.MkdirTemp("", "schulkern-speed-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		env := map[string]string{"SCHULKERN_ENV": "development", "SCHULKERN_DB_URL": testfx.DSN(db), "SCHULKERN_BLOB_DIR": dir, "SCHULKERN_FIELD_KEYS": speedKeys}
		conn, err := pgx.ConnectConfig(ctx, db)
		if err != nil {
			return err
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, `INSERT INTO demo_seed (seeded_at) VALUES ($1) ON CONFLICT DO NOTHING`, at); err != nil {
			return err
		}
		began := time.Now()
		if err := app.DemoResetCommand(ctx, func(k string) string { return env[k] }, clocktest.NewFakeClock(at), nil, io.Discard); err != nil {
			return err
		}
		fmt.Printf("speed: the example data took %.1f s\n", time.Since(began).Seconds())
		keys, err := crypto.ParseKeys(speedKeys)
		if err != nil {
			return err
		}
		return enlarge(ctx, conn, keys)
	}}
}

type speedTable struct {
	name    string
	columns []speedColumn
}

type speedColumn struct {
	name, typ string
	key       bool // the only column of the primary key
	unique    bool // a text that is unique without an ID beside it
	skip      bool // the database makes the value
}

// enlarge adds the copies. The constraints that speak of other rows are off for this connection; the values keep their form.
func enlarge(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys) error {
	rows, err := conn.Query(ctx, `
		SELECT c.relname, a.attname, format_type(a.atttypid, NULL),
		       EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary AND i.indnatts = 1 AND i.indkey[0] = a.attnum),
		       a.atttypid IN ('text'::regtype, 'citext'::regtype) AND EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisunique AND a.attnum = ANY(i.indkey)
		           AND NOT EXISTS (SELECT 1 FROM pg_attribute o WHERE o.attrelid = c.oid AND o.attnum = ANY(i.indkey) AND o.atttypid = 'uuid'::regtype AND o.attname NOT IN ('academic_year_id', 'level_id', 'grid_id', 'site_id'))),
		       a.attgenerated <> '' OR a.attidentity <> ''
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' ORDER BY c.relname, a.attnum`)
	if err != nil {
		return err
	}
	var tables []speedTable
	var name string
	var c speedColumn
	if _, err := pgx.ForEachRow(rows, []any{&name, &c.name, &c.typ, &c.key, &c.unique, &c.skip}, func() error {
		if slices.Contains(speedOnce, name) {
			return nil
		}
		if len(tables) == 0 || tables[len(tables)-1].name != name {
			tables = append(tables, speedTable{name: name})
		}
		t := &tables[len(tables)-1]
		t.columns = append(t.columns, c)
		return nil
	}); err != nil {
		return err
	}
	q := func(s string) string { return pgx.Identifier{s}.Sanitize() }
	exec := func(sql string, args ...any) error {
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			return fmt.Errorf("%s: %w", sql[:min(len(sql), 300)], err)
		}
		return nil
	}
	if err := exec(`SET session_replication_role = replica`); err != nil {
		return err
	}
	// The IDs of everything that is copied: the families, the classes and the teachers without another role first, then whatever names one of them.
	if err := exec(`CREATE TABLE speed_ids (id uuid PRIMARY KEY)`); err != nil {
		return err
	}
	if err := exec(`INSERT INTO speed_ids SELECT student_id FROM students UNION SELECT guardian_id FROM guardians UNION SELECT household_id FROM households UNION SELECT class_id FROM classes
		UNION SELECT user_id FROM users WHERE roles & ~(1 | 2 | 4) = 0 OR user_id IN (SELECT user_id FROM guardians) OR user_id IN (SELECT user_id FROM students) OR user_id IN (SELECT class_teacher_user_id FROM classes)
		UNION SELECT module_id FROM modules`); err != nil {
		return err
	}
	for {
		var before, after int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM speed_ids`).Scan(&before); err != nil {
			return err
		}
		for _, t := range tables {
			var key string
			var of []string
			for _, c := range t.columns {
				if c.key && c.typ == "uuid" {
					key = q(c.name)
				} else if c.typ == "uuid" {
					of = append(of, `EXISTS (SELECT 1 FROM speed_ids s WHERE s.id = t.`+q(c.name)+`)`)
				}
			}
			if key == "" || len(of) == 0 {
				continue
			}
			if err := exec(`INSERT INTO speed_ids SELECT ` + key + ` FROM ` + q(t.name) + ` t WHERE ` + strings.Join(of, " OR ") + ` ON CONFLICT DO NOTHING`); err != nil {
				return err
			}
		}
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM speed_ids`).Scan(&after); err != nil {
			return err
		}
		if after == before {
			break
		}
	}
	if err := exec(`CREATE TABLE speed_map AS SELECT id, k, md5(id::text || k)::uuid AS copy FROM speed_ids, generate_series(1, $1::int) k`, speedCopies); err != nil {
		return err
	}
	if err := exec(`CREATE UNIQUE INDEX ON speed_map (id, k)`); err != nil {
		return err
	}
	if err := exec(`ANALYZE speed_map`); err != nil {
		return err
	}
	for _, t := range tables {
		var into, out, of []string
		for _, c := range t.columns {
			if c.skip {
				continue
			}
			at := "t." + q(c.name)
			into = append(into, q(c.name))
			switch {
			case c.typ == "uuid":
				of = append(of, `EXISTS (SELECT 1 FROM speed_ids s WHERE s.id = `+at+`)`)
				out = append(out, `coalesce((SELECT m.copy FROM speed_map m WHERE m.id = `+at+` AND m.k = n.k), `+at+`)`)
			case c.typ == "uuid[]":
				out = append(out, `CASE WHEN `+at+` IS NULL THEN NULL ELSE ARRAY(SELECT coalesce((SELECT m.copy FROM speed_map m WHERE m.id = x AND m.k = n.k), x) FROM unnest(`+at+`) WITH ORDINALITY u (x, i) ORDER BY i) END`)
			case t.name == "modules" && c.name == "code":
				out = append(out, at+` || '0' || n.k`)
			case c.name == "email":
				out = append(out, `'k' || n.k || '.' || `+at)
			case c.unique:
				out = append(out, at+` || ' ' || n.k`)
			default:
				out = append(out, at)
			}
		}
		if len(of) == 0 {
			continue
		}
		copied := `INSERT INTO ` + q(t.name) + ` (` + strings.Join(into, ", ") + `) SELECT ` + strings.Join(out, ", ") + ` FROM ` + q(t.name) + ` t CROSS JOIN generate_series(1, ` + fmt.Sprint(speedCopies) + `) n (k)
			WHERE ` + strings.Join(of, " OR ")
		// What the school has once more anyway stays once. A deferred constraint knows no ON CONFLICT.
		if exec(copied+` ON CONFLICT DO NOTHING`) != nil {
			if err := exec(copied); err != nil {
				return err
			}
		}
	}
	// A sealed value says whose it is, so that of a copy is sealed anew.
	for _, c := range app.SealedColumns() {
		field := `'` + c.Field + `'`
		if c.FieldColumn != "" {
			field = q(c.FieldColumn) + `::text`
		}
		rows, err := conn.Query(ctx, `SELECT t.`+q(c.ID)+`::text, coalesce((SELECT m.id FROM speed_map m WHERE m.copy = t.`+q(c.ID)+`)::text, ''), `+field+`, `+q(c.Column)+` FROM `+q(c.Table)+` t WHERE `+q(c.Column)+` IS NOT NULL`)
		if err != nil {
			return err
		}
		type value struct {
			ID, Of, Field string
			Held          []byte
		}
		values, err := pgx.CollectRows(rows, pgx.RowToStructByPos[value])
		if err != nil {
			return err
		}
		// The field may be an ID that was copied too.
		fields := map[string]string{}
		rows, err = conn.Query(ctx, `SELECT copy::text, id::text FROM speed_map WHERE copy::text = ANY($1)`, func() (out []string) {
			for _, v := range values {
				out = append(out, v.Field)
			}
			return out
		}())
		if err != nil {
			return err
		}
		var copied, id string
		if _, err := pgx.ForEachRow(rows, []any{&copied, &id}, func() error { fields[copied] = id; return nil }); err != nil {
			return err
		}
		for _, v := range values {
			of, field := v.ID, v.Field
			if v.Of != "" {
				of = v.Of
			}
			if id := fields[field]; id != "" {
				field = id
			}
			if of == v.ID && field == v.Field {
				continue
			}
			plain, err := keys.Open(v.Held, crypto.AAD(of, field))
			if err != nil {
				continue
			}
			anew, err := keys.Seal(plain, crypto.AAD(v.ID, v.Field))
			if err != nil {
				return err
			}
			if err := exec(`UPDATE `+q(c.Table)+` SET `+q(c.Column)+` = $3 WHERE `+q(c.ID)+` = $1::uuid AND `+fieldSQL(field, c.FieldColumn, q)+` = $2`, v.ID, v.Field, anew); err != nil {
				return err
			}
		}
	}
	if err := exec(`DROP TABLE speed_ids, speed_map`); err != nil {
		return err
	}
	if err := exec(`SET session_replication_role = DEFAULT`); err != nil {
		return err
	}
	return exec(`VACUUM ANALYZE`)
}

func fieldSQL(field, column string, q func(string) string) string {
	if column == "" {
		return `$2::text`
	}
	return q(column) + `::text`
}
