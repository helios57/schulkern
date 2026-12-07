# User Journey `UJ-12`: Tenant Provisioning, Upgrade & Rollback, Backup Restore, Key Rotation & Breach Response

- **Primary Actors:** `UP-15` (Operator Ivo), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-01` (Parent Mirjam, as a connected user)
- **Covered Customer Requirements:** `REQ-CUST-GOV-016`, `REQ-CUST-GOV-017`
- **Covered Technical Requirements:** `REQ-TECH-OPS-001` – `REQ-TECH-OPS-010`, `REQ-TECH-SEC-011`, `REQ-TECH-DB-009`, `REQ-TECH-RPC-007`, `REQ-TECH-RPC-011`, `REQ-TECH-SYS-008`, `REQ-TECH-QA-006`

These scenarios run in the **infrastructure test suite** on disposable VMs (`e2e/infra/`), not in the regular browser suite.

---

## Preconditions (Test Seed)
1. A fresh Debian LTS VM with `1 vCPU / 1 GB RAM`, the release artifact of version `N` (signed, with SBOM), and an off-site backup target (local S3-compatible test server).

---

## Happy-Path Scenarios

### `UJ-12.S1` — Install & Provision a New School Tenant
1. **Action:** `UP-15` verifies the release checksum and signature, runs the documented install, and executes `schulkern tenant create --name "Freie Schule Aare" --base-url https://app.schulkern.test --admin-email admin@demo.schulkern.test`.
2. **Expected Result:** HTTPS login works in under 30 minutes. The first `SCHOOL_ADMIN` invitation arrives in Mailpit. Default policies (holidays, cutoffs, quiet hours, retention) exist. `UP-15` has **no** application account, and the CLI output contains no personal data.

### `UJ-12.S2` — Planned Maintenance & Upgrade `N → N+1` with Live Clients
1. **Action:** `UP-15` schedules maintenance for `Sat 07:00`. `UP-01` is connected. At 07:00 `UP-15` runs `schulkern upgrade` (includes an expand migration).
2. **Expected Result:** `UP-01` saw the maintenance banner beforehand. A pre-upgrade backup is taken, the migration holds no lock longer than 2 s, and downtime is `< 30 s`. `UP-01`'s client reconnects via `resilientStream`, detects the new bundle hash, and reloads without losing an unsaved draft message.

### `UJ-12.S3` — Failed Upgrade Rolls Back Automatically
1. **Action:** Version `N+2` is deployed with an intentionally failing readiness check.
2. **Expected Result:** The upgrade command detects `/readyz` failing for 60 s and restarts binary `N+1` against the expanded schema (which it supports). Service is restored, and an alert reaches `UP-15`.

### `UJ-12.S4` — Backup → Wipe → Restore Drill
1. **Action:** The monthly drill restores the latest backup plus WAL to a scratch VM.
2. **Expected Result:** Row counts and blob hashes match, `VerifyChain()` on the restored audit log is `VALID`, and a smoke login with a test persona succeeds. RTO is measured and recorded (`< 15 min`), and the drill report is stored.

### `UJ-12.S5` — Zero-Downtime Field Key Rotation
1. **Action:** `UP-15` prepends `v2:` to `SCHULKERN_FIELD_KEYS`, restarts, and runs `schulkern rotate-keys`.
2. **Expected Result:** New writes use `key_version = 2`. The background job re-seals all rows with their original AAD, while reads keep working throughout. When `MIN(key_version) = 2`, `v1` is removed, and a subsequent decrypt of any row succeeds.

### `UJ-12.S6` — Suspected Breach: Revoke Everything & Notify
1. **Action:** An alert shows a `CiphertextAADFailure` spike. `UP-10` triggers *Revoke all sessions* in the DPO view (step-up required); alternatively, `UP-15` runs `schulkern revoke-all-sessions`.
2. **Expected Result:** All sockets close with `1008` in `< 1 s`, and every user must log in again. `UP-10` exports the affected-record scope from the DSV and admin audit trails, and the system generates pre-filled EDÖB and family notification drafts. Nothing is sent automatically.

---

## Edge & Failure Cases

| Case ID | Trigger / Failure | Expected System Behavior |
| :--- | :--- | :--- |
| `UJ-12.E1` | Boot with a missing `SCHULKERN_FIELD_KEYS` or an `http://` base URL in production. | Refuses to start (fail-closed) with a precise error, and never starts in a degraded mode. |
| `UJ-12.E2` | The audit sink process is down. | Sensitive reads/writes fail closed (`UNAVAILABLE`), non-sensitive features keep working, and `/readyz` reports degraded with an alert. |
| `UJ-12.E3` | The disk reaches 90%. | An alert fires, uploads are rejected with a clear message, and the database and audit sink keep a protected reserve. |
| `UJ-12.E4` | The operator attempts break-glass `psql` access without recording a reason. | The wrapper refuses. With a reason, the access is logged to both audit trails and shown to `UP-10` at next login. |
| `UJ-12.E5` | The backup target is unreachable for 2 nights. | `backup age > 26 h` alert, and local backups are retained until the upload succeeds. |
| `UJ-12.E6` | A release artifact signature does not match. | The install/upgrade script aborts before touching the system. |
