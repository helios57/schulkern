# User Journey `UJ-12`: Install & Initialise, Upgrade & Rollback, Restore, Key Rotation & Incident Response

- **Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, connected)
- **Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`, `REQ-TECH-SYS-008`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-DB-003`, `REQ-TECH-DB-009`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-011`, `REQ-TECH-QA-004`, `REQ-TECH-QA-006`, `REQ-TECH-OPS-001`–`REQ-TECH-OPS-005`, `REQ-TECH-OPS-007`–`REQ-TECH-OPS-009`
- **Preconditions:** release images `N` and `N+1` (tag + digest; `N` is the last image rolled out to the test instance, so S2 and S3 are skipped by a declared skip until one exists); scratch PostgreSQL 18; a backup volume.
- **Features:** core only. Phase 0: S1–S4, E1, E2, E5–E7. Phase 6: S5, E4 (with `health`). Phase 11: S6, S7, E3.
- **Test type:** Go integration tests on the real binary and PostgreSQL; `S1` and the full restore also run as the automated release rehearsal of the `deploy/k8s/` manifests on a throwaway cluster or plain containers ([ADR-25](../DECISIONS.md)). No manual steps.

## Scenarios

### `UJ-12.S1` — Install & Initialise a New School (Release Rehearsal)
1. **Action:** The rehearsal pulls the image by digest, applies the `deploy/k8s/` manifests to an empty namespace (app limited to `1 vCPU / 1 GB`), waits for the bootstrap Job and `/readyz`, and runs `schulkern init --school-name "Spiel-Schule" --admin-email admin@demo.schulkern.test` as a one-off Job.
2. **Expected:** Login works through the ingress; the first admin invitation is in Mailpit; default policies exist; the bootstrap Job (`schulkern bootstrap`, idempotent and versioned) has created the database roles and can be run again without a change (the `audit` schema arrives with its first user, `health`, in Phase 6); PostgreSQL is reachable only from the app; the app refuses to start until `SCHULKERN_FIELD_KEYS` is present in the Secret. No operator app account; no personal data in CLI or Job output.

### `UJ-12.S2` — Upgrade `N → N+1` with Connected Clients
1. **Action:** At `Sat 07:00` the roll-out the owner approved (the image reference of `N+1` set in the school's installation) runs `schulkern backup --tag pre-upgrade` and replaces the pod (`N+1` has an additive migration). `UP-01` is connected and has an unsent draft.
2. **Expected:** The migration runs once, no table lock > 2 s, downtime `< 30 s`. `UP-01` reconnects by herself and keeps her draft; no command is applied twice.

### `UJ-12.S3` — Rollback to the Previous Image
1. **Action:** `UP-15` sets tag + digest back to `N`.
2. **Expected:** `N` runs on the `N+1` schema; smoke tests pass; no restore.

### `UJ-12.S4` — Weekly Automated Restore Test
1. **Action:** The weekly CronJob restores the latest local dump from the backup volume into a scratch database.
2. **Expected:** Row counts and blob hashes match; `VerifyChain` is `VALID`; result and restore time (`< 30 min`) emailed to `UP-15`. Encryption and the off-site copy are the cluster mirror's job and are not part of this test.

### `UJ-12.S5` — Field Key Rotation Without Downtime
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS` in the secret store, restarts the pod, runs `schulkern rotate-keys` as a one-off Job.
2. **Expected:** New writes use `key_version = 2`; all rows are re-encrypted with their AAD while reads work, also those of disabled features; a second run changes nothing and an aborted one continues; `v1` can then be removed. The output holds no personal data and no key.

### `UJ-12.S6` — Suspected Breach: Revoke Everything
1. **Action:** The watchdog emails a `CiphertextAADFailure` alert; `UP-15` runs `schulkern revoke-all-sessions` (or `UP-10` does it in the UI with step-up).
2. **Expected:** All sockets close `1008` live. `UP-10` exports the affected scope from both audit trails; FDPIC and family templates are offered, nothing is sent automatically.

### `UJ-12.S7` — Maintenance Notice and Reload Prompt
1. **Action:** `UP-09` announces maintenance `Sat 07:00–07:15`; the upgrade of `UJ-12.S2` runs while `UP-01` is connected.
2. **Expected:** `UP-01` saw the banner before the window. After reconnecting to `N+1` she sees *"Neue Version — neu laden"* and keeps her draft.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-12.E1` | Production boot without `SCHULKERN_FIELD_KEYS` or with an `http://` base URL. | Refuses to start with a precise error. |
| `UJ-12.E2` | Database unreachable for 60 s. | `/readyz` fails, clients show *reconnecting*, then resume; no command applied twice. |
| `UJ-12.E3` | Disk at 90 %. | Alert email and admin banner; uploads continue until a write fails, then a clear message. |
| `UJ-12.E4` | Role `schulkern_app` runs `UPDATE`/`DELETE` on `audit.entries`. | `permission denied`; only the granted functions (`append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`) work. |
| `UJ-12.E5` | The backup CronJob fails for 2 nights (backup volume not writable). | Alert once the last recorded backup is > 26 h old; earlier backups are kept. |
| `UJ-12.E6` | A second instance starts on the same database. | One migration lock and one relay leader; no duplicate `published_seq` or job runs. |
| `UJ-12.E7` | `schulkern init` runs a second time on the initialised database. | Refuses with a precise error; settings, the admin account and the audit trail are unchanged (until the `audit` schema arrives in Phase 6, the outbox, job queue, token and session tables stand for it); the output shows no personal data. |
