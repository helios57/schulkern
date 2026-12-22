# User Journey `UJ-12`: Install & Initialise, Upgrade & Rollback, Restore, Key Rotation & Incident Response

- **Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, connected), `UP-04` (Teacher Lukas)
- **Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`, `REQ-TECH-SYS-008`, `REQ-TECH-RPC-005`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-DB-003`, `REQ-TECH-DB-009`, `REQ-TECH-SEC-006`, `REQ-TECH-SEC-011`, `REQ-TECH-QA-004`, `REQ-TECH-QA-006`, `REQ-TECH-OPS-001`–`REQ-TECH-OPS-005`, `REQ-TECH-OPS-007`–`REQ-TECH-OPS-009`
- **Preconditions:** release images `N` and `N+1` (tag + digest; `N` is the last image rolled out to the test instance, so S2 and S3 are skipped by a declared skip until one exists); scratch PostgreSQL 18; a backup volume.
- **Features:** core only. Phase 0: S1–S4, E1, E2, E5–E7. Phase 6: S5, E4 (with `health`). Phase 11: S6, S7, E3, E30.
- **Test type:** Playwright for S6, S7 and E30, whose screens are named; all other steps are Go integration tests on the real binary and PostgreSQL; `S1` and the full restore also run as the automated release rehearsal of the `deploy/k8s/` manifests on a throwaway cluster or plain containers ([ADR-25](../DECISIONS.md)). No manual steps.
- **Phone (390 px):** S6 and S7 also run in the phone project (boards `Incident`, `Maintenance`).

## Scenarios

### `UJ-12.S1` — Install & Initialise a New School (Release Rehearsal)
1. **Action:** The rehearsal pulls the image by digest, applies the `deploy/k8s/` manifests to an empty namespace (app limited to `1 vCPU / 1 GB`), waits for the bootstrap Job and `/readyz`, and runs `schulkern init --school-name "Spiel-Schule" --admin-email admin@demo.schulkern.test` as a one-off Job.
2. **Expected:** Login works through the ingress; the first admin invitation is in Mailpit; default policies exist; the bootstrap Job (`schulkern bootstrap`, idempotent and versioned) has created the database roles and the schema `audit` and can be run again without a change; PostgreSQL is reachable only from the app; the app refuses to start until `SCHULKERN_FIELD_KEYS` is present in the Secret. No operator app account; no personal data in CLI or Job output.

### `UJ-12.S2` — Upgrade `N → N+1` with Connected Clients
1. **Action:** At `Sat 07:00` the roll-out the owner approved (the image reference of `N+1` set in the school's installation) runs `schulkern backup --tag pre-upgrade` and replaces the pod (`N+1` has an additive migration). `UP-01` is connected and has an unsent draft.
2. **Expected:** The migration runs once, no table lock > 2 s, downtime `< 30 s`. `UP-01` reconnects by herself and keeps her draft; no command is applied twice.

### `UJ-12.S3` — Rollback to the Previous Image
1. **Action:** `UP-15` sets tag + digest back to `N`.
2. **Expected:** `N` runs on the `N+1` schema; smoke tests pass; no restore.

### `UJ-12.S4` — Weekly Automated Restore Test
1. **Action:** The weekly CronJob restores the latest local dump from the backup volume into a scratch database.
2. **Expected:** Row counts and blob hashes match; the access log is imported and its chain is `VALID` (a backup of a changed or emptied log fails the test with class `audit_chain`, and the earlier backup still has the original); `schulkern restore` refuses such a backup and names the way on; result and restore time (`< 30 min`) emailed to `UP-15`. Encryption and the off-site copy are the cluster mirror's job and are not part of this test.

### `UJ-12.S5` — Field Key Rotation Without Downtime
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS` in the secret store, starts the server with it and runs `schulkern rotate-keys` in its container.
2. **Expected:** New writes use `key_version = 2`; all rows are re-encrypted with their AAD while reads work, also those of disabled features; what somebody saves meanwhile stays; a second run changes nothing and an aborted one continues; `v1` can then be removed, and a teacher signs in with her second factor before, during and after. It refuses, changes nothing and says why when the running server does not know `v2` or has another key under that number, when the newest key does not stand first, and when a stored value does not open, also one under `v2` (the secret was generated again). A backup from before names `v1` as missing in `schulkern restore --check`. The output holds no personal data and no key.

### `UJ-12.S6` — Suspected Breach: Revoke Everything
1. **Action:** The watchdog emails a `CiphertextAADFailure` alert to the operator and `UP-10`. `UP-10` opens *Vorfall*, ends all sessions with step-up, signs in again, exports both audit trails for `2027-01-04` to `2027-01-11` and opens the template for the authority (screens: `Incident`). *(Go)* `UP-15` does the same with `schulkern revoke-all-sessions`.
2. **Expected:** All sockets close `1008` live, also that of `UP-01` in a second browser and `UP-10`'s own; every ticket and every personal API key is gone, and everybody signs in anew. `UP-10` exports the affected scope from both audit trails; the templates for the data protection authority (the FDPIC, or the canton's authority where the school acts under a public mandate) and for the families are offered in four languages with the contents Art. 15 DSV asks for; nothing is sent automatically (after `quiesce` the alert is the only mail). The incident record is kept at least 2 years from the notification.

### `UJ-12.S7` — Maintenance Notice and Reload Prompt
1. **Action:** On `2027-01-11` `UP-09` announces maintenance for Saturday `2027-01-16 07:00–07:15` in *Einstellungen → Wartung*; the upgrade of `UJ-12.S2` runs while `UP-01` is connected and has half-written a request in *Daten berichtigen oder löschen* (screens: `SettingsSchool`, `Maintenance`).
2. **Expected:** `UP-01` sees the banner from the announcement on and can close it; during the window it says that the page reconnects by itself, and after the window it is gone without an event. After reconnecting to `N+1` she sees *"Neue Version — neu laden"*, reloads and keeps her draft. Nobody gets an email about the maintenance; `UP-09` can change or remove the notice.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-12.E1` | Production boot without `SCHULKERN_FIELD_KEYS` or with an `http://` base URL. | Refuses to start with a precise error. |
| `UJ-12.E2` | Database unreachable for 60 s. | `/readyz` fails, clients show *reconnecting*, then resume; no command applied twice. |
| `UJ-12.E3` | Disk at 90 %. | Alert email to the operator once, and the fact for the admin banner is set; uploads continue until a write fails, then the call answers `RESOURCE_EXHAUSTED` `disk_full` without technical details, and nothing is half stored. |
| `UJ-12.E30` | After the watchdog has seen the disk above the alert threshold, `UP-09` opens the overview; `UP-04` uploads a document while the blob directory takes no more writes (screens: `Dashboard`, `Maintenance`). | `UP-09` sees *Der Speicher ist fast voll* with the share used; `UP-04` reads that the file was not saved, that the school knows, and *Nochmals versuchen*; the rest of the app works. When space is free again the banner disappears live. |
| `UJ-12.E4` | Role `schulkern_app` runs `UPDATE`/`DELETE` on `audit.entries`. | `permission denied`, also for reading the table, moving the end of the chain or replacing a function; only the granted functions (`append`, `read_for_dpo`, `verify_chain`, `export_since`, `prune`) work. `schulkern check-access-log` prints the number of entries and `VALID`; after the superuser removes an entry it names it, raises the alarm and fails. `schulkern settle-access-log` with a name and a reason closes the incident as superuser, never as the app's role: the reason is an entry, and the next check is `VALID` again. After the schema was dropped, `schulkern restore --by <who> --access-log-only --backup <name>` brings the log back as superuser: it goes on after the highest number known, the lost ones stay a gap, and an entry and the alarm to the operator and the DPO name who did it, the backup and the lost numbers. |
| `UJ-12.E5` | The backup CronJob fails for 2 nights (backup volume not writable). | Alert once the last recorded backup is > 26 h old; earlier backups are kept. |
| `UJ-12.E6` | A second instance starts on the same database. | One migration lock and one relay leader; no duplicate `published_seq` or job runs. |
| `UJ-12.E7` | `schulkern init` runs a second time on the initialised database. | Refuses with a precise error; settings, the admin account, the admin audit trail, the outbox, the job queue, tokens and sessions are unchanged; the output shows no personal data. |
