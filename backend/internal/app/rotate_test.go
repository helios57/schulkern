package app

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every bytea column of the database is either declared as sealed, so `schulkern rotate-keys` finds it, or named here with what it holds. A new
// sealed column that nobody declares would stay under the old key and be lost with it.
func TestSealedColumns_noneIsForgotten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	sealed := map[string]bool{}
	for _, c := range SealedColumns() {
		sealed[c.Name()] = true
		// The ID stands in the AAD: it is the one uuid that names the row, with the field where the row holds its name.
		var unique bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = $1::regclass AND i.indisunique AND i.indpred IS NULL
			AND (SELECT array_agg(a.attname::text ORDER BY a.attname) FROM pg_attribute a WHERE a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)) =
			    (SELECT array_agg(x ORDER BY x) FROM unnest(ARRAY[$2, NULLIF($3, '')]) AS x WHERE x IS NOT NULL))`, c.Table, c.ID, c.FieldColumn).Scan(&unique); err != nil || !unique {
			t.Errorf("%s: %s names no row alone (%v)", c.Name(), c.ID, err)
		}
	}
	// Each one by table and column: a sealed column of a usual name in another table must not pass.
	plain := map[string]bool{}
	for _, names := range []string{
		// Protobuf messages
		`announcement_changes.payload auth_sessions.demo_appearance background_jobs.payload comm_sendings.params device_pairings.appearance domain_events.payload module_completions.goal_ratings module_completions.upgrades notifications.payload
		 override_requests.payload plan_reflections.payload processed_commands.response reflection_catalogs.payload school_settings.theme self_reflections.payload
		 survey_settings.payload surveys.form sync_runs.report users.appearance`,
		// hashes
		`access_log_checks.last_hash api_keys.key_hash auth_email_tokens.token_hash auth_oauth_states.browser_hash auth_oauth_states.state_hash auth_sessions.refresh_hash
		 auth_sessions.session_hash auth_ws_tickets.ticket_hash backup_runs.log_hash device_codes.code_hash device_codes.refresh_hash
		 device_pairings.refresh_hash device_pairings.session_hash device_tickets.ticket_hash ical_feeds.token_hash invitations.token_hash`,
		// images
		`school_settings.logo`,
	} {
		for _, name := range strings.Fields(names) {
			plain[name] = true
		}
	}
	rows, err := pool.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public' AND data_type = 'bytea' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if sealed[name] {
			found++
		} else if !plain[name] {
			t.Errorf("%s is a new bytea column: declare it as sealed where it is written (feature.Feature.Sealed) or name here what it holds", name)
		}
	}
	if found != len(sealed) {
		t.Errorf("%d of %d declared columns exist", found, len(sealed))
	}
}
