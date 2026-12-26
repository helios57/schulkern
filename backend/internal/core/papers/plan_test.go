package papers_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// statements keeps what a call sends to the database.
type statements struct{ list []pgx.TraceQueryStartData }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.list = append(s.list, d)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// UJ-17.S202, S205 (Go side): the lists of everybody stay below the estimate from which on PostgreSQL compiles a statement, also in a new installation without statistics
// (as in core/schoolyear).
func TestPlansStaySmall(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	limit, err := strconv.ParseFloat(s.text(`SELECT setting FROM pg_settings WHERE name = 'jit_above_cost'`), 64)
	if err != nil || limit <= 0 {
		t.Fatalf("jit_above_cost: %v %v", limit, err)
	}
	sent := &statements{}
	cfg := s.pool.Config()
	cfg.ConnConfig.Tracer = sent
	traced, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	s.on(traced, s.keys)
	for _, team := range []bool{false, true} {
		s.ok("the list", s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{Team: team}, &pieces[corev1.ListDocumentStatesResponse]{ctx: s.as(karin)}))
	}
	_, err = s.svc.ListMyDocuments(s.as(mirjam), &corev1.ListMyDocumentsRequest{})
	s.ok("the family", err)

	// What autovacuum may have learned meanwhile is forgotten.
	s.exec(`SELECT pg_clear_relation_stats('public', c.relname::text) FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	s.exec(`SELECT pg_clear_attribute_stats('public', c.relname::text, a.attname::text, false) FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	asked := 0
	for _, q := range sent.list {
		if !strings.HasPrefix(strings.TrimSpace(q.SQL), "SELECT") && !strings.HasPrefix(strings.TrimSpace(q.SQL), "WITH") {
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
	if asked < 10 {
		t.Errorf("only %d statements asked for the plan", asked)
	}
}
