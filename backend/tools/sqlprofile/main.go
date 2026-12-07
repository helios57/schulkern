// Command sqlprofile reports the slowest SQL statements of a test run with
// their plans (AGENTS.md §10 "Profile every slice"). It reads
// pg_stat_statements of the test PostgreSQL (deploy/compose.yaml preloads it),
// which counts the statements of every database, also of the per-test clones
// that are gone by now.
//
//	go run ./tools/sqlprofile reset     forget the statistics (before the run)
//	go run ./tools/sqlprofile report    the top statements by total time, each with its generic plan
//
// The plan of a statement is taken with EXPLAIN (GENERIC_PLAN) on a fresh
// clone of the fixture template, so it shows the plan for the seeded data.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

const top = 15

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "reset" && os.Args[1] != "report") {
		fmt.Fprintln(os.Stderr, "usage: sqlprofile reset|report")
		os.Exit(2)
	}
	if err := run(context.Background(), os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "sqlprofile:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string) error {
	admin, err := testfx.AdminConfig()
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
		return fmt.Errorf("pg_stat_statements is not available (shared_preload_libraries): %w", err)
	}
	if command == "reset" {
		_, err := conn.Exec(ctx, "SELECT pg_stat_statements_reset()")
		return err
	}

	type statement struct {
		query         string
		calls         int64
		totalMs, mean float64
		maxMs         float64
		rows          int64
	}
	rows, err := conn.Query(ctx, `
		SELECT q, sum(calls)::bigint, sum(total_exec_time)::float8,
		       (sum(total_exec_time) / sum(calls))::float8, max(max_exec_time)::float8, sum(rows)::bigint
		FROM (SELECT *, regexp_replace(query, 'schulkern_(t|tpl)_[0-9a-f]+', 'schulkern_\1_…', 'g') AS q
		      FROM pg_stat_statements WHERE query NOT ILIKE '%pg_stat_statements%') s
		GROUP BY q
		ORDER BY sum(total_exec_time) DESC
		LIMIT $1`, top)
	if err != nil {
		return err
	}
	statements, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (statement, error) {
		var s statement
		err := row.Scan(&s.query, &s.calls, &s.totalMs, &s.mean, &s.maxMs, &s.rows)
		return s, err
	})
	if err != nil {
		return err
	}

	name, cloneCfg, err := testfx.CreateClone(ctx, admin)
	if err != nil {
		return err
	}
	defer func() { _ = testfx.DropDatabase(ctx, admin, name) }()
	clone, err := pgx.ConnectConfig(ctx, cloneCfg)
	if err != nil {
		return err
	}
	defer clone.Close(ctx)

	fmt.Printf("Slowest SQL statements by total time (top %d, all databases of the run)\n\n", top)
	for i, s := range statements {
		fmt.Printf("#%d  total %.2f ms · calls %d · mean %.3f ms · max %.2f ms · rows %d\n    %s\n",
			i+1, s.totalMs, s.calls, s.mean, s.maxMs, s.rows, oneLine(s.query))
		if plannable(s.query) {
			plan, err := explain(ctx, clone, s.query)
			if err != nil {
				fmt.Printf("    plan: not available (%s)\n", firstLine(err.Error()))
			} else {
				for _, line := range plan {
					fmt.Printf("    | %s\n", line)
				}
			}
		} else {
			fmt.Println("    plan: none (utility statement)")
		}
		fmt.Println()
	}
	return nil
}

// plannable reports whether EXPLAIN accepts the statement.
func plannable(query string) bool {
	word := strings.ToUpper(strings.Fields(query + " x")[0])
	switch word {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "WITH", "MERGE":
		return true
	}
	return false
}

func explain(ctx context.Context, conn *pgx.Conn, query string) ([]string, error) {
	// EXPLAIN without ANALYZE runs nothing. The statement still holds its $n placeholders, so it goes
	// over the simple protocol as plain text (pgx would ask for arguments).
	results, err := conn.PgConn().Exec(ctx, "EXPLAIN (GENERIC_PLAN) "+query).ReadAll()
	if err != nil {
		return nil, err
	}
	var plan []string
	for _, result := range results {
		for _, row := range result.Rows {
			plan = append(plan, string(row[0]))
		}
	}
	return plan, nil
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300] + " …"
	}
	return s
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
