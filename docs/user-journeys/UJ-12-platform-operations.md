# User Journey `UJ-12`: Install & Provision, Upgrade & Rollback, Restore, Key Rotation & Incident Response

- **Primary Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, as a connected user)
- **Covered Customer Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`
- **Covered Technical Requirements:** `REQ-TECH-OPS-001` – `REQ-TECH-OPS-010`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-011`, `REQ-TECH-DB-009`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-QA-006`

Operations are deliberately simple ([DECISIONS.md](../DECISIONS.md) D-11–D-13). `S2`–`S5` and `E2`–`E6` run as Go integration tests against real PostgreSQL and the real binary. `S1` and the yearly full restore are a manual release checklist on a fresh VM.

---

## Preconditions (Test Seed)
1. Release artifacts of versions `N` and `N+1` (with SHA-256 checksums), a scratch PostgreSQL 18 database, and a local SFTP/S3-compatible test target for backups.

---

## Happy-Path Scenarios

### `UJ-12.S1` — Install & Provision a New School (Release Checklist)
1. **Action:** `UP-15` checks the release SHA-256, follows the install guide on a fresh Debian LTS VM (`1 vCPU / 1 GB`), and runs `schulkern tenant create --name "Freie Schule Aare" --base-url https://app.schulkern.test --admin-email admin@demo.schulkern.test`.
2. **Expected Result:** HTTPS login works within 1 hour of starting. The first `SCHOOL_ADMIN` invitation arrives (Mailpit in the test VM). Default policies exist. `UP-15` has **no** application account, and no CLI output contains personal data.

### `UJ-12.S2` — Upgrade `N → N+1` with Connected Clients
1. **Action:** `UP-09` sets a maintenance notice for `Sat 07:00–07:15`. At 07:00, `UP-15` runs `schulkern backup --tag pre-upgrade`, replaces the binary and restarts the service. `N+1` contains an additive migration.
2. **Expected Result:** `UP-01` saw the notice banner beforehand. Migrations run on start under `pg_advisory_lock`, no lock is held longer than 2 s, and downtime is `< 30 s`. `UP-01`'s client reconnects via `resilientStream`, offers *"New version — reload"*, and keeps the unsent draft message.

### `UJ-12.S3` — Rollback by Starting the Previous Binary
1. **Action:** After the upgrade to `N+1`, `UP-15` decides to roll back and starts binary `N` again.
2. **Expected Result:** `N` starts against the `N+1` schema (backward compatible per `REQ-TECH-DB-009`), the smoke tests pass, and no restore is needed.

### `UJ-12.S4` — Weekly Automated Restore Test
1. **Action:** The weekly job restores the latest backup into a scratch database.
2. **Expected Result:** Row counts and blob hashes match, `VerifyChain()` on the restored audit schema is `VALID`, and the result is emailed to `UP-15`. Restore time is recorded (`< 30 min`).

### `UJ-12.S5` — Field Key Rotation Without Downtime
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS`, restarts, and runs `schulkern rotate-keys`.
2. **Expected Result:** New writes use `key_version = 2`, and the job re-encrypts all rows with their original AAD while reads keep working. Once no row uses `v1`, it is removed, and every row still decrypts.

### `UJ-12.S6` — Suspected Breach: Revoke Everything
1. **Action:** A `CiphertextAADFailure` alert email arrives. `UP-15` runs `schulkern revoke-all-sessions` (or `UP-10` uses *Revoke all sessions* with step-up).
2. **Expected Result:** All sockets close with `1008` in `< 1 s`, and every user must log in again. `UP-10` exports the affected scope from both audit trails. The runbook's EDÖB and family templates are used manually; nothing is sent automatically.

---

## Edge & Failure Cases

| Case ID | Trigger / Failure | Expected System Behavior |
| :--- | :--- | :--- |
| `UJ-12.E1` | Boot with a missing `SCHULKERN_FIELD_KEYS` or an `http://` base URL in production. | Refuses to start (fail-closed) with a precise error message, and never starts in a degraded mode. |
| `UJ-12.E2` | The database becomes unreachable for 60 s. | `/readyz` fails, and clients show *"reconnecting"*. After the DB returns, the pool recovers, clients resume via `resilientStream` and no command is applied twice. |
| `UJ-12.E3` | The disk reaches 90%. | An alert email is sent, and uploads are rejected with a clear message. Normal portal use continues. |
| `UJ-12.E4` | Application code (role `schulkern_app`) attempts `UPDATE` or `DELETE` on `audit.entries`. | `permission denied` from PostgreSQL. Only `audit.append(...)` works (D-04). |
| `UJ-12.E5` | The backup target is unreachable for 2 nights. | An alert fires when the last backup is older than 26 h. Local backups are kept until the upload succeeds. |
| `UJ-12.E6` | A second instance is started accidentally against the same database. | Only one instance holds the migration lock and the outbox relay leadership. No event gets two `published_seq` values, and no job runs twice. |
