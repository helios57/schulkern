# User Journey `UJ-12`: Install & Initialise, Upgrade & Rollback, Restore, Key Rotation & Incident Response

- **Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, connected)
- **Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`, `REQ-TECH-SYS-008`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-DB-003`, `REQ-TECH-DB-009`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-011`, `REQ-TECH-QA-004`, `REQ-TECH-QA-006`, `REQ-TECH-OPS-001`–`REQ-TECH-OPS-005`, `REQ-TECH-OPS-007`–`REQ-TECH-OPS-009`
- **Preconditions:** releases `N` and `N+1` with SHA-256 checksums; scratch PostgreSQL 18; local SFTP backup target.
- **Features:** core only.
- **Test type:** Go integration tests on the real binary and PostgreSQL; `S1` and the full restore also run as the automated release rehearsal on a fresh container ([ADR-25](../DECISIONS.md)). No manual steps.

## Scenarios

### `UJ-12.S1` — Install & Initialise a New School (Release Rehearsal)
1. **Action:** The rehearsal verifies the checksum, installs on a fresh Debian LTS container (`1 vCPU / 1 GB`) with `deploy/install.sh`, and runs `schulkern init --school-name "Freie Schule Aare" --admin-email admin@demo.schulkern.test`.
2. **Expected:** HTTPS login works; the first admin invitation is in Mailpit; default policies exist; the frozen `audit` DDL is applied; the script reminds the operator to keep an offline copy of `SCHULKERN_FIELD_KEYS`. No operator app account; no personal data in CLI output.

### `UJ-12.S2` — Upgrade `N → N+1` with Connected Clients
1. **Action:** `UP-09` announces maintenance `Sat 07:00–07:15`. At `07:00` the production deploy workflow (started by the owner; the same `deploy/install.sh` steps `UP-15` can run by hand) runs `schulkern backup --tag pre-upgrade`, swaps the binary and restarts (`N+1` has an additive migration).
2. **Expected:** `UP-01` saw the banner. Migration runs once, no table lock > 2 s, downtime `< 30 s`. `UP-01` reconnects, sees *"New version — reload"*, keeps her draft.

### `UJ-12.S3` — Rollback by Starting the Previous Binary
1. **Action:** `UP-15` starts binary `N` again.
2. **Expected:** `N` runs on the `N+1` schema; smoke tests pass; no restore.

### `UJ-12.S4` — Weekly Automated Restore Test
1. **Action:** The weekly job restores the latest local pre-encryption dump into a scratch database.
2. **Expected:** Row counts and blob hashes match; the dump's hash equals the one recorded for the uploaded encrypted file; `VerifyChain` is `VALID`; result and restore time (`< 30 min`) emailed to `UP-15`. Decryption with the `age` key is rehearsed in CI, never on the server.

### `UJ-12.S5` — Field Key Rotation Without Downtime
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS`, restarts, runs `schulkern rotate-keys`.
2. **Expected:** New writes use `key_version = 2`; all rows are re-encrypted with their AAD while reads work; `v1` can then be removed.

### `UJ-12.S6` — Suspected Breach: Revoke Everything
1. **Action:** The watchdog emails a `CiphertextAADFailure` alert; `UP-15` runs `schulkern revoke-all-sessions` (or `UP-10` does it in the UI with step-up).
2. **Expected:** All sockets close `1008` live. `UP-10` exports the affected scope from both audit trails; FDPIC and family templates are offered, nothing is sent automatically.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-12.E1` | Production boot without `SCHULKERN_FIELD_KEYS` or with an `http://` base URL. | Refuses to start with a precise error. |
| `UJ-12.E2` | Database unreachable for 60 s. | `/readyz` fails, clients show *reconnecting*, then resume; no command applied twice. |
| `UJ-12.E3` | Disk at 90 %. | Alert email and admin banner; uploads continue until a write fails, then a clear message. |
| `UJ-12.E4` | Role `schulkern_app` runs `UPDATE`/`DELETE` on `audit.entries`. | `permission denied`; only the granted functions (`append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`) work. |
| `UJ-12.E5` | Backup target unreachable for 2 nights. | Alert once the last backup is > 26 h old; local backups kept until upload succeeds. |
| `UJ-12.E6` | A second instance starts on the same database. | One migration lock and one relay leader; no duplicate `published_seq` or job runs. |
