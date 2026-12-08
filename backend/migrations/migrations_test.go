package migrations_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The categories of DATA-MODEL §5, and NONE for a table without personal data.
var retention = regexp.MustCompile(`^retention: (NONE|APPLICANT|OPERATIONAL|SAFETY|HEALTH|ACADEMIC|FINANCIAL|AUDIT_HEALTH|AUDIT_ADMIN|INCIDENT)\b`)

// DATA-MODEL §1.10: every table states its retention category (or that it holds no personal
// data) as the start of its comment. A new table without one fails here.
func TestSchema_everyTableStatesItsRetention(t *testing.T) {
	pool := testfx.NewPool(t)
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname, coalesce(obj_description(c.oid, 'pg_class'), '')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	type table struct{ name, comment string }
	tables, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (table, error) {
		var tb table
		err := row.Scan(&tb.name, &tb.comment)
		return tb, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) < 9 {
		t.Fatalf("%d tables found; the query does not see the schema", len(tables))
	}
	personal := map[string]bool{"users": true, "auth_sessions": true, "auth_email_tokens": true, "background_jobs": true}
	for _, tb := range tables {
		m := retention.FindStringSubmatch(tb.comment)
		if m == nil {
			t.Errorf("table %s: its comment %q does not start with \"retention: <CATEGORY>\" (DATA-MODEL §5, or NONE)", tb.name, tb.comment)
			continue
		}
		if personal[tb.name] && m[1] == "NONE" {
			t.Errorf("table %s holds personal data and needs a retention category", tb.name)
		}
	}
}

// DATA-MODEL §1.1: the two extensions exist from the first migration that needs them.
func TestSchema_extensions(t *testing.T) {
	pool := testfx.NewPool(t)
	for _, name := range []string{"btree_gist", "citext"} {
		var exists bool
		if err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)`, name).Scan(&exists); err != nil || !exists {
			t.Errorf("extension %s: exists %t, %v", name, exists, err)
		}
	}
}
