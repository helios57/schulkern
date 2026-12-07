# User Journey `UJ-12`: Install & Initialise, Upgrade & Rollback, Restore, Key Rotation & Incident Response

- **Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, connected)
- **Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`, `REQ-TECH-OPS-001`–`REQ-TECH-OPS-010`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-011`, `REQ-TECH-DB-009`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-QA-006`
- **Preconditions:**
  1. Releases `N` and `N+1` with SHA-256 checksums; scratch PostgreSQL 18 database; local SFTP/S3-compatible backup target.
- **Test type:** `S2`–`S5`, `E2`–`E6`: Go integration tests, real PostgreSQL and binary. `S1` and the full restore: automated release rehearsal on a fresh container in CI ([ADR-25](../DECISIONS.md)).

## Scenarios

### `UJ-12.S1` — Install & Initialise a New School (Release Rehearsal)
1. **Action:** `UP-15` checks the SHA-256, installs on a fresh Debian LTS VM (`1 vCPU / 1 GB`), runs `schulkern init --school-name "Freie Schule Aare" --admin-email admin@demo.schulkern.test` (base URL `https://app.schulkern.test` from the environment file).
2. **Expected:** HTTPS login within 1 h. First `SCHOOL_ADMIN` invitation arrives (Mailpit). Default policies exist. `UP-15` has no application account; no personal data in CLI output.

### `UJ-12.S2` — Upgrade `N → N+1` with Connected Clients
1. **Action:** `UP-09` sets a maintenance notice `Sat 07:00–07:15`. At 07:00 `UP-15` runs `schulkern backup --tag pre-upgrade`, swaps the binary, restarts. `N+1` has an additive migration.
2. **Expected:** `UP-01` saw the banner. Migrations run on start under `pg_advisory_lock`; no lock > 2 s; downtime `< 30 s`. `UP-01` reconnects via `resilientStream`, sees *"New version — reload"*, keeps the unsent draft.

### `UJ-12.S3` — Rollback by Starting the Previous Binary
1. **Action:** `UP-15` starts binary `N` again.
2. **Expected:** `N` runs on the `N+1` schema (`REQ-TECH-DB-009`); smoke tests pass; no restore.

### `UJ-12.S4` — Weekly Automated Restore Test
1. **Action:** Weekly job restores the latest backup into a scratch database.
2. **Expected:** Row counts and blob hashes match; `VerifyChain()` on the restored `audit` schema `VALID`; result emailed to `UP-15`; restore time recorded (`< 30 min`).

### `UJ-12.S5` — Field Key Rotation Without Downtime
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS`, restarts, runs `schulkern rotate-keys`.
2. **Expected:** New writes `key_version = 2`; job re-encrypts all rows with original AAD while reads work. When no row uses `v1`, it is removed; all rows decrypt.

### `UJ-12.S6` — Suspected Breach: Revoke Everything
1. **Action:** Watchdog emails a `CiphertextAADFailure` alert. `UP-15` runs `schulkern revoke-all-sessions` (or `UP-10`: *Revoke all sessions* with step-up).
2. **Expected:** All sockets close `1008` in `< 1 s`; everyone re-logs in. `UP-10` exports the affected scope from the admin audit trail and the `audit` schema. EDÖB and family templates from the runbook used manually; nothing sent automatically.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-12.E1` | Production boot without `SCHULKERN_FIELD_KEYS` or with an `http://` base URL. | Refuses to start, precise error; never degraded. |
| `UJ-12.E2` | Database unreachable 60 s. | `/readyz` fails; clients show *"reconnecting"*; then pool recovers, clients resume via `resilientStream`, no command applied twice. |
| `UJ-12.E3` | Disk at 90%. | Watchdog alert email and an admin banner; uploads continue until a write actually fails, then a clear message; portal otherwise normal. |
| `UJ-12.E4` | Role `schulkern_app` runs `UPDATE`/`DELETE` on `audit.entries`. | PostgreSQL `permission denied`; only `audit.append(...)` works. |
| `UJ-12.E5` | Backup target unreachable 2 nights. | Watchdog alert email when last backup > 26 h old; local backups kept until upload succeeds. |
| `UJ-12.E6` | Second instance started against the same database. | One holds migration lock and outbox relay leadership; no event gets two `published_seq`; no job runs twice. |
