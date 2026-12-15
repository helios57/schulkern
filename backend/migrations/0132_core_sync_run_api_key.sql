-- 0132_core_sync_run_api_key: a stored sync run remembers the API key it came through (slice 1D.23; REQ-TECH-RPC-017,
-- UJ-13.S16). The name of the key at the time of the dry run, "" for a run made in the browser; the page Personen-Import
-- shows it as "Probelauf über API: <name>". The previous binary neither reads nor writes the column, which has a default.
ALTER TABLE sync_runs ADD COLUMN created_via_api_key text NOT NULL DEFAULT '';
