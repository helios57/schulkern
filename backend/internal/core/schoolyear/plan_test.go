package schoolyear_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
)

// statements keeps what a call sends to the database.
type statements struct{ list []pgx.TraceQueryStartData }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.list = append(s.list, d)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// UJ-07.S6, S21, S28 (Go side): PostgreSQL compiles a statement (JIT) once its plan is estimated above jit_above_cost, and that alone took more than a second for
// the list of the children. Without statistics, as in a new installation, the estimate was 100 to 1000 times that of a usual list. Asked here is the estimate, never
// the time, so the machine does not matter.
func TestPlansStaySmall(t *testing.T) {
	s := newSuite(t)
	y := s.next()
	ctx := context.Background()
	mara := s.text(`SELECT student_id::text FROM students WHERE first_name = 'Mara'`)
	limit, err := strconv.ParseFloat(s.text(`SELECT setting FROM pg_settings WHERE name = 'jit_above_cost'`), 64)
	if err != nil || limit <= 0 {
		t.Fatalf("jit_above_cost: %v %v", limit, err)
	}

	sent := &statements{}
	cfg := s.pool.Config()
	cfg.ConnConfig.Tracer = sent
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	children, err := schoolyear.Children(ctx, traced, y.ID, y.First)
	s.must(err)
	for what, do := range map[string]func() error{
		"groups":      func() error { _, err := schoolyear.Groups(ctx, traced, y.ID, children); return err },
		"the list":    func() error { _, err := schoolyear.Students(ctx, traced, y.ID, ""); return err },
		"one child":   func() error { _, err := schoolyear.Students(ctx, traced, y.ID, mara); return err },
		"the removal": func() error { _, err := schoolyear.Count(ctx, traced, y.ID); return err },
		"a save": func() error {
			return pgx.BeginFunc(ctx, traced, func(tx pgx.Tx) error {
				_, err := schoolyear.SaveStudents(ctx, tx, s.now, s.actor, y.ID, []schoolyear.Save{{StudentID: mara, Choice: schoolyear.Choice{Goes: of(true)}}})
				return err
			})
		},
	} {
		if err := do(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}

	// What autovacuum may have learned meanwhile is forgotten.
	s.exec(`SELECT pg_clear_relation_stats('public', c.relname::text) FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	s.exec(`SELECT pg_clear_attribute_stats('public', c.relname::text, a.attname::text, false) FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	asked := 0
	for _, q := range sent.list {
		if !strings.Contains(q.SQL, "year_enrolments") && !strings.Contains(q.SQL, "proposed_class") {
			continue
		}
		asked++
		var plan []struct {
			Plan struct {
				Cost float64 `json:"Total Cost"`
			}
		}
		if err := json.Unmarshal([]byte(s.text(`EXPLAIN (FORMAT JSON) `+q.SQL, q.Args...)), &plan); err != nil {
			t.Fatal(err)
		}
		if cost := plan[0].Plan.Cost; cost <= 0 || cost > limit/10 {
			t.Errorf("a plan of %.0f, compiled above %.0f:\n%s", cost, limit, q.SQL)
		}
	}
	if asked != 5 {
		t.Errorf("%d statements asked for the plan, want 5", asked)
	}
}
